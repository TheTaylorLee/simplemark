package main

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"embed"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"html/template"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"golang.org/x/crypto/bcrypt"
)

const (
	authCookieName       = "simplemark_session"
	authSessionLifetime  = 12 * time.Hour
	authLoginWindow      = 15 * time.Minute
	authLoginMaxAttempts = 5
)

//go:embed templates/login.html
var loginTemplateFiles embed.FS

var loginTemplate = template.Must(template.ParseFS(loginTemplateFiles, "templates/login.html"))

var authSessions = newAuthSessions()
var dummyAuthPasswordHash = func() []byte {
	hash, err := bcrypt.GenerateFromPassword(authenticationPasswordInput("unused placeholder"), bcrypt.DefaultCost)
	if err != nil {
		panic(fmt.Sprintf("generate dummy authentication hash: %v", err))
	}
	return hash
}()

const authenticationPasswordHashPrefix = "sha256:"

type loginPageData struct {
	BackgroundURL       string
	BackgroundOpacity   string
	WallpaperBrightness string
	PageColor           string
	GlassColor          string
	GlassBlur           string
	BookmarkText        string
	GlassEnabled        bool
	Error               string
	Username            string
}

type authSessionState struct {
	mu       sync.Mutex
	sessions map[string]time.Time
	attempts map[string][]time.Time
}

type authenticationSettingsError struct {
	message string
}

func (e *authenticationSettingsError) Error() string {
	return e.message
}

func newAuthSessions() *authSessionState {
	return &authSessionState{
		sessions: make(map[string]time.Time),
		attempts: make(map[string][]time.Time),
	}
}

func (s *authSessionState) create(w http.ResponseWriter, r *http.Request) error {
	tokenBytes := make([]byte, 32)
	if _, err := rand.Read(tokenBytes); err != nil {
		return err
	}
	token := base64.RawURLEncoding.EncodeToString(tokenBytes)
	expires := time.Now().Add(authSessionLifetime)

	s.mu.Lock()
	s.sessions[token] = expires
	s.mu.Unlock()

	http.SetCookie(w, &http.Cookie{
		Name:     authCookieName,
		Value:    token,
		Path:     "/",
		HttpOnly: true,
		Secure:   requestIsSecure(r),
		SameSite: http.SameSiteStrictMode,
		Expires:  expires,
		MaxAge:   int(authSessionLifetime.Seconds()),
	})
	return nil
}

func (s *authSessionState) valid(r *http.Request) bool {
	cookie, err := r.Cookie(authCookieName)
	if err != nil || cookie.Value == "" {
		return false
	}
	now := time.Now()
	s.mu.Lock()
	defer s.mu.Unlock()
	expires, exists := s.sessions[cookie.Value]
	if !exists {
		return false
	}
	if !expires.After(now) {
		delete(s.sessions, cookie.Value)
		return false
	}
	return true
}

func (s *authSessionState) revoke(w http.ResponseWriter, r *http.Request) {
	if cookie, err := r.Cookie(authCookieName); err == nil {
		s.mu.Lock()
		delete(s.sessions, cookie.Value)
		s.mu.Unlock()
	}
	http.SetCookie(w, &http.Cookie{
		Name:     authCookieName,
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		Secure:   requestIsSecure(r),
		SameSite: http.SameSiteStrictMode,
		MaxAge:   -1,
		Expires:  time.Unix(1, 0),
	})
}

func (s *authSessionState) clear() {
	s.mu.Lock()
	s.sessions = make(map[string]time.Time)
	s.mu.Unlock()
}

func (s *authSessionState) allowAttempt(ip string, now time.Time) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pruneAttempts(now)
	attempts, exists := s.attempts[ip]
	if !exists && len(s.attempts) >= 2048 {
		return false
	}
	return len(attempts) < authLoginMaxAttempts
}

func (s *authSessionState) recordFailure(ip string, now time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pruneAttempts(now)
	if _, exists := s.attempts[ip]; !exists && len(s.attempts) >= 2048 {
		return
	}
	s.attempts[ip] = append(s.attempts[ip], now)
}

func (s *authSessionState) clearAttempts(ip string) {
	s.mu.Lock()
	delete(s.attempts, ip)
	s.mu.Unlock()
}

func (s *authSessionState) pruneAttempts(now time.Time) {
	for ip, attempts := range s.attempts {
		active := attempts[:0]
		for _, attempt := range attempts {
			if now.Sub(attempt) < authLoginWindow {
				active = append(active, attempt)
			}
		}
		if len(active) == 0 {
			delete(s.attempts, ip)
		} else {
			s.attempts[ip] = active
		}
	}
}

func requestIsSecure(r *http.Request) bool {
	return r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")
}

func authenticationEnabled() bool {
	return appStore != nil && appStore.Snapshot().Settings["auth_enabled"] == "true"
}

func authPublicPath(path string) bool {
	if path == "/login" || path == "/logout" {
		return true
	}
	for _, prefix := range []string{"/static/", "/backgrounds/", "/favicons/", "/icons/"} {
		if strings.HasPrefix(path, prefix) {
			return true
		}
	}
	return false
}

func authenticationMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !authenticationEnabled() || authPublicPath(r.URL.Path) {
			next.ServeHTTP(w, r)
			return
		}
		if !authSessions.valid(r) {
			if strings.HasPrefix(r.URL.Path, "/api/") {
				w.Header().Set("Cache-Control", "no-store")
				jsonOut(w, http.StatusUnauthorized, map[string]string{"error": "Authentication required"})
			} else {
				http.Redirect(w, r, "/login", http.StatusSeeOther)
			}
			return
		}
		if !safeHTTPMethod(r.Method) && !sameOriginRequest(r) {
			if strings.HasPrefix(r.URL.Path, "/api/") {
				jsonOut(w, http.StatusForbidden, map[string]string{"error": "Cross-origin request rejected"})
			} else {
				http.Error(w, "Forbidden", http.StatusForbidden)
			}
			return
		}
		if strings.HasPrefix(r.URL.Path, "/api/") {
			w.Header().Set("Cache-Control", "no-store")
		}
		next.ServeHTTP(w, r)
	})
}

func loginHandler(w http.ResponseWriter, r *http.Request) {
	if !authenticationEnabled() {
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return
	}
	if authSessions.valid(r) {
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return
	}
	if r.Method == http.MethodGet {
		writeLoginPage(w, http.StatusOK, "", "")
		return
	}
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if !sameOriginRequest(r) {
		http.Error(w, "Forbidden", http.StatusForbidden)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 8<<10)
	if err := r.ParseForm(); err != nil {
		writeLoginPage(w, http.StatusBadRequest, "Invalid login request.", "")
		return
	}

	ip := clientIP(r.RemoteAddr)
	now := time.Now()
	if !authSessions.allowAttempt(ip, now) {
		writeLoginPage(w, http.StatusTooManyRequests, "Too many login attempts. Try again later.", strings.TrimSpace(r.FormValue("username")))
		return
	}

	settings := appStore.Snapshot().Settings
	username := strings.TrimSpace(r.FormValue("username"))
	password := r.FormValue("password")
	storedUsername := settings["auth_username"]
	usernameMatches := subtle.ConstantTimeCompare([]byte(username), []byte(storedUsername)) == 1
	passwordMatches := verifyAuthenticationPassword(settings["auth_password_hash"], password)
	if !usernameMatches || !passwordMatches {
		authSessions.recordFailure(ip, now)
		writeLoginPage(w, http.StatusUnauthorized, "Invalid username or password.", username)
		return
	}

	authSessions.clearAttempts(ip)
	if err := authSessions.create(w, r); err != nil {
		http.Error(w, "Could not create login session", http.StatusInternalServerError)
		return
	}
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func logoutHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if !sameOriginRequest(r) {
		http.Error(w, "Forbidden", http.StatusForbidden)
		return
	}
	authSessions.revoke(w, r)
	http.Redirect(w, r, "/login", http.StatusSeeOther)
}

func safeHTTPMethod(method string) bool {
	return method == http.MethodGet || method == http.MethodHead || method == http.MethodOptions
}

func sameOriginRequest(r *http.Request) bool {
	origin := r.Header.Get("Origin")
	if origin == "" {
		referer := r.Header.Get("Referer")
		if referer == "" {
			return true
		}
		parsed, err := url.Parse(referer)
		return err == nil && parsed.Host != "" && strings.EqualFold(parsed.Host, r.Host)
	}
	parsed, err := url.Parse(origin)
	return err == nil && parsed.Host != "" && strings.EqualFold(parsed.Host, r.Host)
}

func clientIP(remoteAddr string) string {
	host, _, err := net.SplitHostPort(remoteAddr)
	if err == nil {
		return host
	}
	return remoteAddr
}

func writeLoginPage(w http.ResponseWriter, status int, message, username string) {
	settings := appStore.Snapshot().Settings
	backgroundURL := ""
	backgroundName := strings.TrimSpace(settings["background"])
	if settings["background_mode"] == "image" && backgroundName != "" && filepath.Base(backgroundName) == backgroundName {
		backgroundURL = (&url.URL{Path: "/backgrounds/" + backgroundName}).String()
	}
	glassColor := safeLoginColor(settings["glass_color"], "#1f2937")
	red, green, blue := hexColorRGB(glassColor)
	glassOpacity := clampedSetting(settings["glass_opacity"], 55, 0, 100)
	data := loginPageData{
		BackgroundURL:       backgroundURL,
		BackgroundOpacity:   fmt.Sprintf("%.2f", float64(clampedSetting(settings["background_opacity"], 100, 0, 100))/100),
		WallpaperBrightness: fmt.Sprintf("%.2f", float64(clampedSetting(settings["wallpaper_brightness"], 100, 0, 200))/100),
		PageColor:           safeLoginColor(settings["background_color"], "#111827"),
		GlassColor:          fmt.Sprintf("rgba(%d, %d, %d, %.2f)", red, green, blue, float64(glassOpacity)/100),
		GlassBlur:           strconv.Itoa(clampedSetting(settings["glass_blur"], 16, 0, 100)),
		BookmarkText:        safeLoginColor(settings["bookmark_text_color"], "#ffffff"),
		GlassEnabled:        settings["glass_enabled"] == "true",
		Error:               message,
		Username:            username,
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	if err := loginTemplate.Execute(w, data); err != nil {
		log.Printf("render login page: %v", err)
	}
}

func safeLoginColor(value, fallback string) string {
	if len(value) != 7 || value[0] != '#' {
		return fallback
	}
	for _, char := range value[1:] {
		if !((char >= '0' && char <= '9') || (char >= 'a' && char <= 'f') || (char >= 'A' && char <= 'F')) {
			return fallback
		}
	}
	return value
}

func hexColorRGB(value string) (int, int, int) {
	var red, green, blue int
	_, _ = fmt.Sscanf(value, "#%02x%02x%02x", &red, &green, &blue)
	return red, green, blue
}

func clampedSetting(value string, fallback, minimum, maximum int) int {
	parsed, err := strconv.Atoi(value)
	if err != nil {
		return fallback
	}
	if parsed < minimum {
		return minimum
	}
	if parsed > maximum {
		return maximum
	}
	return parsed
}

func applyAuthenticationSettings(state *AppState, input Settings) (bool, error) {
	enabled, exists := input["auth_enabled"]
	if !exists {
		return false, nil
	}
	if enabled != "true" && enabled != "false" {
		return false, &authenticationSettingsError{message: "Authentication must be true or false"}
	}
	oldEnabled := state.Settings["auth_enabled"]
	oldUsername := state.Settings["auth_username"]
	oldPasswordHash := state.Settings["auth_password_hash"]
	if enabled == "false" {
		state.Settings["auth_enabled"] = "false"
		state.Settings["auth_username"] = ""
		state.Settings["auth_password_hash"] = ""
		return oldEnabled != "false" || oldUsername != "" || oldPasswordHash != "", nil
	}

	username := strings.TrimSpace(input["auth_username"])
	if username == "" {
		username = oldUsername
	}
	if username == "" {
		return false, &authenticationSettingsError{message: "A username is required to enable authentication"}
	}
	if len(username) > 128 {
		return false, &authenticationSettingsError{message: "Username must be 128 characters or fewer"}
	}

	password := input["auth_password"]
	passwordHash := oldPasswordHash
	if password != "" {
		hash, err := bcrypt.GenerateFromPassword(authenticationPasswordInput(password), bcrypt.DefaultCost)
		if err != nil {
			return false, fmt.Errorf("Could not securely hash the password: %w", err)
		}
		passwordHash = authenticationPasswordHashPrefix + string(hash)
	}
	if passwordHash == "" {
		return false, &authenticationSettingsError{message: "A password is required to enable authentication"}
	}
	state.Settings["auth_enabled"] = "true"
	state.Settings["auth_username"] = username
	state.Settings["auth_password_hash"] = passwordHash
	return oldEnabled != "true" || oldUsername != username || oldPasswordHash != passwordHash, nil
}

func authenticationPasswordInput(password string) []byte {
	digest := sha256.Sum256([]byte("simplemark-auth-password-v1:" + password))
	encoded := make([]byte, hex.EncodedLen(len(digest)))
	hex.Encode(encoded, digest[:])
	return encoded
}

func verifyAuthenticationPassword(storedHash, password string) bool {
	if strings.HasPrefix(storedHash, authenticationPasswordHashPrefix) {
		hash := strings.TrimPrefix(storedHash, authenticationPasswordHashPrefix)
		return bcrypt.CompareHashAndPassword([]byte(hash), authenticationPasswordInput(password)) == nil
	}
	if storedHash == "" {
		return bcrypt.CompareHashAndPassword(dummyAuthPasswordHash, authenticationPasswordInput(password)) == nil
	}
	return bcrypt.CompareHashAndPassword([]byte(storedHash), []byte(password)) == nil
}

func publicSettings(settings Settings) Settings {
	delete(settings, widgetSettingsKey)
	delete(settings, "home_url")
	delete(settings, "show_home_button")
	passwordConfigured := settings["auth_password_hash"] != ""
	delete(settings, "auth_password_hash")
	settings["auth_password_configured"] = strconv.FormatBool(passwordConfigured)
	return settings
}

func resetAuthentication() error {
	if appStore == nil {
		return fmt.Errorf("application store is not open")
	}
	if err := appStore.Update(func(state *AppState) error {
		state.Settings["auth_enabled"] = "false"
		state.Settings["auth_username"] = ""
		state.Settings["auth_password_hash"] = ""
		return nil
	}); err != nil {
		return err
	}
	authSessions.clear()
	return nil
}

func registerAuthResetSignal() {
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, syscall.SIGUSR1)
	go func() {
		for range signals {
			if err := resetAuthentication(); err != nil {
				log.Printf("authentication recovery failed: %v", err)
				continue
			}
			log.Printf("authentication disabled and credentials cleared by recovery signal")
		}
	}()
}

package main

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"embed"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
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

	"github.com/dgraph-io/badger/v4"
	"golang.org/x/crypto/bcrypt"
)

const (
	authCookieName       = "simplemark_session"
	authSessionLifetime  = 30 * 24 * time.Hour
	authLoginWindow      = 15 * time.Minute
	authLoginMaxAttempts = 5
	authMaxPasswordBytes = 1024
)

//go:embed templates/login.html
var loginTemplateFiles embed.FS

var loginTemplate = template.Must(template.ParseFS(loginTemplateFiles, "templates/login.html"))

var authSessions = newAuthSessions()
var authAccessMu sync.RWMutex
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
	Setup               bool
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
	if path == "/login" || path == "/logout" || path == "/setup" {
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
		exclusive := (r.URL.Path == "/login" || r.URL.Path == "/setup" || r.URL.Path == "/logout" ||
			r.URL.Path == "/api/settings" || r.URL.Path == "/api/backup") && !safeHTTPMethod(r.Method)
		if appStore != nil && appStore.Snapshot().Settings["auth_rotation"] != "" {
			exclusive = true
		}
		if exclusive {
			authAccessMu.Lock()
			defer authAccessMu.Unlock()
			if err := finishAuthenticationRotation(); err != nil {
				log.Printf("finish authentication rotation: %v", err)
				http.Error(w, "Credential update could not be completed", http.StatusServiceUnavailable)
				return
			}
		} else {
			authAccessMu.RLock()
			defer authAccessMu.RUnlock()
			if appStore != nil && appStore.Snapshot().Settings["auth_rotation"] != "" {
				http.Error(w, "Credential update is pending; retry the request", http.StatusServiceUnavailable)
				return
			}
		}
		if !authenticationEnabled() && !authPublicPath(r.URL.Path) {
			if strings.HasPrefix(r.URL.Path, "/api/") {
				jsonOut(w, http.StatusUnauthorized, map[string]string{"error": "Authentication setup required"})
			} else {
				http.Redirect(w, r, "/setup", http.StatusSeeOther)
			}
			return
		}
		if authPublicPath(r.URL.Path) {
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
		http.Redirect(w, r, "/setup", http.StatusSeeOther)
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
	passwordMatches := verifyAuthenticationPassword(settings["auth_password_hash"], password)
	storedUsername := settings["auth_username"]
	var key []byte
	var unlockErr error
	if passwordMatches && settings["auth_crypto_version"] == "1" {
		key, unlockErr = unlockEncryptionKey(username, password, settings["auth_crypto_salt"])
		if unlockErr != nil {
			log.Printf("invalid authentication encryption metadata: %v", unlockErr)
			http.Error(w, "Authentication data is invalid", http.StatusInternalServerError)
			return
		}
		storedUsername, unlockErr = decryptLoginUsername(storedUsername, key)
	}
	usernameMatches := unlockErr == nil && subtle.ConstantTimeCompare([]byte(username), []byte(storedUsername)) == 1
	if !usernameMatches || !passwordMatches {
		authSessions.recordFailure(ip, now)
		writeLoginPage(w, http.StatusUnauthorized, "Invalid username or password.", username)
		return
	}

	if settings["auth_crypto_version"] != "1" {
		key, unlockErr = initializeEncryption(username, password, false)
		if unlockErr != nil {
			log.Printf("migrate authentication encryption: %v", unlockErr)
			http.Error(w, "Could not protect existing credentials", http.StatusInternalServerError)
			return
		}
	}
	if err := unlockAndNormalize(key); err != nil {
		log.Printf("unlock widget configuration: %v", err)
		http.Error(w, "Could not unlock widget configuration", http.StatusInternalServerError)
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
	authSessions.mu.Lock()
	active := len(authSessions.sessions) != 0
	authSessions.mu.Unlock()
	if !active {
		appStore.setEncryptionKey(nil)
	}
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
	writeAuthenticationPage(w, status, message, username, false)
}

func writeAuthenticationPage(w http.ResponseWriter, status int, message, username string, setup bool) {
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
		Setup:               setup,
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

type authenticationRotation struct {
	Username     string `json:"username"`
	PasswordHash string `json:"passwordHash"`
	Salt         string `json:"salt"`
	Widgets      string `json:"widgets"`
}

func setupHandler(w http.ResponseWriter, r *http.Request) {
	if authenticationEnabled() {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}
	if r.Method == http.MethodGet {
		writeAuthenticationPage(w, http.StatusOK, "", "", true)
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
		writeAuthenticationPage(w, http.StatusBadRequest, "Invalid setup request.", "", true)
		return
	}
	username, password := strings.TrimSpace(r.FormValue("username")), r.FormValue("password")
	if username == "" || len(username) > 128 || password == "" || len(password) > authMaxPasswordBytes || password != r.FormValue("confirm_password") {
		writeAuthenticationPage(w, http.StatusBadRequest, "Enter a username and matching passwords of at most 1024 bytes.", username, true)
		return
	}
	key, err := initializeEncryption(username, password, true)
	if err != nil {
		log.Printf("authentication setup failed: %v", err)
		http.Error(w, "Could not set up authentication", http.StatusInternalServerError)
		return
	}
	if err := unlockAndNormalize(key); err != nil {
		log.Printf("unlock widget configuration: %v", err)
		http.Error(w, "Could not unlock widget configuration", http.StatusInternalServerError)
		return
	}
	if err := authSessions.create(w, r); err != nil {
		http.Error(w, "Could not create login session", http.StatusInternalServerError)
		return
	}
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func initializeEncryption(username, password string, setup bool) ([]byte, error) {
	key, salt, err := newEncryptionKey(username, password)
	if err != nil {
		return nil, err
	}
	encryptedUsername, err := encryptedLoginUsername(username, key)
	if err != nil {
		return nil, err
	}
	var hash string
	if setup {
		generated, err := bcrypt.GenerateFromPassword(authenticationPasswordInput(password), bcrypt.DefaultCost)
		if err != nil {
			return nil, err
		}
		hash = authenticationPasswordHashPrefix + string(generated)
	}
	err = appStore.Update(func(state *AppState) error {
		if (state.Settings["auth_enabled"] == "true") == setup || state.Settings["auth_crypto_version"] != "" {
			return fmt.Errorf("authentication state changed during initialization")
		}
		raw := state.Settings[widgetSettingsKey]
		if widgets, damaged := recoverWidgetRecords(raw); damaged {
			recovered, err := json.Marshal(widgets)
			if err != nil {
				return err
			}
			raw = string(recovered)
			log.Printf("recovered damaged widget configuration during authentication setup or upgrade")
		}
		encrypted, err := encodeWidgetFields(raw, key, true)
		if err != nil {
			return err
		}
		state.Settings[widgetSettingsKey] = encrypted
		state.Settings["auth_username"] = encryptedUsername
		state.Settings["auth_crypto_salt"] = salt
		state.Settings["auth_crypto_version"] = "1"
		state.Settings["auth_enabled"] = "true"
		if setup {
			state.Settings["auth_password_hash"] = hash
		}
		return nil
	})
	if err != nil {
		clear(key)
		return nil, err
	}
	if err := appStore.db.RunValueLogGC(0.5); err != nil && err != badger.ErrNoRewrite && err != badger.ErrRejected {
		log.Printf("legacy value-log cleanup: %v", err)
	}
	return key, nil
}

func unlockAndNormalize(key []byte) error {
	appStore.setEncryptionKey(key)
	if err := appStore.Update(func(state *AppState) error {
		if err := repairWidgetConfiguration(state, key); err != nil {
			return err
		}
		return normalizeStoredWidgetConfigs(state)
	}); err != nil {
		appStore.setEncryptionKey(nil)
		return err
	}
	return nil
}

func rotateAuthentication(username, currentPassword, password string) error {
	state := appStore.Snapshot()
	if username == "" || len(username) > 128 || currentPassword == "" || password == "" || len(password) > authMaxPasswordBytes {
		return &authenticationSettingsError{message: "Enter the username, current password, and desired password of at most 1024 bytes"}
	}
	if !verifyAuthenticationPassword(state.Settings["auth_password_hash"], currentPassword) {
		return &authenticationSettingsError{message: "Current password is incorrect"}
	}
	oldKey := appStore.encryptionKey()
	oldUsername, err := decryptLoginUsername(state.Settings["auth_username"], oldKey)
	if err != nil {
		return fmt.Errorf("current authentication is locked: %w", err)
	}
	verifiedKey, err := unlockEncryptionKey(oldUsername, currentPassword, state.Settings["auth_crypto_salt"])
	if err != nil || subtle.ConstantTimeCompare(oldKey, verifiedKey) != 1 {
		return &authenticationSettingsError{message: "Current password is incorrect"}
	}
	plain, err := encodeWidgetFields(state.Settings[widgetSettingsKey], oldKey, false)
	if err != nil {
		return err
	}
	newKey, salt, err := newEncryptionKey(username, password)
	if err != nil {
		return err
	}
	defer clear(newKey)
	encrypted, err := encodeWidgetFields(plain, newKey, true)
	if err != nil {
		return err
	}
	newUsername, err := encryptedLoginUsername(username, newKey)
	if err != nil {
		return err
	}
	hash, err := bcrypt.GenerateFromPassword(authenticationPasswordInput(password), bcrypt.DefaultCost)
	if err != nil {
		return err
	}
	rotation, err := json.Marshal(authenticationRotation{
		Username: newUsername, PasswordHash: authenticationPasswordHashPrefix + string(hash),
		Salt: salt, Widgets: encrypted,
	})
	if err != nil {
		return err
	}
	if err := appStore.Update(func(state *AppState) error {
		state.Settings["auth_rotation"] = string(rotation)
		return nil
	}); err != nil {
		return err
	}
	return finishAuthenticationRotation()
}

func finishAuthenticationRotation() error {
	if appStore == nil {
		return nil
	}
	raw := appStore.Snapshot().Settings["auth_rotation"]
	if raw == "" {
		return nil
	}
	var rotation authenticationRotation
	if err := json.Unmarshal([]byte(raw), &rotation); err != nil {
		return fmt.Errorf("invalid credential rotation: %w", err)
	}
	salt, err := base64.RawStdEncoding.DecodeString(rotation.Salt)
	if err != nil || len(salt) != 16 || !strings.HasPrefix(rotation.Username, widgetEncryptionPrefix) ||
		!strings.HasPrefix(rotation.PasswordHash, authenticationPasswordHashPrefix) {
		return fmt.Errorf("invalid credential rotation metadata")
	}
	if err := appStore.Update(func(state *AppState) error {
		if state.Settings["auth_rotation"] != raw {
			return fmt.Errorf("credential rotation changed")
		}
		state.Settings["auth_username"] = rotation.Username
		state.Settings["auth_password_hash"] = rotation.PasswordHash
		state.Settings["auth_crypto_salt"] = rotation.Salt
		state.Settings["auth_crypto_version"] = "1"
		state.Settings[widgetSettingsKey] = rotation.Widgets
		delete(state.Settings, "auth_rotation")
		return nil
	}); err != nil {
		return err
	}
	appStore.setEncryptionKey(nil)
	authSessions.clear()
	return nil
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

func publicSettings(settings Settings) (Settings, error) {
	delete(settings, widgetSettingsKey)
	delete(settings, "home_url")
	delete(settings, "show_home_button")
	delete(settings, "docker_widgets_enabled")
	delete(settings, "docker_disks_enabled")
	delete(settings, "docker_disk_height")
	delete(settings, "docker_disk_preferences")
	passwordConfigured := settings["auth_password_hash"] != ""
	delete(settings, "auth_password_hash")
	delete(settings, "auth_crypto_salt")
	delete(settings, "auth_crypto_version")
	delete(settings, "auth_rotation")
	if appStore != nil && strings.HasPrefix(settings["auth_username"], widgetEncryptionPrefix) {
		username, err := decryptLoginUsername(settings["auth_username"], appStore.encryptionKey())
		if err != nil {
			return nil, err
		}
		settings["auth_username"] = username
	}
	settings["auth_password_configured"] = strconv.FormatBool(passwordConfigured)
	return settings, nil
}

func resetAuthentication() error {
	if appStore == nil {
		return fmt.Errorf("application store is not open")
	}
	if err := appStore.Update(func(state *AppState) error {
		cleared, err := clearProtectedWidgetFields(state.Settings[widgetSettingsKey])
		if err != nil {
			return err
		}
		state.Settings[widgetSettingsKey] = cleared
		state.Settings["auth_enabled"] = "false"
		state.Settings["auth_username"] = ""
		state.Settings["auth_password_hash"] = ""
		delete(state.Settings, "auth_crypto_version")
		delete(state.Settings, "auth_crypto_salt")
		delete(state.Settings, "auth_rotation")
		return nil
	}); err != nil {
		return err
	}
	authSessions.clear()
	appStore.setEncryptionKey(nil)
	return nil
}

func registerAuthResetSignal() {
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, syscall.SIGUSR1)
	go func() {
		for range signals {
			backupMu.RLock()
			authAccessMu.Lock()
			if err := resetAuthentication(); err != nil {
				authAccessMu.Unlock()
				backupMu.RUnlock()
				log.Printf("authentication recovery failed: %v", err)
				continue
			}
			authAccessMu.Unlock()
			backupMu.RUnlock()
			log.Printf("authentication reset; setup is required and protected widget fields were cleared")
		}
	}()
}

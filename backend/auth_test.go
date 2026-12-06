package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"golang.org/x/crypto/bcrypt"
)

func setupAuthTestStore(t *testing.T) *Store {
	t.Helper()
	oldStore, oldSessions := appStore, authSessions
	store, err := openStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	appStore = store
	authSessions = newAuthSessions()
	t.Cleanup(func() {
		_ = store.db.Close()
		appStore, authSessions = oldStore, oldSessions
	})
	return store
}

func TestSettingsStoreOnlyBcryptAuthenticationPassword(t *testing.T) {
	setupAuthTestStore(t)
	password := strings.Repeat("long-password-", 20)
	body, err := json.Marshal(Settings{
		"auth_enabled":  "true",
		"auth_username": "bookmark-admin",
		"auth_password": password,
	})
	if err != nil {
		t.Fatal(err)
	}
	response := httptest.NewRecorder()
	settingsHandler(response, httptest.NewRequest(http.MethodPut, "/api/settings", strings.NewReader(string(body))))
	if response.Code != http.StatusOK {
		t.Fatalf("settings update returned %d: %s", response.Code, response.Body.String())
	}
	if strings.Contains(response.Body.String(), password) || strings.Contains(response.Body.String(), "$2") {
		t.Fatalf("settings response exposed a password or hash: %s", response.Body.String())
	}
	if !strings.Contains(response.Body.String(), `"auth_password_configured":"true"`) {
		t.Fatalf("settings response did not indicate saved credentials: %s", response.Body.String())
	}

	stored := appStore.Snapshot().Settings
	hash := stored["auth_password_hash"]
	if hash == "" || hash == password {
		t.Fatal("authentication password was not stored as a hash")
	}
	if !strings.HasPrefix(hash, authenticationPasswordHashPrefix) || !verifyAuthenticationPassword(hash, password) {
		t.Fatal("stored password hash did not verify for a password longer than bcrypt's input limit")
	}

	response = httptest.NewRecorder()
	settingsHandler(response, httptest.NewRequest(http.MethodGet, "/api/settings", nil))
	if response.Code != http.StatusOK || strings.Contains(response.Body.String(), hash) {
		t.Fatalf("settings GET exposed the password hash or failed: %d %s", response.Code, response.Body.String())
	}
}

func TestAuthenticationRequiresCredentialsAndClearsThemWhenDisabled(t *testing.T) {
	setupAuthTestStore(t)
	for _, body := range []string{
		`{"auth_enabled":"true","auth_username":"","auth_password":"correct horse battery"}`,
	} {
		response := httptest.NewRecorder()
		settingsHandler(response, httptest.NewRequest(http.MethodPut, "/api/settings", strings.NewReader(body)))
		if response.Code != http.StatusBadRequest {
			t.Fatalf("invalid authentication settings returned %d: %s", response.Code, response.Body.String())
		}
	}

	response := httptest.NewRecorder()
	settingsHandler(response, httptest.NewRequest(http.MethodPut, "/api/settings", strings.NewReader(
		`{"auth_enabled":"true","auth_username":"admin","auth_password":"x"}`,
	)))
	if response.Code != http.StatusOK {
		t.Fatalf("enabling authentication returned %d: %s", response.Code, response.Body.String())
	}
	if !verifyAuthenticationPassword(appStore.Snapshot().Settings["auth_password_hash"], "x") {
		t.Fatal("a one-character password did not verify")
	}
	response = httptest.NewRecorder()
	settingsHandler(response, httptest.NewRequest(http.MethodPut, "/api/settings", strings.NewReader(`{"auth_enabled":"false"}`)))
	if response.Code != http.StatusOK {
		t.Fatalf("disabling authentication returned %d: %s", response.Code, response.Body.String())
	}
	stored := appStore.Snapshot().Settings
	if stored["auth_enabled"] != "false" || stored["auth_username"] != "" || stored["auth_password_hash"] != "" {
		t.Fatalf("authentication credentials were not cleared: %#v", stored)
	}
}

func TestAuthenticationMiddlewareLoginAndLogout(t *testing.T) {
	setupAuthTestStore(t)
	hash, err := bcrypt.GenerateFromPassword([]byte("correct horse battery"), bcrypt.DefaultCost)
	if err != nil {
		t.Fatal(err)
	}
	if err := appStore.Update(func(state *AppState) error {
		state.Settings["auth_enabled"] = "true"
		state.Settings["auth_username"] = "admin"
		state.Settings["auth_password_hash"] = string(hash)
		state.Settings["background_mode"] = "image"
		state.Settings["background"] = "wallpaper.jpg"
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, "private page")
	})
	mux.HandleFunc("/login", loginHandler)
	mux.HandleFunc("/logout", logoutHandler)
	handler := authenticationMiddleware(mux)

	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/", nil))
	if response.Code != http.StatusSeeOther || response.Header().Get("Location") != "/login" {
		t.Fatalf("unauthenticated dashboard request returned %d with location %q", response.Code, response.Header().Get("Location"))
	}
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/private", nil))
	if response.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated API request returned %d", response.Code)
	}

	response = httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/login", nil))
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `/backgrounds/wallpaper.jpg`) {
		t.Fatalf("login page did not render with the configured wallpaper: %d %s", response.Code, response.Body.String())
	}

	form := url.Values{"username": {"admin"}, "password": {"correct horse battery"}}
	loginRequest := httptest.NewRequest(http.MethodPost, "/login", strings.NewReader(form.Encode()))
	loginRequest.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	loginRequest.Header.Set("Origin", "http://example.com")
	loginRequest.RemoteAddr = "192.0.2.1:54321"
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, loginRequest)
	if response.Code != http.StatusSeeOther || response.Header().Get("Location") != "/" {
		t.Fatalf("valid login returned %d with location %q", response.Code, response.Header().Get("Location"))
	}
	cookies := response.Result().Cookies()
	if len(cookies) != 1 || cookies[0].Name != authCookieName || !cookies[0].HttpOnly || cookies[0].SameSite != http.SameSiteStrictMode {
		t.Fatalf("login did not issue a protected session cookie: %#v", cookies)
	}

	pageRequest := httptest.NewRequest(http.MethodGet, "/", nil)
	pageRequest.AddCookie(cookies[0])
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, pageRequest)
	if response.Code != http.StatusOK || response.Body.String() != "private page" {
		t.Fatalf("authenticated dashboard request returned %d: %s", response.Code, response.Body.String())
	}

	crossOriginRequest := httptest.NewRequest(http.MethodPost, "/api/private", nil)
	crossOriginRequest.AddCookie(cookies[0])
	crossOriginRequest.Header.Set("Origin", "http://attacker.example")
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, crossOriginRequest)
	if response.Code != http.StatusForbidden {
		t.Fatalf("cross-origin mutation returned %d", response.Code)
	}

	logoutRequest := httptest.NewRequest(http.MethodPost, "/logout", nil)
	logoutRequest.AddCookie(cookies[0])
	logoutRequest.Header.Set("Origin", "http://example.com")
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, logoutRequest)
	if response.Code != http.StatusSeeOther {
		t.Fatalf("logout returned %d", response.Code)
	}
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, pageRequest)
	if response.Code != http.StatusSeeOther {
		t.Fatalf("revoked session still accessed the dashboard: %d", response.Code)
	}
}

func TestResetAuthenticationClearsCredentialsAndSessions(t *testing.T) {
	setupAuthTestStore(t)
	hash, err := bcrypt.GenerateFromPassword([]byte("correct horse battery"), bcrypt.DefaultCost)
	if err != nil {
		t.Fatal(err)
	}
	if err := appStore.Update(func(state *AppState) error {
		state.Settings["auth_enabled"] = "true"
		state.Settings["auth_username"] = "admin"
		state.Settings["auth_password_hash"] = string(hash)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodGet, "/", nil)
	response := httptest.NewRecorder()
	if err := authSessions.create(response, request); err != nil {
		t.Fatal(err)
	}
	request.AddCookie(response.Result().Cookies()[0])

	if err := resetAuthentication(); err != nil {
		t.Fatal(err)
	}
	stored := appStore.Snapshot().Settings
	if stored["auth_enabled"] != "false" || stored["auth_username"] != "" || stored["auth_password_hash"] != "" {
		t.Fatalf("recovery did not clear authentication settings: %#v", stored)
	}
	if authSessions.valid(request) {
		t.Fatal("recovery did not revoke the active session")
	}
}

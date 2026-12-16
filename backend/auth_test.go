package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/dgraph-io/badger/v4"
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
	setupCredentials(t, "bookmark-admin", password)
	response := httptest.NewRecorder()
	settingsHandler(response, httptest.NewRequest(http.MethodGet, "/api/settings", nil))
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

func TestAuthenticationCannotBeDisabled(t *testing.T) {
	setupAuthTestStore(t)
	setupCredentials(t, "admin", "x")
	if !verifyAuthenticationPassword(appStore.Snapshot().Settings["auth_password_hash"], "x") {
		t.Fatal("a one-character password did not verify")
	}
	response := httptest.NewRecorder()
	settingsHandler(response, httptest.NewRequest(http.MethodPut, "/api/settings", strings.NewReader(`{"auth_enabled":"false"}`)))
	if response.Code != http.StatusBadRequest {
		t.Fatalf("disabling authentication returned %d: %s", response.Code, response.Body.String())
	}
	stored := appStore.Snapshot().Settings
	if stored["auth_enabled"] != "true" || stored["auth_username"] == "" || stored["auth_password_hash"] == "" {
		t.Fatalf("authentication credentials changed: %#v", stored)
	}
}

func setupCredentials(t *testing.T, username, password string) {
	t.Helper()
	form := url.Values{"username": {username}, "password": {password}, "confirm_password": {password}}
	request := httptest.NewRequest(http.MethodPost, "/setup", strings.NewReader(form.Encode()))
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	response := httptest.NewRecorder()
	setupHandler(response, request)
	if response.Code != http.StatusSeeOther {
		t.Fatalf("setup returned %d: %s", response.Code, response.Body.String())
	}
}

func loginTestCredentials(t *testing.T, username, password string) {
	t.Helper()
	form := url.Values{"username": {username}, "password": {password}}
	request := httptest.NewRequest(http.MethodPost, "/login", strings.NewReader(form.Encode()))
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	response := httptest.NewRecorder()
	loginHandler(response, request)
	if response.Code != http.StatusSeeOther || response.Header().Get("Location") != "/" {
		t.Fatalf("login returned %d: %s", response.Code, response.Body.String())
	}
}

func TestAuthenticationSessionLastsThirtyDays(t *testing.T) {
	sessions := newAuthSessions()
	response := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodPost, "https://example.com/login", nil)
	before := time.Now()
	if err := sessions.create(response, request); err != nil {
		t.Fatal(err)
	}
	after := time.Now()
	cookies := response.Result().Cookies()
	if len(cookies) != 1 {
		t.Fatalf("expected one session cookie, got %d", len(cookies))
	}
	cookie := cookies[0]
	if cookie.MaxAge != 30*24*60*60 || cookie.Expires.Before(before.Add(30*24*time.Hour).Add(-time.Second)) ||
		cookie.Expires.After(after.Add(30*24*time.Hour)) {
		t.Fatalf("session cookie does not expire in 30 days: %#v", cookie)
	}
	if !cookie.Secure || !cookie.HttpOnly || cookie.SameSite != http.SameSiteStrictMode || cookie.Path != "/" {
		t.Fatalf("session cookie lost its protections: %#v", cookie)
	}
	request.AddCookie(cookie)
	expires := sessions.sessions[cookie.Value]
	if expires.Before(before.Add(30*24*time.Hour)) || expires.After(after.Add(30*24*time.Hour)) || !sessions.valid(request) {
		t.Fatalf("server session does not remain valid for 30 days: %v", expires)
	}
	if newAuthSessions().valid(request) {
		t.Fatal("session survived server restart")
	}
	sessions.sessions[cookie.Value] = time.Now().Add(-time.Second)
	if sessions.valid(request) {
		t.Fatal("expired server session was accepted")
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

func TestSetupMigratesCredentialsAndRequiresLogin(t *testing.T) {
	setupAuthTestStore(t)
	if err := appStore.Update(func(state *AppState) error {
		state.Settings[widgetSettingsKey] = `[{"id":"one","type":"customapi","name":"API","href":"https://example.test/?token=href","options":{"endpoint":"https://example.test/?token=url","username":"service-user","password":"service-pass","headers":"{\"Authorization\":\"header-token\"}","display":"block"}}]`
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	handler := authenticationMiddleware(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/", nil))
	if response.Code != http.StatusSeeOther || response.Header().Get("Location") != "/setup" {
		t.Fatalf("setup was not required: %d %q", response.Code, response.Header().Get("Location"))
	}
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/widgets", nil))
	if response.Code != http.StatusUnauthorized {
		t.Fatalf("API available before setup: %d", response.Code)
	}
	setupCredentials(t, "admin", "login-pass")
	stored := appStore.Snapshot().Settings
	for _, plaintext := range []string{"service-user", "service-pass", "header-token", "token=href", "token=url", "admin"} {
		if strings.Contains(stored[widgetSettingsKey], plaintext) || strings.Contains(stored["auth_username"], plaintext) {
			t.Fatalf("stored plaintext %q", plaintext)
		}
	}
	if err := appStore.db.View(func(txn *badger.Txn) error {
		item, err := txn.Get([]byte(settingKeyPrefix + widgetSettingsKey))
		if err != nil {
			return err
		}
		return item.Value(func(value []byte) error {
			if strings.Contains(string(value), "service-pass") || strings.Contains(string(value), "service-user") {
				t.Fatal("database contains plaintext widget credentials")
			}
			return nil
		})
	}); err != nil {
		t.Fatal(err)
	}
	widgets, err := widgetConfigs(appStore.Snapshot())
	if err != nil || len(widgets) != 1 || widgets[0].Options["password"] != "service-pass" || widgets[0].Options["display"] != "block" {
		t.Fatalf("migration failed: %#v %v", widgets, err)
	}
	appStore.setEncryptionKey(nil)
	authSessions.clear()
	if _, err := widgetConfigs(appStore.Snapshot()); err == nil {
		t.Fatal("widget secrets accessible while locked")
	}
	loginTestCredentials(t, "admin", "login-pass")
	widgets, err = widgetConfigs(appStore.Snapshot())
	if err != nil || widgets[0].Options["username"] != "service-user" {
		t.Fatalf("login did not unlock credentials: %v", err)
	}
}

func TestLegacyLoginMigratesWithoutChangingCredentials(t *testing.T) {
	setupAuthTestStore(t)
	hash, err := bcrypt.GenerateFromPassword([]byte("legacy-password"), bcrypt.DefaultCost)
	if err != nil {
		t.Fatal(err)
	}
	if err := appStore.Update(func(state *AppState) error {
		state.Settings["auth_enabled"] = "true"
		state.Settings["auth_username"] = "legacy-admin"
		state.Settings["auth_password_hash"] = string(hash)
		state.Settings[widgetSettingsKey] = `[{"id":"one","type":"seerr","options":{"api_key":"legacy-secret"}}]`
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	loginTestCredentials(t, "legacy-admin", "legacy-password")
	settings := appStore.Snapshot().Settings
	if settings["auth_password_hash"] != string(hash) || strings.Contains(settings[widgetSettingsKey], "legacy-secret") || strings.Contains(settings["auth_username"], "legacy-admin") {
		t.Fatal("legacy login was changed or credentials were not migrated")
	}
	widgets, err := widgetConfigs(appStore.Snapshot())
	if err != nil || widgets[0].Options["api_key"] != "legacy-secret" {
		t.Fatalf("legacy secret did not survive: %v", err)
	}
}

func TestCredentialRotationAndInterruptedResume(t *testing.T) {
	setupAuthTestStore(t)
	setupCredentials(t, "old-user", "old-pass")
	if err := appStore.Update(func(state *AppState) error {
		return saveWidgetConfigs(state, []WidgetConfig{{ID: "one", Type: "seerr", Options: map[string]string{"api_key": "service-secret"}}})
	}); err != nil {
		t.Fatal(err)
	}
	before := appStore.Snapshot().Settings[widgetSettingsKey]
	if err := rotateAuthentication("new-user", "wrong", "new-pass"); err == nil {
		t.Fatal("accepted incorrect current password")
	}
	if err := rotateAuthentication("new-user", "old-pass", strings.Repeat("x", authMaxPasswordBytes+1)); err == nil {
		t.Fatal("accepted a password that cannot be used safely for login")
	}
	if appStore.Snapshot().Settings[widgetSettingsKey] != before {
		t.Fatal("failed rotation changed the stored credentials")
	}
	oldKey := appStore.encryptionKey()
	plain, err := encodeWidgetFields(before, oldKey, false)
	if err != nil {
		t.Fatal(err)
	}
	newKey, salt, err := newEncryptionKey("new-user", "new-pass")
	if err != nil {
		t.Fatal(err)
	}
	encrypted, err := encodeWidgetFields(plain, newKey, true)
	if err != nil {
		t.Fatal(err)
	}
	username, err := encryptedLoginUsername("new-user", newKey)
	if err != nil {
		t.Fatal(err)
	}
	hash, err := bcrypt.GenerateFromPassword(authenticationPasswordInput("new-pass"), bcrypt.DefaultCost)
	if err != nil {
		t.Fatal(err)
	}
	rotation, err := json.Marshal(authenticationRotation{Username: username, PasswordHash: authenticationPasswordHashPrefix + string(hash), Salt: salt, Widgets: encrypted})
	if err != nil {
		t.Fatal(err)
	}
	if err := appStore.Update(func(state *AppState) error {
		state.Settings["auth_rotation"] = string(rotation)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	directory := filepath.Dir(appStore.db.Opts().Dir)
	if err := appStore.db.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := openStore(directory)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.db.Close()
	appStore = reopened
	authSessions = newAuthSessions()
	handler := authenticationMiddleware(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/", nil))
	if response.Code != http.StatusSeeOther || appStore.Snapshot().Settings["auth_rotation"] != "" {
		t.Fatalf("pending rotation was not resumed: %d", response.Code)
	}
	if appStore.Snapshot().Settings[widgetSettingsKey] == before {
		t.Fatal("rotation did not re-encrypt credentials")
	}
	loginTestCredentials(t, "new-user", "new-pass")
	widgets, err := widgetConfigs(appStore.Snapshot())
	if err != nil || widgets[0].Options["api_key"] != "service-secret" {
		t.Fatalf("rotated secret was lost: %v", err)
	}
}

func TestRecoveryClearsProtectedFieldsAndKeepsLayout(t *testing.T) {
	setupAuthTestStore(t)
	setupCredentials(t, "admin", "password")
	if err := appStore.Update(func(state *AppState) error {
		return saveWidgetConfigs(state, []WidgetConfig{{ID: "one", Type: "customapi", Name: "API", Page: 2, Options: map[string]string{
			"username": "user", "password": "secret", "endpoint": "https://example.test", "headers": "token", "display": "block",
		}}})
	}); err != nil {
		t.Fatal(err)
	}

	if err := resetAuthentication(); err != nil {
		t.Fatal(err)
	}
	setupCredentials(t, "replacement", "new-password")
	widgets, err := widgetConfigs(appStore.Snapshot())
	if err != nil || len(widgets) != 1 || widgets[0].Name != "API" || widgets[0].Page != 2 || widgets[0].Options["display"] != "block" ||
		widgets[0].Options["username"] != "" || widgets[0].Options["password"] != "" || widgets[0].Options["endpoint"] != "" || widgets[0].Options["headers"] != "" {
		t.Fatalf("unexpected recovery result: %#v %v", widgets, err)
	}
}

func TestDatabaseEditorRejectsProtectedEntries(t *testing.T) {
	store := setupAuthTestStore(t)
	setupCredentials(t, "admin", "password")
	for _, key := range []string{"setting:auth_enabled", "setting:auth_crypto_salt", "setting:widget_configs"} {
		if err := writeDBEntry(store, "", key, []byte("plaintext")); err == nil {
			t.Fatalf("allowed writing protected key %q", key)
		}
		if err := deleteDBEntry(store, key); err == nil {
			t.Fatalf("allowed deleting protected key %q", key)
		}
	}
}

func TestConcurrentSetupOnlyAcceptsOneAccount(t *testing.T) {
	setupAuthTestStore(t)
	mux := http.NewServeMux()
	mux.HandleFunc("/setup", setupHandler)
	handler := authenticationMiddleware(mux)
	results := make(chan string, 2)
	for _, username := range []string{"first", "second"} {
		go func(username string) {
			form := url.Values{"username": {username}, "password": {"password"}, "confirm_password": {"password"}}
			request := httptest.NewRequest(http.MethodPost, "/setup", strings.NewReader(form.Encode()))
			request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, request)
			results <- response.Header().Get("Location")
		}(username)
	}
	first, second := <-results, <-results
	if !((first == "/" && second == "/login") || (first == "/login" && second == "/")) {
		t.Fatalf("concurrent setup did not select one account: %q, %q", first, second)
	}
}

func TestLoginReportsInvalidEncryptionMetadata(t *testing.T) {
	setupAuthTestStore(t)
	setupCredentials(t, "admin", "password")
	authSessions.clear()
	appStore.setEncryptionKey(nil)
	if err := appStore.Update(func(state *AppState) error {
		state.Settings["auth_crypto_salt"] = "invalid"
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	form := url.Values{"username": {"admin"}, "password": {"password"}}
	request := httptest.NewRequest(http.MethodPost, "/login", strings.NewReader(form.Encode()))
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	response := httptest.NewRecorder()
	loginHandler(response, request)
	if response.Code != http.StatusInternalServerError {
		t.Fatalf("invalid encryption metadata returned %d", response.Code)
	}
}

func TestLoginRepairsDamagedWidgetConfiguration(t *testing.T) {
	store := setupAuthTestStore(t)
	setupCredentials(t, "admin", "password")
	if err := store.Update(func(state *AppState) error {
		widgets := []WidgetConfig{
			{ID: "disk", Type: "disk-space", Name: "Media", Width: 4, Height: 1,
				Options: map[string]string{"mount_path": "/media", "show_free": "false", "show_used": "false"}},
			{ID: "service", Type: "seerr", Name: "Service", Width: 4, Height: 1,
				Options: map[string]string{"api_key": "healthy-key"}},
		}
		if err := saveWidgetConfigs(state, widgets); err != nil {
			return err
		}
		var stored []WidgetConfig
		if err := json.Unmarshal([]byte(state.Settings[widgetSettingsKey]), &stored); err != nil {
			return err
		}
		stored[1].Href = widgetEncryptionPrefix + "invalid"
		stored[1].Options["endpoint"] = "https://unencrypted.example"
		raw, err := json.Marshal(stored)
		if err != nil {
			return err
		}
		state.Settings[widgetSettingsKey] = `[{"id":"damaged","options":[]},` + string(raw[1:])
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	authSessions.clear()
	store.setEncryptionKey(nil)
	original := store.Snapshot().Settings[widgetSettingsKey]
	form := url.Values{"username": {"admin"}, "password": {"wrong"}}
	request := httptest.NewRequest(http.MethodPost, "/login", strings.NewReader(form.Encode()))
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	response := httptest.NewRecorder()
	loginHandler(response, request)
	if response.Code != http.StatusUnauthorized || store.Snapshot().Settings[widgetSettingsKey] != original {
		t.Fatal("an unsuccessful login modified widget settings")
	}

	loginTestCredentials(t, "admin", "password")
	state := store.Snapshot()
	widgets, err := widgetConfigs(state)
	if err != nil || len(widgets) != 2 {
		t.Fatalf("expected two recovered widgets: %v", err)
	}
	if widgets[0].ID != "disk" || widgets[0].Options["mount_path"] != "/media" ||
		widgets[0].Options["show_free"] != "false" || len(diskSpaceFields(widgets[0])) != 0 {
		t.Fatal("legacy Disk Space options were not preserved")
	}
	service := widgets[1]
	if service.ID != "service" || service.Options["api_key"] != "healthy-key" ||
		service.Href != "" || service.Options["endpoint"] != "" {
		t.Fatal("recovery did not preserve the valid credential and clear only unreadable values")
	}
	if strings.Contains(state.Settings[widgetSettingsKey], "healthy-key") {
		t.Fatal("recovery persisted a plaintext credential")
	}
	if err := validateEncryptedWidgetFields(state.Settings[widgetSettingsKey]); err != nil {
		t.Fatalf("recovered settings are not backup compatible: %v", err)
	}
}

func TestApplicationAssetsRefreshPerSignIn(t *testing.T) {
	setupAuthTestStore(t)
	signIn := func() *http.Cookie {
		w := httptest.NewRecorder()
		if err := authSessions.create(w, httptest.NewRequest("POST", "/login", nil)); err != nil {
			t.Fatal(err)
		}
		return w.Result().Cookies()[0]
	}
	render := func(cookie *http.Cookie, name string) string {
		r := httptest.NewRequest("GET", "/", nil)
		r.AddCookie(cookie)
		w := httptest.NewRecorder()
		applicationPage(name)(w, r)
		body := w.Body.String()
		if w.Header().Get("Cache-Control") != "no-store" || strings.Contains(body, cookie.Value) {
			t.Fatalf("unsafe page response for %s", name)
		}
		version := fmt.Sprintf("?v=%d", authSessions.assetVersion(r))
		if name == "index.html" && !strings.Contains(body, "/static/default-icon.svg"+version) {
			t.Fatal("default icon must refresh on sign-in")
		}
		if !strings.Contains(body, ".js"+version) || !strings.Contains(body, ".css"+version) || strings.Count(body, "/static/") != strings.Count(body, version) {
			t.Fatalf("missing asset version for %s", name)
		}
		return body
	}
	first, second := signIn(), signIn()
	for _, name := range []string{"index.html", "db.html"} {
		page := render(first, name)
		if page != render(first, name) || page == render(second, name) {
			t.Errorf("expected stable URLs within a session and fresh URLs after sign-in for %s", name)
		}
	}
}

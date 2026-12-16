package main

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/dgraph-io/badger/v4"
)

func backupTestStore(t *testing.T) {
	t.Helper()
	oldStore, oldDir, oldSessions := appStore, dataDir, authSessions
	authSessions = newAuthSessions()
	dataDir = t.TempDir()
	var err error
	appStore, err = openStore(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := appStore.db.Close(); err != nil {
			t.Error(err)
		}
		appStore, dataDir, authSessions = oldStore, oldDir, oldSessions
	})
}

func postBackup(t *testing.T, data []byte) *httptest.ResponseRecorder {
	t.Helper()
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	part, err := form.CreateFormFile("file", "backup.zip")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := part.Write(data); err != nil {
		t.Fatal(err)
	}
	if err := form.Close(); err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodPost, "/api/backup", &body)
	request.Header.Set("Content-Type", form.FormDataContentType())
	response := httptest.NewRecorder()
	backupHandler(response, request)
	return response
}

func TestBackupRoundTripRestoresSourceAuthentication(t *testing.T) {
	backupTestStore(t)
	setupCredentials(t, "source-login", "source-password")
	definition := widgetDefinitionByType["stocks"]
	stockFields := []WidgetField{definition.DefaultFields[2], definition.DefaultFields[0]}
	if err := appStore.Update(func(state *AppState) error {
		state.Nodes[1] = Node{ID: 1, Kind: "bookmark", Name: "Source", URL: "https://example.com", Favicon: "/favicons/source.png"}
		state.NextID = 2
		state.Settings["future_setting"] = "future value"
		state.Settings["toggle_bookmark_folders"] = "true"
		state.Settings["bookmark_spacing"] = "compact"
		state.Settings["appearance_theme"] = "material"
		state.Settings["appearance_accent"] = "#abc123"
		state.Settings["appearance_radius"] = "20"
		state.Settings["appearance_depth"] = "75"
		state.Settings["folder_monochrome_color"] = "#0099ff"
		state.Settings["bookmark_position"] = "bottom"
		state.Settings["widget_refresh_interval"] = "30"
		state.Settings["docker_enabled"] = "true"
		state.Settings["widget_health"] = "true"
		state.Settings["docker_stack_totals"] = "true"
		state.Settings["docker_log_lines"] = "2500"
		return saveWidgetConfigs(state, []WidgetConfig{
			{ID: "test", HealthContainer: "service", Type: "customapi", Page: dockerWidgetPage, Options: map[string]string{"api_key": "service-secret"}},
			{ID: "shortcut", Type: "shortcut", Name: "Example", Href: "https://example.com", Options: map[string]string{"alignment": "right"}},
			{ID: "stocks", Type: "stocks", HealthServiceOnly: true, Name: "Stocks", Width: 4, Height: 1, Fields: stockFields, Options: map[string]string{"symbol": "MSFT,AAPL", "api_key": "stock-secret", "refresh_minutes": "45", "color_percent": "true"}},
			{ID: "weather", Type: "weather", Options: map[string]string{"refresh_minutes": "12", "latitude": "0", "longitude": "0"}},
			{ID: "cpu", Type: "cpu", Fields: []WidgetField{{Label: "Free", Path: "free"}}},
		})
	}); err != nil {
		t.Fatal(err)
	}
	if err := appStore.db.Update(func(txn *badger.Txn) error {
		return txn.Set([]byte("future:binary"), []byte{0, 1, 255})
	}); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dataDir, "favicons"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dataDir, "favicons", "source.png"), []byte("icon"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dataDir, "future-assets"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dataDir, "future-assets", "image"), []byte("future"), 0600); err != nil {
		t.Fatal(err)
	}
	response := httptest.NewRecorder()
	backupHandler(response, httptest.NewRequest(http.MethodGet, "/api/backup", nil))
	if response.Code != http.StatusOK {
		t.Fatalf("export: %d %s", response.Code, response.Body.String())
	}
	archive, err := zip.NewReader(bytes.NewReader(response.Body.Bytes()), int64(response.Body.Len()))
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range archive.File {
		if file.Name == backupDatabaseFile {
			input, err := file.Open()
			if err != nil {
				t.Fatal(err)
			}
			content, err := io.ReadAll(input)
			input.Close()
			if err != nil {
				t.Fatal(err)
			}
			if bytes.Contains(content, []byte("source-password")) || bytes.Contains(content, []byte("source-login")) || bytes.Contains(content, []byte("service-secret")) {
				t.Fatal("plaintext credentials leaked into backup")
			}
			var db backupDatabase
			if err := json.Unmarshal(content, &db); err != nil {
				t.Fatal(err)
			}
			if db.Version != backupVersion {
				t.Fatalf("unexpected backup version %d", db.Version)
			}
		}
	}
	if err := rotateAuthentication("destination-login", "source-password", "destination-password"); err != nil {
		t.Fatal(err)
	}
	if err := appStore.Update(func(state *AppState) error {
		state.Nodes = map[int64]Node{2: {ID: 2, Kind: "folder", Name: "Destination"}}
		state.Settings["toggle_bookmark_folders"] = "false"
		state.Settings["bookmark_spacing"] = "normal"
		delete(state.Settings, "appearance_theme")
		delete(state.Settings, "appearance_accent")
		delete(state.Settings, "appearance_radius")
		delete(state.Settings, "appearance_depth")
		delete(state.Settings, "folder_monochrome_color")
		state.Settings["bookmark_position"] = "top"
		state.Settings["widget_refresh_interval"] = "10"
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dataDir, "obsolete"), []byte("old"), 0600); err != nil {
		t.Fatal(err)
	}
	restore := postBackup(t, response.Body.Bytes())
	if restore.Code != http.StatusOK {
		t.Fatalf("restore: %d %s", restore.Code, restore.Body.String())
	}
	state := appStore.Snapshot()
	if state.Settings["toggle_bookmark_folders"] != "true" {
		t.Fatal("bookmark folder toggle setting not restored")
	}
	if state.Settings["bookmark_spacing"] != "compact" {
		t.Fatal("bookmark spacing setting not restored")
	}
	for key, expected := range (Settings{
		"appearance_theme":        "material",
		"appearance_accent":       "#abc123",
		"appearance_radius":       "20",
		"appearance_depth":        "75",
		"folder_monochrome_color": "#0099ff",
		"widget_health":           "true",
		"docker_stack_totals":     "true",
		"docker_log_lines":        "2500",
		"docker_enabled":          "true",
	}) {
		if state.Settings[key] != expected {
			t.Errorf("restored %s = %q, want %q", key, state.Settings[key], expected)
		}
	}

	if state.Settings["bookmark_position"] != "bottom" {
		t.Fatal("bookmark position setting not restored")
	}
	if state.Settings["widget_refresh_interval"] != "30" {
		t.Fatal("widget refresh interval not restored")
	}
	if !verifyAuthenticationPassword(state.Settings["auth_password_hash"], "source-password") || verifyAuthenticationPassword(state.Settings["auth_password_hash"], "destination-password") {
		t.Fatal("source authentication not restored")
	}
	loginTestCredentials(t, "source-login", "source-password")
	widgets, err := widgetConfigs(appStore.Snapshot())
	if err != nil || len(widgets) != 5 || widgets[3].Options["refresh_minutes"] != "12" || len(widgets[4].Fields) != 1 || widgets[4].Fields[0].Path != "free" || !widgets[2].HealthServiceOnly || widgets[0].HealthContainer != "service" || widgets[0].Options["api_key"] != "service-secret" {
		t.Fatalf("restored credentials could not be decrypted: %v", err)
	}
	if err := validateWidgetConfig(widgets[2]); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(widgets[2].Fields, stockFields) {
		t.Fatalf("stock field order changed: %#v", widgets[2].Fields)
	}
	if widgets[2].Options["color_percent"] != "true" || widgets[2].Options["refresh_minutes"] != "45" || widgets[2].Options["symbol"] != "MSFT,AAPL" || widgets[2].Options["api_key"] != "stock-secret" || strings.Contains(state.Settings[widgetSettingsKey], "stock-secret") {
		t.Fatal("stock order or encrypted key did not round trip")
	}
	if widgets[0].Page != dockerWidgetPage {
		t.Fatalf("Docker widget restored on page %d", widgets[0].Page)
	}
	if widgets[1].Options["alignment"] != "right" {
		t.Fatal("shortcut alignment was not restored")
	}
	if state.Nodes[1].Name != "Source" || len(state.Nodes) != 1 || state.Settings["future_setting"] != "future value" || strings.Contains(state.Settings["widget_configs"], "service-secret") {
		t.Fatalf("data not restored: %+v", state)
	}
	for path, want := range map[string]string{"favicons/source.png": "icon", "future-assets/image": "future"} {
		got, err := os.ReadFile(filepath.Join(dataDir, path))
		if err != nil || string(got) != want {
			t.Fatalf("restored file %s: %q, %v", path, got, err)
		}
	}
	if _, err := os.Stat(filepath.Join(dataDir, "obsolete")); !os.IsNotExist(err) {
		t.Fatal("obsolete file was not removed")
	}
	if err := appStore.db.View(func(txn *badger.Txn) error {
		item, err := txn.Get([]byte("future:binary"))
		if err != nil {
			return err
		}
		return item.Value(func(value []byte) error {
			if !bytes.Equal(value, []byte{0, 1, 255}) {
				t.Errorf("unexpected binary value %v", value)
			}
			return nil
		})
	}); err != nil {
		t.Fatal(err)
	}
	if err := appStore.db.Close(); err != nil {
		t.Fatal(err)
	}
	appStore, err = openStore(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	reopened := appStore.Snapshot()
	if reopened.Nodes[1].Name != "Source" || !verifyAuthenticationPassword(reopened.Settings["auth_password_hash"], "source-password") || strings.Contains(reopened.Settings["widget_configs"], "service-secret") {
		t.Fatal("restored data did not persist after reopening the database")
	}
}

func TestRestoreRejectsInvalidBackupWithoutChangingData(t *testing.T) {
	backupTestStore(t)
	if err := os.WriteFile(filepath.Join(dataDir, "existing"), []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		name string
		path string
		data string
	}{
		{"traversal", "../escape", "bad"},
		{"raw database directory", "data/badger/MANIFEST", "bad"},
		{"unsupported version", "database.json", `{"version":999,"entries":[]}`},
		{"authentication key", "database.json", `{"version":1,"entries":[{"key":"c2V0dGluZzphdXRoX2VuYWJsZWQ=","value":"dHJ1ZQ=="}]}`},
		{"invalid node", "database.json", `{"version":1,"entries":[{"key":"bm9kZTox","value":"bm90IGpzb24="}]}`},
	} {
		t.Run(test.name, func(t *testing.T) {
			var buffer bytes.Buffer
			writer := zip.NewWriter(&buffer)
			entry, err := writer.Create(test.path)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := io.WriteString(entry, test.data); err != nil {
				t.Fatal(err)
			}
			if err := writer.Close(); err != nil {
				t.Fatal(err)
			}
			response := postBackup(t, buffer.Bytes())
			if response.Code != http.StatusBadRequest {
				t.Fatalf("invalid backup accepted: %d %s", response.Code, response.Body.String())
			}
			content, err := os.ReadFile(filepath.Join(dataDir, "existing"))
			if err != nil || string(content) != "keep" {
				t.Fatalf("existing data changed: %q, %v", content, err)
			}
		})
	}
}

func TestRestoreLegacyBackupEncryptsSecretsAndKeepsLogin(t *testing.T) {
	backupTestStore(t)
	setupCredentials(t, "destination", "destination-password")
	database := backupDatabase{Version: 1, Entries: []backupEntry{
		{Key: []byte(settingKeyPrefix + widgetSettingsKey), Value: []byte(`[{"id":"one","type":"seerr","options":{"api_key":"legacy-secret","endpoint":"https://example.test"}},{"id":"two","name":"Custom","type":"customapi","width":4,"height":1,"options":{"endpoint":"https://example.test","refresh_interval":"12000"}}]`)},
	}}
	raw, err := json.Marshal(database)
	if err != nil {
		t.Fatal(err)
	}
	var buffer bytes.Buffer
	writer := zip.NewWriter(&buffer)
	entry, err := writer.Create(backupDatabaseFile)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := entry.Write(raw); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	response := postBackup(t, buffer.Bytes())
	if response.Code != http.StatusOK {
		t.Fatalf("legacy restore: %d %s", response.Code, response.Body.String())
	}
	settings := appStore.Snapshot().Settings
	if settings["toggle_bookmark_folders"] != "false" {
		t.Fatal("legacy backup should default the bookmark folder toggle to off")
	}
	if settings["bookmark_spacing"] != "normal" {
		t.Fatal("legacy backup should default bookmark spacing to normal")
	}
	if settings["bookmark_position"] != "top" {
		t.Fatal("legacy backup should default bookmark position to top")
	}
	if settings["widget_refresh_interval"] != "10" {
		t.Fatal("legacy backup should default widget refresh interval to 10 seconds")
	}
	if !verifyAuthenticationPassword(settings["auth_password_hash"], "destination-password") || strings.Contains(settings[widgetSettingsKey], "legacy-secret") {
		t.Fatal("legacy restore changed the login or stored plaintext")
	}
	widgets, err := widgetConfigs(appStore.Snapshot())
	if err != nil || len(widgets) != 2 || widgets[0].Options["api_key"] != "legacy-secret" {
		t.Fatalf("legacy secret not restored: %#v %v", widgets, err)
	}
	if widgets[1].Options["refresh_interval"] != "12000" {
		t.Fatal("legacy Custom API refresh interval not restored")
	}
	if err := validateWidgetConfig(widgets[1]); err != nil {
		t.Fatalf("restored legacy Custom API widget cannot be edited: %v", err)
	}
}

func TestBackupEndpointRequiresLoginAndRejectsCrossOriginRestore(t *testing.T) {
	backupTestStore(t)
	if err := appStore.Update(func(state *AppState) error {
		state.Settings["auth_enabled"] = "true"
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	handler := backupMiddleware(authenticationMiddleware(http.HandlerFunc(backupHandler)))
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/backup", nil))
	if response.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated backup returned %d", response.Code)
	}
	response = httptest.NewRecorder()
	if err := authSessions.create(response, httptest.NewRequest(http.MethodGet, "/", nil)); err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodPost, "/api/backup", nil)
	request.AddCookie(response.Result().Cookies()[0])
	request.Header.Set("Origin", "https://other.example")
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusForbidden {
		t.Fatalf("cross-origin restore returned %d", response.Code)
	}
}

func TestInterruptedRestoreIsReported(t *testing.T) {
	directory := t.TempDir()
	stage := filepath.Join(directory, restoreStagePrefix+"test")
	if err := os.Mkdir(stage, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(stage, restoreMarker), nil, 0600); err != nil {
		t.Fatal(err)
	}
	if err := checkInterruptedRestore(directory); err == nil || !strings.Contains(err.Error(), stage) {
		t.Fatalf("interrupted restore not reported: %v", err)
	}
}

func TestRestoreRollsBackFilesWhenMoveFails(t *testing.T) {
	backupTestStore(t)
	for _, name := range []string{"a", "b"} {
		if err := os.Mkdir(filepath.Join(dataDir, name), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dataDir, name, "original"), []byte(name), 0600); err != nil {
			t.Fatal(err)
		}
	}
	staging := t.TempDir()
	assets, old := filepath.Join(staging, "new"), filepath.Join(staging, "old")
	if err := os.MkdirAll(filepath.Join(old, "b"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(old, "b", "block"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(assets, 0700); err != nil {
		t.Fatal(err)
	}
	err, rollbackFailed := restoreBackupData(backupDatabase{Version: backupVersion, Entries: []backupEntry{
		{Key: []byte("setting:background_color"), Value: []byte("#abcdef")},
	}}, assets, old, "")
	if err == nil || rollbackFailed {
		t.Fatalf("expected a successful rollback after move failure, got %v, rollback failed: %v", err, rollbackFailed)
	}
	for _, name := range []string{"a", "b"} {
		content, err := os.ReadFile(filepath.Join(dataDir, name, "original"))
		if err != nil || string(content) != name {
			t.Fatalf("original %s not restored: %q, %v", name, content, err)
		}
	}
	if appStore.Snapshot().Settings["background_color"] == "#abcdef" {
		t.Fatal("database changed despite failed restore")
	}
}

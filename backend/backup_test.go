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
	"strings"
	"testing"

	"github.com/dgraph-io/badger/v4"
)

func backupTestStore(t *testing.T) {
	t.Helper()
	oldStore, oldDir := appStore, dataDir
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
		appStore, dataDir = oldStore, oldDir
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

func TestBackupRoundTripPreservesDestinationAuthentication(t *testing.T) {
	backupTestStore(t)
	if err := appStore.Update(func(state *AppState) error {
		state.Nodes[1] = Node{ID: 1, Kind: "bookmark", Name: "Source", URL: "https://example.com", Favicon: "/favicons/source.png"}
		state.NextID = 2
		state.Settings["auth_enabled"] = "true"
		state.Settings["auth_username"] = "source-login"
		state.Settings["auth_password_hash"] = "source-hash"
		state.Settings["widget_configs"] = `[{"id":"test","type":"customapi","options":{"api_key":"service-secret"}}]`
		state.Settings["future_setting"] = "future value"
		return nil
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
			if bytes.Contains(content, []byte("source-hash")) || bytes.Contains(content, []byte("source-login")) {
				t.Fatal("website authentication leaked into backup")
			}
			var db backupDatabase
			if err := json.Unmarshal(content, &db); err != nil {
				t.Fatal(err)
			}
			for _, entry := range db.Entries {
				if backupAuthKey(entry.Key) {
					t.Fatal("website authentication key in backup")
				}
			}
		}
	}
	if err := appStore.Update(func(state *AppState) error {
		state.Nodes = map[int64]Node{2: {ID: 2, Kind: "folder", Name: "Destination"}}
		state.Settings["auth_username"] = "destination-login"
		state.Settings["auth_password_hash"] = "destination-hash"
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
	if state.Settings["auth_username"] != "destination-login" || state.Settings["auth_password_hash"] != "destination-hash" || state.Settings["auth_enabled"] != "true" {
		t.Fatal("destination authentication not preserved")
	}
	if state.Nodes[1].Name != "Source" || len(state.Nodes) != 1 || state.Settings["future_setting"] != "future value" || !strings.Contains(state.Settings["widget_configs"], "service-secret") {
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
	if reopened.Nodes[1].Name != "Source" || reopened.Settings["auth_username"] != "destination-login" || !strings.Contains(reopened.Settings["widget_configs"], "service-secret") {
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
	if err := appStore.Update(func(state *AppState) error {
		state.Settings["auth_enabled"] = "false"
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodPost, "/api/backup", nil)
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
		{Key: []byte("setting:home_url"), Value: []byte("https://changed.example")},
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
	if appStore.Snapshot().Settings["home_url"] == "https://changed.example" {
		t.Fatal("database changed despite failed restore")
	}
}

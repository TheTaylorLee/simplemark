package main

import (
	"bytes"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAppearanceThemeSettings(t *testing.T) {
	backupTestStore(t)
	if appearanceTheme(Settings{"glass_enabled": "true"}) != "glass" || appearanceTheme(Settings{"glass_enabled": "false"}) != "none" {
		t.Fatal("legacy glass setting did not determine appearance")
	}
	if appearanceTheme(Settings{"appearance_theme": "neumorphism"}) != "material" {
		t.Fatal("retired Neumorphism theme did not fall back to Material")
	}
	for _, theme := range []string{"material", "minimal", "glass", "none", "unknown"} {
		response := httptest.NewRecorder()
		settingsHandler(response, httptest.NewRequest(http.MethodPut, "/api/settings", strings.NewReader(`{"appearance_theme":"`+theme+`"}`)))
		saved := appStore.Snapshot().Settings
		if theme == "unknown" {
			if response.Code != http.StatusBadRequest || appearanceTheme(saved) != "none" {
				t.Fatalf("invalid theme changed settings: %d %s", response.Code, response.Body)
			}
			continue
		}
		if response.Code != http.StatusOK || appearanceTheme(saved) != theme || (saved["glass_enabled"] == "true") != (theme == "glass") {
			t.Fatalf("theme %s did not save: %d %s", theme, response.Code, response.Body)
		}
	}
}

func TestCustomFolderIconsRoundTrip(t *testing.T) {
	backupTestStore(t)
	setupCredentials(t, "folder-owner", "folder-password")
	oldIconDir := iconDir
	iconDir = filepath.Join(dataDir, "icons")
	t.Cleanup(func() { iconDir = oldIconDir })
	if err := os.MkdirAll(iconDir, 0755); err != nil {
		t.Fatal(err)
	}
	upload := func(image string) *httptest.ResponseRecorder {
		t.Helper()
		var body bytes.Buffer
		form := multipart.NewWriter(&body)
		file, err := form.CreateFormFile("file", "same-name.svg")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := file.Write([]byte(image)); err != nil {
			t.Fatal(err)
		}
		if err := form.Close(); err != nil {
			t.Fatal(err)
		}
		request := httptest.NewRequest(http.MethodPost, "/api/icons/folder", &body)
		request.Header.Set("Content-Type", form.FormDataContentType())
		response := httptest.NewRecorder()
		folderIconUploadHandler(response, request)
		return response
	}
	if invalid := upload("<html>not an icon</html>"); invalid.Code != http.StatusBadRequest {
		t.Fatalf("accepted non-image upload: %d", invalid.Code)
	}
	images := []string{
		`<svg xmlns="http://www.w3.org/2000/svg"><rect width="12" height="12"/></svg>`,
		`<svg xmlns="http://www.w3.org/2000/svg"><circle cx="8" cy="8" r="8"/></svg>`,
	}
	var folders []Node
	for _, image := range images {
		response := upload(image)
		var asset struct{ URL string }
		if response.Code != http.StatusOK || json.Unmarshal(response.Body.Bytes(), &asset) != nil || !strings.HasPrefix(asset.URL, "/icons/") {
			t.Fatalf("upload failed: %d %s", response.Code, response.Body)
		}
		payload, err := json.Marshal(Node{Kind: "folder", Name: "Custom", Icon: asset.URL})
		if err != nil {
			t.Fatal(err)
		}
		response = httptest.NewRecorder()
		nodesHandler(response, httptest.NewRequest(http.MethodPost, "/api/nodes", bytes.NewReader(payload)))
		var folder Node
		if response.Code != http.StatusCreated || json.Unmarshal(response.Body.Bytes(), &folder) != nil || folder.Icon != asset.URL {
			t.Fatalf("folder creation failed: %d %s", response.Code, response.Body)
		}
		folders = append(folders, folder)
	}
	if folders[0].Icon == folders[1].Icon {
		t.Fatal("uploads with the same filename share an icon URL")
	}
	response := httptest.NewRecorder()
	backupHandler(response, httptest.NewRequest(http.MethodGet, "/api/backup", nil))
	if response.Code != http.StatusOK {
		t.Fatalf("backup failed: %d %s", response.Code, response.Body)
	}
	if err := os.Remove(filepath.Join(iconDir, filepath.Base(folders[0].Icon))); err != nil {
		t.Fatal(err)
	}
	restored := postBackup(t, response.Body.Bytes())
	if restored.Code != http.StatusOK {
		t.Fatalf("restore failed: %d %s", restored.Code, restored.Body)
	}
	serveIcon := imageFileHandler("/icons/", iconDir)
	for i, folder := range folders {
		saved, exists := appStore.Node(folder.ID)
		if !exists || saved.Icon != folder.Icon {
			t.Fatalf("folder icon reference did not round-trip: %+v", saved)
		}
		response := httptest.NewRecorder()
		serveIcon.ServeHTTP(response, httptest.NewRequest(http.MethodGet, folder.Icon, nil))
		if response.Code != http.StatusOK || response.Body.String() != images[i] ||
			!strings.HasPrefix(response.Header().Get("Content-Type"), "image/svg+xml") ||
			!strings.Contains(response.Header().Get("Content-Security-Policy"), "sandbox") {
			t.Fatalf("restored icon served incorrectly: %d %s %v", response.Code, response.Body, response.Header())
		}
	}
}

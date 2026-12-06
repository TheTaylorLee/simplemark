package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dgraph-io/badger/v4"
)

func TestFaviconCleanupConfinesLegacyReferences(t *testing.T) {
	oldDataDir, oldFaviconDir := dataDir, faviconDir
	dataDir = t.TempDir()
	faviconDir = filepath.Join(dataDir, "favicons")
	t.Cleanup(func() { dataDir, faviconDir = oldDataDir, oldFaviconDir })
	if err := os.MkdirAll(filepath.Join(faviconDir, "nested"), 0755); err != nil {
		t.Fatal(err)
	}
	sentinel := filepath.Join(dataDir, "sentinel")
	valid := filepath.Join(faviconDir, "nested", "valid.png")
	legacy := filepath.Join(faviconDir, "legacy.ico")
	for _, path := range []string{sentinel, valid, legacy} {
		if err := os.WriteFile(path, []byte("content"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(dataDir, filepath.Join(faviconDir, "link")); err != nil {
		t.Fatal(err)
	}
	removeFavicons([]Node{
		{Favicon: "/sentinel"},
		{Favicon: "/favicons/../sentinel"},
		{Favicon: "/favicons/link/sentinel"},
		{Favicon: "/favicons/nested/valid.png"},
		{Favicon: "favicons/legacy.ico"},
		{Favicon: "/favicons/nested"},
	})
	if _, err := os.Stat(sentinel); err != nil {
		t.Fatalf("unrelated file was removed: %v", err)
	}
	if _, err := os.Stat(valid); !os.IsNotExist(err) {
		t.Fatalf("valid favicon was not removed: %v", err)
	}
	if _, err := os.Stat(legacy); !os.IsNotExist(err) {
		t.Fatalf("legacy favicon was not removed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(faviconDir, "nested")); err != nil {
		t.Fatalf("favicon directory was removed: %v", err)
	}
}

func TestNewBookmarkCannotChooseStoredFavicon(t *testing.T) {
	backupTestStore(t)
	oldFaviconDir := faviconDir
	faviconDir = filepath.Join(dataDir, "favicons")
	t.Cleanup(func() { faviconDir = oldFaviconDir })
	server := httptest.NewServer(http.NotFoundHandler())
	defer server.Close()
	sentinel := filepath.Join(dataDir, "sentinel")
	if err := os.WriteFile(sentinel, []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	body := fmt.Sprintf(`{"kind":"bookmark","name":"Example","url":%q,"favicon":"/sentinel"}`, server.URL)
	response := httptest.NewRecorder()
	nodesHandler(response, httptest.NewRequest(http.MethodPost, "/api/nodes", strings.NewReader(body)))
	if response.Code != http.StatusCreated {
		t.Fatalf("create failed: %d %s", response.Code, response.Body.String())
	}
	node, _ := appStore.Node(1)
	if node.Favicon != "" {
		t.Fatalf("client favicon was stored: %q", node.Favicon)
	}
	response = httptest.NewRecorder()
	nodeHandler(response, httptest.NewRequest(http.MethodDelete, "/api/nodes/1", nil))
	if response.Code != http.StatusOK {
		t.Fatalf("delete failed: %d %s", response.Code, response.Body.String())
	}
	if _, err := os.Stat(sentinel); err != nil {
		t.Fatalf("unrelated file was removed: %v", err)
	}
}

func TestImageResponsesIsolateExistingAssets(t *testing.T) {
	directory := t.TempDir()
	for name, content := range map[string]string{
		"active.html":  "<script>document.body.innerText=document.cookie</script>",
		"active.svg":   `<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`,
		"html.svg":     `<html><script>alert(1)</script></html>`,
		"normal.png":   "image content",
		"no-extension": "\x89PNG\r\n\x1a\nmore image content",
	} {
		if err := os.WriteFile(filepath.Join(directory, name), []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, test := range []struct{ name, contentType string }{
		{"active.html", "application/octet-stream"},
		{"active.svg", "image/svg+xml"},
		{"html.svg", "image/svg+xml"},
		{"normal.png", "image/png"},
		{"no-extension", "image/png"},
	} {
		for _, handler := range []http.Handler{
			imageFileHandler("/images/", directory),
			http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				serveImageFile(w, r, filepath.Join(directory, test.name))
			}),
		} {
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/images/"+test.name, nil))
			if response.Code != http.StatusOK || response.Header().Get("Content-Type") != test.contentType ||
				response.Header().Get("X-Content-Type-Options") != "nosniff" ||
				!strings.Contains(response.Header().Get("Content-Security-Policy"), "sandbox") ||
				!strings.Contains(response.Header().Get("Content-Security-Policy"), "default-src 'none'") {
				t.Fatalf("%s not safely served: status %d, headers %v", test.name, response.Code, response.Header())
			}
			content, _ := os.ReadFile(filepath.Join(directory, test.name))
			if !bytes.Equal(response.Body.Bytes(), content) {
				t.Fatalf("%s was modified", test.name)
			}
			handler := imageFileHandler("/images/", directory)
			first := httptest.NewRecorder()
			handler.ServeHTTP(first, httptest.NewRequest(http.MethodGet, "/images/normal.png", nil))
			request := httptest.NewRequest(http.MethodGet, "/images/normal.png", nil)
			request.Header.Set("If-Modified-Since", first.Header().Get("Last-Modified"))
			cached := httptest.NewRecorder()
			handler.ServeHTTP(cached, request)
			if cached.Code != http.StatusNotModified || cached.Header().Get("Content-Type") == "application/octet-stream" {
				t.Fatalf("cached image response has incorrect metadata: %d %v", cached.Code, cached.Header())
			}
		}
	}
}

func TestRawDatabaseEditsRejectInvalidTrees(t *testing.T) {
	store := setupAuthTestStore(t)
	parent := int64(1)
	if err := store.Update(func(state *AppState) error {
		state.Nodes[1] = Node{ID: 1, Kind: "folder", Name: "Parent"}
		state.Nodes[2] = Node{ID: 2, Kind: "bookmark", Name: "Child", ParentID: &parent}
		state.NextID = 3
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	before := store.Snapshot()
	for _, test := range []struct {
		name, original, key string
		node                Node
	}{
		{"key mismatch", "node:1", "node:1", Node{ID: 3, Kind: "folder"}},
		{"invalid ID", "node:1", "node:0", Node{ID: 0, Kind: "folder"}},
		{"missing parent", "node:2", "node:2", Node{ID: 2, Kind: "bookmark", ParentID: int64Ptr(99)}},
		{"non-folder parent", "node:1", "node:1", Node{ID: 1, Kind: "bookmark"}},
		{"cycle", "node:1", "node:1", Node{ID: 1, Kind: "folder", ParentID: int64Ptr(1)}},
	} {
		t.Run(test.name, func(t *testing.T) {
			value, _ := json.Marshal(test.node)
			if err := writeDBEntry(store, test.original, test.key, value); err == nil {
				t.Fatal("invalid edit was accepted")
			}
			after := store.Snapshot()
			if !equalNode(before.Nodes[1], after.Nodes[1]) || !equalNode(before.Nodes[2], after.Nodes[2]) {
				t.Fatalf("rejected edit changed state: %+v", after.Nodes)
			}
		})
	}
	if err := deleteDBEntry(store, "node:1"); err == nil {
		t.Fatal("deleting a parent with children was accepted")
	}
	if err := writeDBEntry(store, "", "unrelated:key", []byte("value")); err != nil {
		t.Fatalf("valid unrelated edit failed: %v", err)
	}
	if err := store.db.View(func(txn *badger.Txn) error {
		_, err := txn.Get([]byte("node:1"))
		return err
	}); err != nil {
		t.Fatalf("rejected edit changed persisted data: %v", err)
	}
}

func int64Ptr(value int64) *int64 { return &value }

func TestInvalidRestoreLeavesDatabaseAndFilesUntouched(t *testing.T) {
	backupTestStore(t)
	sentinel := filepath.Join(dataDir, "sentinel")
	if err := os.WriteFile(sentinel, []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	stage := t.TempDir()
	assets, old := filepath.Join(stage, "new"), filepath.Join(stage, "old")
	if err := os.Mkdir(assets, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(old, 0700); err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct{ key, value string }{
		{"node:1", `{"id":2,"kind":"folder"}`},
		{"node:1", `{"id":1,"kind":"folder","parentId":1}`},
		{"node:1", `{"id":1,"kind":"folder","parentId":99}`},
	} {
		err, rollbackFailed := restoreBackupData(backupDatabase{Version: backupVersion, Entries: []backupEntry{
			{Key: []byte(test.key), Value: []byte(test.value)},
		}}, assets, old, "")
		if err == nil || rollbackFailed {
			t.Fatalf("invalid restore accepted or rollback failed: %v, %v", err, rollbackFailed)
		}
		if len(appStore.Snapshot().Nodes) != 0 {
			t.Fatal("invalid restore changed database")
		}
		if _, err := os.Stat(sentinel); err != nil {
			t.Fatalf("invalid restore changed files: %v", err)
		}
	}
}

func TestCyclicLegacyTreeOperationsFailSafely(t *testing.T) {
	first, second := int64(1), int64(2)
	state := defaultState()
	state.Nodes[1] = Node{ID: 1, Kind: "folder", ParentID: &second}
	state.Nodes[2] = Node{ID: 2, Kind: "folder", ParentID: &first}
	var removed []Node
	if err := collectSubtree(&state, 1, &removed); err == nil {
		t.Fatal("cyclic deletion succeeded")
	}
	if len(state.Nodes) != 2 || len(removed) != 0 {
		t.Fatal("cyclic deletion changed state")
	}
	if _, err := faviconPath(state, state.Nodes[1], ".png"); err == nil {
		t.Fatal("cyclic favicon path succeeded")
	}
}

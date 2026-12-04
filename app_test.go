package main

import (
	"bytes"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
)

func TestRefreshMissingFaviconsStoresDeclaredIcon(t *testing.T) {
	var iconRequests atomic.Int32
	iconBody := append([]byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a}, make([]byte, 504)...)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/page":
			fmt.Fprint(w, `<html><head><base href="/assets/"><link rel="icon" href="site-icon"></head></html>`)
		case "/assets/site-icon":
			iconRequests.Add(1)
			w.Header().Set("Content-Type", "application/octet-stream")
			_, _ = w.Write(iconBody)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	oldStore, oldDataDir, oldFaviconDir := appStore, dataDir, faviconDir
	dataDir = t.TempDir()
	faviconDir = filepath.Join(dataDir, "favicons")
	if err := os.MkdirAll(faviconDir, 0755); err != nil {
		t.Fatal(err)
	}
	store, err := openStore(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	appStore = store
	t.Cleanup(func() {
		_ = store.db.Close()
		appStore, dataDir, faviconDir = oldStore, oldDataDir, oldFaviconDir
	})

	if err := appStore.Update(func(state *AppState) error {
		state.Nodes[1] = Node{ID: 1, Kind: "bookmark", Name: "Example", URL: server.URL + "/page"}
		state.NextID = 2
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	refreshMissingFavicons()

	node, exists := appStore.Node(1)
	if !exists || node.Favicon != "/favicons/example-1.png" {
		t.Fatalf("expected stored PNG favicon, got node: %+v", node)
	}
	if iconRequests.Load() != 1 {
		t.Fatalf("expected declared icon to be requested once, got %d requests", iconRequests.Load())
	}
	stored, err := os.ReadFile(filepath.Join(faviconDir, "example-1.png"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(stored, iconBody) {
		t.Fatal("stored favicon does not match the downloaded image")
	}
}

func TestDefaultSettingsUseHostURLAndProvideSearchSites(t *testing.T) {
	t.Setenv("HOST_URL", "bookmarks.example.test")
	state := defaultState()
	if state.Settings["home_url"] != "http://bookmarks.example.test" {
		t.Fatalf("unexpected default home URL: %q", state.Settings["home_url"])
	}
	sites, err := parseSearchSites(state.Settings["search_sites"])
	if err != nil {
		t.Fatal(err)
	}
	if len(sites) != 3 {
		t.Fatalf("expected 3 unique default search sites, got %d", len(sites))
	}
}

func TestParseSearchSitesRequiresHTTPSTemplateWithPlaceholder(t *testing.T) {
	if _, err := parseSearchSites(`[{"url":"https://example.com/search?q=%s","enabled":true}]`); err != nil {
		t.Fatalf("valid search URL template was rejected: %v", err)
	}
	for _, invalid := range []string{
		`[{"url":"https://example.com/search?q=test","enabled":true}]`,
		`[{"url":"javascript:alert(%s)","enabled":true}]`,
		`null`,
	} {
		if _, err := parseSearchSites(invalid); err == nil {
			t.Errorf("expected invalid search sites to be rejected: %s", invalid)
		}
	}
}

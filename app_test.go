package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/dgraph-io/badger/v4"
)

func TestRefreshMissingFaviconsStoresDeclaredIcon(t *testing.T) {
	var iconRequests atomic.Int32
	iconBody := append([]byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a}, make([]byte, 504)...)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/":
			fmt.Fprint(w, `<html><head><link rel="icon" href="/assets/site-icon"></head></html>`)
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

	oldStore, oldDataDir, oldFaviconDir, oldSearchIconDir := appStore, dataDir, faviconDir, searchIconDir
	dataDir = t.TempDir()
	faviconDir = filepath.Join(dataDir, "favicons")
	searchIconDir = filepath.Join(dataDir, "search-icons")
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
		appStore, dataDir, faviconDir, searchIconDir = oldStore, oldDataDir, oldFaviconDir, oldSearchIconDir
	})

	searchSites, err := json.Marshal([]SearchSite{{URL: server.URL + "/?q=%s", Enabled: true, Default: true}})
	if err != nil {
		t.Fatal(err)
	}
	if err := appStore.Update(func(state *AppState) error {
		state.Nodes[1] = Node{ID: 1, Kind: "bookmark", Name: "Example", URL: server.URL + "/page"}
		state.NextID = 2
		state.Settings["search_sites"] = string(searchSites)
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

	iconURL := "/api/search-site-icon?origin=" + url.QueryEscape(server.URL)
	response := httptest.NewRecorder()
	searchSiteIconHandler(response, httptest.NewRequest(http.MethodGet, iconURL, nil))
	if response.Code != http.StatusOK || !bytes.Equal(response.Body.Bytes(), iconBody) {
		t.Fatalf("search icon endpoint returned %d and %d bytes", response.Code, response.Body.Len())
	}
	requestsAfterFirstFetch := iconRequests.Load()
	response = httptest.NewRecorder()
	searchSiteIconHandler(response, httptest.NewRequest(http.MethodGet, iconURL, nil))
	if response.Code != http.StatusOK || iconRequests.Load() != requestsAfterFirstFetch {
		t.Fatal("search icon endpoint did not serve its cached icon")
	}
	response = httptest.NewRecorder()
	searchSiteIconHandler(response, httptest.NewRequest(http.MethodGet,
		"/api/search-site-icon?origin="+url.QueryEscape("https://not-enabled.example"), nil))
	if response.Code != http.StatusNotFound {
		t.Fatalf("expected unconfigured search icon origin to be rejected, got %d", response.Code)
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
	defaults := 0
	for _, site := range sites {
		if site.Default {
			defaults++
			if site.URL != "https://www.google.com/search?q=%s" {
				t.Fatalf("expected Google to be the default search site, got %q", site.URL)
			}
		}
	}
	if defaults != 1 {
		t.Fatalf("expected exactly one default search site, got %d", defaults)
	}
}

func TestSetDefaultsUpdatesLegacyChatGPTSearchURL(t *testing.T) {
	state := defaultState()
	state.Settings["search_sites"] = `[{"url":"https://chat.openai.com/?q=%s&hints=reason,search","enabled":true},{"url":"https://www.google.com/search?q=%s","enabled":true}]`
	setDefaults(&state)
	sites, err := parseSearchSites(state.Settings["search_sites"])
	if err != nil {
		t.Fatal(err)
	}
	if sites[0].URL != "https://chatgpt.com/?q=%s&hints=reason,search" {
		t.Fatalf("legacy ChatGPT template was not updated: %q", sites[0].URL)
	}
}

func TestParseSearchSitesRequiresHTTPSTemplateWithPlaceholder(t *testing.T) {
	if _, err := parseSearchSites(`[{"url":"https://example.com/search?q=%s","enabled":true}]`); err != nil {
		t.Fatalf("valid search URL template was rejected: %v", err)
	}
	for _, invalid := range []string{
		`[{"url":"https://example.com/search?q=test","enabled":true}]`,
		`[{"url":"javascript:alert(%s)","enabled":true}]`,
		`[{"url":"https://one.example/?q=%s","enabled":true,"default":true},{"url":"https://two.example/?q=%s","enabled":true,"default":true}]`,
		`[{"url":"https://example.com/?q=%s","enabled":false,"default":true}]`,
		`null`,
	} {
		if _, err := parseSearchSites(invalid); err == nil {
			t.Errorf("expected invalid search sites to be rejected: %s", invalid)
		}
	}
}

func TestExportPreservesSingleRootFolder(t *testing.T) {
	rootID := int64(1)
	state := AppState{
		Nodes: map[int64]Node{
			1: {ID: 1, Kind: "folder", Name: "Favorites"},
			2: {ID: 2, ParentID: &rootID, Kind: "bookmark", Name: "Example", URL: "https://example.com"},
		},
	}
	output := strings.Join(exportNodes(state, nil, 1), "\n")
	if !strings.Contains(output, "<H3>Favorites</H3>") || !strings.Contains(output, `HREF="https://example.com">Example</A>`) {
		t.Fatalf("export did not retain the root folder and nested bookmark: %s", output)
	}
}

func TestDBEntryHandlersPaginateAndKeepStoreSynchronized(t *testing.T) {
	oldStore := appStore
	store, err := openStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	appStore = store
	t.Cleanup(func() {
		_ = store.db.Close()
		appStore = oldStore
	})

	for key, value := range map[string][]byte{
		"db-test:a": []byte("alpha"),
		"db-test:b": []byte{0, 1, 2},
		"db-test:c": []byte("charlie"),
	} {
		if err := writeDBEntry(store, "", key, value); err != nil {
			t.Fatal(err)
		}
	}

	request := httptest.NewRequest(http.MethodGet, "/api/db/entries?prefix=db-test%3A&limit=2", nil)
	response := httptest.NewRecorder()
	dbEntriesHandler(response, request)
	var page struct {
		Entries    []dbEntry `json:"entries"`
		NextCursor string    `json:"nextCursor"`
		HasMore    bool      `json:"hasMore"`
	}
	if response.Code != http.StatusOK {
		t.Fatalf("list returned %d: %s", response.Code, response.Body.String())
	}
	if err := json.Unmarshal(response.Body.Bytes(), &page); err != nil {
		t.Fatal(err)
	}
	if len(page.Entries) != 2 || page.Entries[0].Key != "db-test:a" ||
		page.Entries[1].Key != "db-test:b" || !page.HasMore || page.NextCursor != "db-test:b" {
		t.Fatalf("unexpected first database page: %+v", page)
	}
	if decoded, err := base64.StdEncoding.DecodeString(page.Entries[1].ValueBase64); err != nil ||
		!bytes.Equal(decoded, []byte{0, 1, 2}) {
		t.Fatalf("binary value did not round-trip: %v, %v", decoded, err)
	}

	request = httptest.NewRequest(http.MethodGet,
		"/api/db/entries?prefix=db-test%3A&cursor="+url.QueryEscape(page.NextCursor)+"&limit=2", nil)
	response = httptest.NewRecorder()
	dbEntriesHandler(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("second page returned %d: %s", response.Code, response.Body.String())
	}
	page = struct {
		Entries    []dbEntry `json:"entries"`
		NextCursor string    `json:"nextCursor"`
		HasMore    bool      `json:"hasMore"`
	}{}
	if err := json.Unmarshal(response.Body.Bytes(), &page); err != nil {
		t.Fatal(err)
	}
	if len(page.Entries) != 1 || page.Entries[0].Key != "db-test:c" || page.HasMore {
		t.Fatalf("unexpected second database page: %+v", page)
	}

	if err := appStore.Update(func(state *AppState) error {
		state.Nodes[1] = Node{ID: 1, Kind: "bookmark", Name: "Before"}
		state.NextID = 2
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	updatedNode, err := json.Marshal(Node{ID: 1, Kind: "bookmark", Name: "After"})
	if err != nil {
		t.Fatal(err)
	}
	body, err := json.Marshal(map[string]string{
		"originalKey": "node:1", "key": "node:1",
		"valueBase64": base64.StdEncoding.EncodeToString(updatedNode),
	})
	if err != nil {
		t.Fatal(err)
	}
	response = httptest.NewRecorder()
	dbEntryHandler(response, httptest.NewRequest(http.MethodPut, "/api/db/entry", bytes.NewReader(body)))
	if response.Code != http.StatusOK {
		t.Fatalf("valid edit returned %d: %s", response.Code, response.Body.String())
	}
	if node, exists := appStore.Node(1); !exists || node.Name != "After" {
		t.Fatalf("raw database edit did not update the in-memory store: %+v", node)
	}

	body, err = json.Marshal(map[string]string{
		"originalKey": "node:1", "key": "node:1",
		"valueBase64": base64.StdEncoding.EncodeToString([]byte("not json")),
	})
	if err != nil {
		t.Fatal(err)
	}
	response = httptest.NewRecorder()
	dbEntryHandler(response, httptest.NewRequest(http.MethodPut, "/api/db/entry", bytes.NewReader(body)))
	if response.Code != http.StatusBadRequest {
		t.Fatalf("invalid application record returned %d: %s", response.Code, response.Body.String())
	}
	if node, exists := appStore.Node(1); !exists || node.Name != "After" {
		t.Fatalf("rejected edit changed the in-memory store: %+v", node)
	}
	if err := store.db.View(func(txn *badger.Txn) error {
		item, err := txn.Get([]byte("node:1"))
		if err != nil {
			return err
		}
		return item.Value(func(value []byte) error {
			if !bytes.Equal(value, updatedNode) {
				return fmt.Errorf("rejected edit changed the persisted record: %s", value)
			}
			return nil
		})
	}); err != nil {
		t.Fatal(err)
	}

	body, err = json.Marshal(map[string]string{"originalKey": "db-test:a", "key": "db-test:renamed",
		"valueBase64": base64.StdEncoding.EncodeToString([]byte("renamed"))})
	if err != nil {
		t.Fatal(err)
	}
	response = httptest.NewRecorder()
	dbEntryHandler(response, httptest.NewRequest(http.MethodPut, "/api/db/entry", bytes.NewReader(body)))
	if response.Code != http.StatusOK {
		t.Fatalf("rename returned %d: %s", response.Code, response.Body.String())
	}
	body, err = json.Marshal(map[string]string{"key": "db-test:renamed"})
	if err != nil {
		t.Fatal(err)
	}
	response = httptest.NewRecorder()
	dbEntryHandler(response, httptest.NewRequest(http.MethodDelete, "/api/db/entry", bytes.NewReader(body)))
	if response.Code != http.StatusOK {
		t.Fatalf("delete returned %d: %s", response.Code, response.Body.String())
	}
	if err := store.db.View(func(txn *badger.Txn) error {
		if _, err := txn.Get([]byte("db-test:renamed")); !errors.Is(err, badger.ErrKeyNotFound) {
			return fmt.Errorf("renamed key still exists: %w", err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

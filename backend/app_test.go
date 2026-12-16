package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/dgraph-io/badger/v4"
	nethtml "golang.org/x/net/html"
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
	if response.Header().Get("X-Content-Type-Options") != "nosniff" || !strings.Contains(response.Header().Get("Content-Security-Policy"), "sandbox") {
		t.Fatalf("search icon was not isolated: %v", response.Header())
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

func TestDefaultSettingsProvideSearchSites(t *testing.T) {
	state := defaultState()
	if state.Settings["widget_pages"] != "0" {
		t.Fatalf("additional pages should default to zero, got %q", state.Settings["widget_pages"])
	}
	if state.Settings["wallpaper_brightness"] != "100" {
		t.Fatalf("wallpaper brightness should default to 100, got %q", state.Settings["wallpaper_brightness"])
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

func TestFavoritesBarImportExportRoundTrip(t *testing.T) {
	const input = `<!DOCTYPE NETSCAPE-Bookmark-file-1>
<DL><p>
    <DT><H3> fAvOrItEs bAr </H3>
    <DL><p>
        <DT><A HREF="https://example.com/">Bar link</A>
        <DT><H3>Projects</H3>
        <DL><p>
            <DT><H3>Favorites Bar</H3>
            <DL><p><DT><A HREF="https://example.com/nested">Nested link</A></DL><p>
        </DL><p>
    </DL><p>
    <DT><H3>Other favorites</H3>
    <DL><p>
        <DT><H3>Archive</H3>
        <DL><p><DT><A HREF="https://example.com/other">Other link</A></DL><p>
    </DL><p>
    <DT><A HREF="https://example.com/root">Root link</A>
</DL><p>`

	importHTML := func(state *AppState, source string) int {
		t.Helper()
		document, err := nethtml.Parse(strings.NewReader(source))
		if err != nil {
			t.Fatal(err)
		}
		root := findTag(document, "dl")
		if root == nil {
			t.Fatal("bookmark list not found")
		}
		count, _, _, err := importBookmarkTree(state, root)
		if err != nil {
			t.Fatal(err)
		}
		return count
	}
	find := func(state AppState, parent *int64, name string) Node {
		t.Helper()
		for _, node := range state.Nodes {
			if sameParent(node.ParentID, parent) && node.Name == name {
				return node
			}
		}
		t.Fatalf("node %q with parent %v missing: %+v", name, parent, state.Nodes)
		return Node{}
	}
	check := func(state AppState) {
		t.Helper()
		find(state, nil, "Bar link")
		find(state, nil, "Root link")
		projects := find(state, nil, "Projects")
		nested := find(state, &projects.ID, "Favorites Bar")
		find(state, &nested.ID, "Nested link")
		other := find(state, nil, "Other favorites")
		archive := find(state, &other.ID, "Archive")
		find(state, &archive.ID, "Other link")
		for _, node := range state.Nodes {
			if node.ParentID == nil && strings.EqualFold(node.Name, "Favorites Bar") {
				t.Fatalf("unexpected root Favorites Bar folder: %+v", node)
			}
		}
	}

	state := defaultState()
	if count := importHTML(&state, input); count != 8 {
		t.Fatalf("expected 8 imported nodes, got %d: %+v", count, state.Nodes)
	}
	check(state)
	importHTML(&state, input)
	if len(state.Nodes) != 8 {
		t.Fatalf("reimport duplicated nodes: %+v", state.Nodes)
	}
	exported := exportBookmarkHTML(state)
	document, err := nethtml.Parse(strings.NewReader(exported))
	if err != nil {
		t.Fatal(err)
	}
	var topFolders []string
	for node := findTag(document, "dl").FirstChild; node != nil; node = node.NextSibling {
		if node.Type == nethtml.ElementNode && node.Data == "dt" {
			if heading := directChild(node, "h3"); heading != nil {
				topFolders = append(topFolders, textContent(heading))
			}
		}
	}
	if !reflect.DeepEqual(topFolders, []string{"Favorites Bar", "Other favorites"}) {
		t.Fatalf("unexpected exported top-level folders %v:\n%s", topFolders, exported)
	}
	roundTrip := defaultState()
	importHTML(&roundTrip, exported)
	check(roundTrip)
}

func TestExportFlattensExistingFavoritesBarFolder(t *testing.T) {
	barID := int64(1)
	state := defaultState()
	state.Nodes = map[int64]Node{
		1: {ID: 1, Kind: "folder", Name: "favorites BAR"},
		2: {ID: 2, ParentID: &barID, Kind: "bookmark", Name: "Existing", URL: "https://example.com"},
		3: {ID: 3, Kind: "bookmark", Name: "At root", URL: "https://example.org", SortOrder: 1},
	}
	output := exportBookmarkHTML(state)
	if strings.Count(strings.ToLower(output), "<h3>favorites bar</h3>") != 1 {
		t.Fatalf("export duplicated the Favorites Bar wrapper:\n%s", output)
	}
	document, err := nethtml.Parse(strings.NewReader(output))
	if err != nil {
		t.Fatal(err)
	}
	restored := defaultState()
	if _, _, _, err := importBookmarkTree(&restored, findTag(document, "dl")); err != nil {
		t.Fatal(err)
	}
	if len(restored.Nodes) != 2 {
		t.Fatalf("unexpected restored nodes: %+v", restored.Nodes)
	}
	for _, node := range restored.Nodes {
		if node.Kind != "bookmark" || node.ParentID != nil {
			t.Fatalf("existing Favorites Bar was not flattened: %+v", node)
		}
	}
}

func TestImportMergesAndAppliesImportedOrdering(t *testing.T) {
	workID := int64(1)
	state := defaultState()
	state.Nodes = map[int64]Node{
		1: {ID: 1, Kind: "folder", Name: "Work", Icon: "/icons/work.svg", SortOrder: 0},
		2: {ID: 2, ParentID: &workID, Kind: "bookmark", Name: "First", URL: "https://example.com/first", SortOrder: 0},
		3: {ID: 3, ParentID: &workID, Kind: "bookmark", Name: "Second", URL: "https://example.com/second", SortOrder: 1},
		4: {ID: 4, ParentID: &workID, Kind: "bookmark", Name: "Untouched child", URL: "https://example.com/untouched-child", SortOrder: 2},
		5: {ID: 5, Kind: "bookmark", Name: "Untouched root", URL: "https://example.com/untouched-root", SortOrder: 1},
	}
	state.NextID = 6
	input := `<DL><p><DT><H3>Favorites Bar</H3><DL><p><DT><H3>Work</H3><DL><p><DT><A HREF="https://example.com/second">Second</A><DT><A HREF="https://example.com/new">New</A><DT><A HREF="https://example.com/first">First</A></DL><DT><A HREF="https://example.com/root">Root item</A></DL></DL>`
	document, err := nethtml.Parse(strings.NewReader(input))
	if err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := importBookmarkTree(&state, findTag(document, "dl")); err != nil {
		t.Fatal(err)
	}

	var rootNames, childNames []string
	for _, node := range sortedNodes(state) {
		if node.ParentID == nil {
			rootNames = append(rootNames, node.Name)
		} else if *node.ParentID == workID {
			childNames = append(childNames, node.Name)
		}
	}
	if !reflect.DeepEqual(rootNames, []string{"Work", "Root item", "Untouched root"}) {
		t.Fatalf("unexpected merged root ordering: %v", rootNames)
	}
	if !reflect.DeepEqual(childNames, []string{"Second", "New", "First", "Untouched child"}) {
		t.Fatalf("unexpected merged folder ordering: %v", childNames)
	}
	if state.Nodes[workID].Icon != "/icons/work.svg" {
		t.Fatalf("merge lost folder icon: %+v", state.Nodes[workID])
	}
}

func TestReplaceImportPreservesMatchingFolderIcons(t *testing.T) {
	oldStore, oldDataDir, oldFaviconDir := appStore, dataDir, faviconDir
	dataDir = t.TempDir()
	faviconDir = filepath.Join(dataDir, "favicons")
	store, err := openStore(dataDir)
	if err != nil {
		dataDir, faviconDir = oldDataDir, oldFaviconDir
		t.Fatal(err)
	}
	appStore = store
	t.Cleanup(func() {
		_ = store.db.Close()
		appStore, dataDir, faviconDir = oldStore, oldDataDir, oldFaviconDir
	})
	if err := os.MkdirAll(faviconDir, 0755); err != nil {
		t.Fatal(err)
	}
	favicon := filepath.Join(faviconDir, "shared.ico")
	if err := os.WriteFile(favicon, []byte("icon"), 0644); err != nil {
		t.Fatal(err)
	}
	firstID, secondID, otherID := int64(1), int64(2), int64(5)
	if err := store.Update(func(state *AppState) error {
		state.Nodes = map[int64]Node{
			1: {ID: 1, Kind: "folder", Name: "Same", Icon: "/favicons/shared.ico", SortOrder: 0},
			2: {ID: 2, Kind: "folder", Name: "Same", Icon: "https://example.com/second.svg", SortOrder: 1},
			3: {ID: 3, ParentID: &firstID, Kind: "folder", Name: "Nested", Icon: "/icons/nested-first.svg"},
			4: {ID: 4, ParentID: &secondID, Kind: "folder", Name: "Nested", Icon: "/icons/nested-second.svg"},
			5: {ID: 5, Kind: "folder", Name: "Other", Icon: "/icons/other.svg", SortOrder: 2},
			6: {ID: 6, ParentID: &otherID, Kind: "folder", Name: "Nested", Icon: "/icons/other-nested.svg"},
			7: {ID: 7, Kind: "bookmark", Name: "Was bookmark", URL: "https://example.com", Favicon: "/favicons/shared.ico", SortOrder: 3},
		}
		state.NextID = 8
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	file, err := form.CreateFormFile("file", "bookmarks.html")
	if err != nil {
		t.Fatal(err)
	}
	_, err = io.WriteString(file, `<DL><DT><H3>Favorites Bar</H3><DL><DT><H3>Same</H3><DL><DT><H3>Nested</H3><DL></DL></DL><DT><H3>Same</H3><DL><DT><H3>Nested</H3><DL></DL></DL><DT><H3>New</H3><DL><DT><H3>Nested</H3><DL></DL></DL><DT><H3>Was bookmark</H3><DL></DL></DL></DL>`)
	if err != nil {
		t.Fatal(err)
	}
	if err := form.Close(); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/import/replace", &body)
	req.Header.Set("Content-Type", form.FormDataContentType())
	response := httptest.NewRecorder()
	importHandler(response, req)
	if response.Code != http.StatusOK {
		t.Fatalf("replacement returned %d: %s", response.Code, response.Body.String())
	}

	state := store.Snapshot()
	nodes := sortedNodes(state)
	if len(nodes) != 7 {
		t.Fatalf("unexpected replacement nodes: %+v", nodes)
	}
	wantRootIcons := []string{"/favicons/shared.ico", "https://example.com/second.svg", "/static/icons/folder.svg", "/static/icons/folder.svg"}
	for i, icon := range wantRootIcons {
		if nodes[i].ParentID != nil || nodes[i].Icon != icon {
			t.Fatalf("root folder %d: got %+v, want icon %q", i, nodes[i], icon)
		}
	}
	wantNestedIcons := []string{"/icons/nested-first.svg", "/icons/nested-second.svg", "/static/icons/folder.svg"}
	for i, icon := range wantNestedIcons {
		node := nodes[i+len(wantRootIcons)]
		if node.ParentID == nil || *node.ParentID != nodes[i].ID || node.Icon != icon {
			t.Fatalf("nested folder %d: got %+v, want icon %q under %d", i, node, icon, nodes[i].ID)
		}
	}
	if _, err := os.Stat(favicon); err != nil {
		t.Fatalf("replacement removed a favicon used as a folder icon: %v", err)
	}
}

func TestDeleteAllNodesPreservesSettingsAndRemovesFavicons(t *testing.T) {
	oldStore, oldDataDir, oldFaviconDir := appStore, dataDir, faviconDir
	dataDir = t.TempDir()
	faviconDir = filepath.Join(dataDir, "favicons")
	store, err := openStore(dataDir)
	if err != nil {
		dataDir = oldDataDir
		t.Fatal(err)
	}
	appStore = store
	t.Cleanup(func() {
		_ = store.db.Close()
		appStore, dataDir, faviconDir = oldStore, oldDataDir, oldFaviconDir
	})

	favicon := filepath.Join(dataDir, "favicons", "bookmark.ico")
	if err := os.MkdirAll(filepath.Dir(favicon), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(favicon, []byte("icon"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := store.Update(func(state *AppState) error {
		parentID := int64(1)
		state.Nodes = map[int64]Node{
			1: {ID: 1, Kind: "folder", Name: "Work"},
			2: {ID: 2, ParentID: &parentID, Kind: "bookmark", Name: "Example", URL: "https://example.com", Favicon: "/favicons/bookmark.ico"},
		}
		state.NextID = 3
		state.Settings["background_color"] = "#123456"
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	response := httptest.NewRecorder()
	nodesHandler(response, httptest.NewRequest(http.MethodDelete, "/api/nodes", nil))
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"count":2`) {
		t.Fatalf("delete all returned %d: %s", response.Code, response.Body.String())
	}
	state := store.Snapshot()
	if len(state.Nodes) != 0 || state.NextID != 3 || state.Settings["background_color"] != "#123456" {
		t.Fatalf("delete all changed unrelated state: %+v", state)
	}
	if _, err := os.Stat(favicon); !os.IsNotExist(err) {
		t.Fatalf("bookmark favicon was not removed: %v", err)
	}
}

func TestReplaceImportIsAtomicAndPreservesDuplicates(t *testing.T) {
	oldStore, oldDataDir, oldFaviconDir := appStore, dataDir, faviconDir
	dataDir = t.TempDir()
	faviconDir = filepath.Join(dataDir, "favicons")
	store, err := openStore(dataDir)
	if err != nil {
		dataDir = oldDataDir
		t.Fatal(err)
	}
	appStore = store
	t.Cleanup(func() {
		_ = store.db.Close()
		appStore, dataDir, faviconDir = oldStore, oldDataDir, oldFaviconDir
	})
	favicon := filepath.Join(dataDir, "favicons", "old.ico")
	if err := os.MkdirAll(filepath.Dir(favicon), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(favicon, []byte("icon"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := store.Update(func(state *AppState) error {
		state.Nodes[1] = Node{ID: 1, Kind: "bookmark", Name: "Old", URL: "https://example.com", Favicon: "/favicons/old.ico"}
		state.NextID = 2
		state.Settings["background_color"] = "#123456"
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	request := func(source string) *httptest.ResponseRecorder {
		t.Helper()
		var body bytes.Buffer
		form := multipart.NewWriter(&body)
		file, err := form.CreateFormFile("file", "bookmarks.html")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(file, source); err != nil {
			t.Fatal(err)
		}
		if err := form.Close(); err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(http.MethodPost, "/api/import/replace", &body)
		req.Header.Set("Content-Type", form.FormDataContentType())
		response := httptest.NewRecorder()
		importHandler(response, req)
		return response
	}

	for _, invalid := range []string{
		`<html>No bookmarks</html>`,
		`<DL><DT><H3>Favorites Bar</H3><DL><DT><H3>New</H3><DL></DL><DT><H3></H3><DL></DL></DL></DL>`,
	} {
		before := store.Snapshot()
		response := request(invalid)
		if response.Code != http.StatusBadRequest || !reflect.DeepEqual(before, store.Snapshot()) {
			t.Fatalf("invalid replacement changed state or returned %d: %s", response.Code, response.Body.String())
		}
		if _, err := os.Stat(favicon); err != nil {
			t.Fatalf("invalid replacement removed old favicon: %v", err)
		}
	}
	before := store.Snapshot()
	response := request(strings.Repeat("x", 25*1024*1024+1))
	if response.Code != http.StatusRequestEntityTooLarge || !reflect.DeepEqual(before, store.Snapshot()) {
		t.Fatalf("oversized replacement changed state or returned %d: %s", response.Code, response.Body.String())
	}

	response = request(`<DL><DT><H3>Favorites Bar</H3><DL><DT><H3>Same</H3><DL><DT><H3>Nested</H3><DL></DL><DT><A HREF="javascript:alert(1)">Bookmarklet</A></DL><DT><A HREF="file:///example">File</A><DT><H3>Same</H3><DL></DL></DL></DL>`)
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"count":3`) || !strings.Contains(response.Body.String(), `"skipped":2`) {
		t.Fatalf("replacement returned %d: %s", response.Code, response.Body.String())
	}
	state := store.Snapshot()
	nodes := sortedNodes(state)
	if len(nodes) != 3 || nodes[0].Name != "Same" || nodes[1].Name != "Same" ||
		nodes[0].ID == nodes[1].ID || nodes[2].Name != "Nested" ||
		nodes[2].ParentID == nil || *nodes[2].ParentID != nodes[0].ID ||
		state.Settings["background_color"] != "#123456" {
		t.Fatalf("replacement did not preserve hierarchy, duplicates, or settings: %+v", state)
	}
	if _, err := os.Stat(favicon); !os.IsNotExist(err) {
		t.Fatalf("old favicon was not removed: %v", err)
	}
	response = request(`<DL><DT><H3>Favorites Bar</H3><DL></DL></DL>`)
	if response.Code != http.StatusOK || len(store.Snapshot().Nodes) != 0 {
		t.Fatalf("empty replacement failed: %d %s", response.Code, response.Body.String())
	}
}

func TestReplaceImportKeepsDuplicateBookmarksInOrder(t *testing.T) {
	document, err := nethtml.Parse(strings.NewReader(`<DL><DT><H3>Favorites Bar</H3><DL><DT><A HREF="https://example.com/first">Same</A><DT><A HREF="https://example.com/second">Same</A></DL></DL>`))
	if err != nil {
		t.Fatal(err)
	}
	state := defaultState()
	count, _, _, _, err := importBookmarkTreeMode(&state, findTag(document, "dl"), true)
	if err != nil {
		t.Fatal(err)
	}
	nodes := sortedNodes(state)
	if count != 2 || len(nodes) != 2 || nodes[0].URL != "https://example.com/first" || nodes[1].URL != "https://example.com/second" {
		t.Fatalf("replacement lost duplicate bookmarks or order: %+v", nodes)
	}
}

func TestImportUnnamedBookmarks(t *testing.T) {
	const source = `<DL>
	<DT><A HREF="https://docs.example.co.uk:8443/a"></A>
	<DT><A HREF="https://www.example.co.uk/b">  </A>
	<DT><A HREF="http://192.168.1.2:8080/"> </A>
	<DT><A HREF="http://localhost:8090"></A>
	<DT><A HREF="https://example.org">Custom</A></DL>`
	document, err := nethtml.Parse(strings.NewReader(source))
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"example.co.uk", "example.co.uk", "192.168.1.2", "localhost", "Custom"}
	for _, replace := range []bool{false, true} {
		state := defaultState()
		_, skipped, _, _, err := importBookmarkTreeMode(&state, findTag(document, "dl"), replace)
		nodes := sortedNodes(state)
		if err != nil || skipped != 0 || len(nodes) != len(want) {
			t.Fatalf("replace=%t: nodes=%v skipped=%d err=%v", replace, nodes, skipped, err)
		}
		for i, name := range want {
			if nodes[i].Name != name {
				t.Fatalf("replace=%t: got %q, want %q", replace, nodes[i].Name, name)
			}
		}
	}
}

func TestImportModesCountUnsupportedBookmarks(t *testing.T) {
	const source = `<DL><DT><H3>Favorites Bar</H3><DL><DT><A HREF="https://example.com/first">First</A><DT><A HREF="javascript:alert(1)">Bookmarklet</A><DT><A HREF="JaVaScRiPt:123">Short bookmarklet</A><DT><H3>Nested</H3><DL><DT><A HREF="file:///example">File</A></DL><DT><A HREF="https://example.com/second">Second</A></DL></DL>`
	for _, replace := range []bool{false, true} {
		document, err := nethtml.Parse(strings.NewReader(source))
		if err != nil {
			t.Fatal(err)
		}
		state := defaultState()
		count, skipped, _, _, err := importBookmarkTreeMode(&state, findTag(document, "dl"), replace)
		if err != nil || count != 3 || skipped != 3 {
			t.Fatalf("replace=%t: count=%d skipped=%d err=%v", replace, count, skipped, err)
		}
		nodes := sortedNodes(state)
		if len(nodes) != 3 || nodes[0].Name != "First" || nodes[1].Name != "Nested" || nodes[2].Name != "Second" {
			t.Fatalf("replace=%t: valid nodes lost order: %+v", replace, nodes)
		}
	}
}

func TestFavoritesBarImportExportHandlers(t *testing.T) {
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
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	file, err := form.CreateFormFile("file", "favorites.html")
	if err != nil {
		t.Fatal(err)
	}
	_, err = io.WriteString(file, `<DL><p><DT><H3>FAVORITES BAR</H3><DL><p><DT><H3>Work</H3><DL><p></DL><p></DL><p><DT><H3>Other Favorites</H3><DL><p><DT><H3>Archive</H3><DL><p></DL><p></DL><p></DL><p>`)
	if err != nil {
		t.Fatal(err)
	}
	if err := form.Close(); err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodPost, "/api/import", &body)
	request.Header.Set("Content-Type", form.FormDataContentType())
	response := httptest.NewRecorder()
	importHandler(response, request)
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"count":3`) {
		t.Fatalf("import response: %d %s", response.Code, response.Body.String())
	}
	nodes := sortedNodes(store.Snapshot())
	if len(nodes) != 3 || nodes[0].Name != "Work" || nodes[0].ParentID != nil ||
		nodes[1].Name != "Other Favorites" || nodes[1].ParentID != nil ||
		nodes[2].Name != "Archive" || nodes[2].ParentID == nil || *nodes[2].ParentID != nodes[1].ID {
		t.Fatalf("unexpected imported hierarchy: %+v", nodes)
	}
	response = httptest.NewRecorder()
	exportHandler(response, httptest.NewRequest(http.MethodGet, "/api/export", nil))
	if response.Code != http.StatusOK || response.Header().Get("Content-Disposition") != `attachment; filename="simplemark-bookmarks.html"` {
		t.Fatalf("export response: %d %v", response.Code, response.Header())
	}
	exported := response.Body.String()
	if !strings.Contains(exported, "<H3>Favorites Bar</H3>") || !strings.Contains(exported, "<H3>Other Favorites</H3>") {
		t.Fatalf("export missing browser folders: %s", exported)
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
	type dbPage struct {
		Usage      *diskUsage `json:"diskUsage"`
		Entries    []dbEntry  `json:"entries"`
		NextCursor string     `json:"nextCursor"`
		HasMore    bool       `json:"hasMore"`
	}
	var page dbPage
	if response.Code != http.StatusOK {
		t.Fatalf("list returned %d: %s", response.Code, response.Body.String())
	}
	if err := json.Unmarshal(response.Body.Bytes(), &page); err != nil {
		t.Fatal(err)
	}
	if page.Usage == nil || page.Usage.Apparent <= 0 || page.Usage.Allocated <= 0 {
		t.Fatalf("missing database usage: %+v", page.Usage)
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
	page = dbPage{}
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

func TestWidgetConfigValidatesTypeSizeEndpointAndFieldLimit(t *testing.T) {
	valid := WidgetConfig{
		Type: "seerr", Name: "Requests", Page: 2, Width: 4, Height: 1,
		Options: map[string]string{"endpoint": "https://service.example/api"},
		Fields:  []WidgetField{{Label: "Pending", Path: "counts.pending"}},
	}
	if err := validateWidgetConfig(valid); err != nil {
		t.Fatalf("valid widget was rejected: %v", err)
	}
	lastPage := valid
	lastPage.Page = 4
	if err := validateWidgetConfig(lastPage); err != nil {
		t.Fatalf("widget on the fourth additional page was rejected: %v", err)
	}
	for width := 1; width <= 4; width++ {
		for height := 1; height <= 3; height++ {
			widget := valid
			widget.Width = width
			widget.Height = height
			if err := validateWidgetConfig(widget); err != nil {
				t.Errorf("valid %dx%d widget was rejected: %v", width, height, err)
			}
		}
	}
	tests := []struct {
		name   string
		change func(*WidgetConfig)
	}{
		{"unknown type", func(widget *WidgetConfig) { widget.Type = "unknown" }},
		{"invalid page", func(widget *WidgetConfig) { widget.Page = dockerWidgetPage + 1 }},
		{"invalid size", func(widget *WidgetConfig) { widget.Width = 5 }},
		{"invalid height", func(widget *WidgetConfig) { widget.Height = 4 }},
		{"invalid href", func(widget *WidgetConfig) { widget.Href = "javascript:alert(1)" }},
		{"invalid endpoint", func(widget *WidgetConfig) { widget.Options["endpoint"] = "file:///etc/passwd" }},
		{"more than four fields", func(widget *WidgetConfig) {
			widget.Fields = []WidgetField{
				{Label: "One", Path: "one"}, {Label: "Two", Path: "two"},
				{Label: "Three", Path: "three"}, {Label: "Four", Path: "four"},
				{Label: "Five", Path: "five"},
			}
		}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			widget := valid
			widget.Options = map[string]string{"endpoint": "https://service.example/api"}
			test.change(&widget)
			if err := validateWidgetConfig(widget); err == nil {
				t.Fatal("invalid widget was accepted")
			}
		})
	}
}

func TestSonarrAndRadarrWidgetsHandleLargeLibraryResponses(t *testing.T) {
	entry := `{"monitored":true,"hasFile":true,"overview":"` + strings.Repeat("x", 2048) + `"}`
	libraryResponse := "[" + strings.Repeat(entry+",", 1099) + entry + "]"
	if len(libraryResponse) <= maxWidgetResponseBytes {
		t.Fatal("test library response must exceed the standard widget response limit")
	}

	for _, testCase := range []struct {
		widgetType string
		path       string
		expected   []string
	}{
		{widgetType: "sonarr", path: "series", expected: []string{"1100", "1100", "0", "5"}},
		{widgetType: "radarr", path: "movie", expected: []string{"1100", "1100", "0", "5"}},
	} {
		t.Run(testCase.widgetType, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("X-Api-Key") != "arr-key" {
					http.Error(w, "missing API key", http.StatusUnauthorized)
					return
				}
				switch r.URL.Path {
				case "/api/v3/" + testCase.path:
					_, _ = io.WriteString(w, libraryResponse)
				case "/api/v3/queue/status":
					_, _ = io.WriteString(w, `{"totalCount":5}`)
				default:
					http.NotFound(w, r)
				}
			}))
			defer server.Close()

			definition := widgetDefinitionByType[testCase.widgetType]
			widget := WidgetConfig{
				Name: testCase.widgetType, Type: testCase.widgetType,
				Options: map[string]string{"endpoint": server.URL, "api_key": "arr-key"},
				Fields:  definition.DefaultFields,
			}
			data, err := fetchWidgetData(httptest.NewRequest(http.MethodGet, "/", nil), widget)
			if err != nil {
				t.Fatal(err)
			}
			for index, want := range testCase.expected {
				if got := data.Fields[index].Value; got != want {
					t.Errorf("field %d: got %q, want %q", index, got, want)
				}
			}
		})
	}
}

func TestFetchWidgetDataUsesCredentialsAndJSONPaths(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Api-Key") != "private-token" {
			http.Error(w, "missing token", http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprint(w, `{"counts":{"pending":12},"items":[{"name":"first"}]}`)
	}))
	defer server.Close()

	widget := WidgetConfig{
		Name: "Requests", Type: "seerr",
		Options: map[string]string{"endpoint": server.URL, "api_key": "private-token"},
		Fields: []WidgetField{
			{Label: "Pending", Path: "counts.pending"},
			{Label: "First item", Path: "items[0].name"},
		},
	}
	data, err := fetchWidgetData(httptest.NewRequest(http.MethodGet, "/", nil), widget)
	if err != nil {
		t.Fatal(err)
	}
	if len(data.Fields) != 2 || data.Fields[0].Value != "12" || data.Fields[1].Value != "first" {
		t.Fatalf("unexpected widget values: %+v", data.Fields)
	}
}

func TestSanitizedWidgetDoesNotReturnStoredCredentials(t *testing.T) {
	widget := WidgetConfig{Options: map[string]string{
		"endpoint": "https://service.example/api", "api_key": "token", "password": "secret",
	}}
	sanitized := sanitizedWidget(widget)
	if sanitized.Options["api_key"] != "" || sanitized.Options["password"] != "" || !sanitized.HasSecret {
		t.Fatalf("widget credentials were not redacted: %+v", sanitized)
	}
}

func TestSanitizedWidgetRedactsServiceSpecificSecretOptions(t *testing.T) {
	widget := WidgetConfig{
		Type: "gotify",
		Options: map[string]string{
			"endpoint": "https://notify.example", "key": "client-token",
		},
	}
	sanitized := sanitizedWidget(widget)
	if sanitized.Options["key"] != "" || !sanitized.HasSecret {
		t.Fatalf("Gotify client token was not redacted: %+v", sanitized)
	}
}

func TestPreserveWidgetSecretsRetainsNamedCredentialOnEdit(t *testing.T) {
	input := WidgetConfig{
		Type:    "gotify",
		Options: map[string]string{"endpoint": "https://notify.example"},
	}
	previous := WidgetConfig{
		Type:    "gotify",
		Options: map[string]string{"key": "saved-client-token"},
	}
	preserveWidgetSecrets(&input, previous)
	if input.Options["key"] != "saved-client-token" {
		t.Fatalf("saved Gotify token was not preserved: %+v", input.Options)
	}
}

func TestWidgetUpdateAndClonePreserveAndRedactNamedSecretOptions(t *testing.T) {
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

	original := WidgetConfig{
		ID: "gotify-test", Type: "gotify", Name: "Gotify", Width: 4, Height: 1,
		Fields: widgetDefinitionByType["gotify"].DefaultFields,
		Options: map[string]string{
			"endpoint": "https://notify.example", "key": "saved-client-token",
		},
	}
	if err := appStore.Update(func(state *AppState) error {
		return saveWidgetConfigs(state, []WidgetConfig{original})
	}); err != nil {
		t.Fatal(err)
	}

	update := original
	update.Options = map[string]string{"endpoint": "https://notify.example"}
	body, err := json.Marshal(update)
	if err != nil {
		t.Fatal(err)
	}
	response := httptest.NewRecorder()
	widgetHandler(response, httptest.NewRequest(http.MethodPut, "/api/widgets/gotify-test", bytes.NewReader(body)))
	if response.Code != http.StatusOK {
		t.Fatalf("widget update returned %d: %s", response.Code, response.Body.String())
	}
	var returned WidgetConfig
	if err := json.Unmarshal(response.Body.Bytes(), &returned); err != nil {
		t.Fatal(err)
	}
	if returned.Options["key"] != "" || !returned.HasSecret {
		t.Fatalf("widget update returned a secret: %+v", returned)
	}
	saved, err := widgetConfigs(appStore.Snapshot())
	if err != nil {
		t.Fatal(err)
	}
	if len(saved) != 1 || saved[0].Options["key"] != "saved-client-token" {
		t.Fatalf("widget update did not preserve the saved token: %#v", saved)
	}

	response = httptest.NewRecorder()
	widgetConfigsHandler(response, httptest.NewRequest(http.MethodPost, "/api/widgets?cloneFrom=gotify-test", bytes.NewReader(body)))
	if response.Code != http.StatusCreated || strings.Contains(response.Body.String(), "saved-client-token") {
		t.Fatalf("unexpected clone response status or leaked token: %d", response.Code)
	}
	saved, err = widgetConfigs(appStore.Snapshot())
	if err != nil || len(saved) != 2 || saved[1].ID == original.ID || saved[1].Options["key"] != "saved-client-token" {
		t.Fatal("clone did not preserve credentials under a new ID")
	}
}

func TestSeerrWidgetUsesNativeRequestCountEndpoint(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/request/count" || r.Header.Get("X-Api-Key") != "seerr-key" {
			http.Error(w, "unexpected request", http.StatusBadRequest)
			return
		}
		_, _ = fmt.Fprint(w, `{"pending":2,"approved":8,"available":6}`)
	}))
	defer server.Close()

	widget := WidgetConfig{
		Name: "Requests", Type: "seerr",
		Options: map[string]string{"endpoint": server.URL, "api_key": "seerr-key"},
		Fields:  widgetDefinitionByType["seerr"].DefaultFields,
	}
	data, err := fetchWidgetData(httptest.NewRequest(http.MethodGet, "/", nil), widget)
	if err != nil {
		t.Fatal(err)
	}
	if len(data.Fields) != 3 || data.Fields[0].Value != "2" ||
		data.Fields[1].Value != "8" || data.Fields[2].Value != "6" {
		t.Fatalf("unexpected Seerr values: %+v", data.Fields)
	}
}

func TestSeerrWidgetReportsRejectedAPIKey(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "forbidden", http.StatusForbidden)
	}))
	defer server.Close()

	widget := WidgetConfig{
		Name: "Seerr", Type: "seerr",
		Options: map[string]string{"endpoint": server.URL, "api_key": "seerr-key"},
	}
	_, err := fetchWidgetData(httptest.NewRequest(http.MethodGet, "/", nil), widget)
	if err == nil || !strings.Contains(err.Error(), "rejected the API key (HTTP 403)") {
		t.Fatalf("unexpected Seerr authorization error: %v", err)
	}
}

func TestArrWidgetsUseNativeLibraryAndQueueEndpoints(t *testing.T) {
	for _, testCase := range []struct {
		widgetType string
		version    string
		resource   string
		expected   []string
	}{
		{widgetType: "sonarr", version: "v3", resource: "series", expected: []string{"4", "3", "3", "3"}},
		{widgetType: "radarr", version: "v3", resource: "movie", expected: []string{"4", "1", "1", "3"}},
		{widgetType: "lidarr", version: "v1", resource: "artist", expected: []string{"4", "3", "3"}},
		{widgetType: "readarr", version: "v1", resource: "book", expected: []string{"4", "1", "3"}},
	} {
		t.Run(testCase.widgetType, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("X-Api-Key") != "arr-key" {
					http.Error(w, "missing API key", http.StatusUnauthorized)
					return
				}
				switch r.URL.Path {
				case "/arr/api/" + testCase.version + "/" + testCase.resource:
					_, _ = fmt.Fprint(w, `[{"monitored":true,"hasFile":true,"statistics":{"bookFileCount":2,"episodeCount":5,"episodeFileCount":2}},{"monitored":false},{"monitored":true,"isAvailable":true},{"monitored":true,"isAvailable":false}]`)
				case "/arr/api/" + testCase.version + "/queue/status":
					_, _ = fmt.Fprint(w, `{"totalCount":3}`)
				case "/arr/api/" + testCase.version + "/queue":
					if r.URL.Query().Get("page") != "1" || r.URL.Query().Get("pageSize") != "100" {
						http.Error(w, "missing queue pagination", http.StatusBadRequest)
						return
					}
					_, _ = fmt.Fprint(w, `{"records":[{},{}],"totalRecords":3}`)
				default:
					http.NotFound(w, r)
				}
			}))
			defer server.Close()

			definition := widgetDefinitionByType[testCase.widgetType]
			widget := WidgetConfig{
				Name: testCase.widgetType, Type: testCase.widgetType,
				Options: map[string]string{"endpoint": server.URL + "/arr", "api_key": "arr-key"},
				Fields:  definition.DefaultFields,
			}
			data, err := fetchWidgetData(httptest.NewRequest(http.MethodGet, "/", nil), widget)
			if err != nil {
				t.Fatal(err)
			}
			if len(data.Fields) != len(testCase.expected) {
				t.Fatalf("unexpected %s values: %+v", testCase.widgetType, data.Fields)
			}
			for index, want := range testCase.expected {
				if got := data.Fields[index].Value; got != want {
					t.Errorf("field %d: got %q, want %q", index, got, want)
				}
			}
		})
	}
}

func TestProwlarrAndBazarrUseNativeAPIs(t *testing.T) {
	tests := []struct {
		widgetType string
		handler    http.HandlerFunc
	}{
		{
			widgetType: "prowlarr",
			handler: func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/api/v1/indexer" || r.Header.Get("X-Api-Key") != "media-key" {
					http.Error(w, "unexpected Prowlarr request", http.StatusBadRequest)
					return
				}
				_, _ = fmt.Fprint(w, `[{"enable":true},{"enable":false},{"enable":true}]`)
			},
		},
		{
			widgetType: "bazarr",
			handler: func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Query().Get("apikey") != "media-key" {
					http.Error(w, "missing Bazarr API key", http.StatusUnauthorized)
					return
				}
				switch r.URL.Path {
				case "/api/movies/wanted":
					_, _ = fmt.Fprint(w, `{"total":7}`)
				case "/api/episodes/wanted":
					_, _ = fmt.Fprint(w, `{"total":12}`)
				default:
					http.NotFound(w, r)
				}
			},
		},
	}
	for _, testCase := range tests {
		t.Run(testCase.widgetType, func(t *testing.T) {
			server := httptest.NewServer(testCase.handler)
			defer server.Close()
			definition := widgetDefinitionByType[testCase.widgetType]
			widget := WidgetConfig{
				Name: testCase.widgetType, Type: testCase.widgetType,
				Options: map[string]string{"endpoint": server.URL, "api_key": "media-key"},
				Fields:  definition.DefaultFields,
			}
			data, err := fetchWidgetData(httptest.NewRequest(http.MethodGet, "/", nil), widget)
			if err != nil {
				t.Fatal(err)
			}
			if len(data.Fields) != len(definition.DefaultFields) {
				t.Fatalf("unexpected fields: %+v", data.Fields)
			}
			want := []string{"3", "2"}
			if testCase.widgetType == "bazarr" {
				want = []string{"7", "12"}
			}
			for index, expected := range want {
				if got := data.Fields[index].Value; got != expected {
					t.Errorf("field %d: got %q, want %q", index, got, expected)
				}
			}
		})
	}
}

func TestBazarrWantedCountSupportsLargeResponses(t *testing.T) {
	responseBody := fmt.Sprintf(`{"data":[{"title":%q}],"total":17}`, strings.Repeat("x", maxWidgetResponseBytes))
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("apikey") != "bazarr-key" {
			http.Error(w, "missing API key", http.StatusUnauthorized)
			return
		}
		_, _ = fmt.Fprint(w, responseBody)
	}))
	defer server.Close()

	widget := WidgetConfig{
		Name: "Bazarr", Type: "bazarr",
		Options: map[string]string{"endpoint": server.URL, "api_key": "bazarr-key"},
		Fields:  widgetDefinitionByType["bazarr"].DefaultFields,
	}
	data, err := fetchWidgetData(httptest.NewRequest(http.MethodGet, "/", nil), widget)
	if err != nil {
		t.Fatal(err)
	}
	if len(data.Fields) != 2 || data.Fields[0].Value != "17" || data.Fields[1].Value != "17" {
		t.Fatalf("unexpected Bazarr wanted counts: %+v", data.Fields)
	}
}

func TestJellyfinAndEmbyUseNativeSessionsAndLibraryCounts(t *testing.T) {
	for _, widgetType := range []string{"jellyfin", "emby"} {
		t.Run(widgetType, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("X-Emby-Token") != "media-key" {
					http.Error(w, "missing media token", http.StatusUnauthorized)
					return
				}
				switch r.URL.Path {
				case "/emby/Sessions":
					_, _ = fmt.Fprint(w, `[{"UserName":"Alex","NowPlayingItem":{"Name":"Example Movie"}},{"UserName":"Sam"}]`)
				case "/emby/Items/Counts":
					_, _ = fmt.Fprint(w, `{"MovieCount":2,"SeriesCount":3,"EpisodeCount":7,"SongCount":9}`)
				default:
					http.NotFound(w, r)
				}
			}))
			defer server.Close()
			definition := widgetDefinitionByType[widgetType]
			widget := WidgetConfig{
				Name: widgetType, Type: widgetType,
				Options: map[string]string{
					"endpoint": server.URL, "api_key": "media-key",
					"enable_user": "true", "enable_blocks": "true", "enable_media_control": "false",
				},
				Fields: definition.DefaultFields,
			}
			data, err := fetchWidgetData(httptest.NewRequest(http.MethodGet, "/", nil), widget)
			if err != nil {
				t.Fatal(err)
			}
			if len(data.Items) != 1 || data.Items[0].Value != "Example Movie (Alex)" {
				t.Fatalf("unexpected active sessions: %+v", data.Items)
			}
			expected := []string{"2", "3", "7", "9"}
			for index, want := range expected {
				if got := data.Fields[index].Value; got != want {
					t.Errorf("field %d: got %q, want %q", index, got, want)
				}
			}
		})
	}
}

func TestImmichUsesSelectedNativeAPIVersion(t *testing.T) {
	for _, testCase := range []struct {
		apiVersion string
		version    string
		statsPath  string
	}{
		{apiVersion: "1", version: `{"major":1,"minor":84}`, statsPath: "/api/server-info/stats"},
		{apiVersion: "1", version: `{"major":1,"minor":85}`, statsPath: "/api/server-info/statistics"},
		{apiVersion: "2", version: `{"major":2,"minor":0}`, statsPath: "/api/server/statistics"},
	} {
		t.Run(testCase.apiVersion+testCase.statsPath, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("X-API-Key") != "immich-key" {
					http.Error(w, "missing Immich API key", http.StatusUnauthorized)
					return
				}
				switch r.URL.Path {
				case "/api/server-info/version", "/api/server/version":
					_, _ = fmt.Fprint(w, testCase.version)
				case testCase.statsPath:
					_, _ = fmt.Fprint(w, `{"photos":4,"videos":2,"usage":"10 GiB","usageByUser":[{},{}]}`)
				default:
					http.NotFound(w, r)
				}
			}))
			defer server.Close()
			widget := WidgetConfig{
				Name: "Immich", Type: "immich",
				Options: map[string]string{
					"endpoint": server.URL, "api_key": "immich-key", "api_version": testCase.apiVersion,
				},
				Fields: widgetDefinitionByType["immich"].DefaultFields,
			}
			data, err := fetchWidgetData(httptest.NewRequest(http.MethodGet, "/", nil), widget)
			if err != nil {
				t.Fatal(err)
			}
			expected := []string{"2", "4", "2", "10 GiB"}
			for index, want := range expected {
				if got := data.Fields[index].Value; got != want {
					t.Errorf("field %d: got %q, want %q", index, got, want)
				}
			}
		})
	}
}

func TestPlexWidgetReadsStreamsAndLibrarySections(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Plex-Token") != "plex-key" {
			http.Error(w, "missing Plex token", http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/xml")
		switch r.URL.Path {
		case "/plex/status/sessions":
			_, _ = fmt.Fprint(w, `<MediaContainer size="1"><Video title="Example"/></MediaContainer>`)
		case "/plex/library/sections":
			_, _ = fmt.Fprint(w, `<MediaContainer size="3"><Directory key="1" type="movie"/><Directory key="2" type="show"/><Directory key="3" type="artist"/></MediaContainer>`)
		case "/plex/library/sections/1/all":
			_, _ = fmt.Fprint(w, `<MediaContainer size="10" totalSize="10"/>`)
		case "/plex/library/sections/2/all":
			_, _ = fmt.Fprint(w, `<MediaContainer size="5"/>`)
		case "/plex/library/sections/3/albums":
			_, _ = fmt.Fprint(w, `<MediaContainer size="8"/>`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	widget := WidgetConfig{
		Name: "Plex", Type: "plex",
		Options: map[string]string{"endpoint": server.URL + "/plex", "api_key": "plex-key"},
		Fields:  widgetDefinitionByType["plex"].DefaultFields,
	}
	data, err := fetchWidgetData(httptest.NewRequest(http.MethodGet, "/", nil), widget)
	if err != nil {
		t.Fatal(err)
	}
	expected := []string{"1", "8", "10", "5"}
	for index, want := range expected {
		if got := data.Fields[index].Value; got != want {
			t.Errorf("field %d: got %q, want %q", index, got, want)
		}
	}
}

func TestHomeAssistantWidgetUsesNativeStatesAPI(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/ha/api/states" || r.Header.Get("Authorization") != "Bearer long-lived-token" {
			http.Error(w, "unexpected Home Assistant request", http.StatusUnauthorized)
			return
		}
		_, _ = fmt.Fprint(w, `[
			{"entity_id":"light.kitchen","state":"on"},
			{"entity_id":"switch.fan","state":"off"},
			{"entity_id":"switch.pump","state":"on"},
			{"entity_id":"sensor.temperature","state":"unavailable"}
		]`)
	}))
	defer server.Close()
	widget := WidgetConfig{
		Name: "Home", Type: "homeassistant",
		Options: map[string]string{"endpoint": server.URL + "/ha", "api_key": "long-lived-token"},
		Fields:  widgetDefinitionByType["homeassistant"].DefaultFields,
	}
	data, err := fetchWidgetData(httptest.NewRequest(http.MethodGet, "/", nil), widget)
	if err != nil {
		t.Fatal(err)
	}
	expected := []string{"4", "1", "1"}
	for index, want := range expected {
		if got := data.Fields[index].Value; got != want {
			t.Errorf("field %d: got %q, want %q", index, got, want)
		}
	}
}

func TestNativeSummaryWidgetsUseServiceEndpointsAndAuthentication(t *testing.T) {
	tests := []struct {
		name     string
		version  string
		path     string
		auth     string
		response string
		want     []string
	}{
		{
			name: "mealie", version: "2", path: "/api/households/statistics",
			auth:     "Authorization: Bearer app-token",
			response: `{"totalRecipes":10,"totalUsers":3,"totalCategories":4,"totalTags":6}`,
			want:     []string{"10", "3", "4", "6"},
		},
		{
			name: "mealie", version: "1", path: "/api/groups/statistics",
			auth:     "Authorization: Bearer app-token",
			response: `{"totalRecipes":10,"totalUsers":3,"totalCategories":4,"totalTags":6}`,
			want:     []string{"10", "3", "4", "6"},
		},
		{
			name: "paperlessngx", path: "/api/statistics/",
			auth:     "Authorization: Token app-token",
			response: `{"documents_inbox":2,"documents_total":20}`,
			want:     []string{"2", "20"},
		},
		{
			name: "miniflux", path: "/v1/feeds/counters",
			auth:     "X-Auth-Token: app-token",
			response: `{"reads":{"1":4,"2":3},"unreads":{"1":5,"2":2}}`,
			want:     []string{"7", "7"},
		},
	}
	for _, testCase := range tests {
		t.Run(testCase.name+testCase.version, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != testCase.path {
					http.NotFound(w, r)
					return
				}
				expectedHeader, expectedValue, _ := strings.Cut(testCase.auth, ":")
				if r.Header.Get(expectedHeader) != strings.TrimSpace(expectedValue) {
					http.Error(w, "unexpected service credential", http.StatusUnauthorized)
					return
				}
				_, _ = fmt.Fprint(w, testCase.response)
			}))
			defer server.Close()
			options := map[string]string{"endpoint": server.URL, "api_key": "app-token"}
			if testCase.version != "" {
				options["api_version"] = testCase.version
			}
			widget := WidgetConfig{
				Name: testCase.name, Type: testCase.name,
				Options: options, Fields: widgetDefinitionByType[testCase.name].DefaultFields,
			}
			data, err := fetchWidgetData(httptest.NewRequest(http.MethodGet, "/", nil), widget)
			if err != nil {
				t.Fatal(err)
			}
			if len(data.Fields) != len(testCase.want) {
				t.Fatalf("unexpected fields: %+v", data.Fields)
			}
			for index, want := range testCase.want {
				if got := data.Fields[index].Value; got != want {
					t.Errorf("field %d: got %q, want %q", index, got, want)
				}
			}
		})
	}
}

func TestGiteaWidgetUsesNativeCountEndpoints(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "token gitea-token" {
			http.Error(w, "missing Gitea token", http.StatusUnauthorized)
			return
		}
		counts := map[string]string{
			"/api/v1/notifications":       "4",
			"/api/v1/repos/issues/search": "5",
			"/api/v1/repos/search":        "6",
		}
		count, ok := counts[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		if r.URL.Path == "/api/v1/repos/issues/search" && r.URL.Query().Get("type") == "pulls" {
			count = "2"
		}
		w.Header().Set("X-Total-Count", count)
		_, _ = fmt.Fprint(w, `[]`)
	}))
	defer server.Close()
	widget := WidgetConfig{
		Name: "Gitea", Type: "gitea",
		Options: map[string]string{"endpoint": server.URL, "api_key": "gitea-token"},
		Fields:  widgetDefinitionByType["gitea"].DefaultFields,
	}
	data, err := fetchWidgetData(httptest.NewRequest(http.MethodGet, "/", nil), widget)
	if err != nil {
		t.Fatal(err)
	}
	expected := []string{"4", "5", "2", "6"}
	for index, want := range expected {
		if got := data.Fields[index].Value; got != want {
			t.Errorf("field %d: got %q, want %q", index, got, want)
		}
	}
}

func TestGitLabWidgetUsesUserAssociationsAPI(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/gitlab/api/v4/users/42/associations_count" ||
			r.Header.Get("PRIVATE-TOKEN") != "gitlab-token" {
			http.Error(w, "unexpected GitLab request", http.StatusUnauthorized)
			return
		}
		_, _ = fmt.Fprint(w, `{"groups_count":1,"issues_count":2,"merge_requests_count":3,"projects_count":4}`)
	}))
	defer server.Close()
	widget := WidgetConfig{
		Name: "GitLab", Type: "gitlab", Width: 4, Height: 1,
		Options: map[string]string{
			"endpoint": server.URL + "/gitlab", "api_key": "gitlab-token", "user_id": "42",
		},
		Fields: widgetDefinitionByType["gitlab"].DefaultFields,
	}
	if err := validateWidgetConfig(widget); err != nil {
		t.Fatalf("valid GitLab config rejected: %v", err)
	}
	data, err := fetchWidgetData(httptest.NewRequest(http.MethodGet, "/", nil), widget)
	if err != nil {
		t.Fatal(err)
	}
	expected := []string{"1", "2", "3", "4"}
	for index, want := range expected {
		if got := data.Fields[index].Value; got != want {
			t.Errorf("field %d: got %q, want %q", index, got, want)
		}
	}
	widget.Options["user_id"] = ""
	if err := validateWidgetConfig(widget); err == nil {
		t.Fatal("GitLab configuration without a user ID was accepted")
	}
}

func TestNextcloudWidgetUsesOCSBasicAuthAndMetrics(t *testing.T) {
	optionNames := make(map[string]bool)
	for _, option := range widgetDefinitionByType["nextcloud"].Options {
		optionNames[option.Name] = true
	}
	if !optionNames["username"] || !optionNames["password"] || optionNames["api_key"] {
		t.Fatal("Nextcloud should use username and password options")
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		username, password, ok := r.BasicAuth()
		if !ok || username != "cloud-user" || password != "cloud-password" ||
			r.URL.Path != "/cloud/ocs/v2.php/apps/serverinfo/api/v1/info" ||
			r.URL.Query().Get("format") != "json" || r.Header.Get("OCS-APIRequest") != "true" {
			http.Error(w, "unexpected Nextcloud request", http.StatusUnauthorized)
			return
		}
		_, _ = fmt.Fprint(w, `{"ocs":{"data":{"activeUsers":{"last24hours":5},"nextcloud":{"system":{"freespace":"1000"},"storage":{"num_files":"200"},"shares":{"num_shares":"8"}}}}}`)
	}))
	defer server.Close()
	widget := WidgetConfig{
		Name: "Nextcloud", Type: "nextcloud", Width: 4, Height: 1,
		Options: map[string]string{
			"endpoint": server.URL + "/cloud", "username": "cloud-user", "password": "cloud-password",
		},
		Fields: widgetDefinitionByType["nextcloud"].DefaultFields,
	}
	if err := validateWidgetConfig(widget); err != nil {
		t.Fatalf("valid Nextcloud config rejected: %v", err)
	}
	data, err := fetchWidgetData(httptest.NewRequest(http.MethodGet, "/", nil), widget)
	if err != nil {
		t.Fatal(err)
	}
	expected := []string{"1000", "5", "200", "8"}
	for index, want := range expected {
		if got := data.Fields[index].Value; got != want {
			t.Errorf("field %d: got %q, want %q", index, got, want)
		}
	}
}

func TestPortainerWidgetUsesSelectedEnvironmentAndContainerAPI(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/portainer/api/endpoints/7/docker/containers/json" ||
			r.URL.Query().Get("all") != "1" || r.Header.Get("X-Api-Key") != "portainer-key" {
			http.Error(w, "unexpected Portainer request", http.StatusUnauthorized)
			return
		}
		_, _ = fmt.Fprint(w, `[{"State":"running"},{"State":"exited"},{"State":"paused"}]`)
	}))
	defer server.Close()
	widget := WidgetConfig{
		Name: "Portainer", Type: "portainer",
		Options: map[string]string{
			"endpoint": server.URL + "/portainer", "api_key": "portainer-key", "environment_id": "7",
		},
		Fields: widgetDefinitionByType["portainer"].DefaultFields,
	}
	data, err := fetchWidgetData(httptest.NewRequest(http.MethodGet, "/", nil), widget)
	if err != nil {
		t.Fatal(err)
	}
	expected := []string{"1", "1", "3"}
	for index, want := range expected {
		if got := data.Fields[index].Value; got != want {
			t.Errorf("field %d: got %q, want %q", index, got, want)
		}
	}
}

func TestSabnzbdWidgetUsesNativeQueueEndpoint(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/sab/api/" || r.URL.Query().Get("apikey") != "sab-key" ||
			r.URL.Query().Get("output") != "json" || r.URL.Query().Get("mode") != "queue" ||
			r.Header.Get("Authorization") != "" {
			http.Error(w, "unexpected SABnzbd request", http.StatusUnauthorized)
			return
		}
		_, _ = fmt.Fprint(w, `{"queue":{"speed":"1.2 MB/s","noofslots":4,"timeleft":"0:32:10"}}`)
	}))
	defer server.Close()
	widget := WidgetConfig{
		Name: "SABnzbd", Type: "sabnzbd",
		Options: map[string]string{"endpoint": server.URL + "/sab", "api_key": "sab-key"},
		Fields:  widgetDefinitionByType["sabnzbd"].DefaultFields,
	}
	data, err := fetchWidgetData(httptest.NewRequest(http.MethodGet, "/", nil), widget)
	if err != nil {
		t.Fatal(err)
	}
	expected := []string{"1.2 MB/s", "4", "0:32:10"}
	for index, want := range expected {
		if got := data.Fields[index].Value; got != want {
			t.Errorf("field %d: got %q, want %q", index, got, want)
		}
	}
}

func TestQBittorrentWidgetLogsInAndReadsTorrentStats(t *testing.T) {
	optionNames := make(map[string]bool)
	for _, option := range widgetDefinitionByType["qbittorrent"].Options {
		optionNames[option.Name] = true
	}
	if !optionNames["username"] || !optionNames["password"] || optionNames["api_key"] {
		t.Fatal("qBittorrent should use its username and password options")
	}
	if !optionNames["key"] || !optionNames["enable_leech_progress"] || !optionNames["enable_leech_size"] {
		t.Fatal("qBittorrent is missing documented API key or leech display options")
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/qb/api/v2/auth/login":
			body, _ := io.ReadAll(r.Body)
			form, _ := url.ParseQuery(string(body))
			if r.Method != http.MethodPost || form.Get("username") != "torrent-user" ||
				form.Get("password") != "torrent-password" {
				http.Error(w, "invalid login", http.StatusUnauthorized)
				return
			}
			http.SetCookie(w, &http.Cookie{Name: "SID", Value: "session-cookie", Path: "/"})
			_, _ = fmt.Fprint(w, "Ok.")
		case "/qb/api/v2/torrents/info":
			cookie, err := r.Cookie("SID")
			if err != nil || cookie.Value != "session-cookie" {
				http.Error(w, "missing session cookie", http.StatusUnauthorized)
				return
			}
			_, _ = fmt.Fprint(w, `[
				{"state":"downloading","progress":0.5,"dlspeed":1024,"upspeed":0},
				{"state":"uploading","progress":1,"dlspeed":0,"upspeed":2048},
				{"state":"stalledUP","progress":1,"dlspeed":0,"upspeed":1024}
			]`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	widget := WidgetConfig{
		Name: "qBittorrent", Type: "qbittorrent", Width: 4, Height: 1,
		Options: map[string]string{
			"endpoint": server.URL + "/qb", "username": "torrent-user", "password": "torrent-password",
		},
		Fields: widgetDefinitionByType["qbittorrent"].DefaultFields,
	}
	if err := validateWidgetConfig(widget); err != nil {
		t.Fatalf("valid qBittorrent config rejected: %v", err)
	}
	data, err := fetchWidgetData(httptest.NewRequest(http.MethodGet, "/", nil), widget)
	if err != nil {
		t.Fatal(err)
	}
	expected := []string{"1", "1.0 KiB/s", "2", "3.0 KiB/s"}
	for index, want := range expected {
		if got := data.Fields[index].Value; got != want {
			t.Errorf("field %d: got %q, want %q", index, got, want)
		}
	}
}

func TestQBittorrentWidgetRetrievesFreshUploadRates(t *testing.T) {
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v2/torrents/info" {
			http.NotFound(w, r)
			return
		}
		requests++
		fmt.Fprintf(w, `[{"state":"uploading","progress":1,"dlspeed":0,"upspeed":%d}]`, requests*1024)
	}))
	defer server.Close()
	widget := WidgetConfig{
		Name: "qBittorrent", Type: "qbittorrent", Options: map[string]string{"endpoint": server.URL},
		Fields: []WidgetField{{Label: "Upload rate", Path: "upload"}},
	}
	for _, want := range []string{"1.0 KiB/s", "2.0 KiB/s"} {
		data, err := fetchQBittorrentWidgetData(context.Background(), widget)
		if err != nil || len(data.Fields) != 1 || data.Fields[0].Value != want {
			t.Fatalf("fresh upload rate: got %+v, %v; want %s", data, err, want)
		}
	}
}

func TestQBittorrentWidgetUsesAPIKeyAndShowsLeechProgress(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.URL.Path != "/api/v2/torrents/info" {
			t.Errorf("unexpected qBittorrent path %q", request.URL.Path)
		}
		if got := request.Header.Get("Authorization"); got != "Bearer qbit-token" {
			t.Errorf("qBittorrent authorization = %q", got)
		}
		_, _ = fmt.Fprint(writer, `[{"name":"Linux ISO","state":"downloading","progress":0.25,"dlspeed":0,"upspeed":0,"size":4000,"eta":60}]`)
	}))
	defer server.Close()

	widget := WidgetConfig{
		Name: "qBittorrent", Type: "qbittorrent", Width: 4, Height: 1,
		Options: map[string]string{
			"endpoint": server.URL, "key": "qbit-token",
			"enable_leech_progress": "true", "enable_leech_size": "true",
		},
		Fields: widgetDefinitionByType["qbittorrent"].DefaultFields,
	}
	if err := validateWidgetConfig(widget); err != nil {
		t.Fatalf("valid qBittorrent API key config rejected: %v", err)
	}
	data, err := fetchQBittorrentWidgetData(context.Background(), widget)
	if err != nil {
		t.Fatal(err)
	}
	if data.Layout != "leech-progress" || len(data.Items) != 1 ||
		data.Items[0].Label != "Linux ISO" || data.Items[0].Progress != 25 ||
		data.Items[0].Additional == "" {
		t.Fatalf("unexpected qBittorrent leech progress: %#v", data)
	}
}

func TestQBittorrentWidgetAllowsUnauthenticatedAPIAndOptionalCredentials(t *testing.T) {
	var usernameOption, passwordOption WidgetOption
	for _, option := range widgetDefinitionByType["qbittorrent"].Options {
		switch option.Name {
		case "username":
			usernameOption = option
		case "password":
			passwordOption = option
		}
	}
	if usernameOption.Required || passwordOption.Required ||
		!strings.Contains(usernameOption.Label, "optional") || !strings.Contains(passwordOption.Label, "optional") {
		t.Fatal("qBittorrent username and password should be clearly optional")
	}

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v2/torrents/info" {
			t.Errorf("unauthenticated qBittorrent request used unexpected path %q", r.URL.Path)
		}
		if r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" {
			t.Errorf("unauthenticated qBittorrent request unexpectedly sent credentials: %v", r.Header)
		}
		_, _ = fmt.Fprint(w, `[]`)
	}))
	defer server.Close()

	widget := WidgetConfig{
		Name: "qBittorrent", Type: "qbittorrent", Width: 4, Height: 1,
		Options: map[string]string{"endpoint": server.URL},
		Fields:  widgetDefinitionByType["qbittorrent"].DefaultFields,
	}
	if err := validateWidgetConfig(widget); err != nil {
		t.Fatalf("qBittorrent config without credentials was rejected: %v", err)
	}
	if _, err := fetchQBittorrentWidgetData(context.Background(), widget); err != nil {
		t.Fatalf("unauthenticated qBittorrent API request failed: %v", err)
	}

	widget.Options["username"] = "only-user"
	if _, err := fetchQBittorrentWidgetData(context.Background(), widget); err == nil ||
		!strings.Contains(err.Error(), "Both qBittorrent username and password are required") {
		t.Fatalf("partial qBittorrent credentials returned unexpected error: %v", err)
	}
}

func TestAdGuardHomeWidgetFetchesStatsWithBasicAuth(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/control/stats" {
			t.Errorf("unexpected path: %s", r.URL.Path)
		}
		username, password, ok := r.BasicAuth()
		if !ok || username != "admin" || password != "secret" {
			t.Errorf("unexpected basic auth credentials: %q, %q, %t", username, password, ok)
		}
		_, _ = io.WriteString(w, `{
			"num_dns_queries":100,"num_blocked_filtering":25,
			"num_replaced_safebrowsing":2,"num_replaced_safesearch":3,"num_replaced_parental":1,
			"avg_processing_time":0.012
		}`)
	}))
	defer server.Close()

	widget := WidgetConfig{
		Name: "AdGuard Home", Type: "adguard", Width: 4, Height: 1,
		Options: map[string]string{
			"endpoint": server.URL, "username": "admin", "password": "secret",
		},
		Fields: widgetDefinitionByType["adguard"].DefaultFields,
	}
	if err := validateWidgetConfig(widget); err != nil {
		t.Fatalf("valid AdGuard Home config rejected: %v", err)
	}

	data, err := fetchWidgetData(httptest.NewRequest(http.MethodGet, "/", nil), widget)
	if err != nil {
		t.Fatalf("fetchWidgetData returned error: %v", err)
	}
	want := []WidgetValue{
		{Label: "Queries", Value: "100"},
		{Label: "Blocked", Value: "25"},
		{Label: "Filtered", Value: "6"},
		{Label: "Latency", Value: "12 ms"},
	}
	if !reflect.DeepEqual(data.Fields, want) {
		t.Fatalf("unexpected fields: got %#v, want %#v", data.Fields, want)
	}
}

func TestVikunjaWidgetUsesNativeProjectAndTaskEndpoints(t *testing.T) {
	pastDue := time.Now().UTC().Add(-24 * time.Hour).Format(time.RFC3339)
	soon := time.Now().UTC().Add(48 * time.Hour).Format(time.RFC3339)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer task-token" {
			http.Error(w, "missing Vikunja token", http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/tasks/api/v1/projects":
			_, _ = fmt.Fprint(w, `[{"id":-1},{"id":1},{"id":2}]`)
		case "/tasks/api/v1/tasks":
			if r.URL.Query().Get("filter") != "done=false" || r.URL.Query().Get("sort_by") != "due_date" {
				http.Error(w, "unexpected Vikunja filters", http.StatusBadRequest)
				return
			}
			_, _ = fmt.Fprintf(w, `[
				{"title":"Overdue","due_date":%q,"percent_done":0},
				{"title":"Due soon","due_date":%q,"percent_done":0.5},
				{"title":"No due date","due_date":"0001-01-01T00:00:00Z","percent_done":1}
			]`, pastDue, soon)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	widget := WidgetConfig{
		Name: "Vikunja", Type: "vikunja",
		Options: map[string]string{
			"endpoint": server.URL + "/tasks", "api_key": "task-token", "api_version": "2",
			"enable_task_list": "true",
		},
		Fields: widgetDefinitionByType["vikunja"].DefaultFields,
	}
	data, err := fetchWidgetData(httptest.NewRequest(http.MethodGet, "/", nil), widget)
	if err != nil {
		t.Fatal(err)
	}
	expected := []string{"2", "2", "1", "1"}
	for index, want := range expected {
		if got := data.Fields[index].Value; got != want {
			t.Errorf("field %d: got %q, want %q", index, got, want)
		}
	}
	if len(data.Items) != 3 || data.Items[1].Value != "Due soon" {
		t.Fatalf("unexpected Vikunja tasks: %+v", data.Items)
	}
}

func TestKarakeepAndAudiobookshelfUseNativeAPIs(t *testing.T) {
	t.Run("karakeep", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/api/v1/users/me/stats" ||
				r.Header.Get("Authorization") != "Bearer bookmark-token" {
				http.Error(w, "unexpected Karakeep request", http.StatusUnauthorized)
				return
			}
			_, _ = fmt.Fprint(w, `{"numBookmarks":10,"numFavorites":3,"numArchived":2,"numHighlights":5}`)
		}))
		defer server.Close()
		widget := WidgetConfig{
			Name: "Karakeep", Type: "karakeep",
			Options: map[string]string{"endpoint": server.URL, "api_key": "bookmark-token"},
			Fields:  widgetDefinitionByType["karakeep"].DefaultFields,
		}
		data, err := fetchWidgetData(httptest.NewRequest(http.MethodGet, "/", nil), widget)
		if err != nil {
			t.Fatal(err)
		}
		expected := []string{"10", "3", "2", "5"}
		for index, want := range expected {
			if got := data.Fields[index].Value; got != want {
				t.Errorf("field %d: got %q, want %q", index, got, want)
			}
		}
	})
	t.Run("audiobookshelf", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Authorization") != "Bearer library-token" {
				http.Error(w, "missing Audiobookshelf token", http.StatusUnauthorized)
				return
			}
			switch r.URL.Path {
			case "/abs/api/libraries":
				_, _ = fmt.Fprint(w, `{"libraries":[{"id":"book-id","mediaType":"book"},{"id":"podcast-id","mediaType":"podcast"}]}`)
			case "/abs/api/libraries/book-id/stats":
				_, _ = fmt.Fprint(w, `{"totalItems":2,"totalDuration":7200}`)
			case "/abs/api/libraries/podcast-id/stats":
				_, _ = fmt.Fprint(w, `{"totalItems":3,"totalDuration":2700}`)
			default:
				http.NotFound(w, r)
			}
		}))
		defer server.Close()
		widget := WidgetConfig{
			Name: "Audiobookshelf", Type: "audiobookshelf",
			Options: map[string]string{"endpoint": server.URL + "/abs", "api_key": "library-token"},
			Fields:  widgetDefinitionByType["audiobookshelf"].DefaultFields,
		}
		data, err := fetchWidgetData(httptest.NewRequest(http.MethodGet, "/", nil), widget)
		if err != nil {
			t.Fatal(err)
		}
		expected := []string{"2", "2h 0m", "3", "45m"}
		for index, want := range expected {
			if got := data.Fields[index].Value; got != want {
				t.Errorf("field %d: got %q, want %q", index, got, want)
			}
		}
	})
}

func TestCalendarFeedParsesEventDetails(t *testing.T) {
	data, err := parseWidgetCalendar([]byte("BEGIN:VCALENDAR\r\nBEGIN:VEVENT\r\nDTSTART;VALUE=DATE:20261205\r\nSUMMARY:Movie night\r\nEND:VEVENT\r\nEND:VCALENDAR\r\n"))
	if err != nil {
		t.Fatal(err)
	}
	if len(data.Items) != 1 || data.Items[0].Label != "20261205" || data.Items[0].Value != "Movie night" {
		t.Fatalf("unexpected calendar events: %+v", data.Items)
	}
}

func TestCalendarLoadsUpcomingSonarrAndRadarrEvents(t *testing.T) {
	eventDate := time.Now().UTC().AddDate(0, 0, 3).Format("2006-01-02")
	sonarr := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/sonarr/api/v3/calendar" ||
			r.URL.Query().Get("includeSeries") != "true" ||
			r.Header.Get("X-Api-Key") != "sonarr-token" {
			http.Error(w, "unexpected Sonarr request", http.StatusBadRequest)
			return
		}
		_, _ = fmt.Fprintf(w, `[{"airDate":"%s","seasonNumber":1,"episodeNumber":2,"hasFile":true,"title":"Episode 2","series":{"id":17,"title":"Example Show","titleSlug":"example-show"}}]`, eventDate)
	}))
	defer sonarr.Close()
	radarr := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/radarr/api/v3/calendar" ||
			r.URL.Query().Get("includeMovie") != "true" ||
			r.Header.Get("X-Api-Key") != "radarr-token" {
			http.Error(w, "unexpected Radarr request", http.StatusBadRequest)
			return
		}
		_, _ = fmt.Fprintf(w, `[{"digitalRelease":"%s","hasFile":false,"title":"Example Movie","titleSlug":"example-movie"}]`, eventDate)
	}))
	defer radarr.Close()
	widgets := []WidgetConfig{
		{ID: "calendar", Type: "calendar", Name: "Next up", Width: 4, Height: 3},
		{ID: "sonarr", Type: "sonarr", Name: "Sonarr", Href: "https://sonarr.example/sonarr", Options: map[string]string{
			"endpoint": sonarr.URL + "/sonarr", "api_key": "sonarr-token",
		}},
		{ID: "radarr", Type: "radarr", Name: "Radarr", Href: "https://radarr.example/radarr", Options: map[string]string{
			"endpoint": radarr.URL + "/radarr", "api_key": "radarr-token",
		}},
	}
	if err := validateWidgetConfig(widgets[0]); err != nil {
		t.Fatalf("calendar should not require an iCalendar URL: %v", err)
	}
	data, err := fetchCalendarWidgetData(httptest.NewRequest(http.MethodGet, "/", nil), widgets[0], widgets)
	if err != nil {
		t.Fatal(err)
	}
	if data.Message != "" || len(data.Items) != 2 {
		t.Fatalf("unexpected calendar data: %#v", data)
	}
	if data.Items[0].Value != "Example Show - Episode 2" ||
		data.Items[1].Value != "Example Movie" ||
		data.Items[0].Label != strings.ReplaceAll(eventDate, "-", "") ||
		data.Items[1].Label != strings.ReplaceAll(eventDate, "-", "") {
		t.Fatalf("unexpected Sonarr/Radarr events: %#v", data.Items)
	}
	if data.Items[0].Tooltip != "S01E02" || !data.Items[0].Downloaded || data.Items[1].Downloaded {
		t.Fatalf("unexpected Sonarr tooltip or downloaded indicators: %#v", data.Items)
	}
	if data.Items[0].Source != "sonarr" || data.Items[1].Source != "radarr" ||
		data.Items[0].Href != "https://sonarr.example/sonarr/series/example-show/17" ||
		data.Items[1].Href != "https://radarr.example/radarr/movie/example-movie" {
		t.Fatalf("unexpected source labels or release links: %#v", data.Items)
	}
	if data.Items[0].ReleaseType != "" || data.Items[1].ReleaseType != "Digital" {
		t.Fatalf("unexpected release types: %#v", data.Items)
	}
}

func TestCalendarRadarrReleaseTypeMatchesSelectedDate(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `[
			{"title":"Cinema","inCinemas":"2026-03-15T12:00:00Z","digitalRelease":"2026-04-15T12:00:00Z"},
			{"title":"Digital","inCinemas":"2026-02-01T12:00:00Z","digitalRelease":"2026-03-20T14:00:00Z"},
			{"title":"Physical","digitalRelease":"2026-02-01T12:00:00Z","physicalRelease":"2026-04-01T16:00:00Z"},
			{"title":"Same day","digitalRelease":"2026-05-01T12:00:00Z","physicalRelease":"2026-05-01T12:00:00Z"},
			{"title":"Outside","inCinemas":"2026-02-01"}
		]`)
	}))
	defer server.Close()

	start := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)
	end := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	items, err := fetchCalendarServiceEvents(context.Background(), WidgetConfig{
		Type: "radarr", Options: map[string]string{"endpoint": server.URL, "api_key": "test-key"},
	}, start, end)
	if err != nil {
		t.Fatal(err)
	}
	want := []struct{ title, date, releaseType, eventTime string }{
		{"Cinema", "20260315", "Cinema", "2026-03-15T12:00:00Z"},
		{"Digital", "20260320", "Digital", "2026-03-20T14:00:00Z"},
		{"Physical", "20260401", "Physical", "2026-04-01T16:00:00Z"},
		{"Same day", "20260501", "Digital / Physical", "2026-05-01T12:00:00Z"},
	}
	if len(items) != len(want) {
		t.Fatalf("unexpected Radarr events: %#v", items)
	}
	for i, expected := range want {
		if items[i].Value != expected.title || items[i].Label != expected.date ||
			items[i].ReleaseType != expected.releaseType || items[i].Time != expected.eventTime {
			t.Errorf("event %d = %#v, want %+v", i, items[i], expected)
		}
	}
}

func TestCalendarLoadsReleasesFromDirectSonarrAndRadarrSettings(t *testing.T) {
	eventDate := time.Now().UTC().AddDate(0, 0, 3).Format("2006-01-02")
	sonarr := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/sonarr/api/v3/calendar" || r.Header.Get("X-Api-Key") != "sonarr-token" {
			http.Error(w, "unexpected Sonarr request", http.StatusBadRequest)
			return
		}
		_, _ = fmt.Fprintf(w, `[{"airDate":"%s","hasFile":true,"title":"Sonarr release","series":{"id":23,"title":"Example Show","titleSlug":"example-show"}}]`, eventDate)
	}))
	defer sonarr.Close()
	radarr := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/radarr/api/v3/calendar" || r.Header.Get("X-Api-Key") != "radarr-token" {
			http.Error(w, "unexpected Radarr request", http.StatusBadRequest)
			return
		}
		_, _ = fmt.Fprintf(w, `[{"digitalRelease":"%s","hasFile":true,"title":"Radarr release","titleSlug":"example-movie"}]`, eventDate)
	}))
	defer radarr.Close()

	calendar := WidgetConfig{
		ID: "calendar", Type: "calendar", Name: "Next up", Width: 4, Height: 3,
		Options: map[string]string{
			"sonarr_url": sonarr.URL + "/sonarr", "sonarr_api_key": "sonarr-token",
			"sonarr_href": "https://watch.example/sonarr",
			"radarr_url":  radarr.URL + "/radarr", "radarr_api_key": "radarr-token",
			"radarr_href": "https://watch.example/radarr",
		},
	}
	if err := validateWidgetConfig(calendar); err != nil {
		t.Fatalf("valid direct Sonarr/Radarr configuration rejected: %v", err)
	}
	incomplete := calendar
	incomplete.Options = map[string]string{"sonarr_url": sonarr.URL}
	if err := validateWidgetConfig(incomplete); err == nil || !strings.Contains(err.Error(), "Sonarr API key is required") {
		t.Fatalf("direct Sonarr URL without an API key should fail, got %v", err)
	}
	data, err := fetchCalendarWidgetData(httptest.NewRequest(http.MethodGet, "/", nil), calendar, []WidgetConfig{calendar})
	if err != nil {
		t.Fatal(err)
	}
	if data.Message != "" || len(data.Items) != 2 {
		t.Fatalf("unexpected calendar data: %#v", data)
	}
	if data.Items[0].Value != "Example Show - Sonarr release" || data.Items[1].Value != "Radarr release" {
		t.Fatalf("unexpected Sonarr/Radarr events: %#v", data.Items)
	}
	if !data.Items[0].Downloaded || !data.Items[1].Downloaded {
		t.Fatalf("downloaded Sonarr/Radarr releases were not identified: %#v", data.Items)
	}
	if data.Items[0].Source != "sonarr" || data.Items[1].Source != "radarr" ||
		data.Items[0].Href != "https://watch.example/sonarr/series/example-show/23" ||
		data.Items[1].Href != "https://watch.example/radarr/movie/example-movie" {
		t.Fatalf("unexpected direct-source labels or release links: %#v", data.Items)
	}
	if !widgetOptionIsSecret("calendar", "sonarr_api_key") || !widgetOptionIsSecret("calendar", "radarr_api_key") {
		t.Fatal("calendar service API keys must be treated as secrets")
	}
	sanitized := sanitizedWidget(calendar)
	if sanitized.Options["sonarr_api_key"] != "" || sanitized.Options["radarr_api_key"] != "" || !sanitized.HasSecret {
		t.Fatalf("calendar API keys were not redacted: %#v", sanitized)
	}
}

func TestCalendarServiceEventHrefUsesRadarrMovieIDWhenSlugIsMissing(t *testing.T) {
	href := calendarServiceEventHref(map[string]any{"movieId": json.Number("456")}, "radarr", "https://radarr.example/radarr/")
	if href != "https://radarr.example/radarr/movie/456" {
		t.Fatalf("Radarr movie href = %q, want URL using the movie ID", href)
	}
}

func TestWidgetCatalogContainsHomepageServiceTypesWithRelevantOptions(t *testing.T) {
	if len(widgetTypeNames) < 100 {
		t.Fatalf("expected the full-size service catalog, found %d types", len(widgetTypeNames))
	}
	seen := make(map[string]bool, len(widgetTypeNames))
	for _, entry := range widgetTypeNames {
		if seen[entry.Type] {
			t.Errorf("duplicate widget type %q", entry.Type)
		}
		seen[entry.Type] = true
	}
	if !seen["seerr"] || !seen["calendar"] || !seen["feed"] || !seen["iframe"] {
		t.Fatal("catalog is missing screenshot/general widget types")
	}
	if widgetDefinitionByType["seerr"].Options[1].Name != "api_key" ||
		widgetDefinitionByType["calendar"].Options[0].Label != "Optional iCalendar feed URL" ||
		widgetDefinitionByType["calendar"].Options[0].Required {
		t.Fatal("widget schemas do not expose type-appropriate configuration")
	}
	calendarOptions := make(map[string]bool)
	for _, option := range widgetDefinitionByType["calendar"].Options {
		calendarOptions[option.Name] = true
	}
	for _, name := range []string{"sonarr_url", "sonarr_api_key", "sonarr_href", "radarr_url", "radarr_api_key", "radarr_href"} {
		if !calendarOptions[name] {
			t.Errorf("calendar is missing service configuration option %q", name)
		}
	}
	immichVersion := widgetDefinitionByType["immich"].Options[2]
	if immichVersion.Name != "api_version" || len(immichVersion.Choices) != 2 {
		t.Fatal("Immich schema is missing its API version selector")
	}
	if widgetUsesAPIKey("calendar") || widgetUsesAPIKey("iframe") {
		t.Fatal("calendar or iframe incorrectly requires an API key")
	}
}

func TestMJpegWidgetUsesItsStreamUrlWithoutJSONFields(t *testing.T) {
	definition := widgetDefinitionByType["mjpeg"]
	if len(definition.Options) != 1 || definition.Options[0].Name != "stream" {
		t.Fatalf("unexpected MJPEG options: %#v", definition.Options)
	}
	if len(definition.DefaultFields) != 0 {
		t.Fatalf("MJPEG should not define JSON fields: %#v", definition.DefaultFields)
	}
	widget := WidgetConfig{
		Type: "mjpeg",
		Options: map[string]string{
			"stream": "https://camera.example/stream.mjpg",
		},
	}
	data, err := fetchWidgetData(httptest.NewRequest(http.MethodGet, "/", nil), widget)
	if err != nil {
		t.Fatalf("fetchWidgetData returned error: %v", err)
	}
	if data.EmbedURL != widget.Options["stream"] {
		t.Fatalf("embed URL = %q, want %q", data.EmbedURL, widget.Options["stream"])
	}
}

func TestIFrameWidgetUsesSrcOption(t *testing.T) {
	definition := widgetDefinitionByType["iframe"]
	if len(definition.Options) != 1 || definition.Options[0].Name != "src" {
		t.Fatalf("unexpected iFrame options: %#v", definition.Options)
	}
	widget := WidgetConfig{
		Type: "iframe", Name: "Embedded page", Width: 4, Height: 1,
		Options: map[string]string{"src": "https://example.test/"},
	}
	if err := validateWidgetConfig(widget); err != nil {
		t.Fatalf("valid iFrame config rejected: %v", err)
	}
	data, err := fetchWidgetData(httptest.NewRequest(http.MethodGet, "/", nil), widget)
	if err != nil {
		t.Fatalf("fetchWidgetData returned error: %v", err)
	}
	if data.EmbedURL != widget.Options["src"] {
		t.Fatalf("embed URL = %q, want %q", data.EmbedURL, widget.Options["src"])
	}
}

func TestWidgetValidationRejectsInvalidSelectChoices(t *testing.T) {
	widget := WidgetConfig{
		Type: "immich", Name: "Photos", Width: 4, Height: 1,
		Options: map[string]string{"endpoint": "https://photos.example", "api_version": "3"},
	}
	if err := validateWidgetConfig(widget); err == nil {
		t.Fatal("invalid widget select option was accepted")
	}
}

func TestWidgetValidationRequiresCredentialsWithoutDisplayedFields(t *testing.T) {
	widget := WidgetConfig{
		Type: "wallos", Name: "Subscriptions", Width: 4, Height: 1,
		Options: map[string]string{"endpoint": "https://wallos.example"},
	}
	if err := validateWidgetConfig(widget); err == nil || !strings.Contains(err.Error(), "API key is required") {
		t.Fatalf("missing required API key should fail even with no fields, got %v", err)
	}
}

func TestSettingsEndpointsDoNotReturnWidgetConfigurations(t *testing.T) {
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
	if err := appStore.Update(func(state *AppState) error {
		state.Settings[widgetSettingsKey] = `[{"options":{"api_key":"never-return-this"}}]`
		state.Settings["home_url"] = "https://legacy.example"
		state.Settings["show_home_button"] = "false"
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	for _, method := range []string{http.MethodGet, http.MethodPut} {
		body := strings.NewReader(`{"widget_pages":"4","widget_icon_style":"light","widget_font_size":"16","widget_refresh_interval":"20","toggle_bookmark_folders":"true","bookmark_spacing":"compact","bookmark_panel_height":"75","bookmark_position":"bottom","home_url":"https://changed.example","show_home_button":"true","wallpaper_brightness":"125"}`)
		response := httptest.NewRecorder()
		settingsHandler(response, httptest.NewRequest(method, "/api/settings", body))
		if response.Code != http.StatusOK {
			t.Fatalf("%s settings returned %d: %s", method, response.Code, response.Body.String())
		}
		if strings.Contains(response.Body.String(), "never-return-this") || strings.Contains(response.Body.String(), widgetSettingsKey) {
			t.Fatalf("%s settings response exposed widget configuration", method)
		}
		if strings.Contains(response.Body.String(), "home_url") || strings.Contains(response.Body.String(), "show_home_button") {
			t.Fatalf("%s settings response exposed obsolete home settings", method)
		}
		if method == http.MethodPut && !strings.Contains(response.Body.String(), `"widget_icon_style":"light"`) {
			t.Fatalf("settings response did not return selected widget icon style: %s", response.Body.String())
		}
		if method == http.MethodPut && !strings.Contains(response.Body.String(), `"widget_font_size":"16"`) {
			t.Fatalf("settings response did not return selected widget font size: %s", response.Body.String())
		}
		if method == http.MethodGet && !strings.Contains(response.Body.String(), `"toggle_bookmark_folders":"false"`) ||
			method == http.MethodPut && !strings.Contains(response.Body.String(), `"toggle_bookmark_folders":"true"`) {
			t.Fatalf("settings response did not return bookmark folder toggle: %s", response.Body.String())
		}
		if method == http.MethodGet && !strings.Contains(response.Body.String(), `"bookmark_spacing":"normal"`) ||
			method == http.MethodPut && !strings.Contains(response.Body.String(), `"bookmark_spacing":"compact"`) {
			t.Fatalf("settings response did not return bookmark spacing: %s", response.Body.String())
		}
		if method == http.MethodGet && !strings.Contains(response.Body.String(), `"bookmark_panel_height":"100"`) ||
			method == http.MethodPut && !strings.Contains(response.Body.String(), `"bookmark_panel_height":"75"`) {
			t.Fatalf("settings response did not return bookmark panel height: %s", response.Body.String())
		}
		if method == http.MethodGet && !strings.Contains(response.Body.String(), `"bookmark_position":"top"`) ||
			method == http.MethodPut && !strings.Contains(response.Body.String(), `"bookmark_position":"bottom"`) {
			t.Fatalf("settings response did not return bookmark position: %s", response.Body.String())
		}
		if method == http.MethodGet && !strings.Contains(response.Body.String(), `"widget_refresh_interval":"10"`) ||
			method == http.MethodPut && !strings.Contains(response.Body.String(), `"widget_refresh_interval":"20"`) {
			t.Fatalf("settings response did not return widget refresh interval: %s", response.Body.String())
		}
		if method == http.MethodPut && !strings.Contains(response.Body.String(), `"widget_pages":"4"`) {
			t.Fatalf("settings response did not return four additional pages: %s", response.Body.String())
		}
		if method == http.MethodPut && !strings.Contains(response.Body.String(), `"wallpaper_brightness":"125"`) {
			t.Fatalf("settings response did not return wallpaper brightness: %s", response.Body.String())
		}
	}
	if appStore.Snapshot().Settings["home_url"] != "https://legacy.example" || appStore.Snapshot().Settings["show_home_button"] != "false" {
		t.Fatal("obsolete home settings should not be updated")
	}
	response := httptest.NewRecorder()
	settingsHandler(response, httptest.NewRequest(http.MethodPut, "/api/settings", strings.NewReader(`{"widget_pages":"5"}`)))
	if response.Code != http.StatusBadRequest {
		t.Fatalf("out-of-range page count returned %d, want %d", response.Code, http.StatusBadRequest)
	}
	response = httptest.NewRecorder()
	settingsHandler(response, httptest.NewRequest(http.MethodPut, "/api/settings", strings.NewReader(`{"wallpaper_brightness":"201"}`)))
	if response.Code != http.StatusBadRequest {
		t.Fatalf("out-of-range wallpaper brightness returned %d, want %d", response.Code, http.StatusBadRequest)
	}
	response = httptest.NewRecorder()
	settingsHandler(response, httptest.NewRequest(http.MethodPut, "/api/settings", strings.NewReader(`{"widget_font_size":"19"}`)))
	if response.Code != http.StatusBadRequest {
		t.Fatalf("out-of-range widget font size returned %d, want %d", response.Code, http.StatusBadRequest)
	}
	response = httptest.NewRecorder()
	settingsHandler(response, httptest.NewRequest(http.MethodPut, "/api/settings", strings.NewReader(`{"toggle_bookmark_folders":"yes"}`)))
	if response.Code != http.StatusBadRequest || appStore.Snapshot().Settings["toggle_bookmark_folders"] != "true" {
		t.Fatalf("invalid bookmark folder toggle was not rejected: %d %s", response.Code, response.Body.String())
	}
	response = httptest.NewRecorder()
	settingsHandler(response, httptest.NewRequest(http.MethodPut, "/api/settings", strings.NewReader(`{"toggle_bookmark_folders":"false"}`)))
	if response.Code != http.StatusOK || appStore.Snapshot().Settings["toggle_bookmark_folders"] != "false" {
		t.Fatalf("bookmark folder toggle was not disabled: %d %s", response.Code, response.Body.String())
	}
	response = httptest.NewRecorder()
	settingsHandler(response, httptest.NewRequest(http.MethodPut, "/api/settings", strings.NewReader(`{"bookmark_spacing":"wide"}`)))
	if response.Code != http.StatusBadRequest || appStore.Snapshot().Settings["bookmark_spacing"] != "compact" {
		t.Fatalf("invalid bookmark spacing was not rejected: %d %s", response.Code, response.Body.String())
	}
	response = httptest.NewRecorder()
	settingsHandler(response, httptest.NewRequest(http.MethodPut, "/api/settings", strings.NewReader(`{"bookmark_spacing":"normal"}`)))
	if response.Code != http.StatusOK || appStore.Snapshot().Settings["bookmark_spacing"] != "normal" {
		t.Fatalf("normal bookmark spacing was not saved: %d %s", response.Code, response.Body.String())
	}
	for _, height := range []string{"29", "101", "not-a-number"} {
		response = httptest.NewRecorder()
		settingsHandler(response, httptest.NewRequest(http.MethodPut, "/api/settings", strings.NewReader(`{"bookmark_panel_height":"`+height+`"}`)))
		if response.Code != http.StatusBadRequest || appStore.Snapshot().Settings["bookmark_panel_height"] != "75" {
			t.Fatalf("invalid bookmark panel height %q was not rejected: %d %s", height, response.Code, response.Body.String())
		}
	}
	response = httptest.NewRecorder()
	settingsHandler(response, httptest.NewRequest(http.MethodPut, "/api/settings", strings.NewReader(`{"bookmark_position":"middle"}`)))
	if response.Code != http.StatusBadRequest || appStore.Snapshot().Settings["bookmark_position"] != "bottom" {
		t.Fatalf("invalid bookmark position was not rejected: %d %s", response.Code, response.Body.String())
	}
	response = httptest.NewRecorder()
	settingsHandler(response, httptest.NewRequest(http.MethodPut, "/api/settings", strings.NewReader(`{"bookmark_position":"top"}`)))
	if response.Code != http.StatusOK || appStore.Snapshot().Settings["bookmark_position"] != "top" {
		t.Fatalf("top bookmark position was not saved: %d %s", response.Code, response.Body.String())
	}
	for _, interval := range []string{"0", "3601", "2.5", "invalid"} {
		response = httptest.NewRecorder()
		settingsHandler(response, httptest.NewRequest(http.MethodPut, "/api/settings", strings.NewReader(`{"widget_refresh_interval":"`+interval+`"}`)))
		if response.Code != http.StatusBadRequest || appStore.Snapshot().Settings["widget_refresh_interval"] != "20" {
			t.Fatalf("invalid widget refresh interval %q was not rejected: %d %s", interval, response.Code, response.Body.String())
		}
	}
	for _, interval := range []string{"1", "3600"} {
		response = httptest.NewRecorder()
		settingsHandler(response, httptest.NewRequest(http.MethodPut, "/api/settings", strings.NewReader(`{"widget_refresh_interval":"`+interval+`"}`)))
		if response.Code != http.StatusOK || appStore.Snapshot().Settings["widget_refresh_interval"] != interval {
			t.Fatalf("valid widget refresh interval %q was not saved: %d %s", interval, response.Code, response.Body.String())
		}
	}
}

func TestWidgetIconHandlerUsesCachedConfiguredTheme(t *testing.T) {
	oldStore := appStore
	oldWidgetIconDir := widgetIconDir
	store, err := openStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	appStore = store
	widgetIconDir = t.TempDir()
	t.Cleanup(func() {
		_ = store.db.Close()
		appStore = oldStore
		widgetIconDir = oldWidgetIconDir
	})
	widget := WidgetConfig{ID: "icon-test", Type: "seerr", Name: "Requests"}
	serialized, err := json.Marshal([]WidgetConfig{widget})
	if err != nil {
		t.Fatal(err)
	}
	if err := appStore.Update(func(state *AppState) error {
		state.Settings[widgetSettingsKey] = string(serialized)
		state.Settings["widget_icon_style"] = "dark"
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	darkIcon := []byte("<svg>dark</svg>")
	cachePath, err := widgetIconCachePath(widgetIconDir, widget.Type, "dark")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cachePath, darkIcon, 0644); err != nil {
		t.Fatal(err)
	}
	response := httptest.NewRecorder()
	widgetIconHandler(response, httptest.NewRequest(http.MethodGet, "/api/widgets/icon-test/icon", nil), widget.ID)
	if response.Code != http.StatusOK || !bytes.Equal(response.Body.Bytes(), darkIcon) {
		t.Fatalf("icon request returned %d and %q", response.Code, response.Body.Bytes())
	}
	if response.Header().Get("X-Content-Type-Options") != "nosniff" || !strings.Contains(response.Header().Get("Content-Security-Policy"), "sandbox") {
		t.Fatalf("cached widget icon was not isolated: %v", response.Header())
	}
}

func TestWidgetIconSyncDownloadsOnlyMissingThemeVariants(t *testing.T) {
	var mu sync.Mutex
	downloads := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/tree":
			_, _ = io.WriteString(w, `{"tree":[
				{"path":"svg/adguard-home.svg"},{"path":"svg/adguard-home-light.svg"},{"path":"svg/adguard-home-dark.svg"},
				{"path":"svg/tracearr.svg"},{"path":"svg/tracearr-light.svg"},{"path":"svg/tracearr-dark.svg"}
			]}`)
		case strings.HasPrefix(r.URL.Path, "/raw/svg/"):
			mu.Lock()
			downloads++
			mu.Unlock()
			_, _ = io.WriteString(w, "<svg>icon</svg>")
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	cacheDir := t.TempDir()
	preexisting, err := widgetIconCachePath(cacheDir, "adguard", "colored")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(preexisting, []byte("<svg>cached</svg>"), 0644); err != nil {
		t.Fatal(err)
	}
	definitions := []WidgetDefinition{
		{Type: "adguard", Name: "AdGuard Home"},
		{Type: "tracearr", Name: "Tracearr"},
	}
	client := server.Client()
	for range 2 {
		if err := syncWidgetIconsFrom(context.Background(), cacheDir, server.URL+"/tree", server.URL+"/raw", client, definitions); err != nil {
			t.Fatal(err)
		}
	}
	if downloads != 5 {
		t.Fatalf("downloaded %d icons; want the five missing variants only", downloads)
	}
	for _, entry := range []struct{ widgetType, style string }{
		{"adguard", "colored"}, {"adguard", "light"}, {"adguard", "dark"},
		{"tracearr", "colored"}, {"tracearr", "light"}, {"tracearr", "dark"},
	} {
		path, err := widgetIconCachePath(cacheDir, entry.widgetType, entry.style)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(path); err != nil {
			t.Errorf("missing %s %s icon cache: %v", entry.widgetType, entry.style, err)
		}
	}
}

func TestWidgetIconSyncFallsBackToDashboardDockhandAsset(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/primary/tree":
			_, _ = io.WriteString(w, `{"tree":[]}`)
		case "/fallback/tree":
			_, _ = io.WriteString(w, `{"tree":[
				{"path":"svg/dockhand-svg.svg"},
				{"path":"svg/dockhand-svg-light.svg"},
				{"path":"svg/dockhand-svg-dark.svg"}
			]}`)
		case "/fallback/raw/svg/dockhand-svg.svg",
			"/fallback/raw/svg/dockhand-svg-light.svg",
			"/fallback/raw/svg/dockhand-svg-dark.svg":
			_, _ = io.WriteString(w, "<svg>dashboard icon</svg>")
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	cacheDir := t.TempDir()
	err := syncWidgetIconsWithFallbackFrom(
		context.Background(),
		cacheDir,
		server.URL+"/primary/tree",
		server.URL+"/primary/raw/",
		server.URL+"/fallback/tree",
		server.URL+"/fallback/raw/",
		server.Client(),
		[]WidgetDefinition{{Type: "dockhand", Name: "Dockhand"}},
	)
	if err != nil {
		t.Fatal(err)
	}
	for _, style := range []string{"colored", "light", "dark"} {
		path, err := widgetIconCachePath(cacheDir, "dockhand", style)
		if err != nil {
			t.Fatal(err)
		}
		icon, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read cached Dockhand %s icon: %v", style, err)
		}
		if !bytes.Contains(icon, []byte("dashboard icon")) {
			t.Errorf("Dockhand %s icon did not come from the fallback source: %q", style, icon)
		}
	}
}

func TestWidgetCustomIconUploadPrecedenceResetAndWidgetCleanup(t *testing.T) {
	oldStore, oldWidgetIconDir := appStore, widgetIconDir
	store, err := openStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	appStore = store
	widgetIconDir = t.TempDir()
	t.Cleanup(func() {
		_ = store.db.Close()
		appStore = oldStore
		widgetIconDir = oldWidgetIconDir
	})
	widget := WidgetConfig{ID: "custom-icon-test", Type: "seerr", Name: "Requests"}
	if err := appStore.Update(func(state *AppState) error {
		return saveWidgetConfigs(state, []WidgetConfig{widget})
	}); err != nil {
		t.Fatal(err)
	}

	upload := func(body string) *httptest.ResponseRecorder {
		var requestBody bytes.Buffer
		form := multipart.NewWriter(&requestBody)
		file, err := form.CreateFormFile("file", "custom.svg")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(file, body); err != nil {
			t.Fatal(err)
		}
		if err := form.Close(); err != nil {
			t.Fatal(err)
		}
		request := httptest.NewRequest(http.MethodPost, "/api/widgets/"+widget.ID+"/icon", &requestBody)
		request.Header.Set("Content-Type", form.FormDataContentType())
		response := httptest.NewRecorder()
		widgetIconHandler(response, request, widget.ID)
		return response
	}

	customSVG := `<svg xmlns="http://www.w3.org/2000/svg"><defs><linearGradient id="mark"><stop offset="0" stop-color="#f00"/></linearGradient><filter id="soft"><feGaussianBlur stdDeviation="1"/></filter></defs><style>.mark { fill: url(#mark); filter: url('#soft'); }</style><path class="mark" d="M0 0"/></svg>`
	response := upload(customSVG)
	if response.Code != http.StatusOK {
		t.Fatalf("custom icon upload returned %d: %s", response.Code, response.Body.String())
	}
	var result struct {
		CustomIcon string `json:"customIcon"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if !validWidgetCustomIconName(result.CustomIcon) {
		t.Fatalf("upload returned invalid custom icon filename %q", result.CustomIcon)
	}
	path, err := widgetCustomIconPath(result.CustomIcon)
	if err != nil {
		t.Fatal(err)
	}
	savedSVG, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(savedSVG, []byte(customSVG)) {
		t.Fatal("uploaded SVG was not preserved")
	}

	getResponse := httptest.NewRecorder()
	widgetIconHandler(getResponse, httptest.NewRequest(http.MethodGet, "/api/widgets/"+widget.ID+"/icon", nil), widget.ID)
	if getResponse.Code != http.StatusOK || !bytes.Equal(getResponse.Body.Bytes(), []byte(customSVG)) ||
		getResponse.Header().Get("Content-Type") != "image/svg+xml" || getResponse.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("custom icon was not served first: status=%d headers=%v body=%q", getResponse.Code, getResponse.Header(), getResponse.Body.Bytes())
	}
	if getResponse.Header().Get("X-Content-Type-Options") != "nosniff" || !strings.Contains(getResponse.Header().Get("Content-Security-Policy"), "sandbox") {
		t.Fatalf("custom widget icon was not isolated: %v", getResponse.Header())
	}

	unsafeSVG := `<svg xmlns="http://www.w3.org/2000/svg" xmlns:xlink="http://www.w3.org/1999/xlink"><script>alert(1)</script><foreignObject><div/></foreignObject><image href="https://example.com/a.png"/><style>.a { fill: url(https://example.com/g.svg#m); }</style><path onload="alert(1)" d="M0 0" fill="url(#g)"/><a xlink:href="javascript:alert(1)"><rect/></a></svg>`
	cleaned, err := sanitizeWidgetCustomSVG([]byte(unsafeSVG))
	if err != nil {
		t.Fatal(err)
	}
	for _, forbidden := range []string{"script", "foreignObject", "example.com", "onload", "javascript"} {
		if strings.Contains(string(cleaned), forbidden) {
			t.Errorf("sanitized SVG still contains %q: %s", forbidden, cleaned)
		}
	}
	for _, kept := range []string{`d="M0 0"`, `fill="url(#g)"`, "<rect>"} {
		if !strings.Contains(string(cleaned), kept) {
			t.Errorf("sanitized SVG lost %q: %s", kept, cleaned)
		}
	}
	if _, _, err := validateWidgetCustomIcon(cleaned); err != nil {
		t.Errorf("sanitized SVG failed validation: %v", err)
	}
	if response := upload(unsafeSVG); response.Code != http.StatusOK {
		t.Errorf("unsafe SVG upload returned %d; want sanitized acceptance", response.Code)
	}

	resetResponse := httptest.NewRecorder()
	widgetIconHandler(resetResponse, httptest.NewRequest(http.MethodDelete, "/api/widgets/"+widget.ID+"/icon", nil), widget.ID)
	if resetResponse.Code != http.StatusNoContent {
		t.Fatalf("custom icon reset returned %d: %s", resetResponse.Code, resetResponse.Body.String())
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("reset did not remove the custom icon file: %v", err)
	}

	missingFilename := strings.Repeat("0", 24) + ".svg"
	if _, err := setWidgetCustomIcon(widget.ID, missingFilename); err != nil {
		t.Fatal(err)
	}
	missingIconResponse := httptest.NewRecorder()
	widgetIconHandler(missingIconResponse, httptest.NewRequest(http.MethodGet, "/api/widgets/"+widget.ID+"/icon", nil), widget.ID)
	if missingIconResponse.Code != http.StatusNotFound {
		t.Fatalf("missing custom icon returned %d, want %d instead of the global icon", missingIconResponse.Code, http.StatusNotFound)
	}
	clearMissingIconResponse := httptest.NewRecorder()
	widgetIconHandler(clearMissingIconResponse, httptest.NewRequest(http.MethodDelete, "/api/widgets/"+widget.ID+"/icon", nil), widget.ID)
	if clearMissingIconResponse.Code != http.StatusNoContent {
		t.Fatalf("clearing missing custom icon returned %d, want %d", clearMissingIconResponse.Code, http.StatusNoContent)
	}

	response = upload(customSVG)
	if response.Code != http.StatusOK {
		t.Fatalf("second custom icon upload returned %d: %s", response.Code, response.Body.String())
	}
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	path, err = widgetCustomIconPath(result.CustomIcon)
	if err != nil {
		t.Fatal(err)
	}
	deleteResponse := httptest.NewRecorder()
	widgetHandler(deleteResponse, httptest.NewRequest(http.MethodDelete, "/api/widgets/"+widget.ID, nil))
	if deleteResponse.Code != http.StatusNoContent {
		t.Fatalf("widget deletion returned %d: %s", deleteResponse.Code, deleteResponse.Body.String())
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("widget deletion did not remove its custom icon file: %v", err)
	}
}

func TestWidgetDataHandlerReturnsNAForUnavailableService(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
	}))
	defer server.Close()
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
	widget := WidgetConfig{
		ID: "unavailable", Type: "customapi", Name: "Offline service", Width: 4, Height: 1,
		Options: map[string]string{"endpoint": server.URL},
		Fields:  []WidgetField{{Label: "Jobs", Path: "jobs"}, {Label: "Users", Path: "users.total"}},
	}
	if err := appStore.Update(func(state *AppState) error {
		return saveWidgetConfigs(state, []WidgetConfig{widget})
	}); err != nil {
		t.Fatal(err)
	}
	response := httptest.NewRecorder()
	widgetDataHandler(response, httptest.NewRequest(http.MethodGet, "/api/widgets/unavailable/data", nil), widget.ID)
	if response.Code != http.StatusOK {
		t.Fatalf("widget data returned %d: %s", response.Code, response.Body.String())
	}
	var data WidgetData
	if err := json.Unmarshal(response.Body.Bytes(), &data); err != nil {
		t.Fatal(err)
	}
	if data.Error != "Offline service returned HTTP 503" || len(data.Fields) != 2 {
		t.Fatalf("unexpected unavailable widget response: %#v", data)
	}
	for index, label := range []string{"Jobs", "Users"} {
		if data.Fields[index].Label != label || data.Fields[index].Value != "NA" {
			t.Errorf("field %d = %#v; want %q with value NA", index, data.Fields[index], label)
		}
	}
}

func TestNormalizeStoredWidgetConfigsForValidSizesAndFieldLimit(t *testing.T) {
	state := defaultState()
	state.Settings["widget_columns_collapsible"] = "true"
	state.Settings[widgetSettingsKey] = `[{"id":"legacy","type":"seerr","name":"Requests","width":5,"height":4,"fields":[{"label":"One","path":"one"},{"label":"Two","path":"two"},{"label":"Three","path":"three"},{"label":"Four","path":"four"},{"label":"Five","path":"five"}]},{"id":"calendar","type":"calendar","name":"Next up"}]`
	if err := normalizeStoredWidgetConfigs(&state); err != nil {
		t.Fatal(err)
	}
	widgets, err := widgetConfigs(state)
	if err != nil {
		t.Fatal(err)
	}
	if len(widgets) != 2 || widgets[0].Width != 4 || widgets[0].Height != 1 ||
		len(widgets[0].Fields) != 4 || widgets[1].Width != 4 || widgets[1].Height != 3 {
		t.Fatalf("legacy widget was not normalized to allowed sizes and four fields: %#v", widgets)
	}
	if _, exists := state.Settings["widget_columns_collapsible"]; exists {
		t.Fatal("legacy collapsible widget setting was not removed")
	}
}

func TestCalendarBrowserDay(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/feed" {
			fmt.Fprint(w, "BEGIN:VCALENDAR\n", strings.Repeat("BEGIN:VEVENT\nDTSTART;VALUE=DATE:20261213\nSUMMARY:Old\nEND:VEVENT\n", 101),
				"BEGIN:VEVENT\nDTSTART:20261216T010000Z\nSUMMARY:Meeting\nEND:VEVENT\nEND:VCALENDAR")
			return
		}
		fmt.Fprint(w, `[{"airDate":"2026-12-16","airDateUtc":"2026-12-16T02:00:00Z","title":"Episode","series":{"title":"Show"}}]`)
	}))
	defer server.Close()
	widget := WidgetConfig{Type: "calendar", Options: map[string]string{
		"view": "agenda", "endpoint": server.URL + "/feed", "sonarr_url": server.URL, "sonarr_api_key": "key", "max_events": "2",
	}}
	for _, tc := range []struct{ now, browser, override, day string }{
		{"2026-12-16T03:00:00Z", "America/Chicago", "", "20261215"},
		{"2026-12-15T23:00:00Z", "Asia/Tokyo", "", "20261216"},
		{"2026-12-16T03:00:00Z", "UTC", "America/Chicago", "20261215"},
	} {
		widget.Options["timezone"] = tc.override
		req := httptest.NewRequest(http.MethodGet, "/?now="+tc.now+"&timezone="+tc.browser, nil)
		data, err := fetchCalendarWidgetData(req, widget, nil)
		if err != nil || len(data.Items) != 2 || data.Items[0].Value != "Meeting" || data.Items[1].Source != "sonarr" || data.Items[0].Label != tc.day || data.Items[1].Label != tc.day {
			t.Errorf("%+v: got %+v, %v", tc, data.Items, err)
		}
	}
}

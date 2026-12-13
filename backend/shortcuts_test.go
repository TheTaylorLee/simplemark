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
	"sync/atomic"
	"testing"
)

func TestShortcutValidation(t *testing.T) {
	shortcut := WidgetConfig{Type: "shortcut", Name: "Example", Href: "https://example.com", Width: 1, Height: 1, Options: map[string]string{"show_text": "true"}}
	if err := validateWidgetConfig(shortcut); err != nil {
		t.Fatal(err)
	}
	for _, href := range []string{"", "javascript:alert(1)", "https://user:pass@example.com"} {
		shortcut.Href = href
		if err := validateWidgetConfig(shortcut); err == nil {
			t.Errorf("accepted shortcut href %q", href)
		}
	}
	shortcut.Href = "https://example.com"
	for _, alignment := range []string{"auto", "left", "center", "right"} {
		shortcut.Options["alignment"] = alignment
		if err := validateWidgetConfig(shortcut); err != nil {
			t.Errorf("alignment %q: %v", alignment, err)
		}
	}
	shortcut.Options["alignment"] = "top"
	if err := validateWidgetConfig(shortcut); err == nil {
		t.Fatal("accepted invalid alignment")
	}
	delete(shortcut.Options, "alignment")
	shortcut.Options["show_text"] = "yes"
	if err := validateWidgetConfig(shortcut); err == nil {
		t.Fatal("accepted invalid show_text value")
	}
}

func TestShortcutSizeLimitsAndStoredNormalization(t *testing.T) {
	shortcut := WidgetConfig{Type: "shortcut", Name: "Example", Href: "https://example.com", Width: 8, Height: 6}
	if err := validateWidgetConfig(shortcut); err != nil {
		t.Fatalf("maximum shortcut size rejected: %v", err)
	}
	for _, size := range [][2]int{{9, 6}, {8, 7}, {0, 1}, {1, 0}} {
		invalid := shortcut
		invalid.Width, invalid.Height = size[0], size[1]
		if err := validateWidgetConfig(invalid); err == nil {
			t.Errorf("accepted shortcut size %v", size)
		}
	}
	widget := WidgetConfig{Type: "feed", Name: "Feed", Width: 5, Height: 4, Options: map[string]string{"endpoint": "https://example.com"}}
	if err := validateWidgetConfig(widget); err == nil {
		t.Fatal("accepted oversized service widget")
	}
	state := defaultState()
	if err := saveWidgetConfigs(&state, []WidgetConfig{shortcut, widget}); err != nil {
		t.Fatal(err)
	}
	if err := normalizeStoredWidgetConfigs(&state); err != nil {
		t.Fatal(err)
	}
	saved, err := widgetConfigs(state)
	if err != nil {
		t.Fatal(err)
	}
	if saved[0].Width != 8 || saved[0].Height != 6 || saved[1].Width != 4 || saved[1].Height != 1 {
		t.Fatalf("unexpected normalized sizes: %+v", saved)
	}
}

func TestDeleteShortcutPreservesMixedWidgetOrderAndSides(t *testing.T) {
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
	widgets := []WidgetConfig{
		{ID: "last-widget", Type: "feed", Page: 0, Side: "left", SortOrder: 3},
		{ID: "removed", Type: "shortcut", Page: 0, Side: "left", SortOrder: 1},
		{ID: "other-page-last", Type: "feed", Page: 1, SortOrder: 1},
		{ID: "middle-widget", Type: "feed", Page: 0, SortOrder: 2},
		{ID: "first-shortcut", Type: "shortcut", Page: 0, Side: "left", SortOrder: 0},
		{ID: "other-page-first", Type: "shortcut", Page: 1, SortOrder: 0},
	}
	if err := appStore.Update(func(state *AppState) error {
		return saveWidgetConfigs(state, widgets)
	}); err != nil {
		t.Fatal(err)
	}
	response := httptest.NewRecorder()
	widgetHandler(response, httptest.NewRequest(http.MethodDelete, "/api/widgets/removed", nil))
	if response.Code != http.StatusNoContent {
		t.Fatalf("delete shortcut: %d %s", response.Code, response.Body.String())
	}
	saved, err := widgetConfigs(appStore.Snapshot())
	if err != nil {
		t.Fatal(err)
	}
	byID := make(map[string]WidgetConfig, len(saved))
	for _, widget := range saved {
		byID[widget.ID] = widget
	}
	for id, order := range map[string]int{
		"first-shortcut": 0, "middle-widget": 1, "last-widget": 2,
		"other-page-first": 0, "other-page-last": 1,
	} {
		widget, ok := byID[id]
		if !ok || widget.SortOrder != order {
			t.Errorf("%s: got %+v, want order %d", id, widget, order)
		}
	}
	if _, ok := byID["removed"]; ok {
		t.Fatal("shortcut was not deleted")
	}
	if byID["middle-widget"].Side != "left" {
		t.Errorf("legacy widget changed sides after deletion: %+v", byID["middle-widget"])
	}
}

func TestWidgetFourthAdditionalPageCanBeCreatedAndReordered(t *testing.T) {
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

	response := httptest.NewRecorder()
	widgetConfigsHandler(response, httptest.NewRequest(http.MethodPost, "/api/widgets",
		strings.NewReader(`{"type":"shortcut","name":"Example","href":"https://example.com","page":4,"width":1,"height":1}`)))
	if response.Code != http.StatusCreated {
		t.Fatalf("create widget on page 3: %d %s", response.Code, response.Body.String())
	}
	var widget WidgetConfig
	if err := json.Unmarshal(response.Body.Bytes(), &widget); err != nil {
		t.Fatal(err)
	}
	response = httptest.NewRecorder()
	widgetReorderHandler(response, httptest.NewRequest(http.MethodPost, "/api/widgets/reorder",
		strings.NewReader(fmt.Sprintf(`{"page":4,"ids":[%q]}`, widget.ID))))
	if response.Code != http.StatusOK {
		t.Fatalf("reorder widgets on page 3: %d %s", response.Code, response.Body.String())
	}
}

func TestShortcutIconAndWidgetOrdering(t *testing.T) {
	var requests atomic.Int32
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if r.URL.Path == "/favicon.svg" {
			w.Header().Set("Content-Type", "image/svg+xml")
			fmt.Fprint(w, `<svg xmlns="http://www.w3.org/2000/svg"></svg>`)
			return
		}

		fmt.Fprint(w, `<link rel="icon" href="/favicon.svg">`)
	}))
	defer site.Close()

	oldStore, oldDir := appStore, widgetIconDir
	store, err := openStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	appStore, widgetIconDir = store, t.TempDir()
	t.Cleanup(func() {
		_ = store.db.Close()
		appStore, widgetIconDir = oldStore, oldDir
	})
	shortcut := WidgetConfig{Type: "shortcut", Name: "Example", Href: site.URL, Width: 1, Height: 1, Options: map[string]string{"show_text": "true", "alignment": "right"}}
	payload, _ := json.Marshal(shortcut)
	response := httptest.NewRecorder()
	widgetConfigsHandler(response, httptest.NewRequest(http.MethodPost, "/api/widgets", bytes.NewReader(payload)))
	if response.Code != http.StatusCreated {
		t.Fatalf("create shortcut: %d %s", response.Code, response.Body.String())
	}
	if err := json.Unmarshal(response.Body.Bytes(), &shortcut); err != nil {
		t.Fatal(err)
	}
	service := WidgetConfig{ID: "service", Type: "seerr", Name: "Service", Page: 0, SortOrder: 1}
	if err := appStore.Update(func(state *AppState) error {
		return saveWidgetConfigs(state, []WidgetConfig{shortcut, service})
	}); err != nil {
		t.Fatal(err)
	}
	response = httptest.NewRecorder()
	order := fmt.Sprintf(`{"page":0,"ids":["service",%q]}`, shortcut.ID)
	widgetReorderHandler(response, httptest.NewRequest(http.MethodPost, "/api/widgets/reorder", strings.NewReader(order)))
	if response.Code != http.StatusOK {
		t.Fatalf("reorder: %d %s", response.Code, response.Body.String())
	}
	saved, err := widgetConfigs(appStore.Snapshot())
	if err != nil || saved[0].SortOrder != 1 || saved[1].SortOrder != 0 || saved[0].Options["show_text"] != "true" || saved[0].Options["alignment"] != "right" {
		t.Fatalf("incorrect saved order or shortcut options: %+v, %v", saved, err)
	}

	getIcon := func() *httptest.ResponseRecorder {
		response := httptest.NewRecorder()
		widgetIconHandler(response, httptest.NewRequest(http.MethodGet, "/api/widgets/"+shortcut.ID+"/icon", nil), shortcut.ID)
		return response
	}
	for i := 0; i < 2; i++ {
		response := getIcon()
		if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), "<svg") {
			t.Fatalf("favicon response: %d %s", response.Code, response.Body.String())
		}
		if response.Header().Get("X-Content-Type-Options") != "nosniff" || !strings.Contains(response.Header().Get("Content-Security-Policy"), "sandbox") {
			t.Fatalf("shortcut favicon was not isolated: %v", response.Header())
		}
	}
	if requests.Load() != 2 {
		t.Fatalf("expected one page and one icon request, got %d", requests.Load())
	}
	customName := strings.Repeat("a", 24) + ".svg"
	customPath, err := widgetCustomIconPath(customName)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(customPath), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(customPath, []byte(`<svg>custom</svg>`), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := setWidgetCustomIcon(shortcut.ID, customName); err != nil {
		t.Fatal(err)
	}
	if response := getIcon(); response.Code != http.StatusOK || response.Body.String() != `<svg>custom</svg>` {
		t.Fatalf("custom icon not served: %d %s", response.Code, response.Body.String())
	}
	response = httptest.NewRecorder()
	widgetIconHandler(response, httptest.NewRequest(http.MethodDelete, "/api/widgets/"+shortcut.ID+"/icon", nil), shortcut.ID)
	if response.Code != http.StatusNoContent || getIcon().Code != http.StatusOK || requests.Load() != 2 {
		t.Fatal("clearing custom icon did not restore cached favicon")
	}
}

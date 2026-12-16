package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func TestWidgetSectionPlacementAndDeletion(t *testing.T) {
	for _, contents := range []string{"keep", "delete"} {
		t.Run(contents, func(t *testing.T) {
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
			initial := []WidgetConfig{
				{ID: "before", Type: "shortcut", Name: "Before", Page: 0, Side: "left", SortOrder: 0},
				{ID: "section", Type: "section", Name: "Section", Page: 0, Side: "left", SortOrder: 1},
				{ID: "after", Type: "shortcut", Name: "After", Page: 0, Side: "left", SortOrder: 2},
				{ID: "child", Type: "shortcut", Name: "Child", Page: 0, Side: "right", SortOrder: 3},
				{ID: "other", Type: "shortcut", Name: "Other", Page: 1, SortOrder: 0},
			}
			if err := appStore.Update(func(state *AppState) error { return saveWidgetConfigs(state, initial) }); err != nil {
				t.Fatal(err)
			}
			move := func(payload string, want int) {
				t.Helper()
				response := httptest.NewRecorder()
				widgetHandler(response, httptest.NewRequest(http.MethodPost, "/api/widgets/move", strings.NewReader(payload)))
				if response.Code != want {
					t.Fatalf("move %s: %d %s", payload, response.Code, response.Body.String())
				}
			}
			move(`{"id":"child","page":0,"side":"left","sectionId":"section","position":0}`, http.StatusOK)
			move(`{"id":"child","page":0,"side":"left","position":0}`, http.StatusOK)
			move(`{"id":"child","page":0,"side":"left","sectionId":"section","position":0}`, http.StatusOK)
			move(`{"id":"section","page":0,"side":"left","sectionId":"section","position":0}`, http.StatusBadRequest)
			move(`{"id":"after","page":1,"side":"","sectionId":"section","position":0}`, http.StatusBadRequest)
			move(`{"id":"section","page":1,"side":"","position":0}`, http.StatusOK)
			saved, err := widgetConfigs(appStore.Snapshot())
			if err != nil {
				t.Fatal(err)
			}
			byID := make(map[string]WidgetConfig)
			for _, widget := range saved {
				byID[widget.ID] = widget
			}
			if byID["child"].SectionID != "section" || byID["child"].Page != 1 || byID["child"].Side != "" {
				t.Fatalf("moving section did not move its child: %+v", byID["child"])
			}
			if byID["section"].SortOrder >= byID["other"].SortOrder {
				t.Fatalf("section was not placed before the other item: %+v", saved)
			}
			response := httptest.NewRecorder()
			widgetHandler(response, httptest.NewRequest(http.MethodDelete, "/api/widgets/section", nil))
			if response.Code != http.StatusBadRequest {
				t.Fatalf("deletion without a choice: %d", response.Code)
			}
			response = httptest.NewRecorder()
			widgetHandler(response, httptest.NewRequest(http.MethodDelete, "/api/widgets/section?contents="+contents, nil))
			if response.Code != http.StatusNoContent {
				t.Fatalf("delete section: %d %s", response.Code, response.Body.String())
			}
			saved, err = widgetConfigs(appStore.Snapshot())
			if err != nil {
				t.Fatal(err)
			}
			byID = make(map[string]WidgetConfig)
			for _, widget := range saved {
				byID[widget.ID] = widget
			}
			if _, exists := byID["section"]; exists {
				t.Fatal("section was not deleted")
			}
			child, exists := byID["child"]
			if contents == "delete" && exists {
				t.Fatal("child was not deleted")
			}
			if contents == "keep" && (!exists || child.SectionID != "" || child.Page != 1 || child.SortOrder >= byID["other"].SortOrder) {
				t.Fatalf("child was not retained at the section's position: %+v", saved)
			}
		})
	}
}

func TestHomeBottomWidgetPlacement(t *testing.T) {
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
	initial := []WidgetConfig{
		{ID: "section", Type: "section", Name: "Bottom", Page: 0, Side: "left", Width: 4, Height: 1},
		{ID: "child", Type: "shortcut", Name: "Shortcut", Href: "https://example.com", Page: 0, Side: "left", SectionID: "section", Width: 1, Height: 1},
	}
	if err := appStore.Update(func(state *AppState) error { return saveWidgetConfigs(state, initial) }); err != nil {
		t.Fatal(err)
	}
	move := func(payload string, want int) {
		t.Helper()
		response := httptest.NewRecorder()
		widgetHandler(response, httptest.NewRequest(http.MethodPost, "/api/widgets/move", strings.NewReader(payload)))
		if response.Code != want {
			t.Fatalf("move %s: %d %s", payload, response.Code, response.Body.String())
		}
	}
	move(`{"id":"section","page":0,"side":"bottom","position":0}`, http.StatusOK)
	move(`{"id":"child","page":0,"side":"bottom","sectionId":"section","position":0}`, http.StatusOK)
	move(`{"id":"child","page":1,"side":"bottom","position":0}`, http.StatusBadRequest)
	saved, err := widgetConfigs(appStore.Snapshot())
	if err != nil {
		t.Fatal(err)
	}
	for _, widget := range saved {
		if widget.Side != "bottom" || widget.Page != 0 {
			t.Fatalf("widget did not retain bottom Home placement: %+v", widget)
		}
		if err := validateWidgetConfig(widget); err != nil {
			t.Fatalf("valid bottom placement failed config validation: %v", err)
		}
	}
}

func TestDockerWidgetsMoveBetweenColumns(t *testing.T) {
	setupAuthTestStore(t)
	initial := []WidgetConfig{
		{ID: "section", Type: "section", Page: dockerWidgetPage, SortOrder: 0},
		{ID: "child", Type: "shortcut", Page: dockerWidgetPage, SortOrder: 1, SectionID: "section"},
		{ID: "right", Type: "shortcut", Page: dockerWidgetPage, Side: "right", SortOrder: 2},
		{ID: "left", Type: "shortcut", Page: dockerWidgetPage, Side: "left", SortOrder: 3},
	}
	if err := appStore.Update(func(state *AppState) error { return saveWidgetConfigs(state, initial) }); err != nil {
		t.Fatal(err)
	}
	move := func(id, side, section string, status int) {
		t.Helper()
		body := fmt.Sprintf(`{"id":%q,"page":%d,"side":%q,"sectionId":%q,"position":0}`, id, dockerWidgetPage, side, section)
		response := httptest.NewRecorder()
		widgetMoveHandler(response, httptest.NewRequest(http.MethodPost, "/api/widgets/move", strings.NewReader(body)))
		if response.Code != status {
			t.Fatalf("move %s: %d %s", id, response.Code, response.Body.String())
		}
	}
	move("section", "right", "", http.StatusOK)
	move("left", "right", "section", http.StatusOK)
	move("right", "bottom", "", http.StatusBadRequest)
	saved, err := widgetConfigs(appStore.Snapshot())
	if err != nil {
		t.Fatal(err)
	}
	byID := make(map[string]WidgetConfig)
	for _, widget := range saved {
		byID[widget.ID] = widget
	}
	if byID["section"].Side != "right" || byID["section"].SortOrder >= byID["right"].SortOrder ||
		byID["child"].Side != "right" || byID["child"].SectionID != "section" ||
		byID["left"].Side != "right" || byID["left"].SectionID != "section" {
		t.Fatalf("sidebar order or section placement was lost: %#v", byID)
	}
}

func TestWidgetSectionEditMovesContentsBetweenPages(t *testing.T) {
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
	initial := []WidgetConfig{
		{ID: "section", Type: "section", Name: "Section", Page: 0, Side: "right", SortOrder: 0, Width: 4, Height: 1, CustomIcon: "section.svg"},
		{ID: "widget", Type: "feed", Name: "Feed", Page: 0, Side: "right", SectionID: "section", SortOrder: 1},
		{ID: "shortcut", Type: "shortcut", Name: "Shortcut", Page: 0, Side: "right", SectionID: "section", SortOrder: 2},
		{ID: "home", Type: "shortcut", Name: "Home", Page: 0, Side: "left", SortOrder: 3},
		{ID: "destination", Type: "shortcut", Name: "Destination", Page: 2, SortOrder: 0},
	}
	if err := appStore.Update(func(state *AppState) error { return saveWidgetConfigs(state, initial) }); err != nil {
		t.Fatal(err)
	}
	move := func(page int, side string, want int) map[string]WidgetConfig {
		t.Helper()
		body := fmt.Sprintf(`{"type":"section","name":"Edited","page":%d,"side":%q,"width":3,"height":1,"collapsed":true}`, page, side)
		response := httptest.NewRecorder()
		widgetHandler(response, httptest.NewRequest(http.MethodPut, "/api/widgets/section", strings.NewReader(body)))
		if response.Code != want {
			t.Fatalf("edit section: %d %s", response.Code, response.Body.String())
		}
		saved, err := widgetConfigs(appStore.Snapshot())
		if err != nil {
			t.Fatal(err)
		}
		result := make(map[string]WidgetConfig)
		for _, widget := range saved {
			result[widget.ID] = widget
		}
		return result
	}
	saved := move(2, "", http.StatusOK)
	for _, id := range []string{"section", "widget", "shortcut"} {
		if saved[id].Page != 2 || saved[id].Side != "" {
			t.Fatalf("%s did not move to the destination: %+v", id, saved[id])
		}
	}
	if saved["widget"].SectionID != "section" || saved["shortcut"].SectionID != "section" ||
		saved["widget"].SortOrder >= saved["shortcut"].SortOrder || saved["section"].SortOrder <= saved["destination"].SortOrder {
		t.Fatalf("section membership or order changed: %+v", saved)
	}
	if saved["section"].CustomIcon != "section.svg" || !saved["section"].Collapsed || saved["section"].Width != 3 ||
		saved["home"].Page != 0 || saved["destination"].Page != 2 {
		t.Fatalf("section properties or unrelated items changed: %+v", saved)
	}
	saved = move(dockerWidgetPage+1, "", http.StatusBadRequest)
	if saved["section"].Page != 2 || saved["widget"].Page != 2 || saved["shortcut"].Page != 2 {
		t.Fatalf("invalid edit partially moved the section: %+v", saved)
	}
	saved = move(dockerWidgetPage, "", http.StatusOK)
	for _, id := range []string{"section", "widget", "shortcut"} {
		if saved[id].Page != dockerWidgetPage {
			t.Fatalf("%s did not move to Docker: %+v", id, saved[id])
		}
	}
	saved = move(0, "left", http.StatusOK)
	for _, id := range []string{"section", "widget", "shortcut"} {
		if saved[id].Page != 0 || saved[id].Side != "left" {
			t.Fatalf("%s did not move back to Home: %+v", id, saved[id])
		}
	}
	if saved["widget"].SectionID != "section" || saved["shortcut"].SectionID != "section" ||
		saved["widget"].SortOrder >= saved["shortcut"].SortOrder {
		t.Fatalf("section membership or child order changed on return: %+v", saved)
	}
}

func TestWidgetSectionCustomIconLifecycle(t *testing.T) {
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
	section := WidgetConfig{ID: "section", Type: "section", Name: "Services", Width: 4, Height: 1}
	if err := appStore.Update(func(state *AppState) error {
		return saveWidgetConfigs(state, []WidgetConfig{section})
	}); err != nil {
		t.Fatal(err)
	}
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	file, err := form.CreateFormFile("file", "icon.svg")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := file.Write([]byte(`<svg xmlns="http://www.w3.org/2000/svg"></svg>`)); err != nil {
		t.Fatal(err)
	}
	if err := form.Close(); err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodPost, "/api/widgets/section/icon", &body)
	request.Header.Set("Content-Type", form.FormDataContentType())
	response := httptest.NewRecorder()
	widgetHandler(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("upload section icon: %d %s", response.Code, response.Body.String())
	}
	saved, err := widgetConfigs(appStore.Snapshot())
	if err != nil || len(saved) != 1 || saved[0].CustomIcon == "" {
		t.Fatalf("section icon not persisted: %+v %v", saved, err)
	}
	iconPath, err := widgetCustomIconPath(saved[0].CustomIcon)
	if err != nil {
		t.Fatal(err)
	}
	response = httptest.NewRecorder()
	widgetHandler(response, httptest.NewRequest(http.MethodGet, "/api/widgets/section/icon", nil))
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), "<svg") ||
		!strings.Contains(response.Header().Get("Content-Security-Policy"), "sandbox") {
		t.Fatalf("section icon not safely served: %d %v", response.Code, response.Header())
	}
	response = httptest.NewRecorder()
	widgetHandler(response, httptest.NewRequest(http.MethodDelete, "/api/widgets/section/icon", nil))
	if response.Code != http.StatusNoContent {
		t.Fatalf("clear section icon: %d %s", response.Code, response.Body.String())
	}
	saved, err = widgetConfigs(appStore.Snapshot())
	if err != nil || len(saved) != 1 || saved[0].CustomIcon != "" {
		t.Fatalf("section icon not cleared: %+v %v", saved, err)
	}
	if _, err := os.Stat(iconPath); !os.IsNotExist(err) {
		t.Fatalf("section icon file not removed: %v", err)
	}
}

func TestWidgetSectionPersistenceAndValidation(t *testing.T) {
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
		strings.NewReader(`{"type":"section","name":"Services","icon":"🔧","page":0,"side":"left","width":2,"height":1,"collapsed":true}`)))
	if response.Code != http.StatusCreated {
		t.Fatalf("create section: %d %s", response.Code, response.Body.String())
	}
	var section WidgetConfig
	if err := json.Unmarshal(response.Body.Bytes(), &section); err != nil {
		t.Fatal(err)
	}
	saved, err := widgetConfigs(appStore.Snapshot())
	if err != nil || len(saved) != 1 || !saved[0].Collapsed || saved[0].Name != "Services" || saved[0].Icon != "🔧" || saved[0].Width != 2 {
		t.Fatalf("section was not persisted: %+v %v", saved, err)
	}
	section.Collapsed = false
	section.Name = "Renamed"
	section.Icon = ""
	section.Width = 3
	payload, err := json.Marshal(section)
	if err != nil {
		t.Fatal(err)
	}
	response = httptest.NewRecorder()
	widgetHandler(response, httptest.NewRequest(http.MethodPut, "/api/widgets/"+section.ID, strings.NewReader(string(payload))))
	if response.Code != http.StatusOK {
		t.Fatalf("update section: %d %s", response.Code, response.Body.String())
	}
	saved, err = widgetConfigs(appStore.Snapshot())
	if err != nil || len(saved) != 1 || saved[0].Collapsed || saved[0].Name != "Renamed" || saved[0].Icon != "" || saved[0].Width != 3 {
		t.Fatalf("section update was not persisted: %+v %v", saved, err)
	}
	section.Width = 5
	payload, err = json.Marshal(section)
	if err != nil {
		t.Fatal(err)
	}
	response = httptest.NewRecorder()
	widgetHandler(response, httptest.NewRequest(http.MethodPut, "/api/widgets/"+section.ID, strings.NewReader(string(payload))))
	if response.Code != http.StatusBadRequest {
		t.Fatalf("accepted invalid section width: %d %s", response.Code, response.Body.String())
	}
	response = httptest.NewRecorder()
	body := fmt.Sprintf(`{"type":"shortcut","name":"Link","href":"https://example.com","page":0,"side":"right","sectionId":%q,"width":1,"height":1}`, section.ID)
	widgetConfigsHandler(response, httptest.NewRequest(http.MethodPost, "/api/widgets", strings.NewReader(body)))
	if response.Code != http.StatusBadRequest {
		t.Fatalf("accepted section on different side: %d %s", response.Code, response.Body.String())
	}
}

func TestCloneWidgetSection(t *testing.T) {
	backupTestStore(t)
	setupCredentials(t, "tester", "section-password")
	oldDir := widgetIconDir
	widgetIconDir = t.TempDir()
	t.Cleanup(func() { widgetIconDir = oldDir })
	filename := "0123456789abcdef01234567.svg"
	path, err := widgetCustomIconPath(filename)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(widgetIconDir+"/custom", 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, defaultWidgetIcon, 0644); err != nil {
		t.Fatal(err)
	}
	initial := []WidgetConfig{
		{ID: "tools", Type: "section", Name: "Tools", Side: "right", Width: 2, Height: 1, CustomIcon: filename},
		{ID: "quotes", Type: "stocks", Name: "Quotes", Side: "right", Width: 3, Height: 2, SectionID: "tools", SortOrder: 1, Options: map[string]string{"symbol": "ABC", "api_key": "private-test-key"}},
		{ID: "link", Type: "shortcut", Name: "Link", Side: "right", SectionID: "tools", Href: "https://example.com", Width: 1, Height: 1, CustomIcon: filename},
		{ID: "outside", Type: "shortcut", Name: "Outside", Href: "https://example.com", Width: 1, Height: 1},
	}
	if err := appStore.Update(func(state *AppState) error { return saveWidgetConfigs(state, initial) }); err != nil {
		t.Fatal(err)
	}
	clone := func() *httptest.ResponseRecorder {
		response := httptest.NewRecorder()
		widgetConfigsHandler(response, httptest.NewRequest(http.MethodPost, "/api/widgets?cloneFrom=tools", strings.NewReader(`{"type":"section","name":"Copy","width":2,"height":1,"page":3,"collapsed":true}`)))
		return response
	}
	response := clone()
	if response.Code != http.StatusCreated || strings.Contains(response.Body.String(), "private-test-key") {
		t.Fatalf("clone response failed: %d", response.Code)
	}
	state := appStore.Snapshot()
	saved, err := widgetConfigs(state)
	if err != nil || len(saved) != 7 {
		t.Fatalf("clone result: %d widgets, %v", len(saved), err)
	}
	section, stock, link := saved[4], saved[5], saved[6]
	if section.ID == "tools" || section.Name != "Copy" || !section.Collapsed || stock.ID == "quotes" || link.ID == "link" || stock.SectionID != section.ID || link.SectionID != section.ID || stock.Page != 3 || link.Page != 3 || stock.Side != "" || link.Side != "" || stock.SortOrder != 1 || link.SortOrder != 0 || stock.Height != 2 || link.Href != initial[2].Href {
		t.Fatal("incorrect clone placement or contents")
	}
	if strings.Contains(state.Settings[widgetSettingsKey], "private-test-key") || stock.Options["api_key"] != "private-test-key" || saved[1].Options["api_key"] != "private-test-key" || saved[1].SectionID != "tools" {
		t.Fatal("credential round trip or source failed")
	}
	if link.CustomIcon == section.CustomIcon {
		t.Fatal("shared icon")
	}
	for _, icon := range []string{link.CustomIcon, section.CustomIcon} {
		copyPath, err := widgetCustomIconPath(icon)
		if err != nil || copyPath == path {
			t.Fatal("expected independent icon")
		}
		data, err := os.ReadFile(copyPath)
		if err != nil || !bytes.Equal(data, defaultWidgetIcon) {
			t.Fatal("icon copy failed")
		}
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if clone().Code == http.StatusCreated || appStore.Snapshot().Settings[widgetSettingsKey] != state.Settings[widgetSettingsKey] {
		t.Fatal("saved partial clone after icon failure")
	}
}

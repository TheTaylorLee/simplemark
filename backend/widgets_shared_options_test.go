package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
)

func TestCustomAPIRequestMappingsAndFormats(t *testing.T) {
	if got := formatWidgetValue(json.Number("1600"), "float", map[string]any{
		"scale": "1/1000", "suffix": " kW",
	}); got != "1.60 kW" {
		t.Fatalf("unexpected float format: %q", got)
	}

	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.Method != http.MethodPost || request.Header.Get("X-Widget-Test") != "present" {
			http.Error(writer, "unexpected request", http.StatusBadRequest)
			return
		}
		username, password, ok := request.BasicAuth()
		if !ok || username != "reader" || password != "secret" {
			http.Error(writer, "missing basic auth", http.StatusUnauthorized)
			return
		}
		body, err := io.ReadAll(request.Body)
		if err != nil || string(body) != `{"query":"status"}` {
			http.Error(writer, "unexpected request body", http.StatusBadRequest)
			return
		}
		_, _ = io.WriteString(writer, `{"power":1600,"status":1,"items":[{"name":"Alpha"}]}`)
	}))
	defer server.Close()

	widget := WidgetConfig{
		ID: "custom", Name: "Custom API", Type: "customapi", Width: 4, Height: 1,
		Options: map[string]string{
			"endpoint": server.URL, "method": "POST", "username": "reader", "password": "secret",
			"headers": `{"X-Widget-Test":"present"}`, "request_body": `{"query":"status"}`,
			"display": "block", "refresh_interval": "10000",
		},
		Fields: []WidgetField{
			{Label: "Power", Path: "power", Format: "float", Options: map[string]any{
				"scale": "1/1000", "suffix": " kW",
				"additionalField": map[string]any{"field": "items[0].name"},
			}},
			{Label: "State", Path: "status", Options: map[string]any{
				"remap": []any{map[string]any{"value": json.Number("1"), "to": "Online"}},
			}},
		},
	}
	if err := validateWidgetConfig(widget); err != nil {
		t.Fatalf("valid Custom API config rejected: %v", err)
	}
	data, err := fetchWidgetData(httptest.NewRequest(http.MethodGet, "/", nil), widget)
	if err != nil {
		t.Fatal(err)
	}
	want := []WidgetValue{
		{Label: "Power", Value: "1.60 kW", Additional: "Alpha"},
		{Label: "State", Value: "Online"},
	}
	if !reflect.DeepEqual(data.Fields, want) {
		t.Fatalf("unexpected Custom API fields: got %#v, want %#v", data.Fields, want)
	}
}

func TestLegacyCustomAPIRefreshIntervalRemainsEditable(t *testing.T) {
	setupAuthTestStore(t)
	setupCredentials(t, "admin", "password")
	for _, option := range widgetDefinitionByType["customapi"].Options {
		if option.Name == "refresh_interval" {
			t.Fatal("legacy refresh interval should not appear in the Custom API editor")
		}
	}
	widget := WidgetConfig{
		ID: "custom", Name: "Custom", Type: "customapi", Width: 4, Height: 1,
		Options: map[string]string{"endpoint": "https://example.test", "refresh_interval": "12000"},
	}
	if err := appStore.Update(func(state *AppState) error {
		return saveWidgetConfigs(state, []WidgetConfig{widget})
	}); err != nil {
		t.Fatal(err)
	}
	stored, err := widgetConfigs(appStore.Snapshot())
	if err != nil || len(stored) != 1 {
		t.Fatalf("loading legacy widget failed: %+v %v", stored, err)
	}
	input := sanitizedWidget(stored[0])
	input.Width = 2
	payload, err := json.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}
	response := httptest.NewRecorder()
	widgetHandler(response, httptest.NewRequest(http.MethodPut, "/api/widgets/custom", bytes.NewReader(payload)))
	if response.Code != http.StatusOK {
		t.Fatalf("editing legacy widget failed: %d %s", response.Code, response.Body.String())
	}
	saved, err := widgetConfigs(appStore.Snapshot())
	if err != nil || len(saved) != 1 || saved[0].Width != 2 || saved[0].Options["endpoint"] != "https://example.test" ||
		saved[0].Options["refresh_interval"] != "12000" {
		t.Fatalf("legacy widget data was not preserved: %+v %v", saved, err)
	}
}

func TestCustomAPIDynamicListAndSafeTarget(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		_, _ = io.WriteString(writer, `{"entries":[{"id":"one","name":"First","state":"Ready"},{"id":"two","name":"Second","state":"Busy"}]}`)
	}))
	defer server.Close()
	widget := WidgetConfig{
		ID: "custom-list", Name: "API list", Type: "customapi", Width: 4, Height: 1,
		Options: map[string]string{
			"endpoint": server.URL, "display": "dynamic-list", "items_path": "entries",
			"name_path": "name", "label_path": "state", "target": "https://service.test/item/{id}",
			"list_limit": "1",
		},
	}
	if err := validateWidgetConfig(widget); err != nil {
		t.Fatalf("valid Custom API dynamic list rejected: %v", err)
	}
	data, err := fetchWidgetData(httptest.NewRequest(http.MethodGet, "/", nil), widget)
	if err != nil {
		t.Fatal(err)
	}
	if len(data.Items) != 1 || data.Items[0].Label != "First" ||
		data.Items[0].Value != "Ready" || data.Items[0].Href != "https://service.test/item/one" {
		t.Fatalf("unexpected dynamic-list values: %#v", data.Items)
	}
	if unsafe := customAPITarget("javascript:alert({id})", map[string]any{"id": "bad"}); unsafe != "" {
		t.Fatalf("unsafe target was accepted: %q", unsafe)
	}
}

func TestHomeAssistantCustomStateAndTemplate(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.Header.Get("Authorization") != "Bearer ha-token" {
			http.Error(writer, "missing Home Assistant token", http.StatusUnauthorized)
			return
		}
		switch request.URL.Path {
		case "/api/states":
			_, _ = io.WriteString(writer, `[{"entity_id":"sensor.temperature","state":"21.2","attributes":{"friendly_name":"Living Room","unit_of_measurement":"°C"}}]`)
		case "/api/template":
			if request.Method != http.MethodPost {
				http.Error(writer, "template API must use POST", http.StatusMethodNotAllowed)
				return
			}
			var body map[string]string
			if err := json.NewDecoder(request.Body).Decode(&body); err != nil || body["template"] != "{{ 7 + 10 }}" {
				http.Error(writer, "unexpected template", http.StatusBadRequest)
				return
			}
			_, _ = io.WriteString(writer, "17")
		default:
			http.NotFound(writer, request)
		}
	}))
	defer server.Close()
	custom, _ := json.Marshal([]homeAssistantCustom{
		{State: "sensor.temperature"},
		{Template: "{{ 7 + 10 }}", Label: "Switch count"},
	})
	widget := WidgetConfig{
		ID: "ha", Name: "Home Assistant", Type: "homeassistant", Width: 4, Height: 1,
		Options: map[string]string{"endpoint": server.URL, "api_key": "ha-token", "custom": string(custom)},
		Fields: []WidgetField{
			{Label: "Custom 1", Path: "custom[0]"},
			{Label: "Custom 2", Path: "custom[1]"},
		},
	}
	if err := validateWidgetConfig(widget); err != nil {
		t.Fatalf("valid Home Assistant config rejected: %v", err)
	}
	data, err := fetchWidgetData(httptest.NewRequest(http.MethodGet, "/", nil), widget)
	if err != nil {
		t.Fatal(err)
	}
	want := []WidgetValue{
		{Label: "Living Room", Value: "21.2 °C"},
		{Label: "Switch count", Value: "17"},
	}
	if !reflect.DeepEqual(data.Fields, want) {
		t.Fatalf("unexpected Home Assistant custom fields: got %#v, want %#v", data.Fields, want)
	}
}

func TestFeedOptionsLimitAndImageDisplay(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		_, _ = fmt.Fprint(writer, `<rss version="2.0"><channel><item><title>First</title><enclosure url="https://cdn.example/one.jpg" type="image/jpeg"/></item><item><title>Second</title></item></channel></rss>`)
	}))
	defer server.Close()
	widget := WidgetConfig{
		ID: "feed", Name: "Feed", Type: "feed", Width: 4, Height: 1,
		Options: map[string]string{
			"endpoint": server.URL, "max_items": "1", "layout": "grid", "images": "true",
		},
	}
	data, err := fetchWidgetData(httptest.NewRequest(http.MethodGet, "/", nil), widget)
	if err != nil {
		t.Fatal(err)
	}
	if data.Layout != "grid" || len(data.Items) != 1 ||
		data.Items[0].Value != "First" || data.Items[0].ImageURL != "https://cdn.example/one.jpg" {
		t.Fatalf("unexpected feed data: %#v", data)
	}
}

func TestPortainerKubernetesCounts(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.Header.Get("X-Api-Key") != "portainer-key" {
			http.Error(writer, "missing Portainer key", http.StatusUnauthorized)
			return
		}
		switch request.URL.Path {
		case "/api/endpoints/12/kubernetes/applications":
			_, _ = io.WriteString(writer, `[{},{}]`)
		case "/api/endpoints/12/kubernetes/services":
			_, _ = io.WriteString(writer, `3`)
		case "/api/endpoints/12/kubernetes/namespaces":
			_, _ = io.WriteString(writer, `{"items":[{},{}]}`)
		default:
			http.NotFound(writer, request)
		}
	}))
	defer server.Close()
	widget := WidgetConfig{
		ID: "portainer", Name: "Portainer", Type: "portainer", Width: 4, Height: 1,
		Options: map[string]string{
			"endpoint": server.URL, "environment_id": "12", "api_key": "portainer-key", "kubernetes": "true",
		},
		Fields: []WidgetField{
			{Label: "Applications", Path: "applications"},
			{Label: "Services", Path: "services"},
			{Label: "Namespaces", Path: "namespaces"},
		},
	}
	data, err := fetchWidgetData(httptest.NewRequest(http.MethodGet, "/", nil), widget)
	if err != nil {
		t.Fatal(err)
	}
	want := []WidgetValue{
		{Label: "Applications", Value: "2"},
		{Label: "Services", Value: "3"},
		{Label: "Namespaces", Value: "2"},
	}
	if !reflect.DeepEqual(data.Fields, want) {
		t.Fatalf("unexpected Portainer Kubernetes counts: got %#v, want %#v", data.Fields, want)
	}
}

func TestJellyfinMediaControlRequiresActiveSession(t *testing.T) {
	commandRequests := 0
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.Header.Get("X-Emby-Token") != "media-key" {
			http.Error(writer, "missing media token", http.StatusUnauthorized)
			return
		}
		switch {
		case request.Method == http.MethodGet && request.URL.Path == "/emby/Sessions":
			_, _ = io.WriteString(writer, `[{"Id":"session-1"}]`)
		case request.Method == http.MethodPost && request.URL.Path == "/emby/Sessions/session-1/Playing/Pause":
			commandRequests++
			writer.WriteHeader(http.StatusNoContent)
		default:
			http.NotFound(writer, request)
		}
	}))
	defer server.Close()
	store, err := openStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	oldStore := appStore
	appStore = store
	t.Cleanup(func() {
		appStore = oldStore
		_ = store.db.Close()
	})
	widget := WidgetConfig{
		ID: "media", Name: "Jellyfin", Type: "jellyfin", Width: 4, Height: 1,
		Options: map[string]string{
			"endpoint": server.URL, "api_key": "media-key", "enable_media_control": "true",
		},
	}
	if err := appStore.Update(func(state *AppState) error {
		return saveWidgetConfigs(state, []WidgetConfig{widget})
	}); err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodPost, "/api/widgets/media/control", bytes.NewBufferString(
		`{"sessionId":"session-1","command":"Pause"}`,
	))
	recorder := httptest.NewRecorder()
	widgetHandler(recorder, request)
	if recorder.Code != http.StatusOK || commandRequests != 1 {
		t.Fatalf("control request failed: status=%d body=%s commands=%d", recorder.Code, recorder.Body.String(), commandRequests)
	}
}

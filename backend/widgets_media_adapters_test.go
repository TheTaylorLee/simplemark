package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestPhotoPrismAdapterAppPasswordAndCounts(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/session" || r.Method != http.MethodPost {
			t.Errorf("PhotoPrism request = %s %s", r.Method, r.URL.Path)
		}
		if got := r.Header.Get("Authorization"); got != "Bearer photo-app-password" {
			t.Errorf("Authorization = %q", got)
		}
		var payload map[string]string
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Errorf("decode PhotoPrism request: %v", err)
		}
		if payload["authToken"] != "photo-app-password" || payload["username"] != "" {
			t.Errorf("PhotoPrism login payload = %#v", payload)
		}
		_, _ = fmt.Fprint(w, `{"config":{"count":{"albums":7,"photos":81,"videos":9,"people":4}}}`)
	}))
	defer server.Close()

	widget := WidgetConfig{
		Type: "photoprism", Name: "PhotoPrism",
		Fields: []WidgetField{
			{Label: "Albums", Path: "albums"}, {Label: "Photos", Path: "photos"},
			{Label: "Videos", Path: "videos"}, {Label: "People", Path: "people"},
		},
		Options: map[string]string{"endpoint": server.URL, "password": "photo-app-password"},
	}
	data, err := fetchPhotoPrismAdapterData(context.Background(), widget)
	if err != nil {
		t.Fatalf("fetchPhotoPrismAdapterData returned error: %v", err)
	}
	assertMediaAdapterFieldValues(t, data.Fields, []string{"7", "81", "9", "4"})
}

func TestPhotoPrismAdapterUsernamePasswordAuth(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "" {
			t.Errorf("PhotoPrism login unexpectedly sent Authorization %q", got)
		}
		var payload map[string]string
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Errorf("decode PhotoPrism request: %v", err)
		}
		if payload["username"] != "photo-user" || payload["password"] != "photo-password" {
			t.Errorf("PhotoPrism login payload = %#v", payload)
		}
		_, _ = fmt.Fprint(w, `{"config":{"count":{"albums":3}}}`)
	}))
	defer server.Close()

	data, err := fetchPhotoPrismAdapterData(context.Background(), WidgetConfig{
		Type: "photoprism", Name: "PhotoPrism",
		Fields: []WidgetField{{Label: "Albums", Path: "albums"}},
		Options: map[string]string{
			"endpoint": server.URL, "username": "photo-user", "password": "photo-password",
		},
	})
	if err != nil {
		t.Fatalf("fetchPhotoPrismAdapterData returned error: %v", err)
	}
	assertMediaAdapterFieldValues(t, data.Fields, []string{"3"})
}

func TestKavitaAdapterLoginAndStats(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/Account/login":
			if r.Method != http.MethodPost {
				t.Errorf("Kavita login method = %s, want POST", r.Method)
			}
			var payload map[string]string
			if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
				t.Errorf("decode Kavita login: %v", err)
			}
			if payload["username"] != "reader-admin" || payload["password"] != "reader-password" || payload["apiKey"] != "" {
				t.Errorf("Kavita login payload = %#v", payload)
			}
			_, _ = fmt.Fprint(w, `{"token":"kavita-session-token"}`)
		case "/api/Stats/server/stats":
			if got := r.Header.Get("Authorization"); got != "Bearer kavita-session-token" {
				t.Errorf("Kavita stats Authorization = %q", got)
			}
			_, _ = fmt.Fprint(w, `{"seriesCount":38,"totalFiles":2510}`)
		default:
			t.Errorf("unexpected Kavita path %q", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	widget := WidgetConfig{
		Type: "kavita", Name: "Kavita",
		Fields: []WidgetField{{Label: "Series", Path: "seriesCount"}, {Label: "Files", Path: "totalFiles"}},
		Options: map[string]string{
			"endpoint": server.URL, "username": "reader-admin", "password": "reader-password",
		},
	}
	data, err := fetchKavitaAdapterData(context.Background(), widget)
	if err != nil {
		t.Fatalf("fetchKavitaAdapterData returned error: %v", err)
	}
	assertMediaAdapterFieldValues(t, data.Fields, []string{"38", "2510"})
}

func TestKavitaAdapterAPIKeyLogin(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/Account/login" {
			var payload map[string]string
			if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
				t.Errorf("decode Kavita login: %v", err)
			}
			if payload["apiKey"] != "kavita-api-key" || payload["username"] != "" || payload["password"] != "" {
				t.Errorf("Kavita API-key login payload = %#v", payload)
			}
			_, _ = fmt.Fprint(w, `{"token":"api-key-session-token"}`)
			return
		}
		if r.URL.Path != "/api/Stats/server/stats" {
			t.Errorf("unexpected Kavita path %q", r.URL.Path)
		}
		if got := r.Header.Get("Authorization"); got != "Bearer api-key-session-token" {
			t.Errorf("Kavita stats Authorization = %q", got)
		}
		_, _ = fmt.Fprint(w, `{"seriesCount":5,"totalFiles":70}`)
	}))
	defer server.Close()

	data, err := fetchKavitaAdapterData(context.Background(), WidgetConfig{
		Type: "kavita", Name: "Kavita",
		Fields:  []WidgetField{{Label: "Series", Path: "seriesCount"}, {Label: "Files", Path: "totalFiles"}},
		Options: map[string]string{"endpoint": server.URL, "password": "kavita-api-key"},
	})
	if err != nil {
		t.Fatalf("fetchKavitaAdapterData returned error: %v", err)
	}
	assertMediaAdapterFieldValues(t, data.Fields, []string{"5", "70"})
}

func TestKomgaAdapterV2APIKeyAndMetrics(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("X-API-Key"); got != "komga-api-key" {
			t.Errorf("X-API-Key = %q", got)
		}
		switch r.URL.Path {
		case "/api/v1/libraries":
			if r.Method != http.MethodGet {
				t.Errorf("libraries method = %s, want GET", r.Method)
			}
			_, _ = fmt.Fprint(w, `[{"name":"Books"},{"name":"Unavailable","unavailable":true},{"name":"Comics"}]`)
		case "/api/v1/series/list", "/api/v1/books/list":
			if r.Method != http.MethodPost {
				t.Errorf("%s method = %s, want POST", r.URL.Path, r.Method)
			}
			var payload map[string]any
			if err := json.NewDecoder(r.Body).Decode(&payload); err != nil || len(payload) != 0 {
				t.Errorf("Komga list request body = %#v, error %v", payload, err)
			}
			if strings.HasSuffix(r.URL.Path, "/series/list") {
				_, _ = fmt.Fprint(w, `{"totalElements":23}`)
			} else {
				_, _ = fmt.Fprint(w, `{"totalElements":142}`)
			}
		default:
			t.Errorf("unexpected Komga path %q", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	widget := WidgetConfig{
		Type: "komga", Name: "Komga",
		Fields: []WidgetField{
			{Label: "Libraries", Path: "libraries"}, {Label: "Series", Path: "series"},
			{Label: "Books", Path: "books"},
		},
		Options: map[string]string{"endpoint": server.URL, "password": "komga-api-key", "version": "2"},
	}
	data, err := fetchKomgaAdapterData(context.Background(), widget)
	if err != nil {
		t.Fatalf("fetchKomgaAdapterData returned error: %v", err)
	}
	assertMediaAdapterFieldValues(t, data.Fields, []string{"2", "23", "142"})
}

func TestKomgaAdapterV1BasicAuthAndMetrics(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		username, password, ok := r.BasicAuth()
		if !ok || username != "komga-user" || password != "komga-password" {
			t.Errorf("Komga Basic auth = (%q, %q, %v)", username, password, ok)
		}
		switch r.URL.Path {
		case "/api/v1/libraries":
			_, _ = fmt.Fprint(w, `[{"name":"Library"}]`)
		case "/api/v1/series":
			_, _ = fmt.Fprint(w, `{"totalElements":8}`)
		case "/api/v1/books":
			_, _ = fmt.Fprint(w, `{"totalElements":56}`)
		default:
			t.Errorf("unexpected Komga path %q", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	data, err := fetchKomgaAdapterData(context.Background(), WidgetConfig{
		Type: "komga", Name: "Komga",
		Fields: []WidgetField{{Label: "Libraries", Path: "libraries"}, {Label: "Series", Path: "series"}, {Label: "Books", Path: "books"}},
		Options: map[string]string{
			"endpoint": server.URL, "username": "komga-user", "password": "komga-password", "version": "1",
		},
	})
	if err != nil {
		t.Fatalf("fetchKomgaAdapterData returned error: %v", err)
	}
	assertMediaAdapterFieldValues(t, data.Fields, []string{"1", "8", "56"})
}

func TestNavidromeAdapterSubsonicRequestAndNowPlaying(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/rest/getNowPlaying.view" {
			t.Errorf("Navidrome path = %q", r.URL.Path)
		}
		query := r.URL.Query()
		if query.Get("u") != "music-user" || query.Get("t") != "hashed-token" || query.Get("s") != "random-salt" {
			t.Errorf("Navidrome auth query = %v", query)
		}
		if query.Get("v") != "1.16.1" || query.Get("c") != "simplemark" || query.Get("f") != "json" {
			t.Errorf("Navidrome API query = %v", query)
		}
		_, _ = fmt.Fprint(w, `{"subsonic-response":{"status":"ok","version":"1.16.1","nowPlaying":{"entry":[{"title":"Night Drive","artist":"The Example","album":"After Dark"},{"title":"Blue Hour","artist":"Another Artist","album":"Midnight"}]}}}`)
	}))
	defer server.Close()

	widget := WidgetConfig{
		Type: "navidrome", Name: "Navidrome",
		Fields: []WidgetField{
			{Label: "Now playing", Path: "nowPlaying"}, {Label: "Track", Path: "track"},
			{Label: "Artist", Path: "artist"}, {Label: "Album", Path: "album"},
		},
		Options: map[string]string{
			"endpoint": server.URL, "user": "music-user", "api_key": "hashed-token", "salt": "random-salt",
		},
	}
	data, err := fetchNavidromeAdapterData(context.Background(), widget)
	if err != nil {
		t.Fatalf("fetchNavidromeAdapterData returned error: %v", err)
	}
	assertMediaAdapterFieldValues(t, data.Fields, []string{"2", "Night Drive", "The Example", "After Dark"})
}

func TestMediaAdapterDefinitionsValidateAndStayWithinDefaultFieldLimit(t *testing.T) {
	for _, widgetType := range []string{"photoprism", "kavita", "komga", "navidrome"} {
		definition, ok := widgetDefinitionByType[widgetType]
		if !ok {
			t.Fatalf("no definition registered for %s", widgetType)
		}
		if len(definition.DefaultFields) == 0 || len(definition.DefaultFields) > 4 {
			t.Errorf("%s has %d default fields", widgetType, len(definition.DefaultFields))
		}
		options := map[string]string{"endpoint": "http://example.test"}
		switch widgetType {
		case "photoprism", "kavita":
			options["password"] = "secret"
		case "komga":
			options["password"] = "secret"
			options["version"] = "1"
		case "navidrome":
			options["user"] = "reader"
			options["api_key"] = "token"
			options["salt"] = "salt"
		}
		err := validateWidgetConfig(WidgetConfig{
			Type: widgetType, Name: definition.Name, Width: 4, Height: 1,
			Fields: definition.DefaultFields, Options: options,
		})
		if err != nil {
			t.Errorf("%s options fail widget validation: %v", widgetType, err)
		}
	}
}

func assertMediaAdapterFieldValues(t *testing.T, fields []WidgetValue, want []string) {
	t.Helper()
	if len(fields) != len(want) {
		t.Fatalf("got %d fields, want %d", len(fields), len(want))
	}
	for i := range want {
		if got := strings.TrimSpace(fields[i].Value); got != want[i] {
			t.Errorf("field %d (%s) = %q, want %q", i, fields[i].Label, got, want[i])
		}
	}
}

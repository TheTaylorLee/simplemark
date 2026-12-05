package main

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestChangeDetectionWidgetAdapterUsesAPIKeyAndCountsWatches(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/watch" || r.Method != http.MethodGet {
			t.Errorf("ChangeDetection.io request = %s %s", r.Method, r.URL.Path)
		}
		if got := r.Header.Get("X-API-Key"); got != "watch-api-key" {
			t.Errorf("X-API-Key = %q", got)
		}
		_, _ = fmt.Fprint(w, `{
			"watch-1":{"last_changed":1710000000,"viewed":false},
			"watch-2":{"last_changed":1710000000,"viewed":true},
			"watch-3":{"last_changed":0,"viewed":false}
		}`)
	}))
	defer server.Close()

	widget := WidgetConfig{
		Type: "changedetectionio", Name: "ChangeDetection.io",
		Fields: []WidgetField{
			{Label: "Changes", Path: "diffsDetected"},
			{Label: "Watched", Path: "totalObserved"},
		},
		Options: map[string]string{"endpoint": server.URL, "key": "watch-api-key"},
	}
	data, err := fetchChangeDetectionWidgetData(context.Background(), widget)
	if err != nil {
		t.Fatalf("fetchChangeDetectionWidgetData returned error: %v", err)
	}
	assertMiscAdapterFieldValues(t, data.Fields, []string{"1", "3"})
}

func TestJellystatWidgetAdapterUsesHistoryWindowAndMapsPlaybackCounts(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/stats/getViewsByLibraryType" || r.URL.Query().Get("days") != "14" {
			t.Errorf("Jellystat request = %s?%s", r.URL.Path, r.URL.RawQuery)
		}
		if got := r.Header.Get("X-API-Token"); got != "jellystat-key" {
			t.Errorf("X-API-Token = %q", got)
		}
		_, _ = fmt.Fprint(w, `{"Audio":12,"Movie":20,"Series":30,"Other":4}`)
	}))
	defer server.Close()

	widget := WidgetConfig{
		Type: "jellystat", Name: "Jellystat",
		Fields: []WidgetField{
			{Label: "Songs", Path: "songs"}, {Label: "Movies", Path: "movies"},
			{Label: "Episodes", Path: "episodes"}, {Label: "Other", Path: "other"},
		},
		Options: map[string]string{"endpoint": server.URL, "key": "jellystat-key", "days": "14"},
	}
	data, err := fetchJellystatWidgetData(context.Background(), widget)
	if err != nil {
		t.Fatalf("fetchJellystatWidgetData returned error: %v", err)
	}
	assertMiscAdapterFieldValues(t, data.Fields, []string{"12", "20", "30", "4"})
}

func TestLinkwardenWidgetAdapterCountsCollectionsLinksAndTags(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer linkwarden-token" {
			t.Errorf("Authorization = %q", got)
		}
		switch r.URL.Path {
		case "/api/v1/collections":
			_, _ = fmt.Fprint(w, `{"response":[{"_count":{"links":3}},{"_count":{"links":5}}]}`)
		case "/api/v1/tags":
			_, _ = fmt.Fprint(w, `{"data":{"tags":[{"id":1},{"id":2},{"id":3}]}}`)
		default:
			t.Errorf("unexpected Linkwarden path %q", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	widget := WidgetConfig{
		Type: "linkwarden", Name: "Linkwarden",
		Fields: []WidgetField{
			{Label: "Links", Path: "links"}, {Label: "Collections", Path: "collections"},
			{Label: "Tags", Path: "tags"},
		},
		Options: map[string]string{"endpoint": server.URL, "key": "linkwarden-token"},
	}
	data, err := fetchLinkwardenWidgetData(context.Background(), widget)
	if err != nil {
		t.Fatalf("fetchLinkwardenWidgetData returned error: %v", err)
	}
	assertMiscAdapterFieldValues(t, data.Fields, []string{"8", "2", "3"})
}

func TestTandoorWidgetAdapterMapsSpaceAndKeywordStatistics(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer tandoor-token" {
			t.Errorf("Authorization = %q", got)
		}
		switch r.URL.Path {
		case "/api/space/":
			_, _ = fmt.Fprint(w, `{"results":[{"user_count":4,"recipe_count":120}]}`)
		case "/api/keyword/":
			_, _ = fmt.Fprint(w, `{"count":31}`)
		default:
			t.Errorf("unexpected Tandoor path %q", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	widget := WidgetConfig{
		Type: "tandoor", Name: "Tandoor",
		Fields: []WidgetField{
			{Label: "Users", Path: "users"}, {Label: "Recipes", Path: "recipes"},
			{Label: "Keywords", Path: "keywords"},
		},
		Options: map[string]string{"endpoint": server.URL, "key": "tandoor-token"},
	}
	data, err := fetchTandoorWidgetData(context.Background(), widget)
	if err != nil {
		t.Fatalf("fetchTandoorWidgetData returned error: %v", err)
	}
	assertMiscAdapterFieldValues(t, data.Fields, []string{"4", "120", "31"})
}

func TestTubeArchivistWidgetAdapterMapsAllStatisticEndpoints(t *testing.T) {
	responses := map[string]string{
		"/api/stats/download": `{"pending":2}`,
		"/api/stats/video":    `{"doc_count":100}`,
		"/api/stats/channel":  `{"doc_count":11}`,
		"/api/stats/playlist": `{"doc_count":7}`,
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Token tube-api-key" {
			t.Errorf("Authorization = %q", got)
		}
		response, exists := responses[r.URL.Path]
		if !exists {
			t.Errorf("unexpected Tube Archivist path %q", r.URL.Path)
			http.NotFound(w, r)
			return
		}
		_, _ = fmt.Fprint(w, response)
	}))
	defer server.Close()

	widget := WidgetConfig{
		Type: "tubearchivist", Name: "Tube Archivist",
		Fields: []WidgetField{
			{Label: "Downloads", Path: "downloads"}, {Label: "Videos", Path: "videos"},
			{Label: "Channels", Path: "channels"}, {Label: "Playlists", Path: "playlists"},
		},
		Options: map[string]string{"endpoint": server.URL, "key": "tube-api-key"},
	}
	data, err := fetchTubeArchivistWidgetData(context.Background(), widget)
	if err != nil {
		t.Fatalf("fetchTubeArchivistWidgetData returned error: %v", err)
	}
	assertMiscAdapterFieldValues(t, data.Fields, []string{"2", "100", "11", "7"})
}

func TestFreshRSSWidgetAdapterLogsInAndMapsFeedCounts(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/greader.php/accounts/ClientLogin":
			if r.Method != http.MethodPost {
				t.Errorf("FreshRSS login method = %s", r.Method)
			}
			if got := r.Header.Get("Content-Type"); !strings.HasPrefix(got, "application/x-www-form-urlencoded") {
				t.Errorf("FreshRSS login Content-Type = %q", got)
			}
			values, err := url.ParseQuery(readMiscAdapterBody(t, r))
			if err != nil {
				t.Errorf("parse FreshRSS login body: %v", err)
			}
			if values.Get("Email") != "feed-user" || values.Get("Passwd") != "feed-password" {
				t.Errorf("FreshRSS login values = %#v", values)
			}
			_, _ = fmt.Fprint(w, "SID=unused\nAuth=fresh-rss-token\n")
		case "/api/greader.php/reader/api/0/subscription/list":
			if got := r.Header.Get("Authorization"); got != "GoogleLogin auth=fresh-rss-token" {
				t.Errorf("FreshRSS subscription authorization = %q", got)
			}
			if got := r.URL.Query().Get("output"); got != "json" {
				t.Errorf("FreshRSS subscription output = %q", got)
			}
			_, _ = fmt.Fprint(w, `{"subscriptions":[{"id":"one"},{"id":"two"}]}`)
		case "/api/greader.php/reader/api/0/unread-count":
			if got := r.Header.Get("Authorization"); got != "GoogleLogin auth=fresh-rss-token" {
				t.Errorf("FreshRSS unread authorization = %q", got)
			}
			_, _ = fmt.Fprint(w, `{"max":17}`)
		default:
			t.Errorf("unexpected FreshRSS request path %q", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	widget := WidgetConfig{
		Type: "freshrss", Name: "FreshRSS",
		Fields: []WidgetField{
			{Label: "Unread", Path: "unread"},
			{Label: "Subscriptions", Path: "subscriptions"},
		},
		Options: map[string]string{
			"endpoint": server.URL, "username": "feed-user", "password": "feed-password",
		},
	}
	data, err := fetchFreshRSSWidgetData(context.Background(), widget)
	if err != nil {
		t.Fatalf("fetchFreshRSSWidgetData returned error: %v", err)
	}
	assertMiscAdapterFieldValues(t, data.Fields, []string{"17", "2"})
}

func TestFrigateWidgetAdapterAuthenticatesAndIncludesRecentEvents(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/stats":
			if r.Method == http.MethodGet && r.Header.Get("Cookie") == "" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			if got := r.Header.Get("Cookie"); !strings.Contains(got, "frigate_session=valid") {
				t.Errorf("Frigate stats cookie = %q", got)
			}
			_, _ = fmt.Fprint(w, `{"cameras":{"front":{},"garage":{}},"service":{"uptime":3600,"version":"0.14"}}`)
		case "/api/login":
			if r.Method != http.MethodPost {
				t.Errorf("Frigate login method = %s", r.Method)
			}
			payload := readMiscAdapterBody(t, r)
			if !strings.Contains(payload, `"user":"camera-user"`) || !strings.Contains(payload, `"password":"camera-password"`) {
				t.Errorf("Frigate login body = %s", payload)
			}
			http.SetCookie(w, &http.Cookie{Name: "frigate_session", Value: "valid", Path: "/"})
			w.WriteHeader(http.StatusOK)
		case "/api/events":
			if got := r.Header.Get("Cookie"); !strings.Contains(got, "frigate_session=valid") {
				t.Errorf("Frigate events cookie = %q", got)
			}
			_, _ = fmt.Fprint(w, `[{"id":"event-1","camera":"front","label":"person","start_time":1710000000,"data":{"score":0.92}}]`)
		default:
			t.Errorf("unexpected Frigate path %q", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	widget := WidgetConfig{
		Type: "frigate", Name: "Frigate",
		Fields: []WidgetField{
			{Label: "Cameras", Path: "cameras"},
			{Label: "Version", Path: "version"},
		},
		Options: map[string]string{
			"endpoint": server.URL, "username": "camera-user", "password": "camera-password",
			"enableRecentEvents": "true",
		},
	}
	data, err := fetchFrigateWidgetData(context.Background(), widget)
	if err != nil {
		t.Fatalf("fetchFrigateWidgetData returned error: %v", err)
	}
	assertMiscAdapterFieldValues(t, data.Fields, []string{"2", "0.14"})
	if len(data.Items) != 1 {
		t.Fatalf("Frigate recent events = %#v, want one item", data.Items)
	}
	if data.Items[0].Value != "front (person) 92%" || data.Items[0].Label == "" {
		t.Errorf("Frigate recent event = %#v", data.Items[0])
	}
}

func readMiscAdapterBody(t *testing.T, r *http.Request) string {
	t.Helper()
	defer r.Body.Close()
	data, err := io.ReadAll(r.Body)
	if err != nil {
		t.Fatalf("read request body: %v", err)
	}
	return string(data)
}

func assertMiscAdapterFieldValues(t *testing.T, fields []WidgetValue, want []string) {
	t.Helper()
	if len(fields) != len(want) {
		t.Fatalf("widget fields = %#v, want %d fields", fields, len(want))
	}
	for i := range want {
		if fields[i].Value != want[i] {
			t.Errorf("field %d value = %q, want %q", i, fields[i].Value, want[i])
		}
	}
}

package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestAtsumeruWidgetAdapterUsesBasicAuthAndMapsLibraryCounts(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		username, password, ok := r.BasicAuth()
		if !ok || username != "manga-user" || password != "manga-password" {
			t.Errorf("Atsumeru basic auth = %q, %q, %v", username, password, ok)
		}
		if r.URL.Path != "/api/server/info" {
			t.Errorf("Atsumeru path = %q", r.URL.Path)
		}
		_, _ = fmt.Fprint(w, `{"stats":{
			"total_series":10,"total_archives":20,"total_chapters":30,"total_categories":4
		}}`)
	}))
	defer server.Close()

	widget := WidgetConfig{
		Type: "atsumeru", Name: "Atsumeru",
		Fields: []WidgetField{
			{Label: "Series", Path: "series"}, {Label: "Archives", Path: "archives"},
			{Label: "Chapters", Path: "chapters"}, {Label: "Categories", Path: "categories"},
		},
		Options: map[string]string{
			"endpoint": server.URL, "username": "manga-user", "password": "manga-password",
		},
	}
	data, err := fetchAtsumeruWidgetData(context.Background(), widget)
	if err != nil {
		t.Fatalf("fetchAtsumeruWidgetData returned error: %v", err)
	}
	assertMiscAdapterFieldValues(t, data.Fields, []string{"10", "20", "30", "4"})
}

func TestBookloreWidgetAdapterLogsInAndCountsReadingStatuses(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/auth/login":
			if r.Method != http.MethodPost {
				t.Errorf("Booklore login method = %s", r.Method)
			}
			var credentials map[string]string
			if err := json.NewDecoder(r.Body).Decode(&credentials); err != nil {
				t.Errorf("decode Booklore credentials: %v", err)
			}
			if credentials["username"] != "reader" || credentials["password"] != "reader-password" {
				t.Errorf("Booklore credentials = %#v", credentials)
			}
			_, _ = fmt.Fprint(w, `{"accessToken":"booklore-token"}`)
		case "/api/v1/libraries", "/api/v1/books":
			if got := r.Header.Get("Authorization"); got != "Bearer booklore-token" {
				t.Errorf("Booklore Authorization = %q", got)
			}
			if r.URL.Path == "/api/v1/libraries" {
				_, _ = fmt.Fprint(w, `[{},{}]`)
			} else {
				_, _ = fmt.Fprint(w, `[{"readStatus":"READING"},{"readStatus":"READ"},{"readStatus":"UNREAD"}]`)
			}
		default:
			t.Errorf("unexpected Booklore path %q", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	widget := WidgetConfig{
		Type: "booklore", Name: "Booklore",
		Fields: []WidgetField{
			{Label: "Libraries", Path: "libraries"}, {Label: "Books", Path: "books"},
			{Label: "Reading", Path: "reading"}, {Label: "Finished", Path: "finished"},
		},
		Options: map[string]string{
			"endpoint": server.URL, "username": "reader", "password": "reader-password",
		},
	}
	data, err := fetchBookloreWidgetData(context.Background(), widget)
	if err != nil {
		t.Fatalf("fetchBookloreWidgetData returned error: %v", err)
	}
	assertMiscAdapterFieldValues(t, data.Fields, []string{"2", "3", "1", "1"})
}

func TestCalibreWebWidgetAdapterUsesBasicAuthAndMapsStats(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/opds/stats" {
			t.Errorf("Calibre-Web path = %q", r.URL.Path)
		}
		username, password, ok := r.BasicAuth()
		if !ok || username != "calibre-user" || password != "calibre-password" {
			t.Errorf("Calibre-Web basic auth = %q, %q, %v", username, password, ok)
		}
		_, _ = fmt.Fprint(w, `{"books":100,"authors":25,"categories":8,"series":10}`)
	}))
	defer server.Close()

	widget := WidgetConfig{
		Type: "calibre-web", Name: "Calibre-Web",
		Fields: []WidgetField{
			{Label: "Books", Path: "books"}, {Label: "Authors", Path: "authors"},
			{Label: "Categories", Path: "categories"}, {Label: "Series", Path: "series"},
		},
		Options: map[string]string{
			"endpoint": server.URL, "username": "calibre-user", "password": "calibre-password",
		},
	}
	data, err := fetchCalibreWebWidgetData(context.Background(), widget)
	if err != nil {
		t.Fatalf("fetchCalibreWebWidgetData returned error: %v", err)
	}
	assertMiscAdapterFieldValues(t, data.Fields, []string{"100", "25", "8", "10"})
}

func TestFilebrowserWidgetAdapterPassesLoginTokenAndProxyHeader(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/login":
			if r.Header.Get("X-Proxy-User") != "file-user" {
				t.Errorf("Filebrowser proxy username = %q", r.Header.Get("X-Proxy-User"))
			}
			var credentials map[string]string
			if err := json.NewDecoder(r.Body).Decode(&credentials); err != nil {
				t.Errorf("decode Filebrowser credentials: %v", err)
			}
			if credentials["username"] != "file-user" {
				t.Errorf("Filebrowser credentials = %#v", credentials)
			}
			_, _ = fmt.Fprint(w, "filebrowser-token")
		case "/api/usage":
			if got := r.Header.Get("X-AUTH"); got != "filebrowser-token" {
				t.Errorf("Filebrowser X-AUTH = %q", got)
			}
			_, _ = fmt.Fprint(w, `{"used":2048,"total":8192}`)
		default:
			t.Errorf("unexpected Filebrowser path %q", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	widget := WidgetConfig{
		Type: "filebrowser", Name: "Filebrowser",
		Fields: []WidgetField{
			{Label: "Available", Path: "available"}, {Label: "Used", Path: "used"},
			{Label: "Total", Path: "total"},
		},
		Options: map[string]string{
			"endpoint": server.URL, "username": "file-user", "password": "secret",
			"authHeader": "X-Proxy-User",
		},
	}
	data, err := fetchFilebrowserWidgetData(context.Background(), widget)
	if err != nil {
		t.Fatalf("fetchFilebrowserWidgetData returned error: %v", err)
	}
	assertMiscAdapterFieldValues(t, data.Fields, []string{"6.1 KB", "2.0 KB", "8.2 KB"})
}

func TestFilebrowserWidgetRejectsInvalidProxyHeaderName(t *testing.T) {
	widget := WidgetConfig{
		Type: "filebrowser", Name: "Files", Width: 4, Height: 1,
		Options: map[string]string{
			"endpoint": "https://files.example", "username": "proxy-user", "authHeader": "X-Auth\r\nInjected: true",
		},
	}
	if err := validateWidgetConfig(widget); err == nil {
		t.Fatal("invalid authentication header name was accepted")
	}
}

func TestHDHomeRunWidgetAdapterMapsLineupAndSelectedTuner(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/lineup.json":
			_, _ = fmt.Fprint(w, `[{"GuideName":"One","HD":1},{"GuideName":"Two","HD":0},{"GuideName":"Three","HD":1}]`)
		case "/status.json":
			_, _ = fmt.Fprint(w, `[
				{"VctNumber":5,"VctName":"News","SignalStrengthPercent":90,"SignalQualityPercent":95,"SymbolQualityPercent":100,"NetworkRate":12000000,"TargetIP":"192.168.1.5"},
				{"VctNumber":7,"VctName":"Sports","SignalStrengthPercent":80,"SignalQualityPercent":88,"SymbolQualityPercent":98,"NetworkRate":9000000,"TargetIP":"192.168.1.6"}
			]`)
		default:
			t.Errorf("unexpected HDHomeRun path %q", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	widget := WidgetConfig{
		Type: "hdhomerun", Name: "HDHomeRun",
		Fields: []WidgetField{
			{Label: "Channels", Path: "channels"}, {Label: "HD", Path: "hd"},
			{Label: "Tuner", Path: "tunerCount"}, {Label: "Channel", Path: "channelNumber"},
		},
		Options: map[string]string{"endpoint": server.URL, "tuner": "1"},
	}
	data, err := fetchHDHomeRunWidgetData(context.Background(), widget)
	if err != nil {
		t.Fatalf("fetchHDHomeRunWidgetData returned error: %v", err)
	}
	assertMiscAdapterFieldValues(t, data.Fields, []string{"3", "2", "2 / 2", "7"})
}

func TestChannelsDVRWidgetAdapterMapsServerCounts(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/dvr" {
			t.Errorf("Channels DVR path = %q", r.URL.Path)
		}
		_, _ = fmt.Fprint(w, `{"stats":{"groups":12,"files":150,"jobs":4,"rules":7}}`)
	}))
	defer server.Close()

	widget := WidgetConfig{
		Type: "channelsdvrserver", Name: "Channels DVR",
		Fields: []WidgetField{
			{Label: "Shows", Path: "shows"}, {Label: "Recordings", Path: "recordings"},
			{Label: "Scheduled", Path: "scheduled"}, {Label: "Passes", Path: "passes"},
		},
		Options: map[string]string{"endpoint": server.URL},
	}
	data, err := fetchChannelsDVRWidgetData(context.Background(), widget)
	if err != nil {
		t.Fatalf("fetchChannelsDVRWidgetData returned error: %v", err)
	}
	assertMiscAdapterFieldValues(t, data.Fields, []string{"12", "150", "4", "7"})
}

func TestKopiaWidgetAdapterUsesBasicAuthAndFiltersSources(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/sources" {
			t.Errorf("Kopia path = %q", r.URL.Path)
		}
		username, password, ok := r.BasicAuth()
		if !ok || username != "kopia-user" || password != "kopia-password" {
			t.Errorf("Kopia basic auth = %q, %q, %v", username, password, ok)
		}
		_, _ = fmt.Fprint(w, `{"sources":[
			{"source":{"host":"other","path":"/home"},"status":"ERROR"},
			{"source":{"host":"backup-host","path":"/data"},"status":"Success",
			 "lastSnapshot":{"startTime":"2025-12-01T10:00:00Z","stats":{"errorCount":0,"totalSize":1048576}},
			 "nextSnapshotTime":"2026-12-06T10:00:00Z"}
		]}`)
	}))
	defer server.Close()

	widget := WidgetConfig{
		Type: "kopia", Name: "Kopia",
		Fields: []WidgetField{
			{Label: "Size", Path: "size"}, {Label: "Last run", Path: "lastrun"},
			{Label: "Next run", Path: "nextrun"},
		},
		Options: map[string]string{
			"endpoint": server.URL, "username": "kopia-user", "password": "kopia-password",
			"snapshotHost": "backup-host", "snapshotPath": "/data",
		},
	}
	data, err := fetchKopiaWidgetData(context.Background(), widget)
	if err != nil {
		t.Fatalf("fetchKopiaWidgetData returned error: %v", err)
	}
	if len(data.Fields) != 3 || data.Fields[0].Value != "1.0 MB" ||
		data.Fields[1].Value == "Not available" || data.Fields[2].Value == "Not scheduled" {
		t.Errorf("Kopia fields = %#v", data.Fields)
	}
}

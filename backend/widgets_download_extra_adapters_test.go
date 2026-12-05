package main

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestSlskdWidgetAdapterUsesReadOnlyKeyAndMapsStats(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("X-API-Key"); got != "slskd-readonly-key" {
			t.Errorf("X-API-Key = %q", got)
		}
		switch r.URL.Path {
		case "/api/v0/application":
			_, _ = fmt.Fprint(w, `{
				"server":{"isConnected":true},
				"version":{"isUpdateAvailable":false},
				"shares":{"files":5000}
			}`)
		case "/api/v0/transfers/downloads":
			_, _ = fmt.Fprint(w, `[{},{}]`)
		case "/api/v0/transfers/uploads":
			_, _ = fmt.Fprint(w, `[{}]`)
		default:
			t.Errorf("unexpected Slskd path %q", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	widget := WidgetConfig{
		Type: "slskd", Name: "Slskd",
		Fields: []WidgetField{
			{Label: "Downloads", Path: "downloads"},
			{Label: "Uploads", Path: "uploads"}, {Label: "Shared files", Path: "sharedFiles"},
		},
		Options: map[string]string{"endpoint": server.URL, "key": "slskd-readonly-key"},
	}
	data, err := fetchSlskdWidgetData(context.Background(), widget)
	if err != nil {
		t.Fatalf("fetchSlskdWidgetData returned error: %v", err)
	}
	assertMiscAdapterFieldValues(t, data.Fields, []string{"2", "1", "5000"})
}

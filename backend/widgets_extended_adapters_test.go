package main

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestROMMWidgetAdapterMapsLibraryStatistics(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/stats" {
			t.Errorf("ROMM path = %q", r.URL.Path)
		}
		_, _ = fmt.Fprint(w, `{
			"PLATFORMS": 6, "ROMS": 120, "SAVES": 4, "STATES": 8,
			"SCREENSHOTS": 50, "TOTAL_FILESIZE_BYTES": 2048
		}`)
	}))
	defer server.Close()

	widget := WidgetConfig{
		Type: "romm", Name: "ROMM",
		Fields: []WidgetField{
			{Label: "Platforms", Path: "platforms"}, {Label: "ROMs", Path: "totalRoms"},
			{Label: "Screenshots", Path: "screenshots"}, {Label: "Size", Path: "totalfilesize"},
		},
		Options: map[string]string{"endpoint": server.URL},
	}
	data, err := fetchROMMWidgetData(context.Background(), widget)
	if err != nil {
		t.Fatalf("fetchROMMWidgetData returned error: %v", err)
	}
	assertMiscAdapterFieldValues(t, data.Fields, []string{"6", "120", "50", "2048"})
}

func TestScrutinyWidgetAdapterCountsDrivesWithoutHealthMetrics(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/summary":
			_, _ = fmt.Fprint(w, `{"data":{"summary":{
				"passed":{"device":{"archived":false,"device_status":0}},
				"smart-failed":{"device":{"archived":false,"device_status":1}},
				"scrutiny-failed":{"device":{"archived":false,"device_status":2}},
				"both-failed":{"device":{"archived":false,"device_status":3}},
				"archived":{"device":{"archived":true,"device_status":1}},
				"unknown":{"device":{"archived":false,"device_status":9}}
			}}}`)
		default:
			t.Errorf("unexpected Scrutiny path %q", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	widget := WidgetConfig{
		Type: "scrutiny", Name: "Scrutiny",
		Fields:  []WidgetField{{Label: "Drives", Path: "devices"}},
		Options: map[string]string{"endpoint": server.URL},
	}
	data, err := fetchScrutinyWidgetData(context.Background(), widget)
	if err != nil {
		t.Fatalf("fetchScrutinyWidgetData returned error: %v", err)
	}
	assertMiscAdapterFieldValues(t, data.Fields, []string{"5"})
}

func TestTriliumWidgetAdapterUsesRawETAPITokenAndMapsMetrics(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/etapi/metrics" || r.URL.Query().Get("format") != "json" {
			t.Errorf("Trilium request = %s?%s", r.URL.Path, r.URL.RawQuery)
		}
		if got := r.Header.Get("Authorization"); got != "trilium-etapi-token" {
			t.Errorf("Trilium Authorization = %q", got)
		}
		_, _ = fmt.Fprint(w, `{
			"version":{"app":"0.94.1"},
			"database":{"activeNotes":250},
			"statistics":{"databaseSizeBytes":4096}
		}`)
	}))
	defer server.Close()

	widget := WidgetConfig{
		Type: "trilium", Name: "Trilium",
		Fields: []WidgetField{
			{Label: "Version", Path: "version"}, {Label: "Notes", Path: "notesCount"},
			{Label: "Database size", Path: "dbSize"},
		},
		Options: map[string]string{"endpoint": server.URL, "key": "trilium-etapi-token"},
	}
	data, err := fetchTriliumWidgetData(context.Background(), widget)
	if err != nil {
		t.Fatalf("fetchTriliumWidgetData returned error: %v", err)
	}
	assertMiscAdapterFieldValues(t, data.Fields, []string{"v0.94.1", "250", "4096"})
}

func TestPterodactylWidgetAdapterCountsNodesAndIncludedServers(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/application/nodes" || r.URL.Query().Get("include") != "servers" {
			t.Errorf("Pterodactyl request = %s?%s", r.URL.Path, r.URL.RawQuery)
		}
		if got := r.Header.Get("Authorization"); got != "Bearer pterodactyl-key" {
			t.Errorf("Pterodactyl Authorization = %q", got)
		}
		_, _ = fmt.Fprint(w, `{"data":[
			{"attributes":{"relationships":{"servers":{"data":[{},{}]}}}},
			{"attributes":{"relationships":{"servers":{"data":[{}]}}}}
		]}`)
	}))
	defer server.Close()

	widget := WidgetConfig{
		Type: "pterodactyl", Name: "Pterodactyl",
		Fields:  []WidgetField{{Label: "Nodes", Path: "nodes"}, {Label: "Servers", Path: "servers"}},
		Options: map[string]string{"endpoint": server.URL, "key": "pterodactyl-key"},
	}
	data, err := fetchPterodactylWidgetData(context.Background(), widget)
	if err != nil {
		t.Fatalf("fetchPterodactylWidgetData returned error: %v", err)
	}
	assertMiscAdapterFieldValues(t, data.Fields, []string{"2", "3"})
}

package main

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestMedusaWidgetAdapterMapsStatsAndFutureEpisodes(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/medusa-key/" {
			t.Errorf("Medusa path = %q", r.URL.Path)
		}
		switch r.URL.Query().Get("cmd") {
		case "shows.stats":
			_, _ = fmt.Fprint(w, `{"data":{"ep_snatched":6,"shows_active":22}}`)
		case "future":
			_, _ = fmt.Fprint(w, `{"data":{"later":[{},{}],"missed":[{}],"soon":[],"today":[{}]}}`)
		default:
			t.Errorf("unexpected Medusa command %q", r.URL.Query().Get("cmd"))
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	widget := WidgetConfig{
		Type: "medusa", Name: "Medusa",
		Fields: []WidgetField{
			{Label: "Wanted", Path: "wanted"}, {Label: "Queued", Path: "queued"},
			{Label: "Series", Path: "series"},
		},
		Options: map[string]string{"endpoint": server.URL, "key": "medusa-key"},
	}
	data, err := fetchMedusaWidgetData(context.Background(), widget)
	if err != nil {
		t.Fatalf("fetchMedusaWidgetData returned error: %v", err)
	}
	assertMiscAdapterFieldValues(t, data.Fields, []string{"4", "6", "22"})
}

func TestMylarWidgetAdapterMapsSeriesIssuesAndWanted(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api" || r.URL.Query().Get("apikey") != "mylar-key" {
			t.Errorf("Mylar path/query = %q?%s", r.URL.Path, r.URL.RawQuery)
		}
		switch r.URL.Query().Get("cmd") {
		case "seriesjsonListing":
			_, _ = fmt.Fprint(w, `{"data":[{},{}]}`)
		case "getIndex":
			_, _ = fmt.Fprint(w, `{"data":[{"totalIssues":12},{"totalIssues":7}]}`)
		case "getWanted":
			_, _ = fmt.Fprint(w, `{"issues":[{},{},{}]}`)
		default:
			t.Errorf("unexpected Mylar command %q", r.URL.Query().Get("cmd"))
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	widget := WidgetConfig{
		Type: "mylar", Name: "Mylar3",
		Fields: []WidgetField{
			{Label: "Series", Path: "series"}, {Label: "Issues", Path: "issues"},
			{Label: "Wanted", Path: "wanted"},
		},
		Options: map[string]string{"endpoint": server.URL, "key": "mylar-key"},
	}
	data, err := fetchMylarWidgetData(context.Background(), widget)
	if err != nil {
		t.Fatalf("fetchMylarWidgetData returned error: %v", err)
	}
	assertMiscAdapterFieldValues(t, data.Fields, []string{"2", "19", "3"})
}

func TestMoonrakerWidgetAdapterMapsPrinterAndPrintStatus(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Api-Key") != "moonraker-token" {
			t.Errorf("Moonraker API key header = %q", r.Header.Get("X-Api-Key"))
		}
		switch r.URL.RawQuery {
		case "print_stats":
			_, _ = fmt.Fprint(w, `{"result":{"status":{"print_stats":{"state":"printing","current_layer":4,"total_layer":10}}}}`)
		case "display_status":
			_, _ = fmt.Fprint(w, `{"result":{"status":{"display_status":{"progress":0.456}}}}`)
		case "webhooks":
			_, _ = fmt.Fprint(w, `{"result":{"status":{"webhooks":{"state":"ready"}}}}`)
		default:
			t.Errorf("unexpected Moonraker query %q", r.URL.RawQuery)
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	widget := WidgetConfig{
		Type: "moonraker", Name: "Moonraker",
		Fields: []WidgetField{
			{Label: "Printer", Path: "printer_state"}, {Label: "Status", Path: "print_status"},
			{Label: "Progress", Path: "print_progress"}, {Label: "Layers", Path: "layers"},
		},
		Options: map[string]string{"endpoint": server.URL, "key": "moonraker-token"},
	}
	data, err := fetchMoonrakerWidgetData(context.Background(), widget)
	if err != nil {
		t.Fatalf("fetchMoonrakerWidgetData returned error: %v", err)
	}
	assertMiscAdapterFieldValues(t, data.Fields, []string{"ready", "printing", "45.6%", "4 / 10"})
}

func TestNetAlertXWidgetAdapterSelectsVersionAndMapsTotals(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/devices/totals" || r.Header.Get("X-API-Key") != "netalertx-key" {
			t.Errorf("NetAlertX path/header = %q / %q", r.URL.Path, r.Header.Get("X-API-Key"))
		}
		_, _ = fmt.Fprint(w, `["15","9","ignored","2","1"]`)
	}))
	defer server.Close()

	widget := WidgetConfig{
		Type: "netalertx", Name: "NetAlertX",
		Fields: []WidgetField{
			{Label: "Devices", Path: "total"}, {Label: "Connected", Path: "connected"},
			{Label: "New", Path: "new_devices"},
		},
		Options: map[string]string{"endpoint": server.URL, "key": "netalertx-key", "version": "2"},
	}
	data, err := fetchNetAlertXWidgetData(context.Background(), widget)
	if err != nil {
		t.Fatalf("fetchNetAlertXWidgetData returned error: %v", err)
	}
	assertMiscAdapterFieldValues(t, data.Fields, []string{"15", "9", "2"})
}

func TestGluetunWidgetAdapterMapsPublicIPAndPortForward(t *testing.T) {
	definition := widgetDefinitionByType["gluetun"]
	if len(definition.DefaultFields) != 3 || len(definition.OptionalFields) != 1 ||
		definition.OptionalFields[0].Label != "Forwarded port" || definition.OptionalFields[0].Path != "port_forwarded" {
		t.Fatalf("Gluetun optional forwarded-port field = %+v", definition.OptionalFields)
	}

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-API-Key") != "gluetun-key" {
			t.Errorf("Gluetun API key header = %q", r.Header.Get("X-API-Key"))
		}
		switch r.URL.Path {
		case "/v1/publicip/ip":
			_, _ = fmt.Fprint(w, `{"public_ip":"203.0.113.8","region":"Europe","country":"Netherlands"}`)
		case "/v1/portforward":
			_, _ = fmt.Fprint(w, `{"port":51413}`)
		default:
			t.Errorf("unexpected Gluetun path %q", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	widget := WidgetConfig{
		Type: "gluetun", Name: "Gluetun",
		Fields: []WidgetField{
			{Label: "IP", Path: "public_ip"}, {Label: "Region", Path: "region"},
			{Label: "Country", Path: "country"}, {Label: "Forwarded", Path: "port_forwarded"},
		},
		Options: map[string]string{"endpoint": server.URL, "key": "gluetun-key", "version": "2"},
	}
	data, err := fetchGluetunWidgetData(context.Background(), widget)
	if err != nil {
		t.Fatalf("fetchGluetunWidgetData returned error: %v", err)
	}
	assertMiscAdapterFieldValues(t, data.Fields, []string{"203.0.113.8", "Europe", "Netherlands", "51413"})
}

package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestFileFlowsWidgetAdapterMapsVersionOneStatus(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/status" {
			t.Errorf("FileFlows v1 path = %q", r.URL.Path)
		}
		_, _ = fmt.Fprint(w, `{"queue":4,"processing":1,"processed":12,"time":"0:45"}`)
	}))
	defer server.Close()

	widget := WidgetConfig{
		Type: "fileflows", Name: "FileFlows",
		Fields: []WidgetField{
			{Label: "Queue", Path: "queue"}, {Label: "Processing", Path: "processing"},
			{Label: "Processed", Path: "processed"}, {Label: "Time", Path: "time"},
		},
		Options: map[string]string{"endpoint": server.URL, "version": "1"},
	}
	data, err := fetchFileFlowsWidgetData(context.Background(), widget)
	if err != nil {
		t.Fatalf("fetchFileFlowsWidgetData returned error: %v", err)
	}
	assertMiscAdapterFieldValues(t, data.Fields, []string{"4", "1", "12", "0:45"})
}

func TestFileFlowsWidgetAdapterUsesV2WebhookToken(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/webhook/fenrus" || r.Header.Get("X-Webhook-Token") != "fenrus-token" {
			t.Errorf("FileFlows v2 path/header = %q / %q", r.URL.Path, r.Header.Get("X-Webhook-Token"))
		}
		_, _ = fmt.Fprint(w, `{"Unprocessed":5,"Processing":2,"Processed":20,"Failed":1}`)
	}))
	defer server.Close()

	widget := WidgetConfig{
		Type: "fileflows", Name: "FileFlows",
		Fields: []WidgetField{
			{Label: "Queue", Path: "queue"}, {Label: "Processing", Path: "processing"},
			{Label: "Processed", Path: "processed"}, {Label: "Failed", Path: "failed"},
		},
		Options: map[string]string{"endpoint": server.URL, "version": "2", "key": "fenrus-token"},
	}
	data, err := fetchFileFlowsWidgetData(context.Background(), widget)
	if err != nil {
		t.Fatalf("fetchFileFlowsWidgetData returned error: %v", err)
	}
	assertMiscAdapterFieldValues(t, data.Fields, []string{"5", "2", "20", "1"})
}

func TestUnmanicWidgetAdapterMapsWorkersAndPendingRecords(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/unmanic/api/v2/workers/status":
			_, _ = fmt.Fprint(w, `{"workers_status":[{"idle":false},{"idle":true},{"idle":false}]}`)
		case "/unmanic/api/v2/pending/tasks":
			if r.Method != http.MethodPost {
				t.Errorf("Unmanic pending method = %s", r.Method)
			}
			var body map[string]any
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil || len(body) != 0 {
				t.Errorf("Unmanic pending request body = %#v, error = %v", body, err)
			}
			_, _ = fmt.Fprint(w, `{"recordsTotal":14}`)
		default:
			t.Errorf("unexpected Unmanic path %q", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	widget := WidgetConfig{
		Type: "unmanic", Name: "Unmanic",
		Fields: []WidgetField{
			{Label: "Active workers", Path: "active_workers"}, {Label: "Total workers", Path: "total_workers"},
			{Label: "Pending records", Path: "records_total"},
		},
		Options: map[string]string{"endpoint": server.URL},
	}
	data, err := fetchUnmanicWidgetData(context.Background(), widget)
	if err != nil {
		t.Fatalf("fetchUnmanicWidgetData returned error: %v", err)
	}
	assertMiscAdapterFieldValues(t, data.Fields, []string{"2", "3", "14"})
}

func TestWatchtowerWidgetAdapterParsesPrometheusMetrics(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/metrics" || r.Header.Get("Authorization") != "Bearer watch-token" {
			t.Errorf("Watchtower path/header = %q / %q", r.URL.Path, r.Header.Get("Authorization"))
		}
		_, _ = fmt.Fprint(w, `# HELP watchtower_containers_scanned Number of containers scanned
watchtower_containers_scanned 12
watchtower_containers_updated{host="one"} 3
watchtower_containers_failed 1
other_metric 99
`)
	}))
	defer server.Close()

	widget := WidgetConfig{
		Type: "watchtower", Name: "Watchtower",
		Fields: []WidgetField{
			{Label: "Scanned", Path: "containers_scanned"}, {Label: "Updated", Path: "containers_updated"},
			{Label: "Failed", Path: "containers_failed"},
		},
		Options: map[string]string{"endpoint": server.URL, "key": "watch-token"},
	}
	data, err := fetchWatchtowerWidgetData(context.Background(), widget)
	if err != nil {
		t.Fatalf("fetchWatchtowerWidgetData returned error: %v", err)
	}
	assertMiscAdapterFieldValues(t, data.Fields, []string{"12", "3", "1"})
}

func TestWhatsUpDockerWidgetAdapterUsesTokenAndCountsUpdates(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/containers" || r.Header.Get("Authorization") != "Bearer wud-token" {
			t.Errorf("What's Up Docker path/header = %q / %q", r.URL.Path, r.Header.Get("Authorization"))
		}
		_, _ = fmt.Fprint(w, `[{"updateAvailable":true},{"updateAvailable":false},{"updateAvailable":true}]`)
	}))
	defer server.Close()

	widget := WidgetConfig{
		Type: "whatsupdocker", Name: "What's Up Docker",
		Fields: []WidgetField{
			{Label: "Monitored", Path: "monitoring"}, {Label: "Updates", Path: "updates"},
		},
		Options: map[string]string{"endpoint": server.URL, "key": "wud-token"},
	}
	data, err := fetchWhatsUpDockerWidgetData(context.Background(), widget)
	if err != nil {
		t.Fatalf("fetchWhatsUpDockerWidgetData returned error: %v", err)
	}
	assertMiscAdapterFieldValues(t, data.Fields, []string{"3", "2"})
}

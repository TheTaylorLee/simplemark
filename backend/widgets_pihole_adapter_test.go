package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
)

func TestPiHoleAdapterV5RequestAndMetrics(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/admin/api.php" {
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		}
		if _, ok := r.URL.Query()["summaryRaw"]; !ok {
			t.Errorf("expected summaryRaw parameter, query: %s", r.URL.RawQuery)
		}
		if got := r.URL.Query().Get("auth"); got != "v5-secret" {
			t.Errorf("auth = %q, want v5-secret", got)
		}
		_, _ = w.Write([]byte(`{"dns_queries_today":"12345","ads_blocked_today":"1234","ads_percentage_today":"10.01","domains_being_blocked":"999999"}`))
	}))
	defer server.Close()

	widget := WidgetConfig{
		Type:   "pihole",
		Fields: []WidgetField{{Label: "Queries", Path: "queries"}, {Label: "Blocked", Path: "blocked"}, {Label: "Blocked %", Path: "blocked_percent"}, {Label: "Gravity", Path: "gravity"}},
		Options: map[string]string{
			"endpoint": server.URL,
			"api_key":  "v5-secret",
		},
	}
	data, err := fetchWidgetData(httptest.NewRequest(http.MethodGet, "/", nil), widget)
	if err != nil {
		t.Fatalf("fetchWidgetData returned error: %v", err)
	}
	want := []WidgetValue{
		{Label: "Queries", Value: "12,345"},
		{Label: "Blocked", Value: "1,234"},
		{Label: "Blocked %", Value: "10.01%"},
		{Label: "Gravity", Value: "999,999"},
	}
	if !reflect.DeepEqual(data.Fields, want) {
		t.Fatalf("fields = %#v, want %#v", data.Fields, want)
	}
}

func TestPiHoleAdapterV6AuthenticatesAndRequestsStats(t *testing.T) {
	var authCalls, statsCalls int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/auth":
			authCalls++
			if r.Method != http.MethodPost || r.Header.Get("Content-Type") != "application/json" {
				t.Errorf("unexpected auth request: %s with content type %q", r.Method, r.Header.Get("Content-Type"))
			}
			var payload map[string]string
			if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
				t.Errorf("decode auth payload: %v", err)
			}
			if payload["password"] != "v6-password" {
				t.Errorf("password = %q, want v6-password", payload["password"])
			}
			_, _ = w.Write([]byte(`{"session":{"sid":"session-token","validity":300}}`))
		case "/api/stats/summary":
			statsCalls++
			if r.Method != http.MethodGet || r.Header.Get("X-FTL-SID") != "session-token" {
				t.Errorf("unexpected stats request: %s with SID %q", r.Method, r.Header.Get("X-FTL-SID"))
			}
			_, _ = w.Write([]byte(`{"queries":{"total":250,"blocked":50,"percent_blocked":20.0},"gravity":{"domains_being_blocked":600000}}`))
		default:
			t.Errorf("unexpected endpoint %s", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	widget := WidgetConfig{
		Type:   "pihole",
		Fields: []WidgetField{{Label: "Queries", Path: "queries"}, {Label: "Blocked %", Path: "blocked_percent"}},
		Options: map[string]string{
			"endpoint": server.URL,
			"version":  "6",
			"api_key":  "v6-password",
		},
	}
	data, err := fetchWidgetData(httptest.NewRequest(http.MethodGet, "/", nil), widget)
	if err != nil {
		t.Fatalf("fetchWidgetData returned error: %v", err)
	}
	if authCalls != 1 || statsCalls != 1 {
		t.Fatalf("auth calls = %d, stats calls = %d; want one each", authCalls, statsCalls)
	}
	want := []WidgetValue{{Label: "Queries", Value: "250"}, {Label: "Blocked %", Value: "20%"}}
	if !reflect.DeepEqual(data.Fields, want) {
		t.Fatalf("fields = %#v, want %#v", data.Fields, want)
	}
}

func TestPiHoleAdapterRejectsUnsupportedVersion(t *testing.T) {
	_, err := fetchPiHoleWidgetData(context.Background(), WidgetConfig{
		Options: map[string]string{"endpoint": "http://127.0.0.1:8080", "version": "7"},
	})
	if err == nil {
		t.Fatal("expected unsupported API version to be rejected")
	}
}

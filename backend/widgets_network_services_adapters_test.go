package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
)

func TestCrowdSecWidgetAdapterAuthenticatesAndCountsWatchers(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/watchers/login":
			var credentials map[string]any
			if err := json.NewDecoder(r.Body).Decode(&credentials); err != nil {
				t.Errorf("decode CrowdSec login: %v", err)
			}
			if credentials["machine_id"] != "local-machine" || credentials["password"] != "machine-secret" {
				t.Errorf("CrowdSec credentials = %#v", credentials)
			}
			_, _ = fmt.Fprint(w, `{"token":"crowdsec-token"}`)
		case "/v1/watchers":
			if r.Header.Get("Authorization") != "Bearer crowdsec-token" || r.Header.Get("User-Agent") != "Simplemark" {
				t.Errorf("CrowdSec auth headers = %#v", r.Header)
			}
			_, _ = fmt.Fprint(w, `[{},{}]`)
		default:
			t.Errorf("unexpected CrowdSec path %q", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	widget := WidgetConfig{
		Type: "crowdsec", Name: "CrowdSec",
		Fields: []WidgetField{{Label: "Watchers", Path: "watchers"}},
		Options: map[string]string{
			"endpoint": server.URL, "username": "local-machine", "password": "machine-secret",
		},
	}
	data, err := fetchCrowdSecWidgetData(context.Background(), widget)
	if err != nil {
		t.Fatalf("fetchCrowdSecWidgetData returned error: %v", err)
	}
	assertMiscAdapterFieldValues(t, data.Fields, []string{"2"})
}

func TestCloudflaredWidgetAdapterUsesCloudflareTokenAndMapsTunnel(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer cloudflare-token" {
			t.Errorf("Cloudflare Authorization = %q", r.Header.Get("Authorization"))
		}
		switch r.URL.Path {
		case "/accounts/account-123/cfd_tunnel/tunnel-456/connections":
			_, _ = fmt.Fprint(w, `{"success":true,"result":[{"conns":[{},{"origin_ip":"192.0.2.10"}]}]}`)
		default:
			t.Errorf("unexpected Cloudflare path %q", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	widget := WidgetConfig{
		Type: "cloudflared", Name: "Cloudflare Tunnels", Width: 4, Height: 1,
		Fields: []WidgetField{{Label: "Origin IP", Path: "origin_ip"}},
		Options: map[string]string{
			"accountid": "account-123", "tunnelid": "tunnel-456", "key": "cloudflare-token",
		},
	}
	root, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	if err := validateWidgetConfig(widget); err != nil {
		t.Fatalf("Cloudflared config should not require a configurable endpoint: %v", err)
	}
	data, err := fetchCloudflaredWidgetDataAtRoot(context.Background(), widget, root)
	if err != nil {
		t.Fatalf("fetchCloudflaredWidgetDataAtRoot returned error: %v", err)
	}
	assertMiscAdapterFieldValues(t, data.Fields, []string{"192.0.2.10"})
}

func TestESPHomeWidgetAdapterCountsDevicesWithoutStatusMetrics(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		username, password, ok := r.BasicAuth()
		if !ok || username != "esphome-user" || password != "esphome-password" {
			t.Errorf("ESPHome basic auth = %q, %q, %v", username, password, ok)
		}
		if r.URL.Path != "/ping" {
			t.Errorf("ESPHome path = %q", r.URL.Path)
		}
		_, _ = fmt.Fprint(w, `{"online":true,"offline":false,"unknown":null}`)
	}))
	defer server.Close()

	widget := WidgetConfig{
		Type: "esphome", Name: "ESPHome",
		Fields: []WidgetField{{Label: "Devices", Path: "total"}},
		Options: map[string]string{
			"endpoint": server.URL, "username": "esphome-user", "password": "esphome-password",
		},
	}
	data, err := fetchESPHomeWidgetData(context.Background(), widget)
	if err != nil {
		t.Fatalf("fetchESPHomeWidgetData returned error: %v", err)
	}
	assertMiscAdapterFieldValues(t, data.Fields, []string{"3"})
}

func TestHomebridgeWidgetAdapterLogsInAndMapsUpdatesAndBridges(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/auth/login":
			var credentials map[string]string
			if err := json.NewDecoder(r.Body).Decode(&credentials); err != nil {
				t.Errorf("decode Homebridge login: %v", err)
			}
			if credentials["username"] != "homebridge-user" || credentials["password"] != "homebridge-password" {
				t.Errorf("Homebridge credentials = %#v", credentials)
			}
			_, _ = fmt.Fprint(w, `{"access_token":"homebridge-token"}`)
		case "/api/status/homebridge-version":
			assertHomebridgeAuthorization(t, r)
			_, _ = fmt.Fprint(w, `{"updateAvailable":true}`)
		case "/api/plugins":
			assertHomebridgeAuthorization(t, r)
			_, _ = fmt.Fprint(w, `[{"updateAvailable":false}]`)
		case "/api/status/homebridge/child-bridges":
			assertHomebridgeAuthorization(t, r)
			_, _ = fmt.Fprint(w, `[{"status":"ok"},{"status":"down"}]`)
		default:
			t.Errorf("unexpected Homebridge path %q", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	widget := WidgetConfig{
		Type: "homebridge", Name: "Homebridge",
		Fields: []WidgetField{
			{Label: "Updates", Path: "updates"}, {Label: "Child bridges", Path: "child_bridges"},
		},
		Options: map[string]string{
			"endpoint": server.URL, "username": "homebridge-user", "password": "homebridge-password",
		},
	}
	data, err := fetchHomebridgeWidgetData(context.Background(), widget)
	if err != nil {
		t.Fatalf("fetchHomebridgeWidgetData returned error: %v", err)
	}
	assertMiscAdapterFieldValues(t, data.Fields, []string{"Update available", "2"})
}

func assertHomebridgeAuthorization(t *testing.T, r *http.Request) {
	t.Helper()
	if got := r.Header.Get("Authorization"); got != "Bearer homebridge-token" {
		t.Errorf("Homebridge Authorization = %q", got)
	}
}

func TestCaddyWidgetAdapterMapsUpstreamRequestCounts(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/reverse_proxy/upstreams" {
			t.Errorf("Caddy path = %q", r.URL.Path)
		}
		_, _ = fmt.Fprint(w, `[{"num_requests":10,"fails":2},{"num_requests":5,"fails":1}]`)
	}))
	defer server.Close()

	widget := WidgetConfig{
		Type: "caddy", Name: "Caddy",
		Fields: []WidgetField{
			{Label: "Upstreams", Path: "upstreams"}, {Label: "Requests", Path: "requests"},
		},
		Options: map[string]string{"endpoint": server.URL},
	}
	data, err := fetchCaddyWidgetData(context.Background(), widget)
	if err != nil {
		t.Fatalf("fetchCaddyWidgetData returned error: %v", err)
	}
	assertMiscAdapterFieldValues(t, data.Fields, []string{"2", "15"})
}

func TestTechnitiumWidgetAdapterUsesTokenAndStatisticsRange(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/dashboard/stats/get" || r.URL.Query().Get("token") != "dns-token" ||
			r.URL.Query().Get("type") != "LastDay" || r.URL.Query().Get("node") != "dns-node" {
			t.Errorf("Technitium request = %s?%s", r.URL.Path, r.URL.RawQuery)
		}
		_, _ = fmt.Fprint(w, `{"status":"ok","response":{"status":"ok","stats":{
			"totalQueries":120,"totalAuthoritative":80,"totalCached":20,"totalServerFailure":1
		}}}`)
	}))
	defer server.Close()

	widget := WidgetConfig{
		Type: "technitium", Name: "Technitium",
		Fields: []WidgetField{
			{Label: "Queries", Path: "totalQueries"}, {Label: "Authoritative", Path: "totalAuthoritative"},
			{Label: "Cached", Path: "totalCached"},
		},
		Options: map[string]string{
			"endpoint": server.URL, "key": "dns-token", "node": "dns-node", "range": "LastDay",
		},
	}
	data, err := fetchTechnitiumWidgetData(context.Background(), widget)
	if err != nil {
		t.Fatalf("fetchTechnitiumWidgetData returned error: %v", err)
	}
	assertMiscAdapterFieldValues(t, data.Fields, []string{"120", "80", "20"})
}

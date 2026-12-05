package main

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"
)

func TestArgoCDWidgetAdapterCountsApplicationsWithoutHealthMetrics(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/applications" {
			t.Errorf("ArgoCD path = %q", r.URL.Path)
		}
		if got := r.Header.Get("Authorization"); got != "Bearer argocd-readonly" {
			t.Errorf("ArgoCD Authorization = %q", got)
		}
		_, _ = fmt.Fprint(w, `{"items":[
			{"status":{"sync":{"status":"Synced"},"health":{"status":"Healthy"}}},
			{"status":{"sync":{"status":"OutOfSync"},"health":{"status":"Degraded"}}},
			{"status":{"sync":{"status":"Unknown"},"health":{"status":"Progressing"}}}
		]}`)
	}))
	defer server.Close()

	widget := WidgetConfig{
		Type: "argocd", Name: "ArgoCD",
		Fields:  []WidgetField{{Label: "Apps", Path: "apps"}},
		Options: map[string]string{"endpoint": server.URL, "key": "argocd-readonly"},
	}
	data, err := fetchArgoCDWidgetData(context.Background(), widget)
	if err != nil {
		t.Fatalf("fetchArgoCDWidgetData returned error: %v", err)
	}
	assertMiscAdapterFieldValues(t, data.Fields, []string{"3"})
}

func TestAuthentikWidgetAdapterV2MapsUserAndEventCounts(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer authentik-readonly" {
			t.Errorf("Authentik Authorization = %q", got)
		}
		switch r.URL.Path {
		case "/api/v3/core/users/":
			_, _ = fmt.Fprint(w, `{"pagination":{"count":19}}`)
		case "/api/v3/events/events/volume/":
			_, _ = fmt.Fprint(w, `[
				{"action":"login","count":31},
				{"action":"login_failed","count":2},
				{"action":"authorize_application","count":12}
			]`)
		default:
			t.Errorf("unexpected Authentik path %q", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	widget := WidgetConfig{
		Type: "authentik", Name: "Authentik",
		Fields: []WidgetField{
			{Label: "Users", Path: "users"}, {Label: "Logins", Path: "loginsLast24H"},
			{Label: "Failed", Path: "failedLoginsLast24H"}, {Label: "Authorizations", Path: "authorizationsLast24H"},
		},
		Options: map[string]string{"endpoint": server.URL, "key": "authentik-readonly", "version": "2"},
	}
	data, err := fetchAuthentikWidgetData(context.Background(), widget)
	if err != nil {
		t.Fatalf("fetchAuthentikWidgetData returned error: %v", err)
	}
	assertMiscAdapterFieldValues(t, data.Fields, []string{"19", "31", "2", "12"})
}

func TestOmbiWidgetAdapterUsesAPIKeyAndMapsRequestCounts(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/Request/count" {
			t.Errorf("Ombi path = %q", r.URL.Path)
		}
		if got := r.Header.Get("X-API-Key"); got != "ombi-key" {
			t.Errorf("Ombi X-API-Key = %q", got)
		}
		_, _ = fmt.Fprint(w, `{"pending":4,"approved":5,"available":6}`)
	}))
	defer server.Close()

	widget := WidgetConfig{
		Type: "ombi", Name: "Ombi",
		Fields: []WidgetField{
			{Label: "Pending", Path: "pending"}, {Label: "Approved", Path: "approved"},
			{Label: "Available", Path: "available"},
		},
		Options: map[string]string{"endpoint": server.URL, "key": "ombi-key"},
	}
	data, err := fetchOmbiWidgetData(context.Background(), widget)
	if err != nil {
		t.Fatalf("fetchOmbiWidgetData returned error: %v", err)
	}
	assertMiscAdapterFieldValues(t, data.Fields, []string{"4", "5", "6"})
}

func TestNextDNSWidgetAdapterUsesFixedAPIAndRendersStatuses(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/profiles/profile-1/analytics/status" {
			t.Errorf("NextDNS path = %q", r.URL.Path)
		}
		if got := r.Header.Get("X-Api-Key"); got != "nextdns-key" {
			t.Errorf("NextDNS X-Api-Key = %q", got)
		}
		_, _ = fmt.Fprint(w, `{"data":[{"status":"blocked","queries":23},{"status":"allowed","queries":400}]}`)
	}))
	defer server.Close()
	apiRoot, _ := url.Parse(server.URL)

	widget := WidgetConfig{
		Type: "nextdns", Name: "NextDNS",
		Options: map[string]string{"profile": "profile-1", "key": "nextdns-key"},
	}
	if err := validateWidgetConfig(WidgetConfig{
		Type: "nextdns", Name: "NextDNS", Width: 4, Height: 1,
		Options: widget.Options,
	}); err != nil {
		t.Fatalf("valid fixed-endpoint NextDNS config rejected: %v", err)
	}
	data, err := fetchNextDNSWidgetDataFromRoot(context.Background(), widget, apiRoot)
	if err != nil {
		t.Fatalf("fetchNextDNSWidgetDataFromRoot returned error: %v", err)
	}
	if len(data.Items) != 2 || data.Items[0] != (WidgetValue{Label: "blocked", Value: "23"}) ||
		data.Items[1] != (WidgetValue{Label: "allowed", Value: "400"}) {
		t.Errorf("NextDNS items = %#v", data.Items)
	}
}

func TestTailscaleWidgetAdapterUsesFixedAPIAndMapsDeviceFields(t *testing.T) {
	lastSeen := time.Now().Add(-90 * time.Minute).UTC().Format(time.RFC3339)
	expires := time.Now().Add(48 * time.Hour).UTC().Format(time.RFC3339)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v2/device/machine-idCNTRL" {
			t.Errorf("Tailscale path = %q", r.URL.Path)
		}
		if got := r.Header.Get("Authorization"); got != "Bearer tailscale-token" {
			t.Errorf("Tailscale Authorization = %q", got)
		}
		_, _ = fmt.Fprintf(w, `{
			"addresses":["100.64.0.10","fd7a::10"],
			"keyExpiryDisabled":false,"lastSeen":%q,"expires":%q,
			"user":"user@example.com","hostname":"server","name":"server.tailnet",
			"clientVersion":"1.2.3","os":"linux","created":"2025-01-01T00:00:00Z",
			"authorized":true,"isExternal":false,"updateAvailable":true,"tags":["tag:server"]
		}`, lastSeen, expires)
	}))
	defer server.Close()
	apiRoot, _ := url.Parse(server.URL)

	widget := WidgetConfig{
		Type: "tailscale", Name: "Tailscale",
		Fields: []WidgetField{
			{Label: "Address", Path: "address"}, {Label: "Expires", Path: "expires"},
			{Label: "Tags", Path: "tags"},
		},
		Options: map[string]string{"deviceid": "machine-idCNTRL", "key": "tailscale-token"},
	}
	if err := validateWidgetConfig(WidgetConfig{
		Type: "tailscale", Name: "Tailscale", Width: 4, Height: 1,
		Options: widget.Options,
	}); err != nil {
		t.Fatalf("valid fixed-endpoint Tailscale config rejected: %v", err)
	}
	data, err := fetchTailscaleWidgetDataFromRoot(context.Background(), widget, apiRoot)
	if err != nil {
		t.Fatalf("fetchTailscaleWidgetDataFromRoot returned error: %v", err)
	}
	if len(data.Fields) != 3 || data.Fields[0].Value != "100.64.0.10" ||
		data.Fields[1].Value != "2 days from now" || data.Fields[2].Value != "tag:server" {
		t.Errorf("Tailscale fields = %#v", data.Fields)
	}
}

func TestHeadscaleWidgetAdapterMapsNodeIdentityWithoutHealthStatus(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/node/node-123" {
			t.Errorf("Headscale path = %q", r.URL.Path)
		}
		if got := r.Header.Get("Authorization"); got != "Bearer headscale-key" {
			t.Errorf("Headscale Authorization = %q", got)
		}
		_, _ = fmt.Fprint(w, `{"node":{
			"givenName":"home-server","ipAddresses":["100.64.0.22"],
			"lastSeen":"2025-12-01T00:00:00Z","online":true
		}}`)
	}))
	defer server.Close()

	widget := WidgetConfig{
		Type: "headscale", Name: "Headscale",
		Fields: []WidgetField{
			{Label: "Name", Path: "name"}, {Label: "Address", Path: "address"},
		},
		Options: map[string]string{"endpoint": server.URL, "nodeId": "node-123", "key": "headscale-key"},
	}
	data, err := fetchHeadscaleWidgetData(context.Background(), widget)
	if err != nil {
		t.Fatalf("fetchHeadscaleWidgetData returned error: %v", err)
	}
	if len(data.Fields) != 2 || data.Fields[0].Value != "home-server" ||
		data.Fields[1].Value != "100.64.0.22" {
		t.Errorf("Headscale fields = %#v", data.Fields)
	}
}

func TestMailcowWidgetAdapterUsesAPIKeyAndAggregatesDomainMetrics(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/get/domain/all" {
			t.Errorf("Mailcow path = %q", r.URL.Path)
		}
		if got := r.Header.Get("X-API-Key"); got != "mailcow-readonly" {
			t.Errorf("Mailcow X-API-Key = %q", got)
		}
		_, _ = fmt.Fprint(w, `[
			{"mboxes_in_domain":"2","msgs_total":"12","bytes_total":"1000"},
			{"mboxes_in_domain":"3","msgs_total":"18","bytes_total":"5000"}
		]`)
	}))
	defer server.Close()

	widget := WidgetConfig{
		Type: "mailcow", Name: "Mailcow",
		Fields: []WidgetField{
			{Label: "Domains", Path: "domains"}, {Label: "Mailboxes", Path: "mailboxes"},
			{Label: "Messages", Path: "mails"}, {Label: "Storage", Path: "storage"},
		},
		Options: map[string]string{"endpoint": server.URL, "key": "mailcow-readonly"},
	}
	data, err := fetchMailcowWidgetData(context.Background(), widget)
	if err != nil {
		t.Fatalf("fetchMailcowWidgetData returned error: %v", err)
	}
	assertMiscAdapterFieldValues(t, data.Fields, []string{"2", "5", "30", "6.0 KB"})
}

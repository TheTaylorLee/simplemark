package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"golang.org/x/net/websocket"
)

func TestStorageAdapterDefinitionsRegistered(t *testing.T) {
	requiredOptions := map[string]map[string]string{
		proxmoxWidgetType: {
			"username": "api@pam!simplemark", "password": "token-secret",
		},
		proxmoxBackupServerWidgetType: {
			"username": "api@pbs!simplemark", "password": "pbs-secret",
		},
		unraidWidgetType: {
			"key": "viewer-key", "pool1": "cache",
		},
		trueNASWidgetType: {
			"key": "truenas-key", "version": "2", "enablePools": "true",
		},
	}
	for widgetType, options := range requiredOptions {
		_, exists := additionalWidgetAdapters[widgetType]
		if !exists {
			t.Fatalf("%s adapter was not registered", widgetType)
		}
		definition := widgetDefinitionByType[widgetType]
		if len(definition.DefaultFields) == 0 || len(definition.DefaultFields) > 4 {
			t.Errorf("%s has %d default fields; want 1–4", widgetType, len(definition.DefaultFields))
		}
		options["endpoint"] = "http://example.test"
		if err := validateWidgetConfig(WidgetConfig{
			Type: widgetType, Name: definition.Name, Width: 4, Height: 1,
			Fields: definition.DefaultFields, Options: options,
		}); err != nil {
			t.Errorf("%s definition options fail config validation: %v", widgetType, err)
		}
	}
}

func TestProxmoxAdapterAuthRequestsAndWorkloadCounts(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/api2/json/cluster/resources" {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		if got, want := r.Header.Get("Authorization"), "PVEAPIToken=api@pam!simplemark=token-secret"; got != want {
			t.Errorf("Authorization = %q, want %q", got, want)
		}
		_, _ = fmt.Fprint(w, `{"data":[
			{"type":"qemu","node":"pve-1","status":"running","template":0},
			{"type":"qemu","node":"pve-1","status":"stopped","template":0},
			{"type":"qemu","node":"pve-1","status":"running","template":1},
			{"type":"lxc","node":"pve-1","status":"running","template":0},
			{"type":"node","node":"pve-1","status":"online","cpu":0.25,"maxcpu":8,"mem":2000,"maxmem":8000},
			{"type":"node","node":"pve-2","status":"online","cpu":0.9,"maxcpu":8,"mem":7000,"maxmem":8000}
		]}`)
	}))
	defer server.Close()

	widget := WidgetConfig{
		Type: proxmoxWidgetType,
		Fields: []WidgetField{
			{Label: "VMs", Path: "vms"},
			{Label: "LXC", Path: "lxc"},
		},
		Options: map[string]string{
			"endpoint": server.URL, "username": "api@pam!simplemark", "password": "token-secret", "node": "pve-1",
		},
	}
	data, err := fetchWidgetData(httptest.NewRequest(http.MethodGet, "/", nil), widget)
	if err != nil {
		t.Fatalf("fetchWidgetData returned error: %v", err)
	}
	assertStorageAdapterFieldValues(t, data.Fields, []string{"1 / 2", "1 / 1"})
}

func TestProxmoxBackupServerAdapterReadsDatastoreUsageOnly(t *testing.T) {
	requested := map[string]bool{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got, want := r.Header.Get("Authorization"), "PVEAPIToken=api@pbs!simplemark=pbs-secret"; got != want {
			t.Errorf("Authorization = %q, want %q", got, want)
		}
		requested[r.URL.Path] = true
		switch r.URL.Path {
		case "/api2/json/status/datastore-usage":
			_, _ = fmt.Fprint(w, `{"data":[{"store":"backup","used":50,"total":200},{"store":"archive","used":50,"total":100}]}`)
		default:
			t.Errorf("unexpected path %q", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	widget := WidgetConfig{
		Type: proxmoxBackupServerWidgetType,
		Fields: []WidgetField{
			{Label: "Datastore usage", Path: "datastore_usage"},
		},
		Options: map[string]string{
			"endpoint": server.URL, "username": "api@pbs!simplemark", "password": "pbs-secret", "datastore": "backup",
		},
	}
	data, err := fetchWidgetData(httptest.NewRequest(http.MethodGet, "/", nil), widget)
	if err != nil {
		t.Fatalf("fetchWidgetData returned error: %v", err)
	}
	assertStorageAdapterFieldValues(t, data.Fields, []string{"25.0%"})
	widget.Options["datastore"] = "missing"
	data, err = fetchWidgetData(httptest.NewRequest(http.MethodGet, "/", nil), widget)
	if err != nil {
		t.Fatalf("fetchWidgetData with an unknown datastore returned error: %v", err)
	}
	if got := data.Fields[0].Value; got != "33.3%" {
		t.Errorf("unknown datastore usage = %q, want combined usage 33.3%%", got)
	}
	if !requested["/api2/json/status/datastore-usage"] || len(requested) != 1 {
		t.Errorf("Proxmox Backup Server requested monitoring endpoints: %#v", requested)
	}
}

func TestUnraidAdapterAPIKeyRequestAndCapacity(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/graphql" {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		if got := r.Header.Get("X-API-Key"); got != "unraid-viewer-key" {
			t.Errorf("X-API-Key = %q", got)
		}
		if got := r.Header.Get("Content-Type"); got != "application/json" {
			t.Errorf("Content-Type = %q", got)
		}
		var request struct {
			Query string `json:"query"`
		}
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Errorf("decode GraphQL request: %v", err)
		}
		for _, required := range []string{"array", "capacity", "caches"} {
			if !strings.Contains(request.Query, required) {
				t.Errorf("GraphQL query is missing %q", required)
			}
		}
		for _, excluded := range []string{"metrics", "notifications", "state"} {
			if strings.Contains(request.Query, excluded) {
				t.Errorf("GraphQL query requested monitoring field %q", excluded)
			}
		}
		_, _ = fmt.Fprint(w, `{"data":{
			"array":{"capacity":{"kilobytes":{"free":400,"total":1000,"used":600}},"caches":[{"name":"fast","fsType":"btrfs","fsSize":1000,"fsFree":250,"fsUsed":750}]}
		}}`)
	}))
	defer server.Close()

	widget := WidgetConfig{
		Type: unraidWidgetType,
		Fields: []WidgetField{
			{Label: "Array free", Path: "arrayFree"},
			{Label: "Array used", Path: "arrayUsedSpace"},
			{Label: "Array percent", Path: "arrayUsedPercent"},
			{Label: "Pool used", Path: "pool1UsedSpace"},
		},
		Options: map[string]string{"endpoint": server.URL, "key": "unraid-viewer-key", "pool1": "fast"},
	}
	data, err := fetchWidgetData(httptest.NewRequest(http.MethodGet, "/", nil), widget)
	if err != nil {
		t.Fatalf("fetchWidgetData returned error: %v", err)
	}
	assertStorageAdapterFieldValues(t, data.Fields, []string{
		"400000", "600000", "60.0%", "750000",
	})
}

func TestTrueNASRESTAdapterReadsPoolCapacityWithoutMonitoring(t *testing.T) {
	requested := map[string]bool{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer truenas-api-key" {
			t.Errorf("Authorization = %q", got)
		}
		requested[r.URL.Path] = true
		switch r.URL.Path {
		case "/api/v2.0/pool":
			_, _ = fmt.Fprint(w, `[{"id":2,"name":"tank","healthy":true}]`)
		case "/api/v2.0/pool/dataset":
			_, _ = fmt.Fprint(w, `[{"pool":"tank","name":"tank","used":{"parsed":1000},"available":{"parsed":500}}]`)
		default:
			t.Errorf("unexpected TrueNAS path %q", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	widget := WidgetConfig{
		Type:   trueNASWidgetType,
		Fields: []WidgetField{{Label: "Pools", Path: "poolCount"}},
		Options: map[string]string{
			"endpoint": server.URL, "key": "truenas-api-key", "version": "1", "enablePools": "true",
		},
	}
	data, err := fetchWidgetData(httptest.NewRequest(http.MethodGet, "/", nil), widget)
	if err != nil {
		t.Fatalf("fetchWidgetData returned error: %v", err)
	}
	assertStorageAdapterFieldValues(t, data.Fields, []string{"1"})
	if len(data.Items) != 1 || data.Items[0].Label != "tank" || !strings.Contains(data.Items[0].Value, "used 1000 B") || !strings.Contains(data.Items[0].Value, "free 500 B") || strings.Contains(data.Items[0].Value, "true") {
		t.Errorf("TrueNAS pool items = %#v", data.Items)
	}
	for _, path := range []string{
		"/api/v2.0/pool",
		"/api/v2.0/pool/dataset",
	} {
		if !requested[path] {
			t.Errorf("did not request %s", path)
		}
	}
}

func TestTrueNASWebsocketAdapterAuthenticatesAndReadsPoolCount(t *testing.T) {
	requested := map[string]bool{}
	server := httptest.NewServer(websocket.Handler(func(conn *websocket.Conn) {
		defer conn.Close()
		for {
			var request struct {
				ID     int      `json:"id"`
				Method string   `json:"method"`
				Params []string `json:"params"`
			}
			if err := websocket.JSON.Receive(conn, &request); err != nil {
				return
			}
			var result any
			switch request.Method {
			case "auth.login":
				if len(request.Params) != 2 || request.Params[0] != "nas-user" || request.Params[1] != "nas-pass" {
					t.Errorf("TrueNAS login params = %#v", request.Params)
				}
				result = true
			case "pool.query":
				requested[request.Method] = true
				result = []map[string]any{{"name": "tank"}, {"name": "backup"}}
			default:
				t.Errorf("unexpected TrueNAS WebSocket method %q", request.Method)
			}
			if err := websocket.JSON.Send(conn, map[string]any{"jsonrpc": "2.0", "id": request.ID, "result": result}); err != nil {
				t.Errorf("send TrueNAS response: %v", err)
				return
			}
		}
	}))
	defer server.Close()
	widget := WidgetConfig{
		Type:   trueNASWidgetType,
		Fields: []WidgetField{{Label: "Pools", Path: "poolCount"}},
		Options: map[string]string{
			"endpoint": server.URL, "version": "2", "username": "nas-user", "password": "nas-pass",
		},
	}
	data, err := fetchTrueNASAdapterData(context.Background(), widget)
	if err != nil {
		t.Fatalf("fetchTrueNASAdapterData returned error: %v", err)
	}
	assertStorageAdapterFieldValues(t, data.Fields, []string{"2"})
	if !requested["pool.query"] || len(requested) != 1 {
		t.Errorf("TrueNAS WebSocket methods requested = %#v", requested)
	}
}

func assertStorageAdapterFieldValues(t *testing.T, fields []WidgetValue, want []string) {
	t.Helper()
	if len(fields) != len(want) {
		t.Fatalf("got %d fields, want %d", len(fields), len(want))
	}
	for index := range want {
		if fields[index].Value != want[index] {
			t.Errorf("field %d (%s) = %q, want %q", index, fields[index].Label, fields[index].Value, want[index])
		}
	}
}

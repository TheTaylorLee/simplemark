package main

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestArcaneHomepageDefaultsEnvironmentAndVersion(t *testing.T) {
	requested := make(map[string]bool)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requested[r.URL.Path] = true
		switch r.URL.Path {
		case "/api/environments/0/containers/counts":
			_, _ = fmt.Fprint(w, `{"data":{"runningContainers":1,"stoppedContainers":2,"totalContainers":3}}`)
		case "/api/environments/0/images/counts":
			_, _ = fmt.Fprint(w, `{"data":{"totalImages":4,"imagesInuse":2,"imagesUnused":2}}`)
		case "/api/environments/0/image-updates/summary":
			_, _ = fmt.Fprint(w, `{"data":{"imagesWithUpdates":1}}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	data, err := fetchArcaneWidgetData(context.Background(), WidgetConfig{
		Fields: widgetDefinitionByType["arcane"].DefaultFields,
		Options: map[string]string{
			"endpoint": server.URL, "key": "arcane-key",
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(data.Fields) != 4 || data.Fields[0].Value != "1" || data.Fields[3].Value != "1" {
		t.Fatalf("unexpected Arcane default fields: %#v", data.Fields)
	}
	if len(requested) != 3 || !requested["/api/environments/0/image-updates/summary"] {
		t.Fatalf("Arcane defaults requested unexpected endpoints: %#v", requested)
	}

	for _, name := range []string{"environment", "api_version"} {
		option := findWidgetOption(t, "arcane", name)
		want := map[string]string{"environment": "0", "api_version": "1"}[name]
		if option.Default != want {
			t.Errorf("Arcane %s default = %q, want %q", name, option.Default, want)
		}
		if name == "environment" && option.Required {
			t.Error("Arcane environment should accept its documented default when omitted")
		}
	}
	if err := validateWidgetConfig(WidgetConfig{
		Type: "arcane", Name: "Arcane", Width: 4, Height: 1,
		Fields:  widgetDefinitionByType["arcane"].DefaultFields,
		Options: map[string]string{"endpoint": server.URL, "key": "arcane-key"},
	}); err != nil {
		t.Errorf("Arcane omitted defaulted options should validate: %v", err)
	}
}

func TestTrueNASHomepageDefaultsUseRESTAndDisablePoolDetails(t *testing.T) {
	requested := make(map[string]bool)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requested[r.URL.Path] = true
		if got := r.Header.Get("Authorization"); got != "Bearer truenas-key" {
			t.Errorf("TrueNAS authorization = %q", got)
		}
		if r.URL.Path != "/api/v2.0/pool" {
			t.Errorf("unexpected TrueNAS request %s", r.URL.Path)
			http.NotFound(w, r)
			return
		}
		_, _ = fmt.Fprint(w, `[{"name":"tank"}]`)
	}))
	defer server.Close()

	data, err := fetchTrueNASAdapterData(context.Background(), WidgetConfig{
		Fields: []WidgetField{{Label: "Pools", Path: "poolCount"}},
		Options: map[string]string{
			"endpoint": server.URL, "key": "truenas-key",
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(data.Fields) != 1 || data.Fields[0].Value != "1" || len(data.Items) != 0 {
		t.Fatalf("unexpected TrueNAS default data: %#v", data)
	}
	if len(requested) != 1 || !requested["/api/v2.0/pool"] {
		t.Fatalf("TrueNAS default requests = %#v; pool details should be disabled", requested)
	}

	version := findWidgetOption(t, trueNASWidgetType, "version")
	if version.Default != "1" {
		t.Errorf("TrueNAS version default = %q, want 1", version.Default)
	}
	pools := findWidgetOption(t, trueNASWidgetType, "enablePools")
	if pools.Type != "checkbox" || pools.Default != "false" {
		t.Errorf("TrueNAS enablePools option = %#v, want checkbox default false", pools)
	}
	edition := findWidgetOption(t, trueNASWidgetType, "nasType")
	if edition.Type != "select" || edition.Default != "scale" {
		t.Errorf("TrueNAS nasType option = %#v, want scale select default", edition)
	}
}

func TestTrueNASCoreRejectsWebsocketAPI(t *testing.T) {
	_, err := fetchTrueNASAdapterData(context.Background(), WidgetConfig{
		Options: map[string]string{
			"endpoint": "http://truenas.invalid", "version": "2", "nasType": "core",
		},
	})
	if err == nil {
		t.Fatal("expected TrueNAS Core to reject API version 2")
	}
}

func TestGameDigHomepageOptionsAndDocumentedFieldAliases(t *testing.T) {
	serverType := findWidgetOption(t, "gamedig", "server_type")
	if serverType.Default != "source" {
		t.Errorf("GameDig server type default = %q, want source", serverType.Default)
	}
	token := findWidgetOption(t, "gamedig", "gameToken")
	if token.Type != "password" || !token.Secret {
		t.Errorf("GameDig token option = %#v, want a secret password option", token)
	}

	packet := []byte{0xff, 0xff, 0xff, 0xff, 0x49, 0x11}
	packet = append(packet, []byte("Example Server\x00de_dust2\x00cstrike\x00Counter-Strike\x00")...)
	packet = append(packet, 10, 0, 8, 24, 2)
	values, err := parseGameDigA2SInfo(packet)
	if err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{"name", "currentPlayers", "players", "maxPlayers", "bots"} {
		if _, ok := values[field]; !ok {
			t.Errorf("GameDig response is missing Homepage field %q", field)
		}
	}
	if values["currentPlayers"] != values["players"] {
		t.Errorf("GameDig player aliases differ: currentPlayers=%v players=%v", values["currentPlayers"], values["players"])
	}
}

func TestGameDigTerrariaUsesOptionalHomepageToken(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v2/server/status" {
			t.Errorf("Terraria status path = %q", r.URL.Path)
		}
		if got := r.URL.Query().Get("players"); got != "true" {
			t.Errorf("Terraria players query = %q, want true", got)
		}
		if got := r.URL.Query().Get("token"); got != "private-token" {
			t.Errorf("Terraria token = %q", got)
		}
		_, _ = fmt.Fprint(w, `{"status":"200","name":"Terraria server","port":7777,"playercount":4,"maxplayers":16}`)
	}))
	defer server.Close()

	data, err := fetchGameDigWidgetData(context.Background(), WidgetConfig{
		Fields: []WidgetField{
			{Label: "Server", Path: "name"},
			{Label: "Players", Path: "currentPlayers"},
			{Label: "Maximum players", Path: "maxPlayers"},
		},
		Options: map[string]string{
			"endpoint": server.URL, "server_type": "terraria", "gameToken": "private-token",
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"Terraria server", "4", "16"}
	if len(data.Fields) != len(want) {
		t.Fatalf("got %d Terraria fields, want %d", len(data.Fields), len(want))
	}
	for i := range want {
		if data.Fields[i].Value != want[i] {
			t.Errorf("Terraria field %q = %q, want %q", data.Fields[i].Label, data.Fields[i].Value, want[i])
		}
	}
}

func findWidgetOption(t *testing.T, widgetType, name string) WidgetOption {
	t.Helper()
	definition, ok := widgetDefinitionByType[widgetType]
	if !ok {
		t.Fatalf("unknown widget type %q", widgetType)
	}
	for _, option := range definition.Options {
		if option.Name == name {
			return option
		}
	}
	t.Fatalf("%s option %q was not registered", widgetType, name)
	return WidgetOption{}
}

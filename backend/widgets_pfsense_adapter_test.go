package main

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
)

func TestPFSenseWidgetAdapterShowsVersionAndSelectedInterfaceAddress(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.Header.Get("Authorization") != basicWidgetAuthorization("api-key", "api-secret") {
			t.Errorf("pfSense API credentials were not sent")
		}
		switch request.URL.Path {
		case "/api/v2/status/system":
			fmt.Fprint(writer, `{"data":{"version":"2.7.2-RELEASE","cpu_load_avg":[0.1]}}`)
		case "/api/v2/status/interfaces":
			fmt.Fprint(writer, `{"data":[{"hwif":"igb0","ipaddr":"192.0.2.1","status":"up"}]}`)
		default:
			http.NotFound(writer, request)
		}
	}))
	defer server.Close()

	data, err := fetchPFSenseWidgetData(context.Background(), WidgetConfig{
		Name:   "pfSense",
		Fields: widgetDefinitionByType["pfsense"].DefaultFields,
		Options: map[string]string{
			"endpoint": server.URL, "api_key": "api-key", "api_secret": "api-secret", "interface": "igb0",
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	want := []WidgetValue{
		{Label: "Version", Value: "2.7.2-RELEASE"},
		{Label: "Interface IP", Value: "192.0.2.1"},
	}
	if !reflect.DeepEqual(data.Fields, want) {
		t.Fatalf("unexpected pfSense fields: %#v", data.Fields)
	}
}

func TestPFSenseWidgetAdapterSupportsVersionOneEndpoints(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		switch request.URL.Path {
		case "/api/v1/status/system":
			fmt.Fprint(writer, `{"data":{"version":"2.6.0-RELEASE"}}`)
		case "/api/v1/status/interface":
			fmt.Fprint(writer, `{"data":[{"hwif":"igb0","ipaddr":"192.0.2.2"}]}`)
		default:
			http.NotFound(writer, request)
		}

	}))
	defer server.Close()

	data, err := fetchPFSenseWidgetData(context.Background(), WidgetConfig{
		Name: "pfSense", Fields: widgetDefinitionByType["pfsense"].DefaultFields,
		Options: map[string]string{
			"endpoint": server.URL, "api_key": "api-key", "api_secret": "api-secret",
			"interface": "igb0", "api_version": "1",
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if data.Fields[0].Value != "2.6.0-RELEASE" || data.Fields[1].Value != "192.0.2.2" {
		t.Fatalf("unexpected pfSense v1 fields: %#v", data.Fields)
	}
}

func TestPFSenseWidgetAdapterSupportsDocumentedHeaderAuthenticationAndWANOption(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.Header.Get("X-API-Key") != "read-only-token" {
			t.Errorf("pfSense API key header was not sent")
		}
		switch request.URL.Path {
		case "/api/v2/status/system":
			fmt.Fprint(writer, `{"data":{"version":"2.7.2-RELEASE","cpu_load_avg":[0.25],"mem_usage":0.65,"temp_c":41,"disk_usage":0.3}}`)
		case "/api/v2/status/interfaces":
			fmt.Fprint(writer, `{"data":[{"hwif":"igb0","ipaddr":"192.0.2.1","status":"up"}]}`)
		default:
			http.NotFound(writer, request)
		}
	}))
	defer server.Close()

	fields := []WidgetField{
		{Label: "Load", Path: "load"},
		{Label: "Memory", Path: "memory"},
		{Label: "Temperature", Path: "temp"},
		{Label: "WAN status", Path: "wanStatus"},
	}
	data, err := fetchPFSenseWidgetData(context.Background(), WidgetConfig{
		Name: "pfSense", Fields: fields,
		Options: map[string]string{
			"endpoint": server.URL, "headers": "X-API-Key: read-only-token", "wan": "igb0", "version": "2",
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	want := []WidgetValue{
		{Label: "Load", Value: "0.25"},
		{Label: "Memory", Value: "0.65"},
		{Label: "Temperature", Value: "41"},
		{Label: "WAN status", Value: "up"},
	}
	if !reflect.DeepEqual(data.Fields, want) {
		t.Fatalf("unexpected pfSense documented fields: %#v", data.Fields)
	}
}

func TestPFSenseWidgetAdapterSupportsLocalDatabaseCredentials(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.Header.Get("Authorization") != basicWidgetAuthorization("viewer", "secret") {
			t.Errorf("pfSense username and password were not sent")
		}
		switch request.URL.Path {
		case "/api/v2/status/system":
			fmt.Fprint(writer, `{"data":{"version":"2.7.2-RELEASE"}}`)
		case "/api/v2/status/interfaces":
			fmt.Fprint(writer, `{"data":[{"hwif":"igb0","ipaddr":"192.0.2.1"}]}`)
		default:
			http.NotFound(writer, request)
		}
	}))
	defer server.Close()

	data, err := fetchPFSenseWidgetData(context.Background(), WidgetConfig{
		Name: "pfSense", Fields: widgetDefinitionByType["pfsense"].DefaultFields,
		Options: map[string]string{
			"endpoint": server.URL, "username": "viewer", "password": "secret", "wan": "igb0",
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if data.Fields[0].Value != "2.7.2-RELEASE" || data.Fields[1].Value != "192.0.2.1" {
		t.Fatalf("unexpected pfSense local-auth fields: %#v", data.Fields)
	}
}

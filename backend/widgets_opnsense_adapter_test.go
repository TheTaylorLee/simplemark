package main

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
)

func TestOPNsenseWidgetAdapterShowsProductVersionOnly(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.URL.Path != "/api/core/firmware/status" {
			http.NotFound(writer, request)
			return
		}

		if request.Header.Get("Authorization") != basicWidgetAuthorization("api-key", "api-secret") {
			t.Errorf("OPNsense API credentials were not sent")
		}
		fmt.Fprint(writer, `{"product":{"product_name":"OPNsense","product_version":"24.7.3"}}`)
	}))
	defer server.Close()

	data, err := fetchOPNsenseWidgetData(context.Background(), WidgetConfig{
		Name:   "OPNsense",
		Fields: widgetDefinitionByType["opnsense"].DefaultFields,
		Options: map[string]string{
			"endpoint": server.URL, "api_key": "api-key", "api_secret": "api-secret",
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	want := []WidgetValue{
		{Label: "Product", Value: "OPNsense"},
		{Label: "Version", Value: "24.7.3"},
	}
	if !reflect.DeepEqual(data.Fields, want) {
		t.Fatalf("unexpected OPNsense fields: %#v", data.Fields)
	}
}

func TestOPNsenseWidgetAdapterUsesConfiguredWANInterface(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.Header.Get("Authorization") != basicWidgetAuthorization("api-key", "api-secret") {
			t.Errorf("OPNsense API credentials were not sent")
		}
		switch request.URL.Path {
		case "/api/core/firmware/status":
			fmt.Fprint(writer, `{"product":{"product_name":"OPNsense","product_version":"24.7.3"}}`)
		case "/api/diagnostics/activity/getActivity":
			fmt.Fprint(writer, `{"headers":["","", "CPU: 10% user, 80.5% idle", "Mem: 1G Active, 2G Inactive"]}`)
		case "/api/diagnostics/traffic/interface":
			fmt.Fprint(writer, `{"interfaces":{"wan":{"bytes transmitted":321,"bytes received":654},"opt1":{"bytes transmitted":11,"bytes received":22}}}`)
		default:
			http.NotFound(writer, request)
		}
	}))
	defer server.Close()

	fields := []WidgetField{
		{Label: "CPU", Path: "cpu"},
		{Label: "Memory", Path: "memory"},
		{Label: "Sent", Path: "wanUpload"},
		{Label: "Received", Path: "wanDownload"},
	}
	data, err := fetchOPNsenseWidgetData(context.Background(), WidgetConfig{
		Name: "OPNsense", Fields: fields,
		Options: map[string]string{
			"endpoint": server.URL, "api_key": "api-key", "api_secret": "api-secret", "wan": "opt1",
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	want := []WidgetValue{
		{Label: "CPU", Value: "19.5"},
		{Label: "Memory", Value: "1G"},
		{Label: "Sent", Value: "11"},
		{Label: "Received", Value: "22"},
	}
	if !reflect.DeepEqual(data.Fields, want) {
		t.Fatalf("unexpected OPNsense metrics: %#v", data.Fields)
	}
}

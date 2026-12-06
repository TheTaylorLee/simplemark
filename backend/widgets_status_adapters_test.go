package main

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
)

func TestGotifyWidgetAdapterRequestsAndMapsCounts(t *testing.T) {
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		requests++
		if request.Method != http.MethodGet {
			t.Errorf("unexpected method %s", request.Method)
		}
		if request.Header.Get("X-Gotify-Key") != "client-token" {
			t.Errorf("unexpected Gotify token header %q", request.Header.Get("X-Gotify-Key"))
		}
		if request.Header.Get("Authorization") != "" {
			t.Errorf("Gotify token was sent using Authorization")
		}
		switch request.URL.Path {
		case "/gotify/application":
			fmt.Fprint(writer, `[{"id":1},{"id":2}]`)
		case "/gotify/client":
			fmt.Fprint(writer, `[{"id":1}]`)
		case "/gotify/message":
			fmt.Fprint(writer, `{"messages":[{"id":1},{"id":2},{"id":3}],"paging":{"size":3}}`)
		default:
			http.NotFound(writer, request)
		}
	}))
	defer server.Close()

	data, err := fetchGotifyWidgetData(context.Background(), WidgetConfig{
		Name:    "Gotify",
		Fields:  widgetDefinitionByType[gotifyWidgetType].DefaultFields,
		Options: map[string]string{"endpoint": server.URL + "/gotify", "key": "client-token"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if requests != 3 {
		t.Fatalf("expected 3 Gotify API requests, got %d", requests)
	}
	want := []WidgetValue{
		{Label: "Applications", Value: "2"},
		{Label: "Clients", Value: "1"},
		{Label: "Messages", Value: "3"},
	}
	if !reflect.DeepEqual(data.Fields, want) {
		t.Fatalf("unexpected Gotify fields: %#v", data.Fields)
	}
}

func TestMonitoringWidgetsAreExcluded(t *testing.T) {
	for _, entry := range widgetTypeNames {
		if entry.Category == "Monitoring" {
			t.Errorf("monitoring widget %q remains in the catalog", entry.Type)
		}
	}
	for _, widgetType := range []string{
		"beszel", "checkmk", "gatus", "glances", "grafana", "healthchecks", "myspeed",
		"netdata", "prometheus", "prometheusmetric", "speedtest-tracker",
		"uptime-kuma", "uptimerobot", "zabbix",
	} {
		if _, exists := widgetDefinitionByType[widgetType]; exists {
			t.Errorf("monitoring widget %q remains available", widgetType)
		}
		if _, exists := additionalWidgetAdapters[widgetType]; exists {
			t.Errorf("monitoring adapter %q remains registered", widgetType)
		}
	}
}

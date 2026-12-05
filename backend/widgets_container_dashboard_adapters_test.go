package main

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
)

func TestDispatcharrWidgetAdapterAuthenticatesAndCountsStreams(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		switch request.URL.Path {
		case "/api/accounts/token/":
			fmt.Fprint(writer, `{"access":"dispatcharr-token"}`)
		case "/api/channels/channels/":
			if request.Header.Get("Authorization") != "Bearer dispatcharr-token" {
				t.Errorf("Dispatcharr token was not sent")
			}
			fmt.Fprint(writer, `[{"id":1},{"id":2},{"id":3}]`)
		case "/proxy/ts/status":
			if request.Header.Get("Authorization") != "Bearer dispatcharr-token" {
				t.Errorf("Dispatcharr token was not sent")
			}
			fmt.Fprint(writer, `{"count":2,"channels":[]}`)
		default:
			http.NotFound(writer, request)
		}
	}))
	defer server.Close()

	data, err := fetchDispatcharrWidgetData(context.Background(), WidgetConfig{
		Name: "Dispatcharr", Fields: widgetDefinitionByType["dispatcharr"].DefaultFields,
		Options: map[string]string{"endpoint": server.URL, "username": "viewer", "password": "secret"},
	})
	if err != nil {
		t.Fatal(err)
	}
	want := []WidgetValue{
		{Label: "Channels", Value: "3"},
		{Label: "Active streams", Value: "2"},
	}
	if !reflect.DeepEqual(data.Fields, want) {
		t.Fatalf("unexpected Dispatcharr fields: %#v", data.Fields)
	}
}

func TestDispatcharrWidgetCanShowActiveStreamDetails(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		switch request.URL.Path {
		case "/api/accounts/token/":
			fmt.Fprint(writer, `{"access":"dispatcharr-token"}`)
		case "/api/channels/channels/":
			fmt.Fprint(writer, `[]`)
		case "/proxy/ts/status":
			fmt.Fprint(writer, `{"count":1,"channels":[{"channel_name":"News","clients":[{},{}],"avg_bitrate":1200}]}`)
		default:
			http.NotFound(writer, request)
		}
	}))
	defer server.Close()

	option := findWidgetOption(t, "dispatcharr", "enable_active_streams")
	if option.Type != "checkbox" || option.Default != "false" {
		t.Fatalf("unexpected Dispatcharr active stream option: %#v", option)
	}
	data, err := fetchDispatcharrWidgetData(context.Background(), WidgetConfig{
		Name: "Dispatcharr", Fields: widgetDefinitionByType["dispatcharr"].DefaultFields,
		Options: map[string]string{
			"endpoint": server.URL, "username": "viewer", "password": "secret",
			"enable_active_streams": "true",
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if data.Layout != "active-streams" || len(data.Items) != 1 ||
		data.Items[0].Label != "News" || data.Items[0].Value != "Clients: 2" {
		t.Fatalf("unexpected Dispatcharr active stream data: %#v", data)
	}
}

func TestDockhandWidgetAdapterReturnsContainerCountsWithoutPerformanceMetrics(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.URL.Path != "/api/dashboard/stats" || request.Header.Get("Authorization") != "Bearer dockhand-key" {
			t.Errorf("unexpected Dockhand request: %s %s", request.Method, request.URL.Path)
		}
		fmt.Fprint(writer, `[{"id":"env-1","name":"local","containers":{"running":3,"stopped":1,"paused":0,"total":4,"pendingUpdates":2},"metrics":{"cpuPercent":92,"memoryPercent":75},"images":{"total":5},"volumes":{"total":6},"events":{"today":7},"stacks":{"running":1,"total":2}},{"id":"env-2","name":"remote","containers":{"running":100,"total":100}}]`)
	}))
	defer server.Close()

	data, err := fetchDockhandWidgetData(context.Background(), WidgetConfig{
		Name: "Dockhand", Fields: widgetDefinitionByType["dockhand"].DefaultFields,
		Options: map[string]string{"endpoint": server.URL, "environment": "local", "key": "dockhand-key"},
	})
	if err != nil {
		t.Fatal(err)
	}
	want := []WidgetValue{
		{Label: "Running", Value: "3"},
		{Label: "Total", Value: "4"},
		{Label: "Images", Value: "5"},
		{Label: "Stacks", Value: "1 / 2"},
	}
	if !reflect.DeepEqual(data.Fields, want) {
		t.Fatalf("unexpected Dockhand fields: %#v", data.Fields)
	}
	for _, field := range data.Fields {
		if field.Label == "CPU" || field.Label == "Memory" {
			t.Fatalf("Dockhand performance metrics were exposed: %#v", field)
		}
	}
}

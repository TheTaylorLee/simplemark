package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
)

func TestUniFiControllerWidgetAdapterShowsCountsWithoutHealthMetrics(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		switch request.URL.Path {
		case "/api/auth/login":
			body, err := io.ReadAll(request.Body)
			if err != nil {
				t.Errorf("read UniFi login request: %v", err)
			}

			var credentials map[string]string
			if err := json.Unmarshal(body, &credentials); err != nil ||
				credentials["username"] != "viewer" || credentials["password"] != "secret" {
				t.Errorf("unexpected UniFi login request: %s", body)
			}
			http.SetCookie(writer, &http.Cookie{Name: "TOKEN", Value: "session", Path: "/"})
			fmt.Fprint(writer, `{"meta":{"rc":"ok"},"data":[]}`)
		case "/proxy/network/api/s/default/stat/sta":
			if cookie, err := request.Cookie("TOKEN"); err != nil || cookie.Value != "session" {
				t.Errorf("UniFi session cookie was not sent")
			}
			fmt.Fprint(writer, `{"data":[{"_id":"client-1"},{"_id":"client-2"}]}`)
		case "/proxy/network/api/s/default/stat/device":
			fmt.Fprint(writer, `{"data":[{"type":"uap"},{"type":"uap"},{"type":"usw"}]}`)
		default:
			http.NotFound(writer, request)
		}
	}))
	defer server.Close()

	data, err := fetchUniFiControllerWidgetData(context.Background(), WidgetConfig{
		Name:   "UniFi Controller",
		Fields: widgetDefinitionByType["unifi-controller"].DefaultFields,
		Options: map[string]string{
			"endpoint": server.URL, "username": "viewer", "password": "secret", "site": "default",
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	want := []WidgetValue{
		{Label: "Access points", Value: "2"},
		{Label: "Connected clients", Value: "2"},
	}
	if !reflect.DeepEqual(data.Fields, want) {
		t.Fatalf("unexpected UniFi Controller fields: %#v", data.Fields)
	}
}

func TestUniFiControllerWidgetAdapterSupportsAPIKeyAndNamedSites(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.Header.Get("X-API-KEY") != "read-only-key" {
			t.Errorf("UniFi API key was not sent")
		}
		switch request.URL.Path {
		case "/proxy/network/api/stat/sites":
			fmt.Fprint(writer, `{"data":[{"name":"site2","desc":"Office","health":[
				{"subsystem":"wan","status":"ok","gw_system-stats":{"uptime":172800}},
				{"subsystem":"lan","status":"ok","num_user":4,"num_adopted":5},
				{"subsystem":"wlan","status":"ok","num_user":3,"num_adopted":6}
			]}]}`)
		case "/proxy/network/api/s/site2/stat/sta":
			fmt.Fprint(writer, `{"data":[{"_id":"client-1"}]}`)
		case "/proxy/network/api/s/site2/stat/device":
			fmt.Fprint(writer, `{"data":[{"type":"uap"}]}`)
		default:
			http.NotFound(writer, request)
		}
	}))
	defer server.Close()

	fields := []WidgetField{
		{Label: "WAN", Path: "wan"},
		{Label: "LAN users", Path: "lan_users"},
		{Label: "WLAN devices", Path: "wlan_devices"},
		{Label: "Clients", Path: "clients"},
	}
	data, err := fetchUniFiControllerWidgetData(context.Background(), WidgetConfig{
		Name: "UniFi Controller", Fields: fields,
		Options: map[string]string{"endpoint": server.URL, "key": "read-only-key", "site": "Office"},
	})
	if err != nil {
		t.Fatal(err)
	}
	want := []WidgetValue{
		{Label: "WAN", Value: "up"},
		{Label: "LAN users", Value: "4"},
		{Label: "WLAN devices", Value: "6"},
		{Label: "Clients", Value: "1"},
	}
	if !reflect.DeepEqual(data.Fields, want) {
		t.Fatalf("unexpected UniFi named-site fields: %#v", data.Fields)
	}
}

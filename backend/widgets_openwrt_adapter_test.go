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

func TestOpenWRTWidgetAdapterLoadsIdentityWithoutPerformanceMetrics(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.URL.Path != "/ubus" {
			http.NotFound(writer, request)
			return
		}

		body, err := io.ReadAll(request.Body)
		if err != nil {
			t.Errorf("read OpenWRT request: %v", err)
		}
		var rpc struct {
			Params []any `json:"params"`
		}
		if err := json.Unmarshal(body, &rpc); err != nil || len(rpc.Params) != 4 {
			t.Errorf("invalid OpenWRT RPC request: %s", body)
			return
		}
		object, _ := rpc.Params[1].(string)
		method, _ := rpc.Params[2].(string)
		switch object + "." + method {
		case "session.login":
			fmt.Fprint(writer, `{"jsonrpc":"2.0","id":1,"result":[0,{"ubus_rpc_session":"session-token"}]}`)
		case "system.board":
			if rpc.Params[0] != "session-token" {
				t.Errorf("system request did not use authenticated session")
			}
			fmt.Fprint(writer, `{"jsonrpc":"2.0","id":1,"result":[0,{"hostname":"router","model":"Example Router","release":{"version":"23.05.2"}}]}`)
		default:
			t.Errorf("unexpected OpenWRT method %s", object+"."+method)
			http.Error(writer, "unexpected method", http.StatusBadRequest)
		}
	}))
	defer server.Close()

	data, err := fetchOpenWRTWidgetData(context.Background(), WidgetConfig{
		Name:   "OpenWRT",
		Fields: widgetDefinitionByType["openwrt"].DefaultFields,
		Options: map[string]string{
			"endpoint": server.URL, "username": "admin", "password": "secret",
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	want := []WidgetValue{
		{Label: "Hostname", Value: "router"},
		{Label: "Model", Value: "Example Router"},
		{Label: "Version", Value: "23.05.2"},
	}
	if !reflect.DeepEqual(data.Fields, want) {
		t.Fatalf("unexpected OpenWRT fields: %#v", data.Fields)
	}
}

func TestOpenWRTWidgetAdapterLoadsConfiguredInterface(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		body, err := io.ReadAll(request.Body)
		if err != nil {
			t.Errorf("read OpenWRT request: %v", err)
			return
		}
		var rpc struct {
			Params []any `json:"params"`
		}
		if err := json.Unmarshal(body, &rpc); err != nil || len(rpc.Params) != 4 {
			t.Errorf("invalid OpenWRT RPC request: %s", body)
			return
		}
		object, _ := rpc.Params[1].(string)
		method, _ := rpc.Params[2].(string)
		switch object + "." + method {
		case "session.login":
			fmt.Fprint(writer, `{"result":[0,{"ubus_rpc_session":"token"}]}`)
		case "system.board":
			fmt.Fprint(writer, `{"result":[0,{"hostname":"router","model":"Example","release":{"version":"24.10"}}]}`)
		case "network.device.status":
			fmt.Fprint(writer, `{"result":[0,{"eth0":{"up":true,"statistics":{"rx_bytes":1234,"tx_bytes":5678}}}]}`)
		default:
			t.Errorf("unexpected OpenWRT RPC method %s", object+"."+method)
			http.Error(writer, "unexpected method", http.StatusBadRequest)
		}
	}))
	defer server.Close()

	fields := []WidgetField{
		{Label: "Up", Path: "up"},
		{Label: "Received", Path: "bytesRx"},
		{Label: "Sent", Path: "bytesTx"},
	}
	data, err := fetchOpenWRTWidgetData(context.Background(), WidgetConfig{
		Name: "OpenWRT", Fields: fields,
		Options: map[string]string{
			"endpoint": server.URL, "username": "admin", "password": "secret", "interfaceName": "eth0",
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	want := []WidgetValue{
		{Label: "Up", Value: "true"},
		{Label: "Received", Value: "1234"},
		{Label: "Sent", Value: "5678"},
	}
	if !reflect.DeepEqual(data.Fields, want) {
		t.Fatalf("unexpected OpenWRT interface fields: %#v", data.Fields)
	}
}

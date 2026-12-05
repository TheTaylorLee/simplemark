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

func TestOpenMediaVaultWidgetAdapterLoadsDownloadQueueOnly(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.URL.Path != "/rpc.php" {
			http.NotFound(writer, request)
			return
		}

		body, err := io.ReadAll(request.Body)
		if err != nil {
			t.Errorf("read OpenMediaVault request: %v", err)
		}
		var rpc struct {
			Service string         `json:"service"`
			Method  string         `json:"method"`
			Params  map[string]any `json:"params"`
		}
		if err := json.Unmarshal(body, &rpc); err != nil {
			t.Errorf("decode OpenMediaVault request: %v", err)
			return
		}
		switch rpc.Service + "." + rpc.Method {
		case "session.login":
			if rpc.Params["username"] != "viewer" || rpc.Params["password"] != "secret" {
				t.Errorf("unexpected login credentials: %#v", rpc.Params)
			}
			http.SetCookie(writer, &http.Cookie{Name: "X-OPENMEDIAVAULT-SESSIONID", Value: "session"})
			fmt.Fprint(writer, `{"response":{"authenticated":true}}`)
		case "downloader.getDownloadList":
			if cookie, err := request.Cookie("X-OPENMEDIAVAULT-SESSIONID"); err != nil || cookie.Value != "session" {
				t.Errorf("OpenMediaVault session cookie was not sent")
			}
			fmt.Fprint(writer, `{"response":{"data":[{"downloading":true},{"downloading":false},{"downloading":true}]}}`)
		default:
			t.Errorf("unexpected OpenMediaVault RPC method %q", rpc.Service+"."+rpc.Method)
			http.Error(writer, "unexpected method", http.StatusBadRequest)
		}
	}))
	defer server.Close()

	data, err := fetchOpenMediaVaultWidgetData(context.Background(), WidgetConfig{
		Name:   "OpenMediaVault",
		Fields: widgetDefinitionByType["openmediavault"].DefaultFields,
		Options: map[string]string{
			"endpoint": server.URL, "username": "viewer", "password": "secret",
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	want := []WidgetValue{
		{Label: "Downloading", Value: "2"},
		{Label: "Total downloads", Value: "3"},
	}
	if !reflect.DeepEqual(data.Fields, want) {
		t.Fatalf("unexpected OpenMediaVault fields: %#v", data.Fields)
	}
}

func TestOpenMediaVaultWidgetAdapterSupportsDocumentedMethods(t *testing.T) {
	tests := []struct {
		name   string
		method string
		fields []WidgetField
		want   []WidgetValue
	}{
		{
			name:   "services",
			method: "services.getStatus",
			fields: []WidgetField{
				{Label: "Running", Path: "running"},
				{Label: "Stopped", Path: "stopped"},
				{Label: "Total", Path: "total"},
			},
			want: []WidgetValue{
				{Label: "Running", Value: "1"},
				{Label: "Stopped", Value: "1"},
				{Label: "Total", Value: "2"},
			},
		},
		{
			name:   "SMART",
			method: "smart.getListBg",
			fields: []WidgetField{{Label: "Passed", Path: "passed"}, {Label: "Failed", Path: "failed"}},
			want:   []WidgetValue{{Label: "Passed", Value: "1"}, {Label: "Failed", Value: "1"}},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
				body, err := io.ReadAll(request.Body)
				if err != nil {
					t.Errorf("read OpenMediaVault request: %v", err)
					return
				}
				var rpc struct {
					Service string `json:"service"`
					Method  string `json:"method"`
				}
				if err := json.Unmarshal(body, &rpc); err != nil {
					t.Errorf("decode OpenMediaVault request: %v", err)
					return
				}
				switch rpc.Service + "." + rpc.Method {
				case "session.login":
					fmt.Fprint(writer, `{"response":{"authenticated":true}}`)
				case "services.getStatus":
					fmt.Fprint(writer, `{"response":{"data":[{"running":true},{"running":false}]}}`)
				case "smart.getListBg":
					fmt.Fprint(writer, `{"response":"smart-output"}`)
				case "exec.getOutput":
					fmt.Fprint(writer, `{"response":{"running":false,"output":"{\"data\":[{\"monitor\":true,\"overallstatus\":\"GOOD\"},{\"monitor\":true,\"overallstatus\":\"FAILED\"},{\"monitor\":false,\"overallstatus\":\"FAILED\"}]}"}}`)
				default:
					t.Errorf("unexpected OpenMediaVault RPC method %q", rpc.Service+"."+rpc.Method)
					http.Error(writer, "unexpected method", http.StatusBadRequest)
				}
			}))
			defer server.Close()

			data, err := fetchOpenMediaVaultWidgetData(context.Background(), WidgetConfig{
				Name:    "OpenMediaVault",
				Fields:  test.fields,
				Options: map[string]string{"endpoint": server.URL, "username": "viewer", "password": "secret", "method": test.method},
			})
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(data.Fields, test.want) {
				t.Fatalf("unexpected OpenMediaVault fields: %#v", data.Fields)
			}
		})
	}
}

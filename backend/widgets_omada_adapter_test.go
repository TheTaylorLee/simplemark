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

func TestOmadaWidgetAdapterLoadsSiteCountsWithoutHealthMetrics(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		switch request.URL.Path {
		case "/api/info":
			fmt.Fprint(writer, `{"errorCode":0,"result":{"omadacId":"controller-1","controllerVer":"5.14.32"}}`)
		case "/controller-1/api/v2/login":
			body, err := io.ReadAll(request.Body)
			if err != nil {
				t.Errorf("read login request: %v", err)
			}
			var credentials map[string]string
			if err := json.Unmarshal(body, &credentials); err != nil {
				t.Errorf("decode login request: %v", err)
			}
			if credentials["username"] != "viewer" || credentials["password"] != "secret" {
				t.Errorf("unexpected login credentials: %#v", credentials)
			}
			http.SetCookie(writer, &http.Cookie{Name: "TPOMADA_SESSIONID", Value: "session"})
			fmt.Fprint(writer, `{"errorCode":0,"result":{"token":"csrf-token"}}`)
		case "/controller-1/api/v2/sites":
			if request.URL.Query().Get("token") != "csrf-token" || request.Header.Get("Csrf-Token") != "csrf-token" {
				t.Errorf("Omada site request did not include its session token")
			}
			if cookie, err := request.Cookie("TPOMADA_SESSIONID"); err != nil || cookie.Value != "session" {
				t.Errorf("Omada session cookie was not sent")
			}
			fmt.Fprint(writer, `{"errorCode":0,"result":{"data":[{"id":"site-id","name":"Home"}]}}`)
		case "/controller-1/api/v2/sites/site-id/dashboard/overviewDiagram":
			fmt.Fprint(writer, `{"errorCode":0,"result":{"totalClientNum":17,"connectedApNum":4}}`)
		default:
			t.Errorf("unexpected Omada request path %q", request.URL.String())
			http.NotFound(writer, request)
		}
	}))
	defer server.Close()

	data, err := fetchOmadaWidgetData(context.Background(), WidgetConfig{
		Name:   "Omada",
		Fields: widgetDefinitionByType["omada"].DefaultFields,
		Options: map[string]string{
			"endpoint": server.URL, "username": "viewer", "password": "secret", "site": "Home",
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	want := []WidgetValue{
		{Label: "Connected access points", Value: "4"},
		{Label: "Clients", Value: "17"},
	}
	if !reflect.DeepEqual(data.Fields, want) {
		t.Fatalf("unexpected Omada fields: %#v", data.Fields)
	}
}

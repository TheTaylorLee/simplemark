package main

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
)

func TestSyncthingWidgetAdapterCountsFoldersAndRemoteDevices(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.Header.Get("X-API-Key") != "st-key" {
			http.Error(writer, "missing API key", http.StatusUnauthorized)
			return
		}
		switch request.URL.Path {
		case "/rest/system/version":
			fmt.Fprint(writer, `{"version":"v1.27.0"}`)
		case "/rest/config/folders":
			fmt.Fprint(writer, `[{"id":"a"},{"id":"b"}]`)
		case "/rest/config/devices":
			fmt.Fprint(writer, `[{"id":"self"},{"id":"x"},{"id":"y"}]`)
		case "/rest/system/connections":
			fmt.Fprint(writer, `{"connections":{"x":{"connected":true},"y":{"connected":false}}}`)
		case "/rest/system/error":
			fmt.Fprint(writer, `{"errors":[{"when":"now","message":"boom"}]}`)
		default:
			http.NotFound(writer, request)
		}
	}))
	defer server.Close()

	data, err := fetchSyncthingWidgetData(context.Background(), WidgetConfig{
		Name: "Syncthing", Fields: widgetDefinitionByType["syncthing"].DefaultFields,
		Options: map[string]string{"endpoint": server.URL, "api_key": "st-key"},
	})
	if err != nil {
		t.Fatal(err)
	}
	want := []WidgetValue{
		{Label: "Folders", Value: "2"},
		{Label: "Devices", Value: "2"}, {Label: "Connected", Value: "1"}, {Label: "Errors", Value: "1"},
	}
	if !reflect.DeepEqual(data.Fields, want) {
		t.Fatalf("unexpected Syncthing fields: %#v", data.Fields)
	}
}

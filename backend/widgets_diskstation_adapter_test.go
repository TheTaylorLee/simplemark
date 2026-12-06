package main

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
)

func TestDiskStationWidgetAdapterLoadsSelectedVolumeCapacityOnly(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		switch request.URL.Query().Get("api") {
		case "SYNO.API.Info":
			fmt.Fprint(writer, `{"success":true,"data":{"SYNO.API.Auth":{"path":"entry.cgi","maxVersion":7},"SYNO.Core.System":{"path":"entry.cgi","maxVersion":3}}}`)
		case "SYNO.API.Auth":
			if request.URL.Query().Get("account") != "viewer" || request.URL.Query().Get("passwd") != "secret" {
				t.Errorf("DiskStation credentials were not sent")
			}
			http.SetCookie(writer, &http.Cookie{Name: "id", Value: "session-id"})
			fmt.Fprint(writer, `{"success":true,"data":{"sid":"session-id"}}`)
		case "SYNO.Core.System":
			if cookie, err := request.Cookie("id"); err != nil || cookie.Value != "session-id" {
				t.Errorf("DiskStation session cookie was not sent")
			}
			if request.URL.Query().Get("method") != "info" {
				t.Errorf("unexpected DiskStation system method %q", request.URL.Query().Get("method"))
			}
			if request.URL.Query().Get("type") == "storage" {
				fmt.Fprint(writer, `{"success":true,"data":{"vol_info":[{"name":"volume_1","total_size":"2000","used_size":"1000"},{"name":"volume_2","total_size":"10000000000","used_size":"6000000000"}]}}`)
				return
			}
			t.Errorf("unexpected DiskStation system type %q", request.URL.Query().Get("type"))
			http.NotFound(writer, request)
		default:
			http.NotFound(writer, request)
		}
	}))
	defer server.Close()

	data, err := fetchDiskStationWidgetData(context.Background(), WidgetConfig{
		Name: "DiskStation", Fields: widgetDefinitionByType["diskstation"].DefaultFields,
		Options: map[string]string{
			"endpoint": server.URL, "username": "viewer", "password": "secret", "volume": "volume_2",
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	want := []WidgetValue{
		{Label: "Volume available", Value: "3.7 GiB"},
	}
	if !reflect.DeepEqual(data.Fields, want) {
		t.Fatalf("unexpected DiskStation fields: %#v", data.Fields)
	}
}

package main

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
)

func TestMikrotikWidgetAdapterMapsLeaseCountWithoutMonitoring(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.Header.Get("Authorization") != basicWidgetAuthorization("admin", "secret") {
			t.Errorf("Mikrotik credentials were not sent using Basic Auth")
		}
		switch request.URL.Path {
		case "/rest/ip/dhcp-server/lease":
			if request.URL.Query().Get(".proplist") != "address" {
				t.Errorf("Mikrotik lease request did not restrict returned fields")
			}
			fmt.Fprint(writer, `[{"address":"192.168.1.2"},{"address":"192.168.1.3"}]`)
		default:
			http.NotFound(writer, request)
		}
	}))
	defer server.Close()

	data, err := fetchMikrotikWidgetData(context.Background(), WidgetConfig{
		Name: "Mikrotik", Fields: widgetDefinitionByType["mikrotik"].DefaultFields,
		Options: map[string]string{"endpoint": server.URL, "username": "admin", "password": "secret"},
	})
	if err != nil {
		t.Fatal(err)
	}
	want := []WidgetValue{
		{Label: "DHCP leases", Value: "2"},
	}
	if !reflect.DeepEqual(data.Fields, want) {
		t.Fatalf("unexpected Mikrotik fields: %#v", data.Fields)
	}
}

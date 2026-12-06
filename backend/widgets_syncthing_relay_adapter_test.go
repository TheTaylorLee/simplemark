package main

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
)

func TestSyncthingRelayWidgetAdapterOmitsTransferRateAndFormatsTraffic(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.Method != http.MethodGet || request.URL.Path != "/status" {
			t.Errorf("unexpected Syncthing relay request: %s %s", request.Method, request.URL.Path)
		}
		fmt.Fprint(writer, `{"numActiveSessions":4,"numConnections":8,"bytesProxied":1048576,"kbps10s1m5m15m30m60m":[1,2,3,4,5,6]}`)
	}))
	defer server.Close()

	data, err := fetchSyncthingRelayWidgetData(context.Background(), WidgetConfig{
		Name: "Syncthing Relay Server", Fields: widgetDefinitionByType["syncthing-relay-server"].DefaultFields,
		Options: map[string]string{"endpoint": server.URL},
	})
	if err != nil {
		t.Fatal(err)
	}
	want := []WidgetValue{
		{Label: "Active sessions", Value: "4"},
		{Label: "Connections", Value: "8"},
		{Label: "Data relayed", Value: "1 MiB"},
	}
	if !reflect.DeepEqual(data.Fields, want) {
		t.Fatalf("unexpected Syncthing relay fields: %#v", data.Fields)
	}
}

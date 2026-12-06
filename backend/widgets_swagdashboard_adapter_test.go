package main

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
)

func TestSWAGDashboardWidgetAdapterMapsProxyStats(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.Method != http.MethodGet || request.URL.Path != "/" || request.URL.Query().Get("stats") != "true" {
			t.Errorf("unexpected SWAG Dashboard request: %s %s", request.Method, request.URL.String())
		}
		fmt.Fprint(writer, `{"proxied":10,"auth":3,"outdated":2,"banned":1}`)
	}))
	defer server.Close()

	data, err := fetchSWAGDashboardWidgetData(context.Background(), WidgetConfig{
		Name: "SWAG Dashboard", Fields: widgetDefinitionByType["swagdashboard"].DefaultFields,
		Options: map[string]string{"endpoint": server.URL},
	})
	if err != nil {
		t.Fatal(err)
	}
	want := []WidgetValue{
		{Label: "Proxied", Value: "10"},
		{Label: "Authenticated", Value: "3"},
		{Label: "Outdated", Value: "2"},
		{Label: "Banned", Value: "1"},
	}
	if !reflect.DeepEqual(data.Fields, want) {
		t.Fatalf("unexpected SWAG Dashboard fields: %#v", data.Fields)
	}
}

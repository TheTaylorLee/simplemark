package main

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
)

func TestDeveLanCacheWidgetAdapterFormatsByteTotals(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.Method != http.MethodGet || request.URL.Path != "/DownloadStats/GetTotalDownloadStats" {
			t.Errorf("unexpected DeveLanCacheUI request: %s %s", request.Method, request.URL.Path)
		}
		fmt.Fprint(writer, `{"totalCacheHitBytes":1048576,"totalCacheMissBytes":512}`)
	}))
	defer server.Close()

	data, err := fetchDeveLanCacheWidgetData(context.Background(), WidgetConfig{
		Name: "DeveLanCacheUI", Fields: widgetDefinitionByType["develancacheui"].DefaultFields,
		Options: map[string]string{"endpoint": server.URL},
	})
	if err != nil {
		t.Fatal(err)
	}
	want := []WidgetValue{
		{Label: "Cache hit bytes", Value: "1 MiB"},
		{Label: "Cache miss bytes", Value: "512 B"},
	}
	if !reflect.DeepEqual(data.Fields, want) {
		t.Fatalf("unexpected DeveLanCacheUI fields: %#v", data.Fields)
	}
}

func TestQuiWidgetAdapterUsesAggregatedStatsAndAPIKey(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.URL.Path != "/api/torrents/cross-instance" || request.URL.Query().Get("limit") != "1" {
			t.Errorf("unexpected qui request: %s %s", request.Method, request.URL.String())
		}
		if request.Header.Get("X-API-Key") != "qui-key" {
			t.Errorf("qui API key was not sent")
		}
		fmt.Fprint(writer, `{"stats":{"seeding":4,"downloading":2,"totalDownloadSpeed":2048,"totalUploadSpeed":1024,"total":10,"error":1}}`)
	}))
	defer server.Close()

	data, err := fetchQuiWidgetData(context.Background(), WidgetConfig{
		Name: "qui", Fields: widgetDefinitionByType["qui"].DefaultFields,
		Options: map[string]string{"endpoint": server.URL, "key": "qui-key"},
	})
	if err != nil {
		t.Fatal(err)
	}
	want := []WidgetValue{
		{Label: "Leeching", Value: "2 / 2"},
		{Label: "Download rate", Value: "2.0 KiB/s"},
		{Label: "Seeding", Value: "4 / 4"},
		{Label: "Upload rate", Value: "1.0 KiB/s"},
	}
	if !reflect.DeepEqual(data.Fields, want) {
		t.Fatalf("unexpected qui fields: %#v", data.Fields)
	}
}

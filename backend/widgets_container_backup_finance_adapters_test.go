package main

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"testing"
)

func TestArcaneWidgetAdapterMapsContainerAndImageCounts(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.Header.Get("X-API-Key") != "arcane-key" {
			t.Errorf("Arcane API key was not sent")
		}
		switch request.URL.Path {
		case "/api/agents/env-1/containers/counts":
			fmt.Fprint(writer, `{"data":{"runningContainers":3,"stoppedContainers":2,"totalContainers":5}}`)
		case "/api/agents/env-1/images/counts":
			fmt.Fprint(writer, `{"data":{"totalImages":8,"imagesInuse":4,"imagesUnused":4}}`)
		case "/api/agents/env-1/images/updates/summary":
			fmt.Fprint(writer, `{"data":{"imagesWithUpdates":2}}`)
		default:
			http.NotFound(writer, request)
		}
	}))
	defer server.Close()

	data, err := fetchArcaneWidgetData(context.Background(), WidgetConfig{
		Name: "Arcane", Fields: widgetDefinitionByType["arcane"].DefaultFields,
		Options: map[string]string{
			"endpoint": server.URL, "environment": "env-1", "key": "arcane-key", "api_version": "2",
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	want := []WidgetValue{
		{Label: "Running", Value: "3"},
		{Label: "Stopped", Value: "2"},
		{Label: "Total", Value: "5"},
		{Label: "Image updates", Value: "2"},
	}
	if !reflect.DeepEqual(data.Fields, want) {
		t.Fatalf("unexpected Arcane fields: %#v", data.Fields)
	}
}

func TestBackrestWidgetAdapterAggregatesNonHealthPlanStatistics(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.Method != http.MethodPost || request.URL.Path != "/v1.Backrest/GetSummaryDashboard" {
			t.Errorf("unexpected Backrest request: %s %s", request.Method, request.URL.Path)
		}
		if request.Header.Get("Authorization") != basicWidgetAuthorization("admin", "secret") {
			t.Errorf("Backrest credentials were not sent using Basic Auth")
		}
		fmt.Fprint(writer, `{"planSummaries":[{"backupsSuccessLast30days":5,"backupsFailed30days":1,"bytesAddedLast30days":2048,"recentBackups":{"status":["STATUS_SUCCESS"]}},{"backupsSuccessLast30days":2,"backupsFailed30days":3,"bytesAddedLast30days":512,"recentBackups":{"status":["STATUS_ERROR"]}}]}`)
	}))
	defer server.Close()

	data, err := fetchBackrestWidgetData(context.Background(), WidgetConfig{
		Name: "Backrest", Fields: widgetDefinitionByType["backrest"].DefaultFields,
		Options: map[string]string{"endpoint": server.URL, "username": "admin", "password": "secret"},
	})
	if err != nil {
		t.Fatal(err)
	}
	want := []WidgetValue{
		{Label: "Backup plans", Value: "2"},
		{Label: "Successful backups (30 days)", Value: "7"},
		{Label: "Bytes added (30 days)", Value: "2560"},
	}
	if !reflect.DeepEqual(data.Fields, want) {
		t.Fatalf("unexpected Backrest fields: %#v", data.Fields)
	}
}

func TestCoinMarketCapWidgetAdapterMapsConfiguredCurrencyAndInterval(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.URL.Path != "/v1/cryptocurrency/quotes/latest" {
			t.Errorf("unexpected CoinMarketCap path %q", request.URL.Path)
		}
		if request.URL.Query().Get("symbol") != "BTC" || request.URL.Query().Get("convert") != "EUR" {
			t.Errorf("unexpected CoinMarketCap query: %v", request.URL.Query())
		}
		if request.Header.Get("X-CMC_PRO_API_KEY") != "cmc-key" {
			t.Errorf("CoinMarketCap API key was not sent")
		}
		fmt.Fprint(writer, `{"data":{"BTC":{"symbol":"BTC","quote":{"EUR":{"price":60000.25,"market_cap":1000000,"volume_24h":50000,"percent_change_1h":0.5,"percent_change_24h":1.25,"percent_change_7d":3.5,"percent_change_30d":8.75}}}}}`)
	}))
	defer server.Close()
	root, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}

	data, err := fetchCoinMarketCapWidgetDataAtRoot(context.Background(), WidgetConfig{
		Name: "Coin Market Cap", Fields: widgetDefinitionByType["coin-market-cap"].DefaultFields,
		Options: map[string]string{"symbol": "BTC", "key": "cmc-key", "currency": "EUR", "interval": "7d"},
	}, root)
	if err != nil {
		t.Fatal(err)
	}
	want := []WidgetValue{
		{Label: "Price", Value: "EUR 60000.25"},
		{Label: "Change", Value: "+3.50%"},
		{Label: "Market cap", Value: "EUR 1000000"},
		{Label: "Volume", Value: "EUR 50000"},
	}
	if !reflect.DeepEqual(data.Fields, want) {
		t.Fatalf("unexpected CoinMarketCap fields: %#v", data.Fields)
	}
}

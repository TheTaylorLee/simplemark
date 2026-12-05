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

func TestJackettWidgetAdapterCountsConfiguredAndErroredIndexers(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.Method != http.MethodGet || request.URL.Path != "/api/v2.0/indexers" {
			t.Errorf("unexpected Jackett request: %s %s", request.Method, request.URL.Path)
		}
		if request.URL.Query().Get("apikey") != "jackett-key" || request.URL.Query().Get("configured") != "true" {
			t.Errorf("unexpected Jackett query: %v", request.URL.Query())
		}
		fmt.Fprint(writer, `[{"last_error":""},{"last_error":"timeout"},{"last_error":"  "}]`)
	}))
	defer server.Close()

	data, err := fetchJackettWidgetData(context.Background(), WidgetConfig{
		Name: "Jackett", Fields: widgetDefinitionByType["jackett"].DefaultFields,
		Options: map[string]string{"endpoint": server.URL, "key": "jackett-key"},
	})
	if err != nil {
		t.Fatal(err)
	}
	want := []WidgetValue{
		{Label: "Configured indexers", Value: "3"},
		{Label: "Errored indexers", Value: "1"},
	}
	if !reflect.DeepEqual(data.Fields, want) {
		t.Fatalf("unexpected Jackett fields: %#v", data.Fields)
	}
}

func TestStashWidgetAdapterSendsGraphQLAndMapsStats(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.Method != http.MethodPost || request.URL.Path != "/graphql" {
			t.Errorf("unexpected Stash request: %s %s", request.Method, request.URL.Path)
		}
		if request.URL.Query().Get("apikey") != "stash-key" {
			t.Errorf("Stash API key was not sent in the query")
		}
		fmt.Fprint(writer, `{"data":{"stats":{"scene_count":23,"image_count":42,"performer_count":5}}}`)
	}))
	defer server.Close()

	fields := []WidgetField{
		{Label: "Scenes", Path: "scene_count"},
		{Label: "Images", Path: "image_count"},
		{Label: "Performers", Path: "performer_count"},
	}
	data, err := fetchStashWidgetData(context.Background(), WidgetConfig{
		Name: "Stash", Fields: fields,
		Options: map[string]string{"endpoint": server.URL, "key": "stash-key"},
	})
	if err != nil {
		t.Fatal(err)
	}
	want := []WidgetValue{
		{Label: "Scenes", Value: "23"},
		{Label: "Images", Value: "42"},
		{Label: "Performers", Value: "5"},
	}
	if !reflect.DeepEqual(data.Fields, want) {
		t.Fatalf("unexpected Stash fields: %#v", data.Fields)
	}
}

func TestTdarrWidgetAdapterSumsStatisticsTables(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.Method != http.MethodPost || request.URL.Path != "/api/v2/cruddb" {
			t.Errorf("unexpected Tdarr request: %s %s", request.Method, request.URL.Path)
		}
		if request.Header.Get("x-api-key") != "tdarr-key" {
			t.Errorf("Tdarr API key was not sent")
		}
		fmt.Fprint(writer, `{"table1ViewableCount":2,"table1Count":8,"table2ViewableCount":3,"table4Count":4,"table5Count":5,"table6Count":6,"sizeDiff":1.25}`)
	}))
	defer server.Close()

	data, err := fetchTdarrWidgetData(context.Background(), WidgetConfig{
		Name: "Tdarr", Fields: widgetDefinitionByType["tdarr"].DefaultFields,
		Options: map[string]string{"endpoint": server.URL, "key": "tdarr-key"},
	})
	if err != nil {
		t.Fatal(err)
	}
	want := []WidgetValue{
		{Label: "Queue", Value: "6"},
		{Label: "Processed", Value: "8"},
		{Label: "Errored", Value: "6"},
		{Label: "Space saved (GB)", Value: "1.25"},
	}
	if !reflect.DeepEqual(data.Fields, want) {
		t.Fatalf("unexpected Tdarr fields: %#v", data.Fields)
	}
}

func TestXTeVeWidgetAdapterMapsDottedStreamCounts(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.Method != http.MethodPost || request.URL.Path != "/api/" {
			t.Errorf("unexpected xTeVe request: %s %s", request.Method, request.URL.Path)
		}
		fmt.Fprint(writer, `{"streams.all":12,"streams.active":3,"streams.xepg":4}`)
	}))
	defer server.Close()

	data, err := fetchXTeVeWidgetData(context.Background(), WidgetConfig{
		Name: "xTeVe", Fields: widgetDefinitionByType["xteve"].DefaultFields,
		Options: map[string]string{"endpoint": server.URL},
	})
	if err != nil {
		t.Fatal(err)
	}
	want := []WidgetValue{
		{Label: "All streams", Value: "12"},
		{Label: "Active streams", Value: "3"},
		{Label: "xEPG streams", Value: "4"},
	}
	if !reflect.DeepEqual(data.Fields, want) {
		t.Fatalf("unexpected xTeVe fields: %#v", data.Fields)
	}
}

func TestPeaNUTWidgetAdapterMapsIdentityWithoutMonitoringMetrics(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.Method != http.MethodGet || request.URL.Path != "/api/v1/devices/ups-office" {
			t.Errorf("unexpected PeaNUT request: %s %s", request.Method, request.URL.Path)
		}
		if request.Header.Get("Authorization") != basicWidgetAuthorization("viewer", "secret") {
			t.Errorf("PeaNUT credentials were not sent using Basic Auth")
		}
		fmt.Fprint(writer, `{"device.model":"Smart-UPS","battery.charge":87,"ups.load":31,"ups.status":"OL"}`)
	}))
	defer server.Close()

	data, err := fetchPeaNUTWidgetData(context.Background(), WidgetConfig{
		Name: "PeaNUT", Fields: widgetDefinitionByType["peanut"].DefaultFields,
		Options: map[string]string{
			"endpoint": server.URL, "ups_name": "ups-office", "username": "viewer", "password": "secret",
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	want := []WidgetValue{
		{Label: "UPS name", Value: "ups-office"},
		{Label: "Model", Value: "Smart-UPS"},
	}
	if !reflect.DeepEqual(data.Fields, want) {
		t.Fatalf("unexpected PeaNUT fields: %#v", data.Fields)
	}
}

func TestStocksWidgetAdapterLoadsQuoteAndMarketStatus(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		switch request.URL.Path {
		case "/api/v1/quote":
			if request.URL.Query().Get("symbol") != "AAPL" || request.URL.Query().Get("token") != "finnhub-key" {
				t.Errorf("unexpected Finnhub quote query: %v", request.URL.Query())
			}
			fmt.Fprint(writer, `{"c":192.45,"d":1.25,"dp":0.65}`)
		case "/api/v1/stock/market-status":
			if request.URL.Query().Get("exchange") != "US" || request.URL.Query().Get("token") != "finnhub-key" {
				t.Errorf("unexpected Finnhub market query: %v", request.URL.Query())
			}
			fmt.Fprint(writer, `{"isOpen":true}`)
		default:
			http.NotFound(writer, request)
		}
	}))
	defer server.Close()
	root, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}

	data, err := fetchStocksWidgetDataAtRoot(context.Background(), WidgetConfig{
		Name: "Stocks", Fields: widgetDefinitionByType["stocks"].DefaultFields,
		Options: map[string]string{"symbol": "AAPL", "api_key": "finnhub-key"},
	}, root)
	if err != nil {
		t.Fatal(err)
	}
	want := []WidgetValue{
		{Label: "Price", Value: "$192.45"},
		{Label: "Change", Value: "+1.25"},
		{Label: "Change percent", Value: "+0.65%"},
		{Label: "US market", Value: "Open"},
	}
	if !reflect.DeepEqual(data.Fields, want) {
		t.Fatalf("unexpected Stocks fields: %#v", data.Fields)
	}
}

package main

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
)

func TestBookOrbitWidgetAdapterUsesAPIKeyAndMapsStatistics(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.Header.Get("X-API-Key") != "bookorbit-key" {
			t.Errorf("BookOrbit API key was not sent")
		}
		switch request.URL.Path {
		case "/api/v1/statistics/summary":
			fmt.Fprint(writer, `{"totalBooks":40,"totalAuthors":12,"totalSeries":8,"totalStorageBytes":2048}`)
		case "/api/v1/user-statistics/summary":
			fmt.Fprint(writer, `{"inProgressBooks":3,"completedBooks":9}`)
		default:
			http.NotFound(writer, request)
		}
	}))
	defer server.Close()

	data, err := fetchBookOrbitWidgetData(context.Background(), WidgetConfig{
		Name: "BookOrbit", Fields: widgetDefinitionByType["bookorbit"].DefaultFields,
		Options: map[string]string{"endpoint": server.URL, "key": "bookorbit-key"},
	})
	if err != nil {
		t.Fatal(err)
	}
	want := []WidgetValue{
		{Label: "Books", Value: "40"},
		{Label: "Authors", Value: "12"},
		{Label: "Reading", Value: "3"},
		{Label: "Finished", Value: "9"},
	}
	if !reflect.DeepEqual(data.Fields, want) {
		t.Fatalf("unexpected BookOrbit fields: %#v", data.Fields)
	}
}

func TestBookOrbitWidgetAdapterLogsInWhenAPIKeyIsNotConfigured(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		switch request.URL.Path {
		case "/api/v1/auth/login":
			if request.Method != http.MethodPost || request.Header.Get("Content-Type") != "application/json" {
				t.Errorf("unexpected BookOrbit login request: %s %s", request.Method, request.URL.Path)
			}
			fmt.Fprint(writer, `{"accessToken":"access-token"}`)
		case "/api/v1/statistics/summary", "/api/v1/user-statistics/summary":
			if request.Header.Get("Authorization") != "Bearer access-token" {
				t.Errorf("BookOrbit access token was not sent")
			}
			if request.URL.Path == "/api/v1/statistics/summary" {
				fmt.Fprint(writer, `{"totalBooks":1}`)
			} else {
				fmt.Fprint(writer, `{"inProgressBooks":2,"completedBooks":3}`)
			}
		default:
			http.NotFound(writer, request)
		}
	}))
	defer server.Close()

	data, err := fetchBookOrbitWidgetData(context.Background(), WidgetConfig{
		Name: "BookOrbit", Fields: widgetDefinitionByType["bookorbit"].DefaultFields,
		Options: map[string]string{"endpoint": server.URL, "username": "reader", "password": "secret"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(data.Fields) != 4 || data.Fields[0].Value != "1" || data.Fields[2].Value != "2" || data.Fields[3].Value != "3" {
		t.Fatalf("unexpected BookOrbit fields: %#v", data.Fields)
	}
}

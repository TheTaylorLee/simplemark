package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
)

func TestKomodoWidgetAdapterUsesReadOnlySummaryAPI(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.Method != http.MethodPost || request.URL.Path != "/read" {
			t.Errorf("unexpected Komodo request: %s %s", request.Method, request.URL.Path)
		}

		if request.Header.Get("X-API-Key") != "komodo-key" || request.Header.Get("X-API-Secret") != "komodo-secret" {
			t.Errorf("Komodo API credentials were not sent")
		}
		var payload struct {
			Type string `json:"type"`
		}
		if err := json.NewDecoder(request.Body).Decode(&payload); err != nil {
			t.Fatal(err)
		}
		if payload.Type != "GetDockerContainersSummary" {
			t.Errorf("unexpected Komodo read type %q", payload.Type)
		}
		fmt.Fprint(writer, `{"total":7,"running":5,"stopped":2,"unhealthy":1}`)
	}))
	defer server.Close()

	data, err := fetchKomodoWidgetData(context.Background(), WidgetConfig{
		Name: "Komodo", Fields: widgetDefinitionByType["komodo"].DefaultFields,
		Options: map[string]string{
			"endpoint": server.URL, "key": "komodo-key", "secret": "komodo-secret", "mode": "containers",
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	want := []WidgetValue{
		{Label: "Total", Value: "7"},
		{Label: "Running", Value: "5"},
		{Label: "Stopped", Value: "2"},
	}
	if !reflect.DeepEqual(data.Fields, want) {
		t.Fatalf("unexpected Komodo fields: %#v", data.Fields)
	}
}

func TestKomodoHomepageOptionsAndSummaryPrecedence(t *testing.T) {
	requested := make(map[string]bool)
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		var payload struct {
			Type string `json:"type"`
		}
		if err := json.NewDecoder(request.Body).Decode(&payload); err != nil {
			t.Fatal(err)
		}
		requested[payload.Type] = true
		switch payload.Type {
		case "GetServersSummary":
			fmt.Fprint(writer, `{"total":2}`)
		case "GetStacksSummary":
			fmt.Fprint(writer, `{"total":3,"running":2,"stopped":1}`)
		case "GetDockerContainersSummary":
			fmt.Fprint(writer, `{"total":8,"running":6,"stopped":2}`)
		default:
			t.Errorf("unexpected Komodo read type %q", payload.Type)
			http.NotFound(writer, request)
		}
	}))
	defer server.Close()

	for _, name := range []string{"show_summary", "show_stacks"} {
		option := findWidgetOption(t, "komodo", name)
		if option.Type != "checkbox" || option.Default != "false" {
			t.Errorf("unexpected Komodo %s option: %#v", name, option)
		}
	}
	data, err := fetchKomodoWidgetData(context.Background(), WidgetConfig{
		Name: "Komodo",
		Fields: []WidgetField{
			{Label: "Servers", Path: "servers"},
			{Label: "Stacks", Path: "stacks"},
			{Label: "Containers", Path: "containers"},
		},
		Options: map[string]string{
			"endpoint": server.URL, "key": "komodo-key", "secret": "komodo-secret",
			"show_summary": "true", "show_stacks": "true",
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(data.Fields, []WidgetValue{
		{Label: "Servers", Value: "2"},
		{Label: "Stacks", Value: "3"},
		{Label: "Containers", Value: "8"},
	}) {
		t.Fatalf("unexpected Komodo summary fields: %#v", data.Fields)
	}
	if len(requested) != 3 {
		t.Fatalf("summary mode did not request all summaries: %#v", requested)
	}
}

package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
)

func TestOctoPrintWidgetLoadsPrinterAndJobStats(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("apikey") != "printer-token" {
			http.Error(w, "missing API key", http.StatusUnauthorized)
			return
		}
		if r.Header.Get("Authorization") != "" {
			http.Error(w, "unexpected authorization header", http.StatusBadRequest)
			return
		}
		switch r.URL.Path {
		case "/octo/api/printer":
			_, _ = fmt.Fprint(w, `{
				"state":{"text":"Printing"},
				"temperature":{"tool0":{"actual":205.4},"bed":{"actual":60}}
			}`)
		case "/octo/api/job":
			_, _ = fmt.Fprint(w, `{"state":"Printing","progress":{"completion":42.125}}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	widget := WidgetConfig{
		Name:   "OctoPrint",
		Type:   "octoprint",
		Width:  4,
		Height: 1,
		Fields: widgetDefinitionByType["octoprint"].DefaultFields,
		Options: map[string]string{
			"endpoint": server.URL + "/octo",
			"api_key":  "printer-token",
		},
	}
	if err := validateWidgetConfig(widget); err != nil {
		t.Fatalf("valid OctoPrint config rejected: %v", err)
	}
	data, err := fetchWidgetData(httptest.NewRequest(http.MethodGet, "/", nil), widget)
	if err != nil {
		t.Fatal(err)
	}
	want := []WidgetValue{
		{Label: "Printer state", Value: "Printing"},
		{Label: "Tool temperature", Value: "205.4 °C"},
		{Label: "Bed temperature", Value: "60.0 °C"},
		{Label: "Job completion", Value: "42.12%"},
	}
	if !reflect.DeepEqual(data.Fields, want) {
		t.Fatalf("unexpected fields: got %#v, want %#v", data.Fields, want)
	}
}

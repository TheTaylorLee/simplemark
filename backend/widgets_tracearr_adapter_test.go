package main

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
)

func TestTracearrWidgetAdapterLoadsActiveStreamsAndSummaryWithoutBandwidth(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.URL.Path != "/api/v1/public/streams" {
			http.NotFound(writer, request)
			return
		}
		if request.Header.Get("Authorization") != "Bearer test-api-key" {
			http.Error(writer, "missing API key", http.StatusUnauthorized)
			return
		}
		fmt.Fprint(writer, `{
			"data":[{"mediaType":"episode","mediaTitle":"The Finale","showTitle":"Example Show","state":"playing","username":"Alice","serverName":"Media Server","progressMs":30000,"durationMs":120000}],
			"summary":{"total":1,"transcodes":0,"directPlays":1,"totalBitrate":9876543}
		}`)
	}))
	defer server.Close()

	definition := widgetDefinitionByType["tracearr"]
	data, err := fetchTracearrWidgetData(context.Background(), WidgetConfig{
		Name: "Tracearr", Fields: definition.DefaultFields,
		Options: map[string]string{
			"endpoint": server.URL, "api_key": "test-api-key", "view": "both",
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if want := []WidgetValue{
		{Label: "Streams", Value: "1"},
		{Label: "Transcodes", Value: "0"},
		{Label: "Direct play", Value: "1"},
	}; !reflect.DeepEqual(data.Fields, want) {
		t.Fatalf("unexpected Tracearr fields: %#v", data.Fields)
	}
	if want := []WidgetValue{{Label: "playing", Value: "Example Show - The Finale", Additional: "Alice · Media Server", Progress: 25}}; !reflect.DeepEqual(data.Items, want) {
		t.Fatalf("unexpected Tracearr streams: %#v", data.Items)
	}
	if data.Layout != "tracearr-streams" {
		t.Fatalf("Tracearr layout = %q, want tracearr-streams", data.Layout)
	}
}

func TestTracearrWidgetProgressBoundsAndMissingDetails(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		fmt.Fprint(writer, `{"data":[
			{"progressMs":-10,"durationMs":100},
			{"progressMs":150,"durationMs":100},
			{"progressMs":10,"durationMs":0},
			{"progressMs":10,"durationMs":null}
		]}`)
	}))
	defer server.Close()

	data, err := fetchTracearrWidgetData(context.Background(), WidgetConfig{
		Options: map[string]string{"endpoint": server.URL, "api_key": "test-api-key"},
	})
	if err != nil {
		t.Fatal(err)
	}
	want := []WidgetValue{
		{Label: "Playing", Value: "Unknown stream", Additional: "Unknown user · Unknown server"},
		{Label: "Playing", Value: "Unknown stream", Additional: "Unknown user · Unknown server", Progress: 100},
		{Label: "Playing", Value: "Unknown stream", Additional: "Unknown user · Unknown server"},
		{Label: "Playing", Value: "Unknown stream", Additional: "Unknown user · Unknown server"},
	}
	if !reflect.DeepEqual(data.Items, want) {
		t.Fatalf("unexpected Tracearr streams: %#v", data.Items)
	}
}

func TestTracearrEmptyStreamsRespectView(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		fmt.Fprint(writer, `{"data":[],"summary":{"total":0,"transcodes":0,"directPlays":0}}`)
	}))
	defer server.Close()
	widget := WidgetConfig{
		Fields:  widgetDefinitionByType["tracearr"].DefaultFields,
		Options: map[string]string{"endpoint": server.URL, "api_key": "test-api-key", "view": "details"},
	}
	data, err := fetchTracearrWidgetData(context.Background(), widget)
	if err != nil {
		t.Fatal(err)
	}
	if data.Message != "" || data.Layout != "tracearr-streams" || len(data.Items) != 0 || len(data.Fields) != 0 {
		t.Fatalf("unexpected empty details view: %#v", data)
	}
	for _, view := range []string{"summary", "both"} {
		widget.Options["view"] = view
		data, err = fetchTracearrWidgetData(context.Background(), widget)
		if err != nil || len(data.Fields) != 3 || data.Fields[0].Value != "0" || data.Message != "" {
			t.Fatalf("unexpected empty %s view: %#v, %v", view, data, err)
		}
	}
}

func TestTracearrWidgetCatalogHasSecureOptionsAndNoBandwidthField(t *testing.T) {
	definition, exists := widgetDefinitionByType["tracearr"]
	if !exists {
		t.Fatal("Tracearr is missing from the widget catalog")
	}
	if len(definition.DefaultFields) != 3 {
		t.Fatalf("expected 3 selectable fields, got %d", len(definition.DefaultFields))
	}
	for _, field := range definition.DefaultFields {
		if field.Path == "bitrate" || field.Path == "totalBitrate" {
			t.Fatalf("Tracearr bandwidth field should be omitted: %#v", field)
		}
	}
	if !widgetOptionIsSecret("tracearr", "api_key") {
		t.Fatal("Tracearr API key should be treated as secret")
	}
}

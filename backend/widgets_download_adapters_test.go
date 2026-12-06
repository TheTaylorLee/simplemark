package main

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
)

func TestTransmissionWidgetAdapter(t *testing.T) {
	requestCount := 0
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		requestCount++
		if request.Method != http.MethodPost || request.URL.Path != "/transmission/rpc" {
			t.Errorf("unexpected request: %s %s", request.Method, request.URL.Path)
		}
		if request.Header.Get("Authorization") != "Basic "+base64.StdEncoding.EncodeToString([]byte("transmission-user:secret")) {
			t.Errorf("unexpected Authorization header: %q", request.Header.Get("Authorization"))
		}
		if request.Header.Get("Content-Type") != "application/json" {
			t.Errorf("unexpected Content-Type: %q", request.Header.Get("Content-Type"))
		}
		if requestCount == 1 && request.Header.Get("X-Transmission-Session-Id") != "" {
			t.Errorf("first request unexpectedly had a session ID")
		}
		if requestCount == 2 && request.Header.Get("X-Transmission-Session-Id") != "session-token" {
			t.Errorf("retry did not send the Transmission session ID")
		}

		var payload struct {
			Method    string `json:"method"`
			Arguments struct {
				Fields []string `json:"fields"`
			} `json:"arguments"`
		}
		if err := json.NewDecoder(request.Body).Decode(&payload); err != nil {
			t.Errorf("decode Transmission request: %v", err)
		}
		if payload.Method != "torrent-get" || !reflect.DeepEqual(payload.Arguments.Fields, []string{"percentDone", "status", "rateDownload", "rateUpload"}) {
			t.Errorf("unexpected Transmission request payload: %+v", payload)
		}

		if requestCount == 1 {
			writer.Header().Set("X-Transmission-Session-Id", "session-token")
			writer.WriteHeader(http.StatusConflict)
			return
		}
		writer.Header().Set("Content-Type", "application/json")
		fmt.Fprint(writer, `{"result":"success","arguments":{"torrents":[{"percentDone":0.5,"rateDownload":512,"rateUpload":256},{"percentDone":1,"rateDownload":1024,"rateUpload":256}]}}`)
	}))
	defer server.Close()

	data, err := fetchWidgetData(httptest.NewRequest(http.MethodGet, "/", nil), WidgetConfig{
		Type:   transmissionWidgetType,
		Name:   "Transmission",
		Fields: widgetDefinitionByType[transmissionWidgetType].DefaultFields,
		Options: map[string]string{
			"endpoint": server.URL,
			"username": "transmission-user",
			"password": "secret",
		},
	})
	if err != nil {
		t.Fatalf("fetchWidgetData returned error: %v", err)
	}
	if requestCount != 2 {
		t.Fatalf("expected 2 Transmission requests for session negotiation, got %d", requestCount)
	}
	want := []WidgetValue{
		{Label: "Leeching", Value: "1"},
		{Label: "Download rate", Value: "1.5 KiB/s"},
		{Label: "Seeding", Value: "1"},
		{Label: "Upload rate", Value: "512 B/s"},
	}
	if !reflect.DeepEqual(data.Fields, want) {
		t.Fatalf("unexpected Transmission metrics: %#v", data.Fields)
	}
}

func TestNZBGetWidgetAdapter(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.Method != http.MethodPost || request.URL.Path != "/nzbget/jsonrpc" {
			t.Errorf("unexpected request: %s %s", request.Method, request.URL.Path)
		}
		if request.Header.Get("Authorization") != "Basic "+base64.StdEncoding.EncodeToString([]byte("nzb-user:secret")) {
			t.Errorf("unexpected Authorization header: %q", request.Header.Get("Authorization"))
		}
		if request.Header.Get("Content-Type") != "application/json" {
			t.Errorf("unexpected Content-Type: %q", request.Header.Get("Content-Type"))
		}
		var payload map[string]any
		if err := json.NewDecoder(request.Body).Decode(&payload); err != nil {
			t.Errorf("decode NZBGet request: %v", err)
		}
		if payload["jsonrpc"] != "2.0" || payload["method"] != "status" || payload["id"] != float64(1) || payload["params"] != nil {
			t.Errorf("unexpected NZBGet request payload: %#v", payload)
		}
		writer.Header().Set("Content-Type", "application/json")
		fmt.Fprint(writer, `{"jsonrpc":"2.0","result":{"DownloadRate":1234,"RemainingSizeMB":2,"DownloadedSizeMB":3},"id":1}`)
	}))
	defer server.Close()

	data, err := fetchWidgetData(httptest.NewRequest(http.MethodGet, "/", nil), WidgetConfig{
		Type:   nzbgetWidgetType,
		Name:   "NZBGet",
		Fields: widgetDefinitionByType[nzbgetWidgetType].DefaultFields,
		Options: map[string]string{
			"endpoint": server.URL + "/nzbget/",
			"username": "nzb-user",
			"password": "secret",
		},
	})
	if err != nil {
		t.Fatalf("fetchWidgetData returned error: %v", err)
	}
	want := []WidgetValue{
		{Label: "Download rate", Value: "1.2 KiB/s"},
		{Label: "Remaining", Value: "2 MiB"},
		{Label: "Downloaded", Value: "3 MiB"},
	}
	if !reflect.DeepEqual(data.Fields, want) {
		t.Fatalf("unexpected NZBGet metrics: %#v", data.Fields)
	}
}

func TestDownloadWidgetAdapterDefinitions(t *testing.T) {
	for _, widgetType := range []string{transmissionWidgetType, nzbgetWidgetType} {
		definition, exists := widgetDefinitionByType[widgetType]
		if !exists {
			t.Fatalf("%s adapter definition was not registered", widgetType)
		}
		if len(definition.DefaultFields) == 0 || len(definition.DefaultFields) > 4 {
			t.Errorf("%s has %d default fields; expected 1 to 4", widgetType, len(definition.DefaultFields))
		}
		if _, exists := additionalWidgetAdapters[widgetType]; !exists {
			t.Errorf("%s data loader was not registered", widgetType)
		}
	}
}

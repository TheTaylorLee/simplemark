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

func TestFritzBoxWidgetAdapterLoadsSelectedInformationalFields(t *testing.T) {
	requests := map[string]int{}
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		action := request.Header.Get("SoapAction")
		requests[action]++
		switch action {
		case "urn:schemas-upnp-org:service:WANIPConnection:1#GetStatusInfo":
			fmt.Fprint(writer, `<s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/"><s:Body><u:GetStatusInfoResponse xmlns:u="urn:schemas-upnp-org:service:WANIPConnection:1"><NewUptime>259200</NewUptime></u:GetStatusInfoResponse></s:Body></s:Envelope>`)
		case "urn:schemas-upnp-org:service:WANIPConnection:1#GetExternalIPAddress":
			fmt.Fprint(writer, `<s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/"><s:Body><u:GetExternalIPAddressResponse xmlns:u="urn:schemas-upnp-org:service:WANIPConnection:1"><NewExternalIPAddress>203.0.113.8</NewExternalIPAddress></u:GetExternalIPAddressResponse></s:Body></s:Envelope>`)
		case "urn:schemas-upnp-org:service:WANCommonInterfaceConfig:1#GetAddonInfos":
			fmt.Fprint(writer, `<s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/"><s:Body><u:GetAddonInfosResponse xmlns:u="urn:schemas-upnp-org:service:WANCommonInterfaceConfig:1"><NewX_AVM_DE_TotalBytesReceived64>1200</NewX_AVM_DE_TotalBytesReceived64><NewX_AVM_DE_TotalBytesSent64>3400</NewX_AVM_DE_TotalBytesSent64></u:GetAddonInfosResponse></s:Body></s:Envelope>`)
		default:
			http.Error(writer, "unexpected SOAP action", http.StatusBadRequest)
		}
	}))
	defer server.Close()

	root, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	widget := WidgetConfig{
		Name:   "Router",
		Fields: widgetDefinitionByType["fritzbox"].DefaultFields,
	}
	data, err := fetchFritzBoxWidgetDataAtRoot(context.Background(), widget, root)
	if err != nil {
		t.Fatal(err)
	}
	want := []WidgetValue{
		{Label: "External IPv4", Value: "203.0.113.8"},
		{Label: "Received", Value: "1200"},
		{Label: "Sent", Value: "3400"},
	}
	if !reflect.DeepEqual(data.Fields, want) {
		t.Fatalf("unexpected Fritz!Box fields: %#v", data.Fields)
	}
	if len(requests) != 2 {
		t.Fatalf("expected 2 selected SOAP requests, got %d", len(requests))
	}
}

func TestFritzBoxWidgetAdapterDoesNotRequestHealthOrPerformanceFields(t *testing.T) {
	var requests int
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		requests++
		fmt.Fprint(writer, `<response><NewUptime>3600</NewUptime></response>`)
	}))
	defer server.Close()
	root, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	data, err := fetchFritzBoxWidgetDataAtRoot(context.Background(), WidgetConfig{
		Name:   "Router",
		Fields: []WidgetField{{Label: "External IPv4", Path: "externalIPAddress"}},
	}, root)
	if err != nil {
		t.Fatal(err)
	}
	if requests != 1 || data.Fields[0].Value != "" {
		t.Fatalf("expected only the selected informational field, got %d requests and %#v", requests, data.Fields)
	}
}

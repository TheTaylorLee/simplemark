package main

import (
	"context"
	"encoding/base64"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
)

func TestQNAPWidgetAdapterLoadsVolumeCapacityOnly(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		switch request.URL.Path {
		case "/cgi-bin/authLogin.cgi":
			if request.FormValue("user") != "viewer" || request.FormValue("pwd") != base64.StdEncoding.EncodeToString([]byte("secret")) {
				t.Errorf("unexpected QNAP login form")
			}
			fmt.Fprint(writer, `<QDocRoot><authSid><![CDATA[session-id]]></authSid></QDocRoot>`)
		case "/cgi-bin/management/chartReq.cgi":
			if request.URL.Query().Get("sid") != "session-id" {
				t.Errorf("QNAP volume request did not use the authenticated session")
			}
			fmt.Fprint(writer, `<QDocRoot><volumeUseList><volumeUse><total_size>10000</total_size><free_size>4000</free_size></volumeUse><volumeUse><total_size>20000</total_size><free_size>5000</free_size></volumeUse></volumeUseList></QDocRoot>`)
		default:
			http.NotFound(writer, request)
		}
	}))
	defer server.Close()

	data, err := fetchQNAPWidgetData(context.Background(), WidgetConfig{
		Name:   "QNAP",
		Fields: widgetDefinitionByType["qnap"].DefaultFields,
		Options: map[string]string{
			"endpoint": server.URL, "username": "viewer", "password": "secret",
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	want := []WidgetValue{
		{Label: "Volume total", Value: "29.3 KiB"},
		{Label: "Volume used", Value: "20.5 KiB"},
		{Label: "Volume free", Value: "8.8 KiB"},
	}
	if !reflect.DeepEqual(data.Fields, want) {
		t.Fatalf("unexpected QNAP fields: %#v", data.Fields)
	}
}

func TestQNAPWidgetAdapterCanSelectAVolume(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.URL.Path == "/cgi-bin/authLogin.cgi" {
			fmt.Fprint(writer, `<QDocRoot><authSid>session-id</authSid></QDocRoot>`)
			return
		}
		fmt.Fprint(writer, `<QDocRoot><volumeList><volume><volumeLabel>Primary</volumeLabel><volumeValue>1</volumeValue></volume><volume><volumeLabel>Backup</volumeLabel><volumeValue>2</volumeValue></volume></volumeList><volumeUseList><volumeUse><volumeValue>1</volumeValue><total_size>10000</total_size><free_size>4000</free_size></volumeUse><volumeUse><volumeValue>2</volumeValue><total_size>20000</total_size><free_size>5000</free_size></volumeUse></volumeUseList></QDocRoot>`)
	}))
	defer server.Close()

	data, err := fetchQNAPWidgetData(context.Background(), WidgetConfig{
		Name: "QNAP", Fields: widgetDefinitionByType["qnap"].DefaultFields,
		Options: map[string]string{
			"endpoint": server.URL, "username": "viewer", "password": "secret", "volume": "Primary",
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	want := []WidgetValue{
		{Label: "Volume total", Value: "9.8 KiB"},
		{Label: "Volume used", Value: "5.9 KiB"},
		{Label: "Volume free", Value: "3.9 KiB"},
	}
	if !reflect.DeepEqual(data.Fields, want) {
		t.Fatalf("unexpected selected QNAP volume fields: %#v", data.Fields)
	}
}

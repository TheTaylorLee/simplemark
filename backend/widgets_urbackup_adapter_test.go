package main

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
	"time"
)

func TestUrBackupWidgetAdapterShowsClientCountAndStorageOnly(t *testing.T) {
	const username, password = "viewer", "secret"
	expectedHash, err := urBackupPasswordHash("salt", password, "random", 1)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.URL.Path != "/x" {
			http.NotFound(writer, request)
			return
		}
		switch request.URL.Query().Get("a") {
		case "salt":
			if request.FormValue("username") != username {
				t.Errorf("UrBackup username was not sent")
			}
			fmt.Fprint(writer, `{"salt":"salt","pbkdf2_rounds":1,"rnd":"random","ses":"session-id"}`)
		case "login":
			if request.FormValue("username") != username ||
				request.FormValue("password") != expectedHash ||
				request.FormValue("ses") != "session-id" {
				t.Errorf("UrBackup login form was invalid")
			}
			fmt.Fprint(writer, `{"success":true}`)
		case "status":
			fmt.Fprint(writer, `{"status":[{"file_ok":true,"image_ok":true,"lastbackup":1,"lastbackup_image":1},{"file_ok":true,"image_ok":true,"lastbackup":1,"lastbackup_image":1}]}`)
		case "usage":
			if request.FormValue("ses") != "session-id" {
				t.Errorf("UrBackup usage request did not use the authenticated session")
			}
			fmt.Fprint(writer, `{"usage":[{"name":"laptop","used":1048576},{"name":"desktop","used":524288}]}`)
		default:
			http.NotFound(writer, request)
		}
	}))
	defer server.Close()

	data, err := fetchUrBackupWidgetData(context.Background(), WidgetConfig{
		Name:   "UrBackup",
		Fields: widgetDefinitionByType["urbackup"].DefaultFields,
		Options: map[string]string{
			"endpoint": server.URL, "username": username, "password": password,
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	want := []WidgetValue{
		{Label: "Clients", Value: "2"},
		{Label: "Storage used", Value: "1.5 MiB"},
	}
	if !reflect.DeepEqual(data.Fields, want) {
		t.Fatalf("unexpected UrBackup fields: %#v", data.Fields)
	}
}

func TestUrBackupWidgetAdapterClassifiesClientStatusesUsingMaxDays(t *testing.T) {
	now := time.Now().Unix()
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		switch request.URL.Query().Get("a") {
		case "salt":
			fmt.Fprint(writer, `{"salt":"salt","pbkdf2_rounds":1,"rnd":"random","ses":"session-id"}`)
		case "login":
			fmt.Fprint(writer, `{"success":true}`)
		case "status":
			fmt.Fprintf(writer, `{"status":[
				{"file_ok":true,"image_ok":true,"lastbackup":%d,"lastbackup_image":%d},
				{"file_ok":false,"image_ok":true,"lastbackup":%d,"lastbackup_image":%d},
				{"file_ok":true,"image_ok":true,"lastbackup":%d,"lastbackup_image":%d},
				{"delete_pending":"1","file_ok":false,"lastbackup":%d,"lastbackup_image":%d}
			]}`,
				now-24*60*60, now-24*60*60,
				now-24*60*60, now-24*60*60,
				now-10*24*60*60, now-24*60*60,
				now-24*60*60, now-24*60*60,
			)
		default:
			http.NotFound(writer, request)
		}
	}))
	defer server.Close()

	fields := []WidgetField{
		{Label: "Healthy", Path: "ok"},
		{Label: "Errored", Path: "errored"},
		{Label: "Out of date", Path: "noRecent"},
	}
	data, err := fetchUrBackupWidgetData(context.Background(), WidgetConfig{
		Name: "UrBackup", Fields: fields,
		Options: map[string]string{
			"endpoint": server.URL, "username": "viewer", "password": "secret", "maxDays": "5",
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	want := []WidgetValue{
		{Label: "Healthy", Value: "1"},
		{Label: "Errored", Value: "1"},
		{Label: "Out of date", Value: "1"},
	}
	if !reflect.DeepEqual(data.Fields, want) {
		t.Fatalf("unexpected UrBackup status fields: %#v", data.Fields)
	}
}

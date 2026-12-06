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

func TestWGEasyWidgetAdapterCountsRecentHandshakesAndSupportsBothAPIs(t *testing.T) {
	recent := time.Now().UTC().Add(-time.Minute).Format(time.RFC3339)
	for _, test := range []struct {
		version  string
		path     string
		username string
		password string
	}{
		{version: "1", path: "/api/wireguard/client"},
		{version: "2", path: "/api/client", username: "admin", password: "secret"},
	} {
		t.Run(test.version, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
				if request.URL.Path != test.path {
					t.Errorf("unexpected Wg-Easy endpoint %q", request.URL.Path)
				}
				if test.version == "2" && request.Header.Get("Authorization") != basicWidgetAuthorization(test.username, test.password) {
					t.Errorf("Wg-Easy Basic Auth credentials were not sent")
				}
				fmt.Fprintf(writer, `[{"enabled":true,"latestHandshakeAt":%q},{"enabled":false,"latestHandshakeAt":null}]`, recent)
			}))
			defer server.Close()

			data, err := fetchWGEasyWidgetData(context.Background(), WidgetConfig{
				Name: "Wg-Easy", Fields: widgetDefinitionByType["wgeasy"].DefaultFields,
				Options: map[string]string{
					"endpoint": server.URL, "version": test.version,
					"username": test.username, "password": test.password,
				},
			})
			if err != nil {
				t.Fatal(err)
			}
			want := []WidgetValue{
				{Label: "Connected", Value: "1"},
				{Label: "Enabled", Value: "1"},
				{Label: "Total", Value: "2"},
			}
			if !reflect.DeepEqual(data.Fields, want) {
				t.Fatalf("unexpected Wg-Easy fields: %#v", data.Fields)
			}
		})
	}
}

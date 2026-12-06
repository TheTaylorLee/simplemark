package main

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
)

func TestTautulliWidgetAdapterMapsActiveSessions(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.URL.Path != "/api/v2" ||
			request.URL.Query().Get("apikey") != "tautulli-key" ||
			request.URL.Query().Get("cmd") != "get_activity" {
			t.Errorf("unexpected Tautulli request: %s", request.URL.String())
		}
		fmt.Fprint(writer, `{"response":{"result":"success","data":{"sessions":[{"session_key":"1","media_type":"episode","parent_media_index":2,"media_index":5,"title":"The Episode","grandparent_title":"The Series","full_title":"The Series - S02E05 - The Episode","friendly_name":"Viewer","state":"playing","view_offset":120000,"duration":600000,"progress_percent":20},{"session_key":"2","media_type":"movie","title":"A Movie","full_title":"A Movie","state":"paused","view_offset":90000,"duration":90000,"progress_percent":100}]}}}`)
	}))
	defer server.Close()

	data, err := fetchTautulliWidgetData(context.Background(), WidgetConfig{
		Name: "Plex & Tautulli", Fields: widgetDefinitionByType["plex-tautulli"].DefaultFields,
		Options: map[string]string{
			"endpoint": server.URL, "api_key": "tautulli-key",
			"show_user": "true", "show_episode_number": "true",
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	wantFields := []WidgetValue{{Label: "Active streams", Value: "2"}}
	wantItems := []WidgetValue{
		{Label: "The Series: S02E05 - The Episode (Viewer)", Value: "playing · 20% · 02:00 / 10:00"},
		{Label: "A Movie", Value: "paused · 100% · 01:30 / 01:30"},
	}
	if !reflect.DeepEqual(data.Fields, wantFields) || !reflect.DeepEqual(data.Items, wantItems) {
		t.Fatalf("unexpected Tautulli data: %#v", data)
	}
}

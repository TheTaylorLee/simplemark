package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestDelugeWidgetAdapterLogsInAndMapsTorrentTotals(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request struct {
			Method string `json:"method"`
		}
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Errorf("decode Deluge request: %v", err)
		}
		switch request.Method {
		case "web.update_ui":
			if _, err := r.Cookie("session_id"); err != nil {
				_, _ = fmt.Fprint(w, `{"error":{"code":1}}`)
				return
			}
			_, _ = fmt.Fprint(w, `{"result":{"torrents":{
				"downloading":{"name":"Linux ISO","state":"Downloading","progress":35.5,"total_remaining":100,"download_payload_rate":2048,"upload_payload_rate":512},
				"seeding":{"total_remaining":0,"download_payload_rate":0,"upload_payload_rate":1024}
			}}}`)
		case "auth.login":
			w.Header().Add("Set-Cookie", "session_id=deluge-session; Path=/")
			_, _ = fmt.Fprint(w, `{"result":true}`)
		default:
			t.Errorf("unexpected Deluge method %q", request.Method)
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	widget := WidgetConfig{
		Type: "deluge", Name: "Deluge",
		Fields: []WidgetField{
			{Label: "Leeching", Path: "leech"}, {Label: "Download", Path: "download"},
			{Label: "Seeding", Path: "seed"}, {Label: "Upload", Path: "upload"},
		},
		Options: map[string]string{
			"endpoint": server.URL, "password": "deluge-secret", "enable_leech_progress": "true",
		},
	}
	data, err := fetchDelugeWidgetData(context.Background(), widget)
	if err != nil {
		t.Fatalf("fetchDelugeWidgetData returned error: %v", err)
	}
	assertMiscAdapterFieldValues(t, data.Fields, []string{"1", "2 KiB/s", "1", "1.5 KiB/s"})
	if data.Layout != "leech-progress" || len(data.Items) != 1 ||
		data.Items[0].Label != "Linux ISO" || data.Items[0].Progress != 35.5 {
		t.Fatalf("unexpected Deluge leech progress items: %#v", data.Items)
	}
}

func TestDownloadStationWidgetAdapterDiscoversAPIAndMapsTasks(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/webapi/query.cgi":
			_, _ = fmt.Fprint(w, `{"success":true,"data":{
				"SYNO.API.Auth":{"path":"auth.cgi","maxVersion":7},
				"SYNO.DownloadStation.Task":{"path":"DownloadStation/task.cgi","maxVersion":3}
			}}`)
		case "/webapi/auth.cgi":
			if r.URL.Query().Get("account") != "synology-user" || r.URL.Query().Get("passwd") != "synology-password" ||
				r.URL.Query().Get("format") != "sid" {
				t.Errorf("Download Station auth query = %v", r.URL.Query())
			}
			_, _ = fmt.Fprint(w, `{"success":true,"data":{"sid":"synology-session"}}`)
		case "/webapi/DownloadStation/task.cgi":
			if r.URL.Query().Get("_sid") != "synology-session" || r.URL.Query().Get("method") != "list" {
				t.Errorf("Download Station task query = %v", r.URL.Query())
			}
			_, _ = fmt.Fprint(w, `{"success":true,"data":{"tasks":[
				{"size":1000,"additional":{"transfer":{"size_downloaded":250,"speed_download":2048,"speed_upload":512}}},
				{"size":500,"additional":{"transfer":{"size_downloaded":500,"speed_download":0,"speed_upload":1024}}}
			]}}`)
		default:
			t.Errorf("unexpected Download Station path %q", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	widget := WidgetConfig{
		Type: "downloadstation", Name: "DownloadStation",
		Fields: []WidgetField{
			{Label: "Leeching", Path: "leech"}, {Label: "Download", Path: "download"},
			{Label: "Seeding", Path: "seed"}, {Label: "Upload", Path: "upload"},
		},
		Options: map[string]string{
			"endpoint": server.URL, "username": "synology-user", "password": "synology-password",
		},
	}
	data, err := fetchDownloadStationWidgetData(context.Background(), widget)
	if err != nil {
		t.Fatalf("fetchDownloadStationWidgetData returned error: %v", err)
	}
	assertMiscAdapterFieldValues(t, data.Fields, []string{"1", "2 KiB/s", "1", "1.5 KiB/s"})
}

func TestFloodWidgetAdapterAuthenticatesAndMapsTorrentTotals(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/torrents":
			if _, err := r.Cookie("flood-session"); err != nil {
				http.Error(w, "unauthorized", http.StatusUnauthorized)
				return
			}
			_, _ = fmt.Fprint(w, `{"torrents":{
				"downloading":{"downRate":2048,"upRate":512,"status":"downloading"},
				"seeding":{"downRate":0,"upRate":1024,"status":"complete"}
			}}`)
		case "/api/auth/authenticate":
			var credentials map[string]string
			if err := json.NewDecoder(r.Body).Decode(&credentials); err != nil {
				t.Errorf("decode Flood login body: %v", err)
			}
			if credentials["username"] != "flood-user" || credentials["password"] != "flood-password" {
				t.Errorf("Flood credentials = %#v", credentials)
			}
			http.SetCookie(w, &http.Cookie{Name: "flood-session", Value: "session", Path: "/"})
			w.WriteHeader(http.StatusOK)
		default:
			t.Errorf("unexpected Flood path %q", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	widget := WidgetConfig{
		Type: "flood", Name: "Flood",
		Fields: []WidgetField{
			{Label: "Leeching", Path: "leech"}, {Label: "Download", Path: "download"},
			{Label: "Seeding", Path: "seed"}, {Label: "Upload", Path: "upload"},
		},
		Options: map[string]string{
			"endpoint": server.URL, "username": "flood-user", "password": "flood-password",
		},
	}
	data, err := fetchFloodWidgetData(context.Background(), widget)
	if err != nil {
		t.Fatalf("fetchFloodWidgetData returned error: %v", err)
	}
	assertMiscAdapterFieldValues(t, data.Fields, []string{"1", "2 KiB/s", "1", "1.5 KiB/s"})
}

func TestPyLoadWidgetAdapterUsesAPIKeyAndFormatsStatus(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/statusServer" || r.Header.Get("X-API-Key") != "pyload-key" {
			t.Errorf("PyLoad request path/header = %q / %q", r.URL.Path, r.Header.Get("X-API-Key"))
		}
		_, _ = fmt.Fprint(w, `{"speed":2048,"active":2,"queue":3,"total":12}`)
	}))
	defer server.Close()

	widget := WidgetConfig{
		Type: "pyload", Name: "PyLoad",
		Fields: []WidgetField{
			{Label: "Speed", Path: "speed"}, {Label: "Active", Path: "active"},
			{Label: "Queue", Path: "queue"}, {Label: "Total", Path: "total"},
		},
		Options: map[string]string{"endpoint": server.URL, "key": "pyload-key"},
	}
	data, err := fetchPyLoadWidgetData(context.Background(), widget)
	if err != nil {
		t.Fatalf("fetchPyLoadWidgetData returned error: %v", err)
	}
	assertMiscAdapterFieldValues(t, data.Fields, []string{"2 KiB/s", "2", "3", "12"})
}

func TestRuTorrentWidgetAdapterUsesHTTPRPCAndMapsTotals(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/plugins/httprpc/action.php" {
			t.Errorf("ruTorrent request path = %q", r.URL.Path)
		}
		if r.Header.Get("Authorization") != "Basic dXJ1dG9ycmVudDpwdw==" {
			t.Errorf("ruTorrent Authorization = %q", r.Header.Get("Authorization"))
		}
		if err := r.ParseForm(); err != nil || r.Form.Get("mode") != "list" {
			t.Errorf("ruTorrent form = %v, error = %v", r.Form, err)
		}
		_, _ = fmt.Fprint(w, `{"t":{
			"active":[true,false,false,"1","active",0,0,0,0,0,0,512,2048],
			"paused":[true,false,false,"0","paused",0,0,0,0,0,0,1024,0]
		}}`)
	}))
	defer server.Close()

	widget := WidgetConfig{
		Type: "rutorrent", Name: "ruTorrent",
		Fields: []WidgetField{
			{Label: "Active", Path: "active"}, {Label: "Upload", Path: "upload"},
			{Label: "Download", Path: "download"},
		},
		Options: map[string]string{"endpoint": server.URL, "username": "urutorrent", "password": "pw"},
	}
	data, err := fetchRuTorrentWidgetData(context.Background(), widget)
	if err != nil {
		t.Fatalf("fetchRuTorrentWidgetData returned error: %v", err)
	}
	assertMiscAdapterFieldValues(t, data.Fields, []string{"1", "1.5 KiB/s", "2 KiB/s"})
}

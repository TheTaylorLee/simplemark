package main

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestEVCCWidgetAdapterMapsCurrentPowerMetrics(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/state" {
			t.Errorf("EVCC path = %q", r.URL.Path)
		}
		_, _ = fmt.Fprint(w, `{"result":{
			"pvPower":2400,"grid":{"power":-100},"homePower":1700,
			"loadpoints":[{"chargePower":400},{"chargePower":300}]
		}}`)
	}))
	defer server.Close()

	widget := WidgetConfig{
		Type: "evcc", Name: "EVCC",
		Fields: []WidgetField{
			{Label: "Solar", Path: "pv_power"}, {Label: "Grid", Path: "grid_power"},
			{Label: "Home", Path: "home_power"}, {Label: "Charging", Path: "charge_power"},
		},
		Options: map[string]string{"endpoint": server.URL},
	}
	data, err := fetchEVCCWidgetData(context.Background(), widget)
	if err != nil {
		t.Fatalf("fetchEVCCWidgetData returned error: %v", err)
	}
	assertMiscAdapterFieldValues(t, data.Fields, []string{"2.4 kW", "0 kW", "1.7 kW", "0.7 kW"})
}

func TestLubeLoggerWidgetAdapterBasicAuthAndVehicleFilter(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/vehicle/info" {
			t.Errorf("LubeLogger path = %q", r.URL.Path)
		}
		username, password, ok := r.BasicAuth()
		if !ok || username != "car-user" || password != "car-password" {
			t.Errorf("LubeLogger basic auth = %q, %q, %v", username, password, ok)
		}
		_, _ = fmt.Fprint(w, `[
			{
				"vehicleData":{"id":4,"year":2020,"model":"Roadster"},
				"serviceRecordCount":7,"veryUrgentReminderCount":1,
				"urgentReminderCount":2,"notUrgentReminderCount":3,
				"nextReminder":{"dueDate":"2025-11-03"}
			},
			{
				"vehicleData":{"id":8,"year":2022,"model":"Tourer"},
				"serviceRecordCount":11,"veryUrgentReminderCount":0,
				"urgentReminderCount":1,"notUrgentReminderCount":0
			}
		]`)
	}))
	defer server.Close()

	widget := WidgetConfig{
		Type: "lubelogger", Name: "LubeLogger",
		Fields: []WidgetField{
			{Label: "Vehicle", Path: "vehicle"}, {Label: "Records", Path: "serviceRecords"},
			{Label: "Reminders", Path: "reminders"}, {Label: "Next", Path: "nextReminder"},
		},
		Options: map[string]string{
			"endpoint": server.URL, "username": "car-user", "password": "car-password", "vehicleID": "4",
		},
	}
	data, err := fetchLubeLoggerWidgetData(context.Background(), widget)
	if err != nil {
		t.Fatalf("fetchLubeLoggerWidgetData returned error: %v", err)
	}
	assertMiscAdapterFieldValues(t, data.Fields, []string{"2020 Roadster", "7", "6", "2025-11-03"})
}

func TestPlantItWidgetAdapterUsesKeyHeaderAndMapsStats(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/stats" {
			t.Errorf("Plant-it path = %q", r.URL.Path)
		}
		if got := r.Header.Get("Key"); got != "plantit-read-token" {
			t.Errorf("Plant-it Key = %q", got)
		}
		_, _ = fmt.Fprint(w, `{
			"diaryEntryCount":14,"plantCount":22,"imageCount":45,"botanicalInfoCount":9
		}`)
	}))
	defer server.Close()

	widget := WidgetConfig{
		Type: "plantit", Name: "Plant-it",
		Fields: []WidgetField{
			{Label: "Events", Path: "events"}, {Label: "Plants", Path: "plants"},
			{Label: "Photos", Path: "photos"}, {Label: "Species", Path: "species"},
		},
		Options: map[string]string{"endpoint": server.URL, "key": "plantit-read-token"},
	}
	data, err := fetchPlantItWidgetData(context.Background(), widget)
	if err != nil {
		t.Fatalf("fetchPlantItWidgetData returned error: %v", err)
	}
	assertMiscAdapterFieldValues(t, data.Fields, []string{"14", "22", "45", "9"})
}

func TestOpenDTUWidgetAdapterCalculatesRelativePowerAndLimit(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/livedata/status" {
			t.Errorf("OpenDTU path = %q", r.URL.Path)
		}
		_, _ = fmt.Fprint(w, `{
			"total":{
				"YieldDay":{"v":1234.5,"u":"kWh"},
				"Power":{"v":600,"u":"W"}
			},
			"inverters":[{"limit_absolute":400},{"limit_absolute":600}]
		}`)
	}))
	defer server.Close()

	widget := WidgetConfig{
		Type: "opendtu", Name: "OpenDTU",
		Fields: []WidgetField{
			{Label: "Yield", Path: "yieldDay"}, {Label: "Relative", Path: "relativePower"},
			{Label: "Power", Path: "absolutePower"}, {Label: "Limit", Path: "limit"},
		},
		Options: map[string]string{"endpoint": server.URL},
	}
	data, err := fetchOpenDTUWidgetData(context.Background(), widget)
	if err != nil {
		t.Fatalf("fetchOpenDTUWidgetData returned error: %v", err)
	}
	assertMiscAdapterFieldValues(t, data.Fields, []string{"1235kWh", "60%", "600W", "1000W"})
}

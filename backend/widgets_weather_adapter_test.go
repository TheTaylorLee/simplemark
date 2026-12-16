package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
)

func TestWeatherForecast(t *testing.T) {
	for _, tc := range []struct {
		name    string
		days    int
		hourly  bool
		unit    string
		apiUnit string
	}{
		{name: "today by default", days: 1, unit: "°C", apiUnit: "celsius"},
		{name: "today and next two days with today's hours", days: 3, hourly: true, unit: "°F", apiUnit: "fahrenheit"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			service := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				query := r.URL.Query()
				if query.Get("latitude") != "43.65" || query.Get("longitude") != "-79.38" ||
					query.Get("timezone") != "auto" || query.Get("temperature_unit") != tc.apiUnit ||
					query.Get("forecast_days") != strconv.Itoa(tc.days) ||
					query.Get("current") != "temperature_2m" || query.Get("daily") != "temperature_2m_max,temperature_2m_min,precipitation_probability_max,weather_code" ||
					(query.Get("hourly") != "") != tc.hourly {
					t.Errorf("unexpected forecast query: %s", query.Encode())
				}
				w.Write([]byte(`{
					"current":{"temperature_2m":0}, "daily": {"time":["2026-12-13","2026-12-14","2026-12-15"],
						"temperature_2m_max":[12,8,6],"temperature_2m_min":[-2,0,1],
						"precipitation_probability_max":[0,20,null],"weather_code":[0,3,75]},
					"hourly": {"time":["2026-12-13T00:00","2026-12-14T00:00"],
						"temperature_2m":[0,2],"precipitation_probability":[0,20],"weather_code":[0,3],"is_day":[0,0]}
				}`))
			}))
			defer service.Close()
			widget := WidgetConfig{Type: "weather", Name: "Toronto", Width: 4, Height: 1,
				Options: map[string]string{"latitude": "43.65", "longitude": "-79.38"}}
			if tc.hourly {
				widget.Options["hourly"] = "true"
				widget.Options["three_days"] = "true"
				widget.Options["temperature_unit"] = "Fahrenheit"
			}
			if err := validateWidgetConfig(widget); err != nil {
				t.Fatal(err)
			}
			data, err := loadWeatherForecast(context.Background(), widget, service.URL)
			if err != nil {
				t.Fatal(err)
			}
			forecast := data.Weather
			if forecast.Current == nil || *forecast.Current != 0 || forecast.Unit != tc.unit || len(forecast.Days) != tc.days {
				t.Fatalf("unexpected forecast: %+v", forecast)
			}
			today := forecast.Days[0]
			if today.Date != "2026-12-13" || *today.High != 12 || *today.Low != -2 || *today.Chance != 0 || *today.Code != 0 {
				t.Fatalf("unexpected data for today: %+v", today)
			}
			if tc.hourly {
				if forecast.Days[2].Chance != nil || len(forecast.Hours) != 1 || forecast.Hours[0].Time != "00:00" || *forecast.Hours[0].IsDay != 0 {
					t.Fatalf("unexpected three-day or hourly data: %+v", forecast)
				}
			} else if len(forecast.Hours) != 0 {
				t.Fatalf("unexpected hourly data: %+v", forecast.Hours)
			}
		})
	}
}

func TestWeatherRejectsInvalidCoordinates(t *testing.T) {
	widget := WidgetConfig{Type: "weather", Name: "Weather", Width: 4, Height: 1,
		Options: map[string]string{"latitude": "NaN", "longitude": "0"}}
	if err := validateWidgetConfig(widget); err == nil {
		t.Fatal("accepted NaN latitude")
	}
	widget.Options["latitude"] = "0"
	widget.Options["longitude"] = "-181"
	if err := validateWidgetConfig(widget); err == nil {
		t.Fatal("accepted out-of-range longitude")
	}
}

func TestWeatherInterval(t *testing.T) {
	for _, value := range []string{"0", "1.5", "1441"} {
		w := WidgetConfig{Type: "weather", Name: "Weather", Width: 4, Height: 1, Options: map[string]string{"latitude": "0", "longitude": "0", "refresh_minutes": value}}
		if err := validateWidgetConfig(w); err == nil {
			t.Errorf("accepted interval %s", value)
		}
	}
}

package main

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"net/url"
	"strconv"
	"strings"
	"time"
)

func init() {
	registerWidgetAdapter(WidgetDefinition{
		Type: "weather", Name: "Weather", Category: "General",
		FieldHelp: "Enter decimal coordinates for your location. Forecasts use the location's local time.",
		Options: []WidgetOption{
			{Name: "refresh_minutes", Label: "Refresh interval (minutes)", Type: "number", Default: "15", Min: 1, Max: 1440, Step: 1},
			{Name: "latitude", Label: "Latitude", Type: "number", Required: true, Min: -90, Max: 90, Step: 0.000001},
			{Name: "longitude", Label: "Longitude", Type: "number", Required: true, Min: -180, Max: 180, Step: 0.000001},
			{Name: "temperature_unit", Label: "Temperature unit", Type: "select", Default: "Celsius", Choices: []string{"Celsius", "Fahrenheit"}},
			{Name: "icon_theme", Label: "Weather icon theme", Type: "select", Default: "Color", Choices: []string{"Color", "Light", "Dark"}},
			{Name: "three_days", Label: "Show the next two days", Type: "checkbox"},
			{Name: "hourly", Label: "Show today's hourly forecast", Type: "checkbox"},
		},
	}, fetchWeatherWidgetData)
}

type weatherOptions struct {
	latitude, longitude float64
	fahrenheit, hourly  bool
	days                int
}

func weatherOptionsFromWidget(widget WidgetConfig) (weatherOptions, error) {
	if raw := widget.Options["refresh_minutes"]; raw != "" {
		if minutes, err := strconv.Atoi(raw); err != nil || minutes < 1 || minutes > 1440 {
			return weatherOptions{}, errors.New("Weather refresh interval must be 1 to 1440 whole minutes")
		}
	}
	latitude, err := strconv.ParseFloat(strings.TrimSpace(widget.Options["latitude"]), 64)
	if err != nil || math.IsNaN(latitude) || math.Abs(latitude) > 90 {
		return weatherOptions{}, errors.New("Latitude must be between -90 and 90")
	}
	longitude, err := strconv.ParseFloat(strings.TrimSpace(widget.Options["longitude"]), 64)
	if err != nil || math.IsNaN(longitude) || math.Abs(longitude) > 180 {
		return weatherOptions{}, errors.New("Longitude must be between -180 and 180")
	}
	options := weatherOptions{
		latitude: latitude, longitude: longitude, days: 1,
		fahrenheit: widget.Options["temperature_unit"] == "Fahrenheit",
		hourly:     optionBool(widget, "hourly", false),
	}
	if optionBool(widget, "three_days", false) {
		options.days = 3
	}
	return options, nil
}

type weatherForecast struct {
	Current *float64      `json:"current"`
	Unit    string        `json:"unit"`
	Days    []weatherDay  `json:"days"`
	Hours   []weatherHour `json:"hours,omitempty"`
}

type weatherDay struct {
	Date   string   `json:"date"`
	High   *float64 `json:"high"`
	Low    *float64 `json:"low"`
	Chance *int     `json:"chance"`
	Code   *int     `json:"code"`
}

type weatherHour struct {
	Time        string   `json:"time"`
	Temperature *float64 `json:"temperature"`
	Chance      *int     `json:"chance"`
	Code        *int     `json:"code"`
	IsDay       *int     `json:"isDay"`
}

func fetchWeatherWidgetData(ctx context.Context, widget WidgetConfig) (WidgetData, error) {
	return loadWeatherForecast(ctx, widget, "https://api.open-meteo.com/v1/forecast")
}

func loadWeatherForecast(ctx context.Context, widget WidgetConfig, endpoint string) (WidgetData, error) {
	options, err := weatherOptionsFromWidget(widget)
	if err != nil {
		return WidgetData{}, err
	}
	unit, unitParam := "°C", "celsius"
	if options.fahrenheit {
		unit, unitParam = "°F", "fahrenheit"
	}
	query := url.Values{
		"latitude":         {strconv.FormatFloat(options.latitude, 'f', -1, 64)},
		"longitude":        {strconv.FormatFloat(options.longitude, 'f', -1, 64)},
		"timezone":         {"auto"},
		"temperature_unit": {unitParam},
		"forecast_days":    {strconv.Itoa(options.days)},
		"current":          {"temperature_2m"},
		"daily":            {"temperature_2m_max,temperature_2m_min,precipitation_probability_max,weather_code"},
	}
	if options.hourly {
		query.Set("hourly", "temperature_2m,precipitation_probability,weather_code,is_day")
	}
	// Send only the forecast parameters to the public API.
	body, err := fetchWidgetResponse(ctx, WidgetConfig{Name: "Open-Meteo"}, endpoint+"?"+query.Encode())
	if err != nil {
		return WidgetData{}, err
	}
	var response struct {
		Current struct {
			Temperature *float64 `json:"temperature_2m"`
		} `json:"current"`
		Daily struct {
			Time   []string   `json:"time"`
			High   []*float64 `json:"temperature_2m_max"`
			Low    []*float64 `json:"temperature_2m_min"`
			Chance []*int     `json:"precipitation_probability_max"`
			Code   []*int     `json:"weather_code"`
		} `json:"daily"`
		Hourly struct {
			Time        []string   `json:"time"`
			Temperature []*float64 `json:"temperature_2m"`
			Chance      []*int     `json:"precipitation_probability"`
			Code        []*int     `json:"weather_code"`
			IsDay       []*int     `json:"is_day"`
		} `json:"hourly"`
	}
	if err := json.Unmarshal(body, &response); err != nil {
		return WidgetData{}, errors.New("Open-Meteo returned an invalid forecast")
	}
	daily, hourly := response.Daily, response.Hourly
	days := min(len(daily.Time), options.days)
	if days == 0 || len(daily.High) < days || len(daily.Low) < days || len(daily.Chance) < days || len(daily.Code) < days {
		return WidgetData{}, errors.New("Open-Meteo returned an incomplete daily forecast")
	}
	forecast := &weatherForecast{Unit: unit, Current: response.Current.Temperature}
	for i, date := range daily.Time[:days] {
		if _, err := time.Parse(time.DateOnly, date); err != nil {
			return WidgetData{}, errors.New("Open-Meteo returned an invalid forecast date")
		}
		forecast.Days = append(forecast.Days, weatherDay{Date: date, High: daily.High[i], Low: daily.Low[i], Chance: daily.Chance[i], Code: daily.Code[i]})
	}
	if options.hourly {
		hours := len(hourly.Time)
		if len(hourly.Temperature) != hours || len(hourly.Chance) != hours || len(hourly.Code) != hours || len(hourly.IsDay) != hours {
			return WidgetData{}, errors.New("Open-Meteo returned an incomplete hourly forecast")
		}
		for i, timestamp := range hourly.Time {
			localTime, err := time.Parse("2006-01-02T15:04", timestamp)
			if err != nil || localTime.Format(time.DateOnly) != forecast.Days[0].Date {
				continue
			}
			forecast.Hours = append(forecast.Hours, weatherHour{
				Time: localTime.Format("15:04"), Temperature: hourly.Temperature[i],
				Chance: hourly.Chance[i], Code: hourly.Code[i], IsDay: hourly.IsDay[i],
			})
		}
	}
	return WidgetData{Weather: forecast}, nil
}

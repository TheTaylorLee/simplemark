package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
)

func init() {
	registerWidgetAdapter(WidgetDefinition{
		Type:     "octoprint",
		Name:     "OctoPrint",
		Category: "Home",
		Options: []WidgetOption{
			{Name: "endpoint", Label: "OctoPrint URL", Type: "url", Required: true},
			{Name: "api_key", Label: "API key", Type: "password", Required: true, Secret: true},
		},
		DefaultFields: []WidgetField{
			{Label: "Printer state", Path: "state"},
			{Label: "Tool temperature", Path: "tool"},
			{Label: "Bed temperature", Path: "bed"},
			{Label: "Job completion", Path: "completion"},
		},
		FieldHelp: "Shows the printer state, tool and bed temperatures, and active job completion.",
	}, fetchOctoPrintWidgetData)
}

func fetchOctoPrintWidgetData(ctx context.Context, widget WidgetConfig) (WidgetData, error) {
	apiRoot, err := url.Parse(strings.TrimRight(widget.Options["endpoint"], "/"))
	if err != nil || apiRoot.Host == "" {
		return WidgetData{}, errors.New("Widget API endpoint is invalid")
	}
	fetch := func(path string) (map[string]any, error) {
		requestURL := *apiRoot
		requestURL.Path = strings.TrimRight(requestURL.Path, "/") + "/api/" + path
		query := requestURL.Query()
		if apiKey := widget.Options["api_key"]; apiKey != "" {
			query.Set("apikey", apiKey)
		}
		requestURL.RawQuery = query.Encode()
		requestWidget := widget
		requestWidget.Options = make(map[string]string, len(widget.Options))
		for key, value := range widget.Options {
			if key != "api_key" {
				requestWidget.Options[key] = value
			}
		}
		body, err := fetchWidgetResponse(ctx, requestWidget, requestURL.String())
		if err != nil {
			return nil, err
		}
		var response map[string]any
		decoder := json.NewDecoder(bytes.NewReader(body))
		decoder.UseNumber()
		if err := decoder.Decode(&response); err != nil {
			return nil, errors.New("OctoPrint response must be JSON")
		}
		return response, nil
	}

	printer, err := fetch("printer")
	if err != nil {
		return WidgetData{}, err
	}
	job, err := fetch("job")
	if err != nil {
		return WidgetData{}, err
	}
	state := ""
	if value, ok := printer["state"].(map[string]any); ok {
		state, _ = value["text"].(string)
	}
	if state == "" {
		state, _ = job["state"].(string)
	}
	temperature, _ := printer["temperature"].(map[string]any)
	tool := octoPrintTemperature(temperature, "tool0")
	bed := octoPrintTemperature(temperature, "bed")
	completion := ""
	if progress, ok := job["progress"].(map[string]any); ok {
		if value, err := numericFloat(progress["completion"]); err == nil {
			completion = fmt.Sprintf("%.2f%%", value)
		}
	}
	root := map[string]any{
		"state":      state,
		"tool":       tool,
		"bed":        bed,
		"completion": completion,
	}
	return widgetDataFromRoot(root, widget.Fields, nil), nil
}

func octoPrintTemperature(temperature map[string]any, item string) string {
	values, ok := temperature[item].(map[string]any)
	if !ok {
		return ""
	}
	value, err := numericFloat(values["actual"])
	if err != nil {
		return ""
	}
	return strconv.FormatFloat(value, 'f', 1, 64) + " °C"
}

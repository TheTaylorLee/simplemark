package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
)

func init() {
	registerWidgetAdapter(WidgetDefinition{
		Type:     "komodo",
		Name:     "Komodo",
		Category: "Containers",
		Options: []WidgetOption{
			{Name: "endpoint", Label: "Komodo URL", Type: "url", Required: true},
			{Name: "key", Label: "API key", Type: "password", Required: true, Secret: true},
			{Name: "secret", Label: "API secret", Type: "password", Required: true, Secret: true},
			{Name: "show_summary", Label: "Show summary", Type: "checkbox", Default: "false"},
			{Name: "show_stacks", Label: "Show stacks", Type: "checkbox", Default: "false"},
		},
		DefaultFields: []WidgetField{
			{Label: "Total", Path: "total"},
			{Label: "Running", Path: "running"},
			{Label: "Stopped", Path: "stopped"},
		},
		FieldHelp: "Container fields: total, running, stopped. Stack fields: total, running, down. Summary fields: servers, stacks, containers. Show summary takes precedence over show stacks.",
	}, fetchKomodoWidgetData)
}

func fetchKomodoWidgetData(ctx context.Context, widget WidgetConfig) (WidgetData, error) {
	root, err := widgetAdapterRootURL(widget)
	if err != nil {
		return WidgetData{}, errors.New("Komodo API endpoint is invalid")
	}
	key, secret := strings.TrimSpace(widget.Options["key"]), strings.TrimSpace(widget.Options["secret"])
	if key == "" || secret == "" {
		return WidgetData{}, errors.New("Komodo API key and secret are required")
	}
	mode := "containers"
	if optionBool(widget, "show_stacks", false) {
		mode = "stacks"
	}
	if optionBool(widget, "show_summary", false) {
		mode = "summary"
	} else if legacyMode := strings.TrimSpace(widget.Options["mode"]); legacyMode != "" &&
		widget.Options["show_stacks"] == "" && widget.Options["show_summary"] == "" {
		mode = legacyMode
	}
	if mode != "containers" && mode != "stacks" && mode != "summary" {
		return WidgetData{}, errors.New("Komodo mode must be containers, stacks, or summary")
	}
	read := func(recordType string) (map[string]any, error) {
		endpoint, err := widgetMiscURL(root, "/read")
		if err != nil {
			return nil, errors.New("Komodo API endpoint is invalid")
		}
		requestBody, err := json.Marshal(map[string]any{
			"type": recordType, "params": map[string]any{},
		})
		if err != nil {
			return nil, errors.New("Could not create Komodo request")
		}
		headers := http.Header{
			"Content-Type": []string{"application/json"},
			"X-API-Key":    []string{key},
			"X-API-Secret": []string{secret},
		}
		body, err := widgetMiscRequest(ctx, widget, http.MethodPost, endpoint, requestBody, headers)
		if err != nil {
			return nil, err
		}
		var response map[string]any
		if err := decodeWidgetAdapterJSON(body, &response); err != nil {
			return nil, errors.New("Komodo response must be valid JSON")
		}
		if data, ok := response["data"].(map[string]any); ok {
			response = data
		}
		return response, nil
	}
	values := make(map[string]any)
	switch mode {
	case "containers":
		data, err := read("GetDockerContainersSummary")
		if err != nil {
			return WidgetData{}, err
		}
		values["total"] = data["total"]
		values["running"] = data["running"]
		values["stopped"] = data["stopped"]
	case "stacks":
		data, err := read("GetStacksSummary")
		if err != nil {
			return WidgetData{}, err
		}
		down, err := sumOptionalNumbers(data["stopped"], data["down"])
		if err != nil {
			return WidgetData{}, errors.New("Komodo stack down count is invalid")
		}
		values["total"] = data["total"]
		values["running"] = data["running"]
		values["down"] = down
	case "summary":
		for _, record := range []struct {
			kind  string
			field string
		}{
			{kind: "GetServersSummary", field: "servers"},
			{kind: "GetStacksSummary", field: "stacks"},
			{kind: "GetDockerContainersSummary", field: "containers"},
		} {
			data, err := read(record.kind)
			if err != nil {
				return WidgetData{}, err
			}
			values[record.field] = data["total"]
		}
	}
	for _, field := range widget.Fields {
		if _, exists := values[field.Path]; !exists {
			values[field.Path] = "NA"
		}
	}
	return widgetDataFromRoot(values, widget.Fields, nil), nil
}

func sumOptionalNumbers(first, second any) (float64, error) {
	var total float64
	for _, value := range []any{first, second} {
		if value == nil {
			continue
		}
		number, err := numericFloat(value)
		if err != nil {
			return 0, err
		}
		total += number
	}
	return total, nil
}

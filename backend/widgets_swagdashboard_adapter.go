package main

import (
	"context"
	"errors"
	"net/http"
)

func init() {
	registerWidgetAdapter(WidgetDefinition{
		Type:     "swagdashboard",
		Name:     "SWAG Dashboard",
		Category: "Network",
		Options: []WidgetOption{
			{Name: "endpoint", Label: "SWAG Dashboard URL", Type: "url", Required: true},
		},
		DefaultFields: []WidgetField{
			{Label: "Proxied", Path: "proxied"},
			{Label: "Authenticated", Path: "auth"},
			{Label: "Outdated", Path: "outdated"},
			{Label: "Banned", Path: "banned"},
		},
		FieldHelp: "Shows reverse-proxy and authentication statistics from SWAG Dashboard.",
	}, fetchSWAGDashboardWidgetData)
}

func fetchSWAGDashboardWidgetData(ctx context.Context, widget WidgetConfig) (WidgetData, error) {
	root, err := widgetAdapterRootURL(widget)
	if err != nil {
		return WidgetData{}, errors.New("SWAG Dashboard API endpoint is invalid")
	}
	endpoint, err := widgetMiscURL(root, "/?stats=true")
	if err != nil {
		return WidgetData{}, errors.New("SWAG Dashboard API endpoint is invalid")
	}
	body, err := widgetMiscRequest(ctx, widget, http.MethodGet, endpoint, nil, nil)
	if err != nil {
		return WidgetData{}, err
	}
	var response map[string]any
	if err := decodeWidgetAdapterJSON(body, &response); err != nil {
		return WidgetData{}, errors.New("SWAG Dashboard stats response must be valid JSON")
	}
	for _, field := range []string{"proxied", "auth", "outdated", "banned"} {
		if _, exists := response[field]; !exists {
			return WidgetData{}, errors.New("SWAG Dashboard stats response is incomplete")
		}
	}
	return widgetDataFromRoot(response, widget.Fields, nil), nil
}

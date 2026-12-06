package main

import (
	"context"
	"errors"
	"net/http"
)

func init() {
	registerWidgetAdapter(WidgetDefinition{
		Type:     "syncthing-relay-server",
		Name:     "Syncthing Relay Server",
		Category: "Storage",
		Options: []WidgetOption{
			{Name: "endpoint", Label: "Relay server URL", Type: "url", Required: true},
		},
		DefaultFields: []WidgetField{
			{Label: "Active sessions", Path: "numActiveSessions"},
			{Label: "Connections", Path: "numConnections"},
			{Label: "Data relayed", Path: "bytesProxied"},
		},
		FieldHelp: "Shows active sessions, connections, and data relayed. Transfer-rate metrics are intentionally omitted.",
	}, fetchSyncthingRelayWidgetData)
}

func fetchSyncthingRelayWidgetData(ctx context.Context, widget WidgetConfig) (WidgetData, error) {
	root, err := widgetAdapterRootURL(widget)
	if err != nil {
		return WidgetData{}, errors.New("Syncthing Relay Server API endpoint is invalid")
	}
	endpoint, err := widgetMiscURL(root, "/status")
	if err != nil {
		return WidgetData{}, errors.New("Syncthing Relay Server API endpoint is invalid")
	}
	body, err := widgetMiscRequest(ctx, widget, http.MethodGet, endpoint, nil, nil)
	if err != nil {
		return WidgetData{}, err
	}
	var response map[string]any
	if err := decodeWidgetAdapterJSON(body, &response); err != nil {
		return WidgetData{}, errors.New("Syncthing Relay Server status response must be valid JSON")
	}
	for _, field := range []string{"numActiveSessions", "numConnections", "bytesProxied"} {
		if _, exists := response[field]; !exists {
			return WidgetData{}, errors.New("Syncthing Relay Server status response is incomplete")
		}
	}
	bytes, err := numericFloat(response["bytesProxied"])
	if err != nil || bytes < 0 {
		return WidgetData{}, errors.New("Syncthing Relay Server byte count is invalid")
	}
	response["bytesProxied"] = formatDownloadAdapterSize(bytes)
	return widgetDataFromRoot(response, widget.Fields, nil), nil
}

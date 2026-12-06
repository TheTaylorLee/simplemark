package main

import (
	"context"
	"errors"
	"net/http"
)

func init() {
	registerWidgetAdapter(WidgetDefinition{
		Type:     "syncthing",
		Name:     "Syncthing",
		Category: "Storage",
		Options: []WidgetOption{
			{Name: "endpoint", Label: "Syncthing URL", Type: "url", Required: true},
			{Name: "api_key", Label: "API key", Type: "password", Secret: true, Required: true},
		},
		DefaultFields: []WidgetField{
			{Label: "Folders", Path: "folders"},
			{Label: "Devices", Path: "devices"},
			{Label: "Connected", Path: "connected"},
			{Label: "Errors", Path: "errors"},
		},
		FieldHelp: "Shows folder and device counts, and connected devices, and errors.",
	}, fetchSyncthingWidgetData)
}

func fetchSyncthingWidgetData(ctx context.Context, widget WidgetConfig) (WidgetData, error) {
	root, err := widgetAdapterRootURL(widget)
	if err != nil {
		return WidgetData{}, errors.New("Syncthing endpoint is invalid")
	}
	headers := http.Header{"X-API-Key": []string{widget.Options["api_key"]}}
	fetch := func(path string, target any) error {
		body, err := widgetMiscRequest(ctx, widget, http.MethodGet, widgetAdapterURL(root, path), nil, headers)
		if err != nil {
			return err
		}
		if err := decodeWidgetAdapterJSON(body, target); err != nil {
			return errors.New("Syncthing response must be valid JSON")
		}
		return nil
	}

	var version struct {
		Version string `json:"version"`
	}
	var folders, devices []struct {
		ID string `json:"id"`
	}
	var connections struct {
		Connections map[string]struct {
			Connected bool `json:"connected"`
		} `json:"connections"`
	}
	if err := fetch("/rest/system/version", &version); err != nil {
		return WidgetData{}, err
	}
	if err := fetch("/rest/config/folders", &folders); err != nil {
		return WidgetData{}, err
	}
	if err := fetch("/rest/config/devices", &devices); err != nil {
		return WidgetData{}, err
	}
	if err := fetch("/rest/system/connections", &connections); err != nil {
		return WidgetData{}, err
	}
	var errorsResponse struct {
		Errors []any `json:"errors"`
	}
	if err := fetch("/rest/system/error", &errorsResponse); err != nil {
		return WidgetData{}, err
	}
	connected := 0
	for _, connection := range connections.Connections {
		if connection.Connected {
			connected++
		}
	}
	// The local device is always listed in the config but never in connections.
	remoteDevices := len(devices) - 1
	if remoteDevices < 0 {
		remoteDevices = 0
	}
	return widgetDataFromRoot(map[string]any{
		"version": version.Version, "folders": len(folders),
		"devices": remoteDevices, "connected": connected, "errors": len(errorsResponse.Errors),
	}, widget.Fields, nil), nil
}

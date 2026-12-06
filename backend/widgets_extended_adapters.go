package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
)

func init() {
	registerWidgetAdapter(WidgetDefinition{
		Type:     "romm",
		Name:     "ROMM",
		Category: "Gaming",
		Options: []WidgetOption{
			{Name: "endpoint", Label: "ROMM URL", Type: "url", Required: true},
		},
		DefaultFields: []WidgetField{
			{Label: "Platforms", Path: "platforms"},
			{Label: "ROMs", Path: "totalRoms"},
			{Label: "Saves", Path: "saves"},
			{Label: "States", Path: "states"},
		},
		FieldHelp: "Available fields: platforms, totalRoms, saves, states, screenshots, and totalfilesize.",
	}, fetchROMMWidgetData)

	registerWidgetAdapter(WidgetDefinition{
		Type:     "scrutiny",
		Name:     "Scrutiny",
		Category: "Storage",
		Options: []WidgetOption{
			{Name: "endpoint", Label: "Scrutiny URL", Type: "url", Required: true},
		},
		DefaultFields: []WidgetField{
			{Label: "Drives", Path: "devices"},
		},
		FieldHelp: "Shows the number of non-archived drives. SMART health and performance monitoring are omitted.",
	}, fetchScrutinyWidgetData)

	registerWidgetAdapter(WidgetDefinition{
		Type:     "trilium",
		Name:     "Trilium",
		Category: "General",
		Options: []WidgetOption{
			{Name: "endpoint", Label: "Trilium URL", Type: "url", Required: true},
			{Name: "key", Label: "ETAPI token", Type: "password", Required: true, Secret: true},
		},
		DefaultFields: []WidgetField{
			{Label: "Version", Path: "version"},
			{Label: "Notes", Path: "notesCount"},
			{Label: "Database size (bytes)", Path: "dbSize"},
		},
		FieldHelp: "Available fields: version, notesCount, and dbSize. Requires TriliumNext 0.94.0 or newer.",
	}, fetchTriliumWidgetData)

	registerWidgetAdapter(WidgetDefinition{
		Type:     "pterodactyl",
		Name:     "Pterodactyl",
		Category: "Gaming",
		Options: []WidgetOption{
			{Name: "endpoint", Label: "Pterodactyl URL", Type: "url", Required: true},
			{Name: "key", Label: "Application API key", Type: "password", Required: true, Secret: true},
		},
		DefaultFields: []WidgetField{
			{Label: "Nodes", Path: "nodes"},
			{Label: "Servers", Path: "servers"},
		},
		FieldHelp: "Shows the number of nodes and servers returned by the Pterodactyl Application API.",
	}, fetchPterodactylWidgetData)
}

func fetchROMMWidgetData(ctx context.Context, widget WidgetConfig) (WidgetData, error) {
	apiRoot, err := widgetAdapterRootURL(widget)
	if err != nil {
		return WidgetData{}, errors.New("ROMM API endpoint is invalid")
	}
	requestURL, err := widgetMiscURL(apiRoot, "/api/stats")
	if err != nil {
		return WidgetData{}, errors.New("ROMM API endpoint is invalid")
	}
	body, err := widgetMiscRequest(ctx, widget, http.MethodGet, requestURL, nil, nil)
	if err != nil {
		return WidgetData{}, err
	}
	var response map[string]any
	if err := decodeWidgetAdapterJSON(body, &response); err != nil {
		return WidgetData{}, errors.New("ROMM statistics response must be valid JSON")
	}
	root := map[string]any{
		"platforms":     response["PLATFORMS"],
		"totalRoms":     response["ROMS"],
		"saves":         response["SAVES"],
		"states":        response["STATES"],
		"screenshots":   response["SCREENSHOTS"],
		"totalfilesize": response["FILESIZE"],
	}
	if root["totalfilesize"] == nil {
		root["totalfilesize"] = response["TOTAL_FILESIZE_BYTES"]
	}
	return widgetDataFromRoot(root, widget.Fields, nil), nil
}

func fetchScrutinyWidgetData(ctx context.Context, widget WidgetConfig) (WidgetData, error) {
	apiRoot, err := widgetAdapterRootURL(widget)
	if err != nil {
		return WidgetData{}, errors.New("Scrutiny API endpoint is invalid")
	}
	summaryURL, err := widgetMiscURL(apiRoot, "/api/summary")
	if err != nil {
		return WidgetData{}, errors.New("Scrutiny API endpoint is invalid")
	}
	summaryBody, err := widgetMiscRequest(ctx, widget, http.MethodGet, summaryURL, nil, nil)
	if err != nil {
		return WidgetData{}, err
	}
	var summary struct {
		Data struct {
			Summary map[string]struct {
				Device struct {
					Archived bool `json:"archived"`
				} `json:"device"`
			} `json:"summary"`
		} `json:"data"`
	}
	if err := decodeWidgetAdapterJSON(summaryBody, &summary); err != nil {
		return WidgetData{}, errors.New("Scrutiny summary response must be valid JSON")
	}
	devices := 0
	for _, entry := range summary.Data.Summary {
		if !entry.Device.Archived {
			devices++
		}
	}
	root := map[string]any{"devices": devices}
	return widgetDataFromRoot(root, widget.Fields, nil), nil
}

func fetchTriliumWidgetData(ctx context.Context, widget WidgetConfig) (WidgetData, error) {
	apiRoot, err := widgetAdapterRootURL(widget)
	if err != nil {
		return WidgetData{}, errors.New("Trilium API endpoint is invalid")
	}
	requestURL, err := widgetMiscURL(apiRoot, "/etapi/metrics?format=json")
	if err != nil {
		return WidgetData{}, errors.New("Trilium API endpoint is invalid")
	}
	body, err := widgetMiscRequest(ctx, widget, http.MethodGet, requestURL, nil, http.Header{
		"Authorization": []string{widget.Options["key"]},
	})
	if err != nil {
		return WidgetData{}, err
	}
	var response struct {
		Version struct {
			App string `json:"app"`
		} `json:"version"`
		Database struct {
			ActiveNotes int `json:"activeNotes"`
		} `json:"database"`
		Statistics struct {
			DatabaseSizeBytes int64 `json:"databaseSizeBytes"`
		} `json:"statistics"`
	}
	if err := decodeWidgetAdapterJSON(body, &response); err != nil {
		return WidgetData{}, errors.New("Trilium metrics response must be valid JSON")
	}
	version := response.Version.App
	if version != "" {
		version = "v" + version
	}
	root := map[string]any{
		"version":    version,
		"notesCount": response.Database.ActiveNotes,
		"dbSize":     response.Statistics.DatabaseSizeBytes,
	}
	return widgetDataFromRoot(root, widget.Fields, nil), nil
}

func fetchPterodactylWidgetData(ctx context.Context, widget WidgetConfig) (WidgetData, error) {
	apiRoot, err := widgetAdapterRootURL(widget)
	if err != nil {
		return WidgetData{}, errors.New("Pterodactyl API endpoint is invalid")
	}
	requestURL, err := widgetMiscURL(apiRoot, "/api/application/nodes?include=servers")
	if err != nil {
		return WidgetData{}, errors.New("Pterodactyl API endpoint is invalid")
	}
	body, err := widgetMiscRequest(ctx, widget, http.MethodGet, requestURL, nil, http.Header{
		"Authorization": []string{"Bearer " + widget.Options["key"]},
	})
	if err != nil {
		return WidgetData{}, err
	}
	var response struct {
		Data []struct {
			Attributes struct {
				Relationships struct {
					Servers struct {
						Data []json.RawMessage `json:"data"`
					} `json:"servers"`
				} `json:"relationships"`
			} `json:"attributes"`
		} `json:"data"`
	}
	if err := decodeWidgetAdapterJSON(body, &response); err != nil {
		return WidgetData{}, errors.New("Pterodactyl nodes response must be valid JSON")
	}
	serverCount := 0
	for _, node := range response.Data {
		serverCount += len(node.Attributes.Relationships.Servers.Data)
	}
	root := map[string]any{
		"nodes":   len(response.Data),
		"servers": serverCount,
	}
	return widgetDataFromRoot(root, widget.Fields, nil), nil
}

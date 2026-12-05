package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
)

func init() {
	registerWidgetAdapter(WidgetDefinition{
		Type:     "slskd",
		Name:     "Slskd",
		Category: "Downloads",
		Options: []WidgetOption{
			{Name: "endpoint", Label: "Slskd URL", Type: "url", Required: true},
			{Name: "key", Label: "Read-only API key", Type: "password", Required: true, Secret: true},
		},
		DefaultFields: []WidgetField{
			{Label: "Downloads", Path: "downloads"},
			{Label: "Uploads", Path: "uploads"},
			{Label: "Shared files", Path: "sharedFiles"},
		},
		FieldHelp: "Available fields: downloads, uploads, and sharedFiles. Connection and update monitoring are omitted; use a read-only API key.",
	}, fetchSlskdWidgetData)
}

func fetchSlskdWidgetData(ctx context.Context, widget WidgetConfig) (WidgetData, error) {
	apiRoot, err := widgetAdapterRootURL(widget)
	if err != nil {
		return WidgetData{}, errors.New("Slskd API endpoint is invalid")
	}
	headers := http.Header{"X-API-Key": []string{widget.Options["key"]}}
	applicationURL, err := widgetMiscURL(apiRoot, "/api/v0/application")
	if err != nil {
		return WidgetData{}, errors.New("Slskd API endpoint is invalid")
	}
	applicationBody, err := widgetMiscRequest(ctx, widget, http.MethodGet, applicationURL, nil, headers)
	if err != nil {
		return WidgetData{}, err
	}
	var application struct {
		Shares struct {
			Files int `json:"files"`
		} `json:"shares"`
	}
	if err := decodeWidgetAdapterJSON(applicationBody, &application); err != nil {
		return WidgetData{}, errors.New("Slskd application response must be valid JSON")
	}
	downloadsURL, err := widgetMiscURL(apiRoot, "/api/v0/transfers/downloads")
	if err != nil {
		return WidgetData{}, errors.New("Slskd API endpoint is invalid")
	}
	downloadsBody, err := widgetMiscRequest(ctx, widget, http.MethodGet, downloadsURL, nil, headers)
	if err != nil {
		return WidgetData{}, err
	}
	var downloads []json.RawMessage
	if err := decodeWidgetAdapterJSON(downloadsBody, &downloads); err != nil {
		return WidgetData{}, errors.New("Slskd downloads response must be valid JSON")
	}
	uploadsURL, err := widgetMiscURL(apiRoot, "/api/v0/transfers/uploads")
	if err != nil {
		return WidgetData{}, errors.New("Slskd API endpoint is invalid")
	}
	uploadsBody, err := widgetMiscRequest(ctx, widget, http.MethodGet, uploadsURL, nil, headers)
	if err != nil {
		return WidgetData{}, err
	}
	var uploads []json.RawMessage
	if err := decodeWidgetAdapterJSON(uploadsBody, &uploads); err != nil {
		return WidgetData{}, errors.New("Slskd uploads response must be valid JSON")
	}
	root := map[string]any{
		"downloads":   len(downloads),
		"uploads":     len(uploads),
		"sharedFiles": application.Shares.Files,
	}
	return widgetDataFromRoot(root, widget.Fields, nil), nil
}

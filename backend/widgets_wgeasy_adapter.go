package main

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"
)

func init() {
	registerWidgetAdapter(WidgetDefinition{
		Type:     "wgeasy",
		Name:     "Wg-Easy",
		Category: "Network",
		Options: []WidgetOption{
			{Name: "endpoint", Label: "Wg-Easy URL", Type: "url", Required: true},
			{Name: "version", Label: "Wg-Easy API version", Type: "select", Choices: []string{"1", "2"}},
			{Name: "username", Label: "Username (required for v2)", Type: "text"},
			{Name: "password", Label: "Password (required for v2)", Type: "password", Secret: true},
			{Name: "threshold", Label: "Handshake threshold in minutes", Type: "number"},
		},
		DefaultFields: []WidgetField{
			{Label: "Connected", Path: "connected"},
			{Label: "Enabled", Path: "enabled"},
			{Label: "Total", Path: "total"},
		},
		FieldHelp: "Available fields: connected, enabled, disabled, and total. A peer is connected when its last handshake is newer than the configured threshold (2 minutes by default).",
	}, fetchWGEasyWidgetData)
}

func fetchWGEasyWidgetData(ctx context.Context, widget WidgetConfig) (WidgetData, error) {
	root, err := widgetAdapterRootURL(widget)
	if err != nil {
		return WidgetData{}, errors.New("Wg-Easy API endpoint is invalid")
	}
	version := strings.TrimSpace(widget.Options["version"])
	if version == "" {
		version = "1"
	}
	path := "/api/wireguard/client"
	if version == "2" {
		path = "/api/client"
		if widget.Options["username"] == "" || widget.Options["password"] == "" {
			return WidgetData{}, errors.New("Wg-Easy API version 2 requires a username and password")
		}
	} else if version != "1" {
		return WidgetData{}, errors.New("Wg-Easy API version must be 1 or 2")
	}
	endpoint, err := widgetMiscURL(root, path)
	if err != nil {
		return WidgetData{}, errors.New("Wg-Easy API endpoint is invalid")
	}
	headers := make(http.Header)
	if username, password := widget.Options["username"], widget.Options["password"]; username != "" || password != "" {
		if username == "" || password == "" {
			return WidgetData{}, errors.New("Wg-Easy username and password must both be provided")
		}
		headers.Set("Authorization", basicWidgetAuthorization(username, password))
	}
	body, err := widgetMiscRequest(ctx, widget, http.MethodGet, endpoint, nil, headers)
	if err != nil {
		return WidgetData{}, err
	}
	var clients []struct {
		Enabled           bool    `json:"enabled"`
		LatestHandshakeAt *string `json:"latestHandshakeAt"`
	}
	if err := decodeWidgetAdapterJSON(body, &clients); err != nil {
		return WidgetData{}, errors.New("Wg-Easy clients response must be a JSON array")
	}
	threshold := 2.0
	if raw := strings.TrimSpace(widget.Options["threshold"]); raw != "" {
		threshold, err = strconv.ParseFloat(raw, 64)
		if err != nil || threshold <= 0 || threshold > 1440 {
			return WidgetData{}, errors.New("Wg-Easy handshake threshold must be between 0 and 1440 minutes")
		}
	}
	now := time.Now()
	connected, enabled := 0, 0
	for _, client := range clients {
		if client.Enabled {
			enabled++
		}
		if client.LatestHandshakeAt == nil || *client.LatestHandshakeAt == "" {
			continue
		}
		handshake, err := time.Parse(time.RFC3339, *client.LatestHandshakeAt)
		if err != nil {
			return WidgetData{}, errors.New("Wg-Easy client handshake time is invalid")
		}
		if now.Sub(handshake) >= 0 && now.Sub(handshake) <= time.Duration(threshold*float64(time.Minute)) {
			connected++
		}
	}
	values := map[string]any{
		"connected": connected, "enabled": enabled, "disabled": len(clients) - enabled, "total": len(clients),
	}
	return widgetDataFromRoot(values, widget.Fields, nil), nil
}

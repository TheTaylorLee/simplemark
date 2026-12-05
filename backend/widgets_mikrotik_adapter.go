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
		Type:     "mikrotik",
		Name:     "Mikrotik",
		Category: "Network",
		Options: []WidgetOption{
			{Name: "endpoint", Label: "Mikrotik URL", Type: "url", Required: true},
			{Name: "username", Label: "Username", Type: "text", Required: true},
			{Name: "password", Label: "Password", Type: "password", Required: true, Secret: true},
		},
		DefaultFields: []WidgetField{
			{Label: "DHCP leases", Path: "numberOfLeases"},
		},
		FieldHelp: "Shows DHCP lease count. Router health and uptime monitoring are omitted.",
	}, fetchMikrotikWidgetData)
}

func fetchMikrotikWidgetData(ctx context.Context, widget WidgetConfig) (WidgetData, error) {
	root, err := widgetAdapterRootURL(widget)
	if err != nil {
		return WidgetData{}, errors.New("Mikrotik API endpoint is invalid")
	}
	username, password := strings.TrimSpace(widget.Options["username"]), widget.Options["password"]
	if username == "" || password == "" {
		return WidgetData{}, errors.New("Mikrotik username and password are required")
	}
	headers := http.Header{"Authorization": []string{basicWidgetAuthorization(username, password)}}
	leasesURL, err := widgetMiscURL(root, "/rest/ip/dhcp-server/lease?.proplist=address")
	if err != nil {
		return WidgetData{}, errors.New("Mikrotik API endpoint is invalid")
	}
	leasesBody, err := widgetMiscRequest(ctx, widget, http.MethodGet, leasesURL, nil, headers)
	if err != nil {
		return WidgetData{}, err
	}
	var leases []json.RawMessage
	if err := decodeWidgetAdapterJSON(leasesBody, &leases); err != nil {
		return WidgetData{}, errors.New("Mikrotik DHCP leases response must be a JSON array")
	}
	values := map[string]any{"numberOfLeases": len(leases)}
	return widgetDataFromRoot(values, widget.Fields, nil), nil
}

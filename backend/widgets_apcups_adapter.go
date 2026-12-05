package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"strings"
	"time"
)

func init() {
	registerWidgetAdapter(WidgetDefinition{
		Type:     "apcups",
		Name:     "APC UPS",
		Category: "System",
		Options: []WidgetOption{
			{Name: "endpoint", Label: "apcupsd TCP URL", Type: "url", Required: true},
		},
		DefaultFields: []WidgetField{
			{Label: "UPS name", Path: "name"},
			{Label: "Model", Path: "model"},
		},
		FieldHelp: "Shows UPS identity from the apcupsd NIS TCP endpoint. Battery, load, and health monitoring are omitted.",
	}, fetchAPCUPSWidgetData)
}

func fetchAPCUPSWidgetData(ctx context.Context, widget WidgetConfig) (WidgetData, error) {
	endpoint, err := url.Parse(widget.Options["endpoint"])
	if err != nil || endpoint.Scheme != "tcp" || endpoint.Hostname() == "" {
		return WidgetData{}, errors.New("APC UPS endpoint must be a tcp:// URL")
	}
	port := endpoint.Port()
	if port == "" {
		port = "3551"
	}
	address := net.JoinHostPort(endpoint.Hostname(), port)
	dialer := net.Dialer{Timeout: 3 * time.Second}
	connection, err := dialer.DialContext(ctx, "tcp", address)
	if err != nil {
		return WidgetData{}, fmt.Errorf("Could not connect to APC UPS at %s", address)
	}
	defer connection.Close()
	if err := connection.SetDeadline(time.Now().Add(3 * time.Second)); err != nil {
		return WidgetData{}, errors.New("Could not set APC UPS request deadline")
	}
	if _, err := io.WriteString(connection, "status\n"); err != nil {
		return WidgetData{}, errors.New("Could not request APC UPS status")
	}
	values := make(map[string]any, 2)
	scanner := bufio.NewScanner(io.LimitReader(connection, maxWidgetResponseBytes))
	for scanner.Scan() {
		line := scanner.Text()
		if strings.HasPrefix(line, "END APC") {
			break
		}
		key, value, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		value = strings.TrimSpace(value)
		switch strings.TrimSpace(key) {
		case "UPSNAME":
			values["name"] = value
		case "MODEL":
			values["model"] = value
		}
	}
	if err := scanner.Err(); err != nil {
		return WidgetData{}, errors.New("Could not read APC UPS status")
	}
	if values["name"] == nil {
		return WidgetData{}, errors.New("APC UPS identity response is missing its name")
	}
	return widgetDataFromRoot(values, widget.Fields, nil), nil
}

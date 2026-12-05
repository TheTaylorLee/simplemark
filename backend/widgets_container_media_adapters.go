package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
)

func init() {
	registerWidgetAdapter(WidgetDefinition{
		Type:     "fileflows",
		Name:     "FileFlows",
		Category: "Media",
		Options: []WidgetOption{
			{Name: "endpoint", Label: "FileFlows URL", Type: "url", Required: true},
			{Name: "version", Label: "FileFlows API version", Type: "select", Choices: []string{"1", "2"}},
			{Name: "key", Label: "Fenrus webhook token (version 2)", Type: "password", Secret: true},
		},
		DefaultFields: []WidgetField{
			{Label: "Queue", Path: "queue"},
			{Label: "Processing", Path: "processing"},
			{Label: "Processed", Path: "processed"},
			{Label: "Time", Path: "time"},
		},
		FieldHelp: "Version 1 uses queue, processing, processed, and time. Version 2 requires the Fenrus Dashboard Endpoint and its token; it provides queue, processing, processed, and failed.",
	}, fetchFileFlowsWidgetData)

	registerWidgetAdapter(WidgetDefinition{
		Type:     "unmanic",
		Name:     "Unmanic",
		Category: "Media",
		Options: []WidgetOption{
			{Name: "endpoint", Label: "Unmanic URL", Type: "url", Required: true},
		},
		DefaultFields: []WidgetField{
			{Label: "Active workers", Path: "active_workers"},
			{Label: "Total workers", Path: "total_workers"},
			{Label: "Pending records", Path: "records_total"},
		},
	}, fetchUnmanicWidgetData)

	registerWidgetAdapter(WidgetDefinition{
		Type:     "watchtower",
		Name:     "Watchtower",
		Category: "Containers",
		Options: []WidgetOption{
			{Name: "endpoint", Label: "Watchtower metrics URL", Type: "url", Required: true},
			{Name: "key", Label: "Metrics API token", Type: "password", Required: true, Secret: true},
		},
		DefaultFields: []WidgetField{
			{Label: "Scanned", Path: "containers_scanned"},
			{Label: "Updated", Path: "containers_updated"},
			{Label: "Failed", Path: "containers_failed"},
		},
		FieldHelp: "Requires Watchtower's metrics API to be enabled.",
	}, fetchWatchtowerWidgetData)

	registerWidgetAdapter(WidgetDefinition{
		Type:     "whatsupdocker",
		Name:     "What's Up Docker",
		Category: "Containers",
		Options: []WidgetOption{
			{Name: "endpoint", Label: "What's Up Docker URL", Type: "url", Required: true},
			{Name: "username", Label: "Username (optional)", Type: "text"},
			{Name: "password", Label: "Password (optional)", Type: "password", Secret: true},
			{Name: "key", Label: "Bearer token (optional)", Type: "password", Secret: true},
		},
		DefaultFields: []WidgetField{
			{Label: "Monitored", Path: "monitoring"},
			{Label: "Updates available", Path: "updates"},
		},
	}, fetchWhatsUpDockerWidgetData)
}

func fetchFileFlowsWidgetData(ctx context.Context, widget WidgetConfig) (WidgetData, error) {
	root, err := widgetAdapterRootURL(widget)
	if err != nil {
		return WidgetData{}, errors.New("FileFlows API endpoint is invalid")
	}
	version := widget.Options["version"]
	if version == "" {
		version = "1"
	}
	path := "/api/status"
	if version == "2" {
		path = "/webhook/fenrus"
		if widget.Options["key"] == "" {
			return WidgetData{}, errors.New("FileFlows version 2 requires a Fenrus webhook token")
		}
	} else if version != "1" {
		return WidgetData{}, errors.New("FileFlows API version is invalid")
	}
	endpoint, err := widgetMiscURL(root, path)
	if err != nil {
		return WidgetData{}, errors.New("FileFlows API endpoint is invalid")
	}
	var headers http.Header
	if widget.Options["key"] != "" {
		headers = http.Header{"X-Webhook-Token": []string{widget.Options["key"]}}
	}
	body, err := widgetMiscRequest(ctx, widget, http.MethodGet, endpoint, nil, headers)
	if err != nil {
		return WidgetData{}, err
	}
	var response map[string]any
	if err := decodeWidgetAdapterJSON(body, &response); err != nil {
		return WidgetData{}, errors.New("FileFlows status response must be valid JSON")
	}
	rootData := make(map[string]any, 4)
	if version == "2" {
		rootData["queue"] = response["Unprocessed"]
		rootData["processing"] = response["Processing"]
		rootData["processed"] = response["Processed"]
		rootData["failed"] = response["Failed"]
	} else {
		rootData["queue"] = response["queue"]
		rootData["processing"] = response["processing"]
		rootData["processed"] = response["processed"]
		rootData["time"] = response["time"]
	}
	return widgetDataFromRoot(rootData, widget.Fields, nil), nil
}

func fetchUnmanicWidgetData(ctx context.Context, widget WidgetConfig) (WidgetData, error) {
	root, err := widgetAdapterRootURL(widget)
	if err != nil {
		return WidgetData{}, errors.New("Unmanic API endpoint is invalid")
	}
	workersURL, err := widgetMiscURL(root, "/unmanic/api/v2/workers/status")
	if err != nil {
		return WidgetData{}, errors.New("Unmanic API endpoint is invalid")
	}
	workersBody, err := widgetMiscRequest(ctx, widget, http.MethodGet, workersURL, nil, nil)
	if err != nil {
		return WidgetData{}, err
	}
	var workersResponse struct {
		Workers []struct {
			Idle bool `json:"idle"`
		} `json:"workers_status"`
	}
	if err := decodeWidgetAdapterJSON(workersBody, &workersResponse); err != nil {
		return WidgetData{}, errors.New("Unmanic workers response must be valid JSON")
	}
	pendingURL, err := widgetMiscURL(root, "/unmanic/api/v2/pending/tasks")
	if err != nil {
		return WidgetData{}, errors.New("Unmanic API endpoint is invalid")
	}
	pendingBody, err := widgetMiscRequest(ctx, widget, http.MethodPost, pendingURL, []byte("{}"),
		http.Header{"Content-Type": []string{"application/json"}})
	if err != nil {
		return WidgetData{}, err
	}
	var pendingResponse struct {
		RecordsTotal json.Number `json:"recordsTotal"`
	}
	if err := decodeWidgetAdapterJSON(pendingBody, &pendingResponse); err != nil {
		return WidgetData{}, errors.New("Unmanic pending tasks response must be valid JSON")
	}
	pending, err := numericFloat(pendingResponse.RecordsTotal)
	if err != nil {
		return WidgetData{}, errors.New("Unmanic returned an invalid pending record count")
	}
	active := 0
	for _, worker := range workersResponse.Workers {
		if !worker.Idle {
			active++
		}
	}
	rootData := map[string]any{
		"active_workers": active, "total_workers": len(workersResponse.Workers), "records_total": pending,
	}
	return widgetDataFromRoot(rootData, widget.Fields, nil), nil
}

func fetchWatchtowerWidgetData(ctx context.Context, widget WidgetConfig) (WidgetData, error) {
	root, err := widgetAdapterRootURL(widget)
	if err != nil {
		return WidgetData{}, errors.New("Watchtower API endpoint is invalid")
	}
	endpoint, err := widgetMiscURL(root, "/v1/metrics")
	if err != nil {
		return WidgetData{}, errors.New("Watchtower API endpoint is invalid")
	}
	body, err := widgetMiscRequest(ctx, widget, http.MethodGet, endpoint, nil,
		http.Header{"Authorization": []string{"Bearer " + widget.Options["key"]}})
	if err != nil {
		return WidgetData{}, err
	}
	metrics := map[string]any{}
	for _, line := range strings.Split(string(body), "\n") {
		parts := strings.Fields(line)
		if len(parts) < 2 || !strings.HasPrefix(parts[0], "watchtower_containers_") {
			continue
		}
		value, err := strconv.ParseFloat(parts[1], 64)
		if err != nil || value < 0 {
			return WidgetData{}, errors.New("Watchtower returned an invalid metric")
		}
		metricName := strings.TrimPrefix(strings.SplitN(parts[0], "{", 2)[0], "watchtower_")
		metrics[metricName] = value
	}
	for _, field := range []string{"containers_scanned", "containers_updated", "containers_failed"} {
		if _, exists := metrics[field]; !exists {
			return WidgetData{}, fmt.Errorf("Watchtower response did not contain %s", field)
		}
	}
	return widgetDataFromRoot(metrics, widget.Fields, nil), nil
}

func fetchWhatsUpDockerWidgetData(ctx context.Context, widget WidgetConfig) (WidgetData, error) {
	root, err := widgetAdapterRootURL(widget)
	if err != nil {
		return WidgetData{}, errors.New("What's Up Docker API endpoint is invalid")
	}
	endpoint, err := widgetMiscURL(root, "/api/containers")
	if err != nil {
		return WidgetData{}, errors.New("What's Up Docker API endpoint is invalid")
	}
	var headers http.Header
	if token := widget.Options["key"]; token != "" {
		headers = http.Header{"Authorization": []string{"Bearer " + token}}
	} else if username, password := widget.Options["username"], widget.Options["password"]; username != "" && password != "" {
		headers = http.Header{"Authorization": []string{basicWidgetAuthorization(username, password)}}
	}
	body, err := widgetMiscRequest(ctx, widget, http.MethodGet, endpoint, nil, headers)
	if err != nil {
		return WidgetData{}, err
	}
	var containers []struct {
		UpdateAvailable bool `json:"updateAvailable"`
	}
	if err := decodeWidgetAdapterJSON(body, &containers); err != nil {
		return WidgetData{}, errors.New("What's Up Docker containers response must be valid JSON")
	}
	updates := 0
	for _, container := range containers {
		if container.UpdateAvailable {
			updates++
		}
	}
	rootData := map[string]any{"monitoring": len(containers), "updates": updates}
	return widgetDataFromRoot(rootData, widget.Fields, nil), nil
}

package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
)

func init() {
	registerWidgetAdapter(WidgetDefinition{
		Type:     "develancacheui",
		Name:     "DeveLanCacheUI",
		Category: "Network",
		Options: []WidgetOption{
			{Name: "endpoint", Label: "DeveLanCacheUI API URL", Type: "url", Required: true},
		},
		DefaultFields: []WidgetField{
			{Label: "Cache hit bytes", Path: "cacheHit"},
			{Label: "Cache miss bytes", Path: "cacheMiss"},
		},
		FieldHelp: "Shows total cached and uncached download data.",
	}, fetchDeveLanCacheWidgetData)

	registerWidgetAdapter(WidgetDefinition{
		Type:     "qui",
		Name:     "qui",
		Category: "Downloads",
		Options: []WidgetOption{
			{Name: "endpoint", Label: "qui URL", Type: "url", Required: true},
			{Name: "key", Label: "API key", Type: "password", Required: true, Secret: true},
			{Name: "instance", Label: "Instance ID (optional)", Type: "text"},
		},
		DefaultFields: []WidgetField{
			{Label: "Leeching", Path: "leech"},
			{Label: "Download rate", Path: "download"},
			{Label: "Seeding", Path: "seed"},
			{Label: "Upload rate", Path: "upload"},
		},
		FieldHelp: "Available fields: leech, download, seed, upload, total, errored, ratio, and freeSpace. Ratio and freeSpace require a specific instance.",
	}, fetchQuiWidgetData)
}

func fetchDeveLanCacheWidgetData(ctx context.Context, widget WidgetConfig) (WidgetData, error) {
	root, err := widgetAdapterRootURL(widget)
	if err != nil {
		return WidgetData{}, errors.New("DeveLanCacheUI API endpoint is invalid")
	}
	endpoint, err := widgetMiscURL(root, "/DownloadStats/GetTotalDownloadStats")
	if err != nil {
		return WidgetData{}, errors.New("DeveLanCacheUI API endpoint is invalid")
	}
	body, err := widgetMiscRequest(ctx, widget, http.MethodGet, endpoint, nil, nil)
	if err != nil {
		return WidgetData{}, err
	}
	var response map[string]any
	if err := decodeWidgetAdapterJSON(body, &response); err != nil {
		return WidgetData{}, errors.New("DeveLanCacheUI response must be valid JSON")
	}
	values := make(map[string]any, 2)
	for source, destination := range map[string]string{
		"totalCacheHitBytes":  "cacheHit",
		"totalCacheMissBytes": "cacheMiss",
	} {
		value, exists := response[source]
		if !exists {
			return WidgetData{}, fmt.Errorf("DeveLanCacheUI response is missing %s", source)
		}
		number, err := numericFloat(value)
		if err != nil || number < 0 {
			return WidgetData{}, fmt.Errorf("DeveLanCacheUI %s value is invalid", source)
		}
		values[destination] = formatDownloadAdapterSize(number)
	}
	return widgetDataFromRoot(values, widget.Fields, nil), nil
}

func fetchQuiWidgetData(ctx context.Context, widget WidgetConfig) (WidgetData, error) {
	root, err := widgetAdapterRootURL(widget)
	if err != nil {
		return WidgetData{}, errors.New("qui API endpoint is invalid")
	}
	key := strings.TrimSpace(widget.Options["key"])
	if key == "" {
		return WidgetData{}, errors.New("qui API key is required")
	}
	instance := strings.TrimSpace(widget.Options["instance"])
	var endpoint string
	if instance != "" {
		endpoint, err = widgetMiscPathURL(root, "/api/instances", instance, "/torrents")
	} else {
		endpoint, err = widgetMiscURL(root, "/api/torrents/cross-instance")
	}
	if err != nil {
		return WidgetData{}, errors.New("qui API endpoint is invalid")
	}
	parsed, err := url.Parse(endpoint)
	if err != nil {
		return WidgetData{}, errors.New("qui API endpoint is invalid")
	}
	query := parsed.Query()
	query.Set("limit", "1")
	parsed.RawQuery = query.Encode()
	body, err := widgetMiscRequest(ctx, widget, http.MethodGet, parsed.String(), nil,
		http.Header{"X-API-Key": []string{key}})
	if err != nil {
		return WidgetData{}, err
	}
	var response map[string]any
	if err := decodeWidgetAdapterJSON(body, &response); err != nil {
		return WidgetData{}, errors.New("qui torrent statistics response must be valid JSON")
	}
	stats, ok := response["stats"].(map[string]any)
	if !ok {
		return WidgetData{}, errors.New("qui response did not contain torrent statistics")
	}
	statusValue, _ := jsonPathValue(response, "counts.status")
	status, _ := statusValue.(map[string]any)
	leechTotal, seedTotal := stats["downloading"], stats["seeding"]
	total, errored := stats["total"], stats["error"]
	if status != nil {
		if value, exists := status["all"]; exists {
			total = value
		}
		if value, exists := status["completed"]; exists {
			seedTotal = value
		}
		if value, exists := status["errored"]; exists {
			errored = value
		}
		if all, allOK := numericFloat(status["all"]); allOK == nil {
			if completed, completedOK := numericFloat(status["completed"]); completedOK == nil {
				leechTotal = all - completed
			}
		}
	}
	seeding, err := numericFloat(stats["seeding"])
	if err != nil {
		return WidgetData{}, errors.New("qui seeding count is invalid")
	}
	downloading, err := numericFloat(stats["downloading"])
	if err != nil {
		return WidgetData{}, errors.New("qui downloading count is invalid")
	}
	seedCount, err := numericFloat(seedTotal)
	if err != nil {
		return WidgetData{}, errors.New("qui completed count is invalid")
	}
	leechCount, err := numericFloat(leechTotal)
	if err != nil {
		return WidgetData{}, errors.New("qui incomplete count is invalid")
	}
	downloadRate, err := numericFloat(stats["totalDownloadSpeed"])
	if err != nil {
		return WidgetData{}, errors.New("qui download rate is invalid")
	}
	uploadRate, err := numericFloat(stats["totalUploadSpeed"])
	if err != nil {
		return WidgetData{}, errors.New("qui upload rate is invalid")
	}
	values := map[string]any{
		"leech":    fmt.Sprintf("%.0f / %.0f", downloading, leechCount),
		"download": formatWidgetRate(downloadRate),
		"seed":     fmt.Sprintf("%.0f / %.0f", seeding, seedCount),
		"upload":   formatWidgetRate(uploadRate),
		"total":    total,
		"errored":  errored,
	}
	if instance != "" {
		if serverState, ok := response["serverState"].(map[string]any); ok {
			if ratio, exists := serverState["global_ratio"]; exists {
				values["ratio"] = ratio
			}
			if freeSpace, exists := serverState["free_space_on_disk"]; exists {
				if bytes, err := numericFloat(freeSpace); err == nil {
					values["freeSpace"] = formatDownloadAdapterSize(bytes)
				}
			}
		}
	}
	return widgetDataFromRoot(values, widget.Fields, nil), nil
}

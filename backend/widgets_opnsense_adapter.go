package main

import (
	"context"
	"errors"
	"net/http"
	"regexp"
	"strconv"
	"strings"
)

func init() {
	registerWidgetAdapter(WidgetDefinition{
		Type:     "opnsense",
		Name:     "OPNsense",
		Category: "Network",
		Options: []WidgetOption{
			{Name: "endpoint", Label: "OPNsense URL", Type: "url", Required: true},
			{Name: "api_key", Label: "API key", Type: "password", Required: true, Secret: true},
			{Name: "api_secret", Label: "API secret", Type: "password", Required: true, Secret: true},
			{Name: "wan", Label: "WAN interface name", Type: "text", Default: "wan"},
		},
		DefaultFields: []WidgetField{
			{Label: "Product", Path: "product.product_name"},
			{Label: "Version", Path: "product.product_version"},
		},
		FieldHelp: "Available fields: product.product_name, product.product_version, cpu, memory, wanUpload, and wanDownload. The WAN interface defaults to wan and can be changed with the wan option.",
	}, fetchOPNsenseWidgetData)
}

func fetchOPNsenseWidgetData(ctx context.Context, widget WidgetConfig) (WidgetData, error) {
	root, err := widgetAdapterRootURL(widget)
	if err != nil {
		return WidgetData{}, errors.New("OPNsense endpoint is invalid")
	}
	key, secret := strings.TrimSpace(widget.Options["api_key"]), widget.Options["api_secret"]
	if key == "" || secret == "" {
		return WidgetData{}, errors.New("OPNsense API key and secret are required")
	}
	values := make(map[string]any)
	needProduct := len(widget.Fields) == 0 ||
		widgetAdapterHasField(widget.Fields, "product.product_name") ||
		widgetAdapterHasField(widget.Fields, "product.product_version")
	if needProduct {
		endpoint, err := widgetMiscURL(root, "/api/core/firmware/status")
		if err != nil {
			return WidgetData{}, errors.New("OPNsense API endpoint is invalid")
		}
		body, err := widgetMiscRequest(ctx, widget, http.MethodGet, endpoint, nil,
			http.Header{"Authorization": []string{basicWidgetAuthorization(key, secret)}})
		if err != nil {
			return WidgetData{}, err
		}
		var response map[string]any
		if err := decodeWidgetAdapterJSON(body, &response); err != nil {
			return WidgetData{}, errors.New("OPNsense firmware response must be valid JSON")
		}
		product, ok := response["product"].(map[string]any)
		if !ok {
			return WidgetData{}, errors.New("OPNsense response did not contain product information")
		}
		version, _ := product["product_version"].(string)
		if version == "" {
			return WidgetData{}, errors.New("OPNsense response did not contain a firmware version")
		}
		values["product"] = product
	}
	needActivity := widgetAdapterHasField(widget.Fields, "cpu") || widgetAdapterHasField(widget.Fields, "memory")
	needInterface := widgetAdapterHasField(widget.Fields, "wanUpload") || widgetAdapterHasField(widget.Fields, "wanDownload")
	headers := http.Header{"Authorization": []string{basicWidgetAuthorization(key, secret)}}
	if needActivity {
		activityURL, err := widgetMiscURL(root, "/api/diagnostics/activity/getActivity")
		if err != nil {
			return WidgetData{}, errors.New("OPNsense API endpoint is invalid")
		}
		activityBody, err := widgetMiscRequest(ctx, widget, http.MethodGet, activityURL, nil, headers)
		if err != nil {
			return WidgetData{}, err
		}
		var activity struct {
			Headers []string `json:"headers"`
		}
		if err := decodeWidgetAdapterJSON(activityBody, &activity); err != nil || len(activity.Headers) < 4 {
			return WidgetData{}, errors.New("OPNsense activity response is invalid")
		}
		cpuIdle := regexp.MustCompile(` ([0-9.]+)% idle`).FindStringSubmatch(activity.Headers[2])
		if len(cpuIdle) != 2 {
			return WidgetData{}, errors.New("OPNsense activity response did not contain CPU data")
		}
		idle, err := strconv.ParseFloat(cpuIdle[1], 64)
		if err != nil {
			return WidgetData{}, errors.New("OPNsense activity response contained invalid CPU data")
		}
		values["cpu"] = 100 - idle
		memory := regexp.MustCompile(`Mem: (.+) Active,`).FindStringSubmatch(activity.Headers[3])
		if len(memory) != 2 {
			return WidgetData{}, errors.New("OPNsense activity response did not contain memory data")
		}
		values["memory"] = memory[1]
	}
	if needInterface {
		interfaceURL, err := widgetMiscURL(root, "/api/diagnostics/traffic/interface")
		if err != nil {
			return WidgetData{}, errors.New("OPNsense API endpoint is invalid")
		}
		interfaceBody, err := widgetMiscRequest(ctx, widget, http.MethodGet, interfaceURL, nil, headers)
		if err != nil {
			return WidgetData{}, err
		}
		var traffic struct {
			Interfaces map[string]map[string]any `json:"interfaces"`
		}
		if err := decodeWidgetAdapterJSON(interfaceBody, &traffic); err != nil || traffic.Interfaces == nil {
			return WidgetData{}, errors.New("OPNsense traffic response is invalid")
		}
		wan := strings.TrimSpace(widget.Options["wan"])
		if wan == "" {
			wan = "wan"
		}
		interfaceData, exists := traffic.Interfaces[wan]
		if !exists {
			return WidgetData{}, errors.New("OPNsense WAN interface was not found")
		}
		values["wanUpload"] = interfaceData["bytes transmitted"]
		values["wanDownload"] = interfaceData["bytes received"]
	}
	return widgetDataFromRoot(values, widget.Fields, nil), nil
}

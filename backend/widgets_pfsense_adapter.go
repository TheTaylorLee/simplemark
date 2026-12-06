package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
)

func init() {
	registerWidgetAdapter(WidgetDefinition{
		Type:     "pfsense",
		Name:     "pfSense",
		Category: "Network",
		Options: []WidgetOption{
			{Name: "endpoint", Label: "pfSense URL", Type: "url", Required: true},
			{Name: "api_key", Label: "API key", Type: "password", Secret: true},
			{Name: "api_secret", Label: "API secret", Type: "password", Secret: true},
			{Name: "username", Label: "Username (alternative)", Type: "text"},
			{Name: "password", Label: "Password (alternative)", Type: "password", Secret: true},
			{Name: "headers", Label: "API headers (one per line)", Type: "textarea", Secret: true},
			{Name: "interface", Label: "Interface name (legacy, e.g. igb0)", Type: "text"},
			{Name: "wan", Label: "WAN interface name (e.g. igb0)", Type: "text"},
			{Name: "version", Label: "pfSense API version", Type: "select", Default: "2", Choices: []string{"2", "1"}},
		},
		DefaultFields: []WidgetField{
			{Label: "Version", Path: "version"},
			{Label: "Interface IP", Path: "interfaceIP"},
		},
		FieldHelp: "Available fields: version, interfaceIP, load, memory, temp, wanStatus, wanIP, and disk. Supports API versions 1 and 2. Use wan for the interface name; the previous interface option remains supported.",
	}, fetchPFSenseWidgetData)
}

func fetchPFSenseWidgetData(ctx context.Context, widget WidgetConfig) (WidgetData, error) {
	root, err := widgetAdapterRootURL(widget)
	if err != nil {
		return WidgetData{}, errors.New("pfSense endpoint is invalid")
	}
	key, secret := strings.TrimSpace(widget.Options["api_key"]), widget.Options["api_secret"]
	interfaceName := strings.TrimSpace(widget.Options["interface"])
	if wan := strings.TrimSpace(widget.Options["wan"]); wan != "" {
		interfaceName = wan
	}
	apiVersion := strings.TrimSpace(widget.Options["version"])
	if apiVersion == "" {
		apiVersion = strings.TrimSpace(widget.Options["api_version"])
	}
	if apiVersion == "" {
		apiVersion = "2"
	}
	if apiVersion != "1" && apiVersion != "2" {
		return WidgetData{}, errors.New("pfSense API version must be 1 or 2")
	}
	headers, err := pfSenseWidgetHeaders(widget, key, secret)
	if err != nil {
		return WidgetData{}, err
	}
	if interfaceName == "" {
		return WidgetData{}, errors.New("pfSense interface name is required")
	}
	systemURL, err := widgetMiscURL(root, "/api/v"+apiVersion+"/status/system")
	if err != nil {
		return WidgetData{}, errors.New("pfSense API endpoint is invalid")
	}
	systemBody, err := widgetMiscRequest(ctx, widget, http.MethodGet, systemURL, nil, headers)
	if err != nil {
		return WidgetData{}, err
	}
	var system struct {
		Data map[string]any `json:"data"`
	}
	if err := decodeWidgetAdapterJSON(systemBody, &system); err != nil || system.Data == nil {
		return WidgetData{}, errors.New("pfSense system information response is invalid")
	}
	version, _ := system.Data["version"].(string)
	if version == "" {
		version, _ = system.Data["product_version"].(string)
	}
	if version == "" {
		return WidgetData{}, errors.New("pfSense response did not contain a version")
	}
	interfacePath := "/api/v" + apiVersion + "/status/interface"
	if apiVersion == "2" {
		interfacePath = "/api/v2/status/interfaces?limit=0&offset=0"
	}
	interfacesURL, err := widgetMiscURL(root, interfacePath)
	if err != nil {
		return WidgetData{}, errors.New("pfSense API endpoint is invalid")
	}
	interfacesBody, err := widgetMiscRequest(ctx, widget, http.MethodGet, interfacesURL, nil, headers)
	if err != nil {
		return WidgetData{}, err
	}
	var interfaces struct {
		Data []struct {
			HardwareInterface string `json:"hwif"`
			Name              string `json:"name"`
			IP                string `json:"ipaddr"`
			Status            string `json:"status"`
		} `json:"data"`
	}
	if err := decodeWidgetAdapterJSON(interfacesBody, &interfaces); err != nil || interfaces.Data == nil {
		return WidgetData{}, errors.New("pfSense interface response is invalid")
	}
	var interfaceIP string
	interfaceFound := false
	for _, current := range interfaces.Data {
		if current.HardwareInterface == interfaceName || current.Name == interfaceName {
			interfaceFound = true
			interfaceIP = current.IP
			break
		}
	}
	if !interfaceFound {
		return WidgetData{}, fmt.Errorf("pfSense interface %q was not found", interfaceName)
	}
	if interfaceIP == "" && (len(widget.Fields) == 0 || widgetAdapterHasField(widget.Fields, "interfaceIP")) {
		return WidgetData{}, fmt.Errorf("pfSense interface %q was not found", interfaceName)
	}
	values := map[string]any{"version": version, "interfaceIP": interfaceIP}
	loadKey, memoryScale := "cpu_load_avg", float64(1)
	if apiVersion == "1" {
		loadKey, memoryScale = "load_avg", 100
	}
	if load, ok := system.Data[loadKey].([]any); ok && len(load) > 0 {
		values["load"] = load[0]
	}
	if memory, ok := numericFloat(system.Data["mem_usage"]); ok == nil {
		values["memory"] = memory * memoryScale
	}
	if temperature, exists := system.Data["temp_c"]; exists {
		values["temp"] = temperature
	}
	if disk, ok := numericFloat(system.Data["disk_usage"]); ok == nil {
		values["disk"] = disk * memoryScale
	}
	for _, current := range interfaces.Data {
		if current.HardwareInterface == interfaceName || current.Name == interfaceName {
			values["wanStatus"] = current.Status
			if current.IP != "" {
				values["wanIP"] = current.IP
			}
			break
		}
	}
	return widgetDataFromRoot(values, widget.Fields, nil), nil
}

func pfSenseWidgetHeaders(widget WidgetConfig, key, secret string) (http.Header, error) {
	rawHeaders := strings.TrimSpace(widget.Options["headers"])
	if rawHeaders != "" {
		if key != "" || secret != "" || strings.TrimSpace(widget.Options["username"]) != "" || widget.Options["password"] != "" {
			return nil, errors.New("pfSense API headers cannot be combined with credentials")
		}
		headers := make(http.Header)
		for _, line := range strings.Split(rawHeaders, "\n") {
			if strings.TrimSpace(line) == "" {
				continue
			}
			name, value, ok := strings.Cut(line, ":")
			name, value = strings.TrimSpace(name), strings.TrimSpace(value)
			if !ok || name == "" || http.CanonicalHeaderKey(name) == "" || strings.ContainsAny(value, "\r\n") {
				return nil, errors.New("pfSense API headers are invalid")
			}
			headers.Add(name, value)
		}
		return headers, nil
	}
	username, password := strings.TrimSpace(widget.Options["username"]), widget.Options["password"]
	if key != "" || secret != "" {
		if key == "" || secret == "" {
			return nil, errors.New("pfSense API key and secret are both required")
		}
		return http.Header{"Authorization": []string{basicWidgetAuthorization(key, secret)}}, nil
	}
	if username != "" || password != "" {
		if username == "" || password == "" {
			return nil, errors.New("pfSense username and password are both required")
		}
		return http.Header{"Authorization": []string{basicWidgetAuthorization(username, password)}}, nil
	}
	return nil, errors.New("pfSense API credentials or headers are required")
}

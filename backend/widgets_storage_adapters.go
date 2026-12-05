package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"golang.org/x/net/websocket"
)

const (
	proxmoxWidgetType             = "proxmox"
	proxmoxBackupServerWidgetType = "proxmoxbackupserver"
	unraidWidgetType              = "unraid"
	trueNASWidgetType             = "truenas"
)

func init() {
	registerWidgetAdapter(WidgetDefinition{
		Type:     proxmoxWidgetType,
		Name:     "Proxmox",
		Category: "System",
		Options: []WidgetOption{
			{Name: "endpoint", Label: "Proxmox URL", Type: "url", Required: true},
			{Name: "username", Label: "API token ID (user@realm!token)", Type: "text", Required: true},
			{Name: "password", Label: "API token secret", Type: "password", Required: true, Secret: true},
			{Name: "node", Label: "Node (optional)", Type: "text"},
		},
		DefaultFields: []WidgetField{
			{Label: "VMs", Path: "vms"},
			{Label: "LXC", Path: "lxc"},
		},
		FieldHelp: "Shows running and total VM and LXC counts. Optionally select a node to show only its workloads.",
	}, fetchProxmoxAdapterData)

	registerWidgetAdapter(WidgetDefinition{
		Type:     proxmoxBackupServerWidgetType,
		Name:     "Proxmox Backup Server",
		Category: "Storage",
		Options: []WidgetOption{
			{Name: "endpoint", Label: "Proxmox Backup Server URL", Type: "url", Required: true},
			{Name: "username", Label: "API token ID (user@realm!token)", Type: "text", Required: true},
			{Name: "password", Label: "API token secret", Type: "password", Required: true, Secret: true},
			{Name: "datastore", Label: "Datastore (optional)", Type: "text"},
		},
		DefaultFields: []WidgetField{
			{Label: "Datastore usage", Path: "datastore_usage"},
		},
		FieldHelp: "Shows datastore capacity usage. Optionally select a datastore; otherwise usage is combined across all datastores. Task, health, and system performance monitoring are omitted.",
	}, fetchProxmoxBackupServerAdapterData)

	registerWidgetAdapter(WidgetDefinition{
		Type:     unraidWidgetType,
		Name:     "Unraid",
		Category: "Storage",
		Options: []WidgetOption{
			{Name: "endpoint", Label: "Unraid URL", Type: "url", Required: true},
			{Name: "key", Label: "Viewer API key (Unraid 7.2+)", Type: "password", Secret: true, Required: true},
			{Name: "pool1", Label: "Pool 1 name (optional)", Type: "text"},
			{Name: "pool2", Label: "Pool 2 name (optional)", Type: "text"},
			{Name: "pool3", Label: "Pool 3 name (optional)", Type: "text"},
			{Name: "pool4", Label: "Pool 4 name (optional)", Type: "text"},
		},
		DefaultFields: []WidgetField{
			{Label: "Array free", Path: "arrayFree"},
			{Label: "Array used", Path: "arrayUsedSpace"},
			{Label: "Array used", Path: "arrayUsedPercent"},
		},
		FieldHelp: "Available fields: arrayFree, arrayUsedSpace, arrayUsedPercent, and pool1–pool4 UsedSpace, FreeSpace, or UsedPercent fields. Enter the matching pool name for each selected pool field. Health, notification, CPU, and memory monitoring are omitted.",
	}, fetchUnraidAdapterData)

	registerWidgetAdapter(WidgetDefinition{
		Type:     trueNASWidgetType,
		Name:     "TrueNAS",
		Category: "Storage",
		Options: []WidgetOption{
			{Name: "endpoint", Label: "TrueNAS URL", Type: "url", Required: true},
			{Name: "version", Label: "TrueNAS API version", Type: "select", Default: "1", Choices: []string{"1", "2"}},
			{Name: "key", Label: "API key (optional)", Type: "password", Secret: true},
			{Name: "username", Label: "Username (optional)", Type: "text"},
			{Name: "password", Label: "Password (optional)", Type: "password", Secret: true},
			{Name: "enablePools", Label: "Include pool capacity details", Type: "checkbox", Default: "false"},
			{Name: "nasType", Label: "TrueNAS edition", Type: "select", Default: "scale", Choices: []string{"scale", "core"}},
		},
		DefaultFields: []WidgetField{
			{Label: "Pools", Path: "poolCount"},
		},
		FieldHelp: "Shows the pool count. Pool capacity details are disabled by default; enable them to include used and free space for each pool. Choose TrueNAS Core when enabling pool details on Core. API version defaults to 1 (REST); version 2 uses the TrueNAS WebSocket API and requires TrueNAS SCALE. Health and system performance monitoring are omitted.",
	}, fetchTrueNASAdapterData)
}

func fetchProxmoxAdapterData(ctx context.Context, widget WidgetConfig) (WidgetData, error) {
	apiRoot, err := widgetAdapterRootURL(widget)
	if err != nil {
		return WidgetData{}, errors.New("Proxmox API endpoint is invalid")
	}
	body, err := fetchPVEAPI(ctx, widget, widgetAdapterURL(apiRoot, "/api2/json/cluster/resources"))
	if err != nil {
		return WidgetData{}, err
	}
	var response struct {
		Data []map[string]any `json:"data"`
	}
	if err := decodeWidgetAdapterJSON(body, &response); err != nil {
		return WidgetData{}, errors.New("Proxmox cluster resources response must be JSON")
	}

	nodeFilter := widget.Options["node"]
	vmTotal, vmRunning, lxcTotal, lxcRunning := 0, 0, 0, 0
	for _, resource := range response.Data {
		node, _ := resource["node"].(string)
		if nodeFilter != "" && node != nodeFilter {
			continue
		}
		switch resource["type"] {
		case "qemu", "lxc":
			if template, exists := resource["template"]; exists {
				isTemplate, err := numericFloat(template)
				if err == nil && isTemplate != 0 {
					continue
				}
			}
			if resource["type"] == "qemu" {
				vmTotal++
				if resource["status"] == "running" {
					vmRunning++
				}
			} else {
				lxcTotal++
				if resource["status"] == "running" {
					lxcRunning++
				}
			}
		}
	}
	root := map[string]any{
		"vms": fmt.Sprintf("%d / %d", vmRunning, vmTotal),
		"lxc": fmt.Sprintf("%d / %d", lxcRunning, lxcTotal),
	}
	return widgetDataFromRoot(root, widget.Fields, nil), nil
}

func fetchProxmoxBackupServerAdapterData(ctx context.Context, widget WidgetConfig) (WidgetData, error) {
	apiRoot, err := widgetAdapterRootURL(widget)
	if err != nil {
		return WidgetData{}, errors.New("Proxmox Backup Server API endpoint is invalid")
	}
	datastoreBody, err := fetchPVEAPI(ctx, widget, widgetAdapterURL(apiRoot, "/api2/json/status/datastore-usage"))
	if err != nil {
		return WidgetData{}, err
	}
	var datastoreResponse struct {
		Data []map[string]any `json:"data"`
	}
	if err := decodeWidgetAdapterJSON(datastoreBody, &datastoreResponse); err != nil {
		return WidgetData{}, errors.New("Proxmox Backup Server datastore response must be JSON")
	}

	selected := widget.Options["datastore"]
	selectedFound := false
	for _, datastore := range datastoreResponse.Data {
		name, _ := datastore["store"].(string)
		if selected != "" && name == selected {
			selectedFound = true
			break
		}
	}
	var used, total float64
	for _, datastore := range datastoreResponse.Data {
		name, _ := datastore["store"].(string)
		if selectedFound && name != selected {
			continue
		}
		usedValue, _ := storageAdapterNumber(datastore["used"])
		totalValue, _ := storageAdapterNumber(datastore["total"])
		used += usedValue
		total += totalValue
	}
	root := map[string]any{
		"datastore_usage": storageAdapterPercent(used, total),
	}
	return widgetDataFromRoot(root, widget.Fields, nil), nil
}

func fetchUnraidAdapterData(ctx context.Context, widget WidgetConfig) (WidgetData, error) {
	apiRoot, err := widgetAdapterRootURL(widget)
	if err != nil {
		return WidgetData{}, errors.New("Unraid API endpoint is invalid")
	}
	query := `{
  array {
    capacity { kilobytes { free total used } }
    caches { name fsType fsSize fsFree fsUsed }
  }
}`
	apiKey := widget.Options["key"]
	if apiKey == "" {
		apiKey = widget.Options["api_key"]
	}
	body, err := storageAdapterRequest(ctx, http.MethodPost, widgetAdapterURL(apiRoot, "/graphql"), []byte(`{"query":`+strconv.Quote(query)+`}`), "application/json", http.Header{
		"X-API-Key": {apiKey},
		"Accept":    {"application/json"},
	})
	if err != nil {
		return WidgetData{}, err
	}
	var response struct {
		Data struct {
			Array struct {
				Capacity struct {
					Kilobytes struct {
						Free  any `json:"free"`
						Total any `json:"total"`
						Used  any `json:"used"`
					} `json:"kilobytes"`
				} `json:"capacity"`
				Caches []struct {
					Name   string `json:"name"`
					FSType string `json:"fsType"`
					Size   any    `json:"fsSize"`
					Free   any    `json:"fsFree"`
					Used   any    `json:"fsUsed"`
				} `json:"caches"`
			} `json:"array"`
		} `json:"data"`
	}
	if err := decodeWidgetAdapterJSON(body, &response); err != nil {
		return WidgetData{}, errors.New("Unraid GraphQL response must be JSON")
	}
	arrayFree, _ := storageAdapterNumber(response.Data.Array.Capacity.Kilobytes.Free)
	arrayUsed, _ := storageAdapterNumber(response.Data.Array.Capacity.Kilobytes.Used)
	arrayTotal, _ := storageAdapterNumber(response.Data.Array.Capacity.Kilobytes.Total)
	root := map[string]any{
		"arrayFree":        arrayFree * 1000,
		"arrayUsedSpace":   arrayUsed * 1000,
		"arrayUsedPercent": storageAdapterPercent(arrayUsed, arrayTotal),
	}
	for index := 1; index <= 4; index++ {
		poolName := widget.Options[fmt.Sprintf("pool%d", index)]
		for _, pool := range response.Data.Array.Caches {
			if poolName == "" || pool.Name != poolName || pool.FSType == "" {
				continue
			}
			size, _ := storageAdapterNumber(pool.Size)
			free, _ := storageAdapterNumber(pool.Free)
			used, _ := storageAdapterNumber(pool.Used)
			prefix := fmt.Sprintf("pool%d", index)
			root[prefix+"UsedSpace"] = used * 1000
			root[prefix+"FreeSpace"] = free * 1000
			root[prefix+"UsedPercent"] = storageAdapterPercent(used, size)
			break
		}
	}
	return widgetDataFromRoot(root, widget.Fields, nil), nil
}

func fetchTrueNASAdapterData(ctx context.Context, widget WidgetConfig) (WidgetData, error) {
	version := widget.Options["version"]
	if version == "" {
		version = "1"
	}
	if version != "1" && version != "2" {
		return WidgetData{}, errors.New("TrueNAS API version must be 1 or 2")
	}
	nasType := strings.ToLower(strings.TrimSpace(widget.Options["nasType"]))
	if nasType == "" {
		nasType = "scale"
	}
	if nasType != "scale" && nasType != "core" {
		return WidgetData{}, errors.New("TrueNAS edition must be scale or core")
	}
	if nasType == "core" && version == "2" {
		return WidgetData{}, errors.New("TrueNAS Core supports API version 1 only")
	}
	enablePools := strings.EqualFold(strings.TrimSpace(widget.Options["enablePools"]), "true")
	var poolData, datasetData any
	var err error
	if version == "2" {
		poolData, err = trueNASWebsocketCall(ctx, widget, "pool.query")
		if err == nil && enablePools {
			datasetData, err = trueNASWebsocketCall(ctx, widget, "pool.dataset.query")
		}
	} else {
		apiRoot, rootErr := widgetAdapterRootURL(widget)
		if rootErr != nil {
			return WidgetData{}, errors.New("TrueNAS API endpoint is invalid")
		}
		poolData, err = fetchTrueNASREST(ctx, widget, apiRoot, "pool")
		if err == nil && enablePools {
			datasetData, err = fetchTrueNASREST(ctx, widget, apiRoot, "pool/dataset")
		}
	}
	if err != nil {
		return WidgetData{}, err
	}

	root := map[string]any{"poolCount": len(storageAdapterArray(poolData))}
	var items []WidgetValue
	if enablePools {
		items = trueNASPoolItems(poolData, datasetData)
	}
	return widgetDataFromRoot(root, widget.Fields, items), nil
}

func fetchTrueNASREST(ctx context.Context, widget WidgetConfig, apiRoot *url.URL, path string) (any, error) {
	endpoint := widgetAdapterURL(apiRoot, "/api/v2.0/"+path)
	requestWidget := widget
	requestWidget.Options = make(map[string]string, len(widget.Options)+1)
	for name, value := range widget.Options {
		requestWidget.Options[name] = value
	}
	if key := requestWidget.Options["key"]; key != "" {
		requestWidget.Options["api_key"] = key
		requestWidget.Options["username"] = ""
		requestWidget.Options["password"] = ""
	}
	body, err := fetchWidgetResponse(ctx, requestWidget, endpoint)
	if err != nil {
		return nil, err
	}
	var result any
	if err := decodeWidgetAdapterJSON(body, &result); err != nil {
		return nil, errors.New("TrueNAS API response must be JSON")
	}
	return result, nil
}

func trueNASWebsocketCall(ctx context.Context, widget WidgetConfig, method string) (any, error) {
	apiRoot, err := widgetAdapterRootURL(widget)
	if err != nil {
		return nil, errors.New("TrueNAS API endpoint is invalid")
	}
	secure := apiRoot.Scheme == "https" || widget.Options["key"] != "" || widget.Options["api_key"] != ""
	wsURL := *apiRoot
	if secure {
		wsURL.Scheme = "wss"
	} else {
		wsURL.Scheme = "ws"
	}
	wsURL.Path = strings.TrimRight(wsURL.Path, "/") + "/api/current"
	origin := *apiRoot
	origin.RawQuery = ""
	origin.Fragment = ""
	config, err := websocket.NewConfig(wsURL.String(), origin.String())
	if err != nil {
		return nil, errors.New("TrueNAS WebSocket endpoint is invalid")
	}
	dialContext := ctx
	cancel := func() {}
	if _, hasDeadline := ctx.Deadline(); !hasDeadline {
		dialContext, cancel = context.WithTimeout(ctx, 8*time.Second)
	}
	defer cancel()
	conn, err := config.DialContext(dialContext)
	if err != nil {
		return nil, errors.New("Could not connect to TrueNAS WebSocket API")
	}
	defer conn.Close()
	conn.MaxPayloadBytes = maxWidgetResponseBytes
	if deadline, ok := dialContext.Deadline(); ok {
		_ = conn.SetDeadline(deadline)
	}
	sequence := 0
	call := func(name string, params ...any) (any, error) {
		sequence++
		id := sequence
		request := map[string]any{"jsonrpc": "2.0", "id": id, "method": name, "params": params}
		if err := websocket.JSON.Send(conn, request); err != nil {
			return nil, errors.New("Could not send TrueNAS API request")
		}
		for {
			var response struct {
				ID     int             `json:"id"`
				Result json.RawMessage `json:"result"`
				Error  *struct {
					Message string `json:"message"`
				} `json:"error"`
			}
			if err := websocket.JSON.Receive(conn, &response); err != nil {
				return nil, errors.New("Could not read TrueNAS API response")
			}
			if response.ID != id {
				continue
			}
			if response.Error != nil {
				if response.Error.Message == "" {
					response.Error.Message = "TrueNAS returned an API error"
				}
				return nil, errors.New(response.Error.Message)
			}
			var value any
			if len(response.Result) == 0 || string(response.Result) == "null" {
				return nil, nil
			}
			if err := json.Unmarshal(response.Result, &value); err != nil {
				return nil, errors.New("TrueNAS API response must be JSON")
			}
			return value, nil
		}
	}

	key := widget.Options["key"]
	if key == "" {
		key = widget.Options["api_key"]
	}
	if key != "" {
		result, authErr := call("auth.login_with_api_key", key)
		if authErr == nil && result == true {
			return call(method)
		}
	}
	if username, password := widget.Options["username"], widget.Options["password"]; username != "" && password != "" {
		result, authErr := call("auth.login", username, password)
		if authErr == nil && result == true {
			return call(method)
		}
	}
	return nil, errors.New("TrueNAS authentication failed")
}

func trueNASPoolItems(poolData, datasetData any) []WidgetValue {
	pools := storageAdapterArray(poolData)
	datasets := storageAdapterArray(datasetData)
	items := make([]WidgetValue, 0, len(pools))
	for _, value := range pools {
		pool, ok := value.(map[string]any)
		if !ok {
			continue
		}
		name, _ := pool["name"].(string)
		if name == "" {
			continue
		}
		details := ""
		for _, datasetValue := range datasets {
			dataset, ok := datasetValue.(map[string]any)
			if !ok || dataset["pool"] != name || dataset["name"] != name {
				continue
			}
			used := storageAdapterParsedBytes(dataset["used"])
			available := storageAdapterParsedBytes(dataset["available"])
			if used != "" || available != "" {
				details = "used " + used + " · free " + available
			}
			break
		}
		items = append(items, WidgetValue{Label: name, Value: details})
	}
	return items
}

func storageAdapterParsedBytes(value any) string {
	object, _ := value.(map[string]any)
	if object == nil {
		return ""
	}
	number, err := storageAdapterNumber(object["parsed"])
	if err != nil {
		return ""
	}
	return strconv.FormatFloat(number, 'f', -1, 64) + " B"
}

func fetchPVEAPI(ctx context.Context, widget WidgetConfig, endpoint string) ([]byte, error) {
	username, password := widget.Options["username"], widget.Options["password"]
	if username == "" || password == "" {
		return nil, errors.New("Proxmox API token ID and secret are required")
	}
	header := http.Header{
		"Authorization": {"PVEAPIToken=" + username + "=" + password},
		"Accept":        {"application/json"},
	}
	body, err := storageAdapterRequest(ctx, http.MethodGet, endpoint, nil, "", header)
	if err != nil {
		return nil, err
	}
	return body, nil
}

func storageAdapterRequest(ctx context.Context, method, endpoint string, body []byte, contentType string, headers http.Header) ([]byte, error) {
	request, err := http.NewRequestWithContext(ctx, method, endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, errors.New("Could not create storage service API request")
	}
	for name, values := range headers {
		for _, value := range values {
			request.Header.Add(name, value)
		}
	}
	if contentType != "" {
		request.Header.Set("Content-Type", contentType)
	}
	client := &http.Client{
		Timeout: 8 * time.Second,
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	response, err := client.Do(request)
	if err != nil {
		return nil, errors.New("Could not connect to storage service")
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return nil, fmt.Errorf("Storage service returned HTTP %d", response.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, maxWidgetResponseBytes+1))
	if err != nil {
		return nil, errors.New("Could not read storage service response")
	}
	if len(data) > maxWidgetResponseBytes {
		return nil, errors.New("Widget API response is too large")
	}
	return data, nil
}

func storageAdapterNumber(value any) (float64, error) {
	switch typed := value.(type) {
	case json.Number:
		return typed.Float64()
	case float64:
		return typed, nil
	case int:
		return float64(typed), nil
	case int64:
		return float64(typed), nil
	default:
		return numericFloat(value)
	}
}

func storageAdapterPercent(value, total float64) string {
	if total == 0 || math.IsNaN(value) || math.IsNaN(total) || math.IsInf(value, 0) || math.IsInf(total, 0) {
		return "—"
	}
	return fmt.Sprintf("%.1f%%", value/total*100)
}

func storageAdapterArray(value any) []any {
	array, _ := value.([]any)
	return array
}

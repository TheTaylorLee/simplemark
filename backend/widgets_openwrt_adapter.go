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
		Type:     "openwrt",
		Name:     "OpenWRT",
		Category: "Network",
		Options: []WidgetOption{
			{Name: "endpoint", Label: "OpenWRT URL", Type: "url", Required: true},
			{Name: "username", Label: "Username", Type: "text", Required: true},
			{Name: "password", Label: "Password", Type: "password", Required: true, Secret: true},
			{Name: "interfaceName", Label: "Interface name (optional)", Type: "text"},
		},
		DefaultFields: []WidgetField{
			{Label: "Hostname", Path: "hostname"},
			{Label: "Model", Path: "model"},
			{Label: "Version", Path: "version"},
		},
		FieldHelp: "Shows router identity and firmware version. Setting interfaceName also exposes up, bytesRx, and bytesTx for that device.",
	}, fetchOpenWRTWidgetData)
}

func fetchOpenWRTWidgetData(ctx context.Context, widget WidgetConfig) (WidgetData, error) {
	root, err := widgetAdapterRootURL(widget)
	if err != nil {
		return WidgetData{}, errors.New("OpenWRT endpoint is invalid")
	}
	username := strings.TrimSpace(widget.Options["username"])
	password := widget.Options["password"]
	if username == "" || password == "" {
		return WidgetData{}, errors.New("OpenWRT username and password are required")
	}
	endpoint, err := widgetMiscURL(root, "/ubus")
	if err != nil {
		return WidgetData{}, errors.New("OpenWRT API endpoint is invalid")
	}
	call := func(session, object, method string, params map[string]any) (map[string]any, error) {
		body, err := json.Marshal(map[string]any{
			"jsonrpc": "2.0",
			"id":      1,
			"method":  "call",
			"params":  []any{session, object, method, params},
		})
		if err != nil {
			return nil, errors.New("Could not create an OpenWRT RPC request")
		}
		responseBody, err := widgetMiscRequest(ctx, widget, http.MethodPost, endpoint, body,
			http.Header{"Content-Type": []string{"application/json"}})
		if err != nil {
			return nil, err
		}
		var response struct {
			Result []any `json:"result"`
			Error  any   `json:"error"`
		}
		if err := decodeWidgetAdapterJSON(responseBody, &response); err != nil || response.Error != nil || len(response.Result) < 2 {
			return nil, errors.New("OpenWRT RPC response is invalid")
		}
		if code, ok := response.Result[0].(json.Number); !ok || code != "0" {
			return nil, errors.New("OpenWRT RPC request was rejected")
		}
		result, ok := response.Result[1].(map[string]any)
		if !ok {
			return nil, errors.New("OpenWRT RPC result is invalid")
		}
		return result, nil
	}
	login, err := call("00000000000000000000000000000000", "session", "login",
		map[string]any{"username": username, "password": password})
	if err != nil {
		return WidgetData{}, err
	}
	session, ok := login["ubus_rpc_session"].(string)
	if !ok || session == "" {
		return WidgetData{}, errors.New("OpenWRT login response did not contain a session")
	}
	boardInfo, err := call(session, "system", "board", map[string]any{})
	if err != nil {
		return WidgetData{}, err
	}
	release, _ := boardInfo["release"].(map[string]any)
	values := map[string]any{
		"hostname": boardInfo["hostname"],
		"model":    boardInfo["model"],
		"version":  release["version"],
	}
	if _, ok := values["hostname"].(string); !ok {
		return WidgetData{}, errors.New("OpenWRT board response did not contain a hostname")
	}
	if interfaceName := strings.TrimSpace(widget.Options["interfaceName"]); interfaceName != "" {
		device, err := call(session, "network.device", "status", map[string]any{})
		if err != nil {
			return WidgetData{}, err
		}
		interfaceInfo, ok := device[interfaceName].(map[string]any)
		if !ok {
			return WidgetData{}, errors.New("OpenWRT interface was not found")
		}
		statistics, _ := interfaceInfo["statistics"].(map[string]any)
		values["up"] = interfaceInfo["up"]
		values["bytesRx"] = statistics["rx_bytes"]
		values["bytesTx"] = statistics["tx_bytes"]
	}
	return widgetDataFromRoot(values, widget.Fields, nil), nil
}

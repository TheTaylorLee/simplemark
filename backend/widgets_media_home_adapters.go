package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
)

func init() {
	registerWidgetAdapter(WidgetDefinition{
		Type:     "medusa",
		Name:     "Medusa",
		Category: "Media",
		Options: []WidgetOption{
			{Name: "endpoint", Label: "Medusa URL", Type: "url", Required: true},
			{Name: "key", Label: "API key", Type: "password", Required: true, Secret: true},
		},
		DefaultFields: []WidgetField{
			{Label: "Wanted", Path: "wanted"},
			{Label: "Queued", Path: "queued"},
			{Label: "Series", Path: "series"},
		},
	}, fetchMedusaWidgetData)

	registerWidgetAdapter(WidgetDefinition{
		Type:     "mylar",
		Name:     "Mylar3",
		Category: "Media",
		Options: []WidgetOption{
			{Name: "endpoint", Label: "Mylar URL", Type: "url", Required: true},
			{Name: "key", Label: "API key", Type: "password", Required: true, Secret: true},
		},
		DefaultFields: []WidgetField{
			{Label: "Series", Path: "series"},
			{Label: "Issues", Path: "issues"},
			{Label: "Wanted", Path: "wanted"},
		},
		FieldHelp: "The Mylar API must be enabled in the service settings.",
	}, fetchMylarWidgetData)

	registerWidgetAdapter(WidgetDefinition{
		Type:     "moonraker",
		Name:     "Moonraker",
		Category: "Home",
		Options: []WidgetOption{
			{Name: "endpoint", Label: "Moonraker URL", Type: "url", Required: true},
			{Name: "key", Label: "API key (optional)", Type: "password", Secret: true},
		},
		DefaultFields: []WidgetField{
			{Label: "Printer state", Path: "printer_state"},
			{Label: "Print status", Path: "print_status"},
			{Label: "Progress", Path: "print_progress"},
			{Label: "Layers", Path: "layers"},
		},
	}, fetchMoonrakerWidgetData)

	registerWidgetAdapter(WidgetDefinition{
		Type:     "netalertx",
		Name:     "NetAlertX",
		Category: "Network",
		Options: []WidgetOption{
			{Name: "endpoint", Label: "NetAlertX URL", Type: "url", Required: true},
			{Name: "key", Label: "API token", Type: "password", Required: true, Secret: true},
			{Name: "version", Label: "NetAlertX API version", Type: "select", Choices: []string{"1", "2"}},
		},
		DefaultFields: []WidgetField{
			{Label: "Devices", Path: "total"},
			{Label: "Connected", Path: "connected"},
			{Label: "New devices", Path: "new_devices"},
		},
		FieldHelp: "Version 2 is available in NetAlertX v26.1.17 and newer.",
	}, fetchNetAlertXWidgetData)

	registerWidgetAdapter(WidgetDefinition{
		Type:     "gluetun",
		Name:     "Gluetun",
		Category: "Network",
		Options: []WidgetOption{
			{Name: "endpoint", Label: "Gluetun control server URL", Type: "url", Required: true},
			{Name: "key", Label: "API key (optional)", Type: "password", Secret: true},
			{Name: "version", Label: "Gluetun API version", Type: "select", Choices: []string{"1", "2"}},
		},
		DefaultFields: []WidgetField{
			{Label: "Public IP", Path: "public_ip"},
			{Label: "Region", Path: "region"},
			{Label: "Country", Path: "country"},
		},
		OptionalFields: []WidgetField{
			{Label: "Forwarded port", Path: "port_forwarded"},
		},
		FieldHelp: "Requires Gluetun's HTTP control server. To display port_forwarded, the matching route must be enabled in Gluetun.",
	}, fetchGluetunWidgetData)
}

func fetchMedusaWidgetData(ctx context.Context, widget WidgetConfig) (WidgetData, error) {
	root, err := widgetAdapterRootURL(widget)
	if err != nil {
		return WidgetData{}, errors.New("Medusa API endpoint is invalid")
	}
	makeRequestURL := func(command string) (string, error) {
		return widgetMiscPathURL(root, "/api/v1", widget.Options["key"], "/?cmd="+url.QueryEscape(command))
	}
	statsURL, err := makeRequestURL("shows.stats")
	if err != nil {
		return WidgetData{}, errors.New("Medusa API endpoint is invalid")
	}
	statsBody, err := widgetMiscRequest(ctx, widget, http.MethodGet, statsURL, nil, nil)
	if err != nil {
		return WidgetData{}, err
	}
	var stats struct {
		Data struct {
			Queued int `json:"ep_snatched"`
			Series int `json:"shows_active"`
		} `json:"data"`
	}
	if err := decodeWidgetAdapterJSON(statsBody, &stats); err != nil {
		return WidgetData{}, errors.New("Medusa statistics response must be valid JSON")
	}
	futureURL, err := makeRequestURL("future")
	if err != nil {
		return WidgetData{}, errors.New("Medusa API endpoint is invalid")
	}
	futureBody, err := widgetMiscRequest(ctx, widget, http.MethodGet, futureURL, nil, nil)
	if err != nil {
		return WidgetData{}, err
	}
	var future struct {
		Data struct {
			Later  []json.RawMessage `json:"later"`
			Missed []json.RawMessage `json:"missed"`
			Soon   []json.RawMessage `json:"soon"`
			Today  []json.RawMessage `json:"today"`
		} `json:"data"`
	}
	if err := decodeWidgetAdapterJSON(futureBody, &future); err != nil {
		return WidgetData{}, errors.New("Medusa future episodes response must be valid JSON")
	}
	wanted := len(future.Data.Later) + len(future.Data.Missed) + len(future.Data.Soon) + len(future.Data.Today)
	rootData := map[string]any{"wanted": wanted, "queued": stats.Data.Queued, "series": stats.Data.Series}
	return widgetDataFromRoot(rootData, widget.Fields, nil), nil
}

func fetchMylarWidgetData(ctx context.Context, widget WidgetConfig) (WidgetData, error) {
	root, err := widgetAdapterRootURL(widget)
	if err != nil {
		return WidgetData{}, errors.New("Mylar API endpoint is invalid")
	}
	fetch := func(command string) ([]byte, error) {
		endpoint, err := widgetMiscURL(root, "/api")
		if err != nil {
			return nil, errors.New("Mylar API endpoint is invalid")
		}
		parsed, err := url.Parse(endpoint)
		if err != nil {
			return nil, errors.New("Mylar API endpoint is invalid")
		}
		query := parsed.Query()
		query.Set("cmd", command)
		query.Set("apikey", widget.Options["key"])
		parsed.RawQuery = query.Encode()
		return widgetMiscRequest(ctx, widget, http.MethodGet, parsed.String(), nil, nil)
	}
	seriesBody, err := fetch("seriesjsonListing")
	if err != nil {
		return WidgetData{}, err
	}
	var series struct {
		Data []json.RawMessage `json:"data"`
	}
	if err := decodeWidgetAdapterJSON(seriesBody, &series); err != nil {
		return WidgetData{}, errors.New("Mylar series response must be valid JSON")
	}
	issuesBody, err := fetch("getIndex")
	if err != nil {
		return WidgetData{}, err
	}
	var issues struct {
		Data []struct {
			TotalIssues json.Number `json:"totalIssues"`
		} `json:"data"`
	}
	if err := decodeWidgetAdapterJSON(issuesBody, &issues); err != nil {
		return WidgetData{}, errors.New("Mylar issues response must be valid JSON")
	}
	totalIssues := 0.0
	for _, issue := range issues.Data {
		count, err := numericFloat(issue.TotalIssues)
		if err != nil {
			return WidgetData{}, errors.New("Mylar returned an invalid issue count")
		}
		totalIssues += count
	}
	wantedBody, err := fetch("getWanted")
	if err != nil {
		return WidgetData{}, err
	}
	var wanted struct {
		Issues []json.RawMessage `json:"issues"`
	}
	if err := decodeWidgetAdapterJSON(wantedBody, &wanted); err != nil {
		return WidgetData{}, errors.New("Mylar wanted issues response must be valid JSON")
	}
	rootData := map[string]any{"series": len(series.Data), "issues": totalIssues, "wanted": len(wanted.Issues)}
	return widgetDataFromRoot(rootData, widget.Fields, nil), nil
}

func fetchMoonrakerWidgetData(ctx context.Context, widget WidgetConfig) (WidgetData, error) {
	root, err := widgetAdapterRootURL(widget)
	if err != nil {
		return WidgetData{}, errors.New("Moonraker API endpoint is invalid")
	}
	headers := make(http.Header)
	if key := widget.Options["key"]; key != "" {
		headers.Set("X-Api-Key", key)
	}
	fetch := func(object string) (map[string]any, error) {
		endpoint, err := widgetMiscURL(root, "/printer/objects/query?"+url.QueryEscape(object))
		if err != nil {
			return nil, errors.New("Moonraker API endpoint is invalid")
		}
		body, err := widgetMiscRequest(ctx, widget, http.MethodGet, endpoint, nil, headers)
		if err != nil {
			return nil, err
		}
		var response struct {
			Result struct {
				Status map[string]any `json:"status"`
			} `json:"result"`
		}
		if err := decodeWidgetAdapterJSON(body, &response); err != nil {
			return nil, errors.New("Moonraker response must be valid JSON")
		}
		return response.Result.Status, nil
	}
	printStats, err := fetch("print_stats")
	if err != nil {
		return WidgetData{}, err
	}
	displayStatus, err := fetch("display_status")
	if err != nil {
		return WidgetData{}, err
	}
	webhooks, err := fetch("webhooks")
	if err != nil {
		return WidgetData{}, err
	}
	printInfo, _ := printStats["print_stats"].(map[string]any)
	displayInfo, _ := displayStatus["display_status"].(map[string]any)
	webhookInfo, _ := webhooks["webhooks"].(map[string]any)
	state, _ := printInfo["state"].(string)
	printerState, _ := webhookInfo["state"].(string)
	layers := "- / -"
	progress := "-"
	if state != "standby" && state != "" {
		currentLayer := fmt.Sprint(printInfo["current_layer"])
		totalLayer := fmt.Sprint(printInfo["total_layer"])
		if printInfo["current_layer"] == nil {
			currentLayer = "-"
		}
		if printInfo["total_layer"] == nil {
			totalLayer = "-"
		}
		layers = currentLayer + " / " + totalLayer
		if value, err := numericFloat(displayInfo["progress"]); err == nil {
			progress = fmt.Sprintf("%.1f%%", value*100)
		}
	}
	rootData := map[string]any{
		"printer_state": printerState, "print_status": state,
		"print_progress": progress, "layers": layers,
	}
	return widgetDataFromRoot(rootData, widget.Fields, nil), nil
}

func fetchNetAlertXWidgetData(ctx context.Context, widget WidgetConfig) (WidgetData, error) {
	root, err := widgetAdapterRootURL(widget)
	if err != nil {
		return WidgetData{}, errors.New("NetAlertX API endpoint is invalid")
	}
	version := widget.Options["version"]
	if version == "" {
		version = "1"
	}
	path := "/php/server/devices.php?action=getDevicesTotals"
	if version == "2" {
		path = "/devices/totals"
	} else if version != "1" {
		return WidgetData{}, errors.New("NetAlertX API version is invalid")
	}
	endpoint, err := widgetMiscURL(root, path)
	if err != nil {
		return WidgetData{}, errors.New("NetAlertX API endpoint is invalid")
	}
	body, err := widgetMiscRequest(ctx, widget, http.MethodGet, endpoint, nil,
		http.Header{"X-API-Key": []string{widget.Options["key"]}})
	if err != nil {
		return WidgetData{}, err
	}
	var values []json.RawMessage
	if err := decodeWidgetAdapterJSON(body, &values); err != nil || len(values) < 4 {
		return WidgetData{}, errors.New("NetAlertX totals response must contain at least four values")
	}
	counts := make([]float64, 5)
	for _, index := range []int{0, 1, 3} {
		value, err := netAlertXNumber(values[index])
		if err != nil {
			return WidgetData{}, errors.New("NetAlertX returned an invalid device count")
		}
		counts[index] = value
	}
	rootData := map[string]any{
		"total": counts[0], "connected": counts[1], "new_devices": counts[3],
	}
	return widgetDataFromRoot(rootData, widget.Fields, nil), nil
}

func netAlertXNumber(raw json.RawMessage) (float64, error) {
	var value any
	if err := decodeWidgetAdapterJSON(raw, &value); err != nil {
		return 0, err
	}
	if text, ok := value.(string); ok {
		return strconv.ParseFloat(text, 64)
	}
	return numericFloat(value)
}

func fetchGluetunWidgetData(ctx context.Context, widget WidgetConfig) (WidgetData, error) {
	root, err := widgetAdapterRootURL(widget)
	if err != nil {
		return WidgetData{}, errors.New("Gluetun API endpoint is invalid")
	}
	headers := make(http.Header)
	if key := widget.Options["key"]; key != "" {
		headers.Set("X-API-Key", key)
	}
	ipURL, err := widgetMiscURL(root, "/v1/publicip/ip")
	if err != nil {
		return WidgetData{}, errors.New("Gluetun API endpoint is invalid")
	}
	ipBody, err := widgetMiscRequest(ctx, widget, http.MethodGet, ipURL, nil, headers)
	if err != nil {
		return WidgetData{}, err
	}
	var ipResponse struct {
		PublicIP string `json:"public_ip"`
		Region   string `json:"region"`
		Country  string `json:"country"`
	}
	if err := decodeWidgetAdapterJSON(ipBody, &ipResponse); err != nil {
		return WidgetData{}, errors.New("Gluetun public IP response must be valid JSON")
	}
	rootData := map[string]any{
		"public_ip": ipResponse.PublicIP, "region": ipResponse.Region, "country": ipResponse.Country,
	}
	if hasWidgetField(widget.Fields, "port_forwarded") {
		version := widget.Options["version"]
		if version == "" {
			version = "1"
		}
		path := "/v1/openvpn/portforwarded"
		if version == "2" {
			path = "/v1/portforward"
		} else if version != "1" {
			return WidgetData{}, errors.New("Gluetun API version is invalid")
		}
		portURL, err := widgetMiscURL(root, path)
		if err != nil {
			return WidgetData{}, errors.New("Gluetun API endpoint is invalid")
		}
		portBody, err := widgetMiscRequest(ctx, widget, http.MethodGet, portURL, nil, headers)
		if err != nil {
			return WidgetData{}, err
		}
		var portResponse struct {
			Port json.Number `json:"port"`
		}
		if err := decodeWidgetAdapterJSON(portBody, &portResponse); err != nil {
			return WidgetData{}, errors.New("Gluetun port forwarding response must be valid JSON")
		}
		rootData["port_forwarded"] = portResponse.Port
	}
	return widgetDataFromRoot(rootData, widget.Fields, nil), nil
}

func hasWidgetField(fields []WidgetField, path string) bool {
	for _, field := range fields {
		if field.Path == path {
			return true
		}
	}
	return false
}

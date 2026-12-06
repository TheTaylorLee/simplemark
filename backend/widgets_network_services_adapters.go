package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
)

func init() {
	registerWidgetAdapter(WidgetDefinition{
		Type:     "cloudflared",
		Name:     "Cloudflare Tunnels",
		Category: "Network",
		Options: []WidgetOption{
			{Name: "accountid", Label: "Cloudflare account ID", Type: "text", Required: true},
			{Name: "tunnelid", Label: "Tunnel ID", Type: "text", Required: true},
			{Name: "key", Label: "API token (tunnel read permission)", Type: "password", Required: true, Secret: true},
		},
		DefaultFields: []WidgetField{
			{Label: "Origin IP", Path: "origin_ip"},
		},
		FieldHelp: "Uses Cloudflare's public API and requires an API token with Account.Cloudflare Tunnel:Read permission.",
	}, fetchCloudflaredWidgetData)

	registerWidgetAdapter(WidgetDefinition{
		Type:     "crowdsec",
		Name:     "CrowdSec",
		Category: "Security",
		Options: []WidgetOption{
			{Name: "endpoint", Label: "CrowdSec URL", Type: "url", Required: true},
			{Name: "username", Label: "Machine ID", Type: "text", Required: true},
			{Name: "password", Label: "Machine password", Type: "password", Required: true, Secret: true},
		},
		DefaultFields: []WidgetField{
			{Label: "Watchers", Path: "watchers"},
		},
	}, fetchCrowdSecWidgetData)

	registerWidgetAdapter(WidgetDefinition{
		Type:     "esphome",
		Name:     "ESPHome",
		Category: "Home",
		Options: []WidgetOption{
			{Name: "endpoint", Label: "ESPHome URL", Type: "url", Required: true},
			{Name: "username", Label: "Username (optional)", Type: "text"},
			{Name: "password", Label: "Password (optional)", Type: "password", Secret: true},
			{Name: "key", Label: "Authentication cookie (optional)", Type: "password", Secret: true},
		},
		DefaultFields: []WidgetField{
			{Label: "Devices", Path: "total"},
		},
		FieldHelp: "The optional offline_alt field counts every device that is not online.",
	}, fetchESPHomeWidgetData)

	registerWidgetAdapter(WidgetDefinition{
		Type:     "homebridge",
		Name:     "Homebridge",
		Category: "Home",
		Options: []WidgetOption{
			{Name: "endpoint", Label: "Homebridge URL", Type: "url", Required: true},
			{Name: "username", Label: "Username", Type: "text", Required: true},
			{Name: "password", Label: "Password", Type: "password", Required: true, Secret: true},
		},
		DefaultFields: []WidgetField{
			{Label: "Updates", Path: "updates"},
			{Label: "Child bridges", Path: "child_bridges"},
		},
	}, fetchHomebridgeWidgetData)

	registerWidgetAdapter(WidgetDefinition{
		Type:     "caddy",
		Name:     "Caddy",
		Category: "Network",
		Options: []WidgetOption{
			{Name: "endpoint", Label: "Caddy admin URL", Type: "url", Required: true},
		},
		DefaultFields: []WidgetField{
			{Label: "Upstreams", Path: "upstreams"},
			{Label: "Requests", Path: "requests"},
		},
		FieldHelp: "The URL should point to the Caddy admin API, which defaults to port 2019.",
	}, fetchCaddyWidgetData)

	registerWidgetAdapter(WidgetDefinition{
		Type:     "technitium",
		Name:     "Technitium DNS Server",
		Category: "Network",
		Options: []WidgetOption{
			{Name: "endpoint", Label: "Technitium URL", Type: "url", Required: true},
			{Name: "key", Label: "API key", Type: "password", Required: true, Secret: true},
			{Name: "node", Label: "Node name (optional)", Type: "text"},
			{Name: "range", Label: "Statistics range", Type: "select", Choices: []string{"LastHour", "LastDay", "LastWeek", "LastMonth", "LastYear"}},
		},
		DefaultFields: []WidgetField{
			{Label: "Queries", Path: "totalQueries"},
			{Label: "Authoritative", Path: "totalAuthoritative"},
			{Label: "Cached", Path: "totalCached"},
		},
		FieldHelp: "The statistics range defaults to LastHour. Query counts by result are available; server failure and health monitoring are omitted.",
	}, fetchTechnitiumWidgetData)
}

func fetchCloudflaredWidgetData(ctx context.Context, widget WidgetConfig) (WidgetData, error) {
	root, err := url.Parse("https://api.cloudflare.com/client/v4")
	if err != nil {
		return WidgetData{}, errors.New("Cloudflare API endpoint is invalid")
	}
	return fetchCloudflaredWidgetDataAtRoot(ctx, widget, root)
}

func fetchCloudflaredWidgetDataAtRoot(ctx context.Context, widget WidgetConfig, root *url.URL) (WidgetData, error) {
	accountURL, err := widgetMiscPathURL(root, "/accounts", widget.Options["accountid"], "")
	if err != nil {
		return WidgetData{}, errors.New("Cloudflare account ID is invalid")
	}
	accountRoot, err := url.Parse(accountURL)
	if err != nil {
		return WidgetData{}, errors.New("Cloudflare API endpoint is invalid")
	}
	headers := http.Header{"Authorization": []string{"Bearer " + widget.Options["key"]}}
	connectionsURL, err := widgetMiscPathURL(accountRoot, "/cfd_tunnel", widget.Options["tunnelid"], "/connections")
	if err != nil {
		return WidgetData{}, errors.New("Cloudflare connections endpoint is invalid")
	}
	connectionsBody, err := widgetMiscRequest(ctx, widget, http.MethodGet, connectionsURL, nil, headers)
	if err != nil {
		return WidgetData{}, err
	}
	var connectionsResponse struct {
		Success bool `json:"success"`
		Result  []struct {
			Connections []struct {
				OriginIP string `json:"origin_ip"`
			} `json:"conns"`
		} `json:"result"`
	}
	if err := decodeWidgetAdapterJSON(connectionsBody, &connectionsResponse); err != nil || !connectionsResponse.Success {
		return WidgetData{}, errors.New("Cloudflare connections response is invalid")
	}
	originIP := "-"
	for _, connector := range connectionsResponse.Result {
		for _, connection := range connector.Connections {
			if connection.OriginIP != "" {
				originIP = connection.OriginIP
				break
			}
		}
		if originIP != "-" {
			break
		}
	}
	rootData := map[string]any{"origin_ip": originIP}
	return widgetDataFromRoot(rootData, widget.Fields, nil), nil
}

func fetchCrowdSecWidgetData(ctx context.Context, widget WidgetConfig) (WidgetData, error) {
	root, err := widgetAdapterRootURL(widget)
	if err != nil {
		return WidgetData{}, errors.New("CrowdSec API endpoint is invalid")
	}
	loginURL, err := widgetMiscURL(root, "/v1/watchers/login")
	if err != nil {
		return WidgetData{}, errors.New("CrowdSec API endpoint is invalid")
	}
	loginBody, err := json.Marshal(map[string]any{
		"machine_id": widget.Options["username"],
		"password":   widget.Options["password"],
		"scenarios":  []string{},
	})
	if err != nil {
		return WidgetData{}, errors.New("Could not create CrowdSec login request")
	}
	headers := http.Header{
		"Content-Type": []string{"application/json"},
		"User-Agent":   []string{"Simplemark"},
	}
	loginResponse, err := widgetMiscRequest(ctx, widget, http.MethodPost, loginURL, loginBody, headers)
	if err != nil {
		return WidgetData{}, err
	}
	var login struct {
		Token string `json:"token"`
	}
	if err := decodeWidgetAdapterJSON(loginResponse, &login); err != nil || login.Token == "" {
		return WidgetData{}, errors.New("CrowdSec login response did not contain a token")
	}
	headers.Set("Authorization", "Bearer "+login.Token)
	watchersURL, err := widgetMiscURL(root, "/v1/watchers")
	if err != nil {
		return WidgetData{}, errors.New("CrowdSec API endpoint is invalid")
	}
	watchersBody, err := widgetMiscRequest(ctx, widget, http.MethodGet, watchersURL, nil, headers)
	if err != nil {
		return WidgetData{}, err
	}
	var watchers []json.RawMessage
	if err := decodeWidgetAdapterJSON(watchersBody, &watchers); err != nil {
		return WidgetData{}, errors.New("CrowdSec watchers response must be a JSON array")
	}
	return widgetDataFromRoot(map[string]any{"watchers": len(watchers)}, widget.Fields, nil), nil
}

func fetchESPHomeWidgetData(ctx context.Context, widget WidgetConfig) (WidgetData, error) {
	root, err := widgetAdapterRootURL(widget)
	if err != nil {
		return WidgetData{}, errors.New("ESPHome API endpoint is invalid")
	}
	endpoint, err := widgetMiscURL(root, "/ping")
	if err != nil {
		return WidgetData{}, errors.New("ESPHome API endpoint is invalid")
	}
	var headers http.Header
	if username, password := widget.Options["username"], widget.Options["password"]; username != "" && password != "" {
		headers = http.Header{"Authorization": []string{
			basicWidgetAuthorization(username, password),
		}}
	} else if key := widget.Options["key"]; key != "" {
		headers = http.Header{"Cookie": []string{"authenticated=" + key}}
	}
	body, err := widgetMiscRequest(ctx, widget, http.MethodGet, endpoint, nil, headers)
	if err != nil {
		return WidgetData{}, err
	}
	var devices map[string]any
	if err := decodeWidgetAdapterJSON(body, &devices); err != nil {
		return WidgetData{}, errors.New("ESPHome response must be a JSON object")
	}
	rootData := map[string]any{"total": len(devices)}
	return widgetDataFromRoot(rootData, widget.Fields, nil), nil
}

func fetchHomebridgeWidgetData(ctx context.Context, widget WidgetConfig) (WidgetData, error) {
	root, err := widgetAdapterRootURL(widget)
	if err != nil {
		return WidgetData{}, errors.New("Homebridge API endpoint is invalid")
	}
	loginURL, err := widgetMiscURL(root, "/api/auth/login")
	if err != nil {
		return WidgetData{}, errors.New("Homebridge API endpoint is invalid")
	}
	loginBody, err := json.Marshal(map[string]string{
		"username": widget.Options["username"],
		"password": widget.Options["password"],
	})
	if err != nil {
		return WidgetData{}, errors.New("Could not create Homebridge login request")
	}
	loginResponse, err := widgetMiscRequest(ctx, widget, http.MethodPost, loginURL, loginBody,
		http.Header{"Content-Type": []string{"application/json"}})
	if err != nil {
		return WidgetData{}, err
	}
	var login struct {
		AccessToken string `json:"access_token"`
	}
	if err := decodeWidgetAdapterJSON(loginResponse, &login); err != nil || login.AccessToken == "" {
		return WidgetData{}, errors.New("Homebridge login response did not contain an access token")
	}
	headers := http.Header{"Authorization": []string{"Bearer " + login.AccessToken}}
	versionURL, err := widgetMiscURL(root, "/api/status/homebridge-version")
	if err != nil {
		return WidgetData{}, errors.New("Homebridge API endpoint is invalid")
	}
	versionBody, err := widgetMiscRequest(ctx, widget, http.MethodGet, versionURL, nil, headers)
	if err != nil {
		return WidgetData{}, err
	}
	var version struct {
		UpdateAvailable bool `json:"updateAvailable"`
	}
	if err := decodeWidgetAdapterJSON(versionBody, &version); err != nil {
		return WidgetData{}, errors.New("Homebridge version response must be valid JSON")
	}
	pluginsURL, err := widgetMiscURL(root, "/api/plugins")
	if err != nil {
		return WidgetData{}, errors.New("Homebridge API endpoint is invalid")
	}
	pluginsBody, err := widgetMiscRequest(ctx, widget, http.MethodGet, pluginsURL, nil, headers)
	if err != nil {
		return WidgetData{}, err
	}
	var plugins []struct {
		UpdateAvailable bool `json:"updateAvailable"`
	}
	if err := decodeWidgetAdapterJSON(pluginsBody, &plugins); err != nil {
		return WidgetData{}, errors.New("Homebridge plugins response must be valid JSON")
	}
	updateAvailable := version.UpdateAvailable
	for _, plugin := range plugins {
		updateAvailable = updateAvailable || plugin.UpdateAvailable
	}
	updateText := "Up to date"
	if updateAvailable {
		updateText = "Update available"
	}
	bridgesURL, err := widgetMiscURL(root, "/api/status/homebridge/child-bridges")
	if err != nil {
		return WidgetData{}, errors.New("Homebridge API endpoint is invalid")
	}
	bridgesBody, err := widgetMiscRequest(ctx, widget, http.MethodGet, bridgesURL, nil, headers)
	if err != nil {
		return WidgetData{}, err
	}
	var bridges []json.RawMessage
	if err := decodeWidgetAdapterJSON(bridgesBody, &bridges); err != nil {
		return WidgetData{}, errors.New("Homebridge child bridges response must be valid JSON")
	}
	rootData := map[string]any{
		"updates": updateText, "child_bridges": len(bridges),
	}
	return widgetDataFromRoot(rootData, widget.Fields, nil), nil
}

func fetchCaddyWidgetData(ctx context.Context, widget WidgetConfig) (WidgetData, error) {
	root, err := widgetAdapterRootURL(widget)
	if err != nil {
		return WidgetData{}, errors.New("Caddy API endpoint is invalid")
	}
	endpoint, err := widgetMiscURL(root, "/reverse_proxy/upstreams")
	if err != nil {
		return WidgetData{}, errors.New("Caddy API endpoint is invalid")
	}
	body, err := widgetMiscRequest(ctx, widget, http.MethodGet, endpoint, nil, nil)
	if err != nil {
		return WidgetData{}, err
	}
	var upstreams []struct {
		Requests json.Number `json:"num_requests"`
	}
	if err := decodeWidgetAdapterJSON(body, &upstreams); err != nil {
		return WidgetData{}, errors.New("Caddy upstream response must be a JSON array")
	}
	var requests float64
	for _, upstream := range upstreams {
		requestCount, err := numericFloat(upstream.Requests)
		if err != nil {
			return WidgetData{}, errors.New("Caddy returned an invalid request count")
		}
		requests += requestCount
	}
	rootData := map[string]any{
		"upstreams": len(upstreams), "requests": requests,
	}
	return widgetDataFromRoot(rootData, widget.Fields, nil), nil
}

func fetchTechnitiumWidgetData(ctx context.Context, widget WidgetConfig) (WidgetData, error) {
	root, err := widgetAdapterRootURL(widget)
	if err != nil {
		return WidgetData{}, errors.New("Technitium API endpoint is invalid")
	}
	requestURL, err := widgetMiscURL(root, "/api/dashboard/stats/get")
	if err != nil {
		return WidgetData{}, errors.New("Technitium API endpoint is invalid")
	}
	parsed, err := url.Parse(requestURL)
	if err != nil {
		return WidgetData{}, errors.New("Technitium API endpoint is invalid")
	}
	params := parsed.Query()
	params.Set("token", widget.Options["key"])
	params.Set("utc", "true")
	params.Set("node", widget.Options["node"])
	rangeValue := widget.Options["range"]
	if rangeValue == "" {
		rangeValue = "LastHour"
	}
	params.Set("type", rangeValue)
	parsed.RawQuery = params.Encode()
	body, err := widgetMiscRequest(ctx, widget, http.MethodGet, parsed.String(), nil, nil)
	if err != nil {
		return WidgetData{}, err
	}
	var response struct {
		Response struct {
			Status string         `json:"status"`
			Stats  map[string]any `json:"stats"`
		} `json:"response"`
	}
	if err := decodeWidgetAdapterJSON(body, &response); err != nil || response.Response.Status != "ok" {
		return WidgetData{}, errors.New("Technitium statistics response is invalid")
	}
	delete(response.Response.Stats, "totalServerFailure")
	return widgetDataFromRoot(response.Response.Stats, widget.Fields, nil), nil
}

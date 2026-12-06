package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strconv"
	"strings"
)

func init() {
	registerWidgetAdapter(WidgetDefinition{
		Type:     "unifi-controller",
		Name:     "UniFi Controller",
		Category: "Network",
		Options: []WidgetOption{
			{Name: "endpoint", Label: "UniFi Controller URL", Type: "url", Required: true},
			{Name: "username", Label: "Username", Type: "text"},
			{Name: "password", Label: "Password", Type: "password", Secret: true},
			{Name: "key", Label: "API key (alternative)", Type: "password", Secret: true},
			{Name: "site", Label: "Site name (optional)", Type: "text", Default: "default"},
		},
		DefaultFields: []WidgetField{
			{Label: "Access points", Path: "accessPoints"},
			{Label: "Connected clients", Path: "clients"},
		},
		FieldHelp: "Available fields: uptime, wan, lan, lan_users, lan_devices, wlan, wlan_users, wlan_devices, accessPoints, and clients. The site defaults to default; use a local account or an API key.",
	}, fetchUniFiControllerWidgetData)
}

func fetchUniFiControllerWidgetData(ctx context.Context, widget WidgetConfig) (WidgetData, error) {
	root, err := widgetAdapterRootURL(widget)
	if err != nil {
		return WidgetData{}, errors.New("UniFi Controller endpoint is invalid")
	}
	username := strings.TrimSpace(widget.Options["username"])
	password := widget.Options["password"]
	site := strings.TrimSpace(widget.Options["site"])
	apiKey := strings.TrimSpace(widget.Options["key"])
	if apiKey == "" {
		apiKey = strings.TrimSpace(widget.Options["api_key"])
	}
	if site == "" {
		site = "default"
	}
	if apiKey == "" && (username == "" || password == "") {
		return WidgetData{}, errors.New("UniFi Controller username and password or API key are required")
	}
	jar, err := cookiejar.New(nil)
	if err != nil {
		return WidgetData{}, errors.New("Could not create a UniFi Controller session")
	}
	client := newWidgetMiscClient(jar)
	request := func(method, path string, body []byte) (int, []byte, error) {
		endpoint, err := widgetMiscURL(root, path)
		if err != nil {
			return 0, nil, errors.New("UniFi Controller API endpoint is invalid")
		}
		headers := http.Header{"Content-Type": []string{"application/json"}}
		if apiKey != "" {
			headers.Set("X-API-KEY", apiKey)
			headers.Set("Accept", "application/json")
		}
		return widgetMiscDo(ctx, client, widget, method, endpoint, body, headers)
	}
	prefix := "/api"
	if apiKey != "" {
		prefix = "/proxy/network/api"
	} else {
		loginBody, err := json.Marshal(map[string]string{"username": username, "password": password})
		if err != nil {
			return WidgetData{}, errors.New("Could not create a UniFi Controller login request")
		}
		status, response, err := request(http.MethodPost, "/api/auth/login", loginBody)
		if err != nil {
			return WidgetData{}, err
		}
		if status == http.StatusNotFound {
			status, response, err = request(http.MethodPost, "/api/login", loginBody)
		}
		if status == http.StatusNotFound {
			status, response, err = request(http.MethodPost, "/proxy/network/api/auth/login", loginBody)
			if status == http.StatusNotFound {
				status, response, err = request(http.MethodPost, "/proxy/network/api/login", loginBody)
			}
		}
		if err != nil {
			return WidgetData{}, err
		}
		if status < 200 || status >= 300 {
			return WidgetData{}, errors.New("UniFi Controller login failed")
		}
		var login map[string]any
		if err := decodeWidgetAdapterJSON(response, &login); err != nil {
			return WidgetData{}, errors.New("UniFi Controller login response is invalid")
		}
		if meta, ok := login["meta"].(map[string]any); ok {
			if result, _ := meta["rc"].(string); result != "" && result != "ok" {
				return WidgetData{}, errors.New("UniFi Controller login failed")
			}
		}
	}

	resolvedSite := site
	if site != "default" {
		for _, path := range []string{prefix + "/stat/sites", "/proxy/network/api/stat/sites"} {
			siteStatus, sitesBody, requestErr := request(http.MethodGet, path, nil)
			if requestErr != nil {
				return WidgetData{}, requestErr
			}
			if siteStatus < 200 || siteStatus >= 300 {
				continue
			}
			var sites struct {
				Data []struct {
					Name string `json:"name"`
					Desc string `json:"desc"`
				} `json:"data"`
			}
			if err := decodeWidgetAdapterJSON(sitesBody, &sites); err != nil || sites.Data == nil {
				return WidgetData{}, errors.New("UniFi Controller site response is invalid")
			}
			resolvedSite = ""
			for _, candidate := range sites.Data {
				if candidate.Desc == site || candidate.Name == site {
					resolvedSite = candidate.Name
					break
				}
			}
			if resolvedSite == "" {
				return WidgetData{}, errors.New("UniFi Controller site was not found")
			}
			break
		}
	}

	sitePath := prefix + "/s/" + url.PathEscape(resolvedSite)
	clientStatus, clientsBody, err := request(http.MethodGet, sitePath+"/stat/sta", nil)
	if err != nil {
		return WidgetData{}, err
	}
	deviceStatus, devicesBody, err := request(http.MethodGet, sitePath+"/stat/device", nil)
	if err != nil {
		return WidgetData{}, err
	}
	if clientStatus == http.StatusNotFound || deviceStatus == http.StatusNotFound {
		if prefix == "/proxy/network/api" {
			sitePath = "/api/s/" + url.PathEscape(resolvedSite)
		} else {
			sitePath = "/proxy/network/api/s/" + url.PathEscape(resolvedSite)
		}
		clientStatus, clientsBody, err = request(http.MethodGet, sitePath+"/stat/sta", nil)
		if err != nil {
			return WidgetData{}, err
		}
		deviceStatus, devicesBody, err = request(http.MethodGet, sitePath+"/stat/device", nil)
		if err != nil {
			return WidgetData{}, err
		}
	}
	if clientStatus < 200 || clientStatus >= 300 || deviceStatus < 200 || deviceStatus >= 300 {
		return WidgetData{}, errors.New("UniFi Controller site data request failed")
	}
	var clients struct {
		Data []json.RawMessage `json:"data"`
	}
	if err := decodeWidgetAdapterJSON(clientsBody, &clients); err != nil || clients.Data == nil {
		return WidgetData{}, errors.New("UniFi Controller client response is invalid")
	}
	var devices struct {
		Data []struct {
			Type string `json:"type"`
		} `json:"data"`
	}
	if err := decodeWidgetAdapterJSON(devicesBody, &devices); err != nil || devices.Data == nil {
		return WidgetData{}, errors.New("UniFi Controller device response is invalid")
	}
	accessPoints := 0
	for _, device := range devices.Data {
		if device.Type == "uap" {
			accessPoints++
		}
	}
	values := map[string]any{"clients": len(clients.Data), "accessPoints": accessPoints}
	sitePaths := []string{prefix + "/stat/sites", "/proxy/network/api/stat/sites", "/api/stat/sites"}
	for _, path := range sitePaths {
		siteStatus, sitesBody, requestErr := request(http.MethodGet, path, nil)
		if requestErr != nil {
			return WidgetData{}, requestErr
		}
		if siteStatus < 200 || siteStatus >= 300 {
			continue
		}
		var sites struct {
			Data []struct {
				Name   string `json:"name"`
				Desc   string `json:"desc"`
				Health []struct {
					Subsystem string `json:"subsystem"`
					Status    string `json:"status"`
					Users     int    `json:"num_user"`
					Devices   int    `json:"num_adopted"`
					Gateway   struct {
						Uptime json.Number `json:"uptime"`
					} `json:"gw_system-stats"`
				} `json:"health"`
			} `json:"data"`
		}
		if err := decodeWidgetAdapterJSON(sitesBody, &sites); err != nil || sites.Data == nil {
			return WidgetData{}, errors.New("UniFi Controller site response is invalid")
		}
		var selected *struct {
			Name   string `json:"name"`
			Desc   string `json:"desc"`
			Health []struct {
				Subsystem string `json:"subsystem"`
				Status    string `json:"status"`
				Users     int    `json:"num_user"`
				Devices   int    `json:"num_adopted"`
				Gateway   struct {
					Uptime json.Number `json:"uptime"`
				} `json:"gw_system-stats"`
			} `json:"health"`
		}
		for i := range sites.Data {
			if sites.Data[i].Name == resolvedSite {
				selected = &sites.Data[i]
				break
			}
		}
		if selected == nil {
			continue
		}
		for _, health := range selected.Health {
			switch health.Subsystem {
			case "wan":
				values["wan"] = unifiConnectionStatus(health.Status)
				if uptime, err := strconv.ParseFloat(health.Gateway.Uptime.String(), 64); err == nil && uptime > 0 {
					values["uptime"] = strconv.FormatFloat(uptime/86400, 'f', 1, 64) + " days"
				}
			case "lan":
				values["lan"] = unifiConnectionStatus(health.Status)
				values["lan_users"] = health.Users
				values["lan_devices"] = health.Devices
			case "wlan":
				values["wlan"] = unifiConnectionStatus(health.Status)
				values["wlan_users"] = health.Users
				values["wlan_devices"] = health.Devices
			}
		}
		break
	}
	return widgetDataFromRoot(values, widget.Fields, nil), nil
}

func unifiConnectionStatus(status string) string {
	if status == "ok" {
		return "up"
	}
	return "down"
}

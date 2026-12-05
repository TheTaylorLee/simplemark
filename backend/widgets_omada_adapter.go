package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strconv"
	"strings"
)

func init() {
	registerWidgetAdapter(WidgetDefinition{
		Type:     "omada",
		Name:     "Omada",
		Category: "Network",
		Options: []WidgetOption{
			{Name: "endpoint", Label: "Omada Controller URL", Type: "url", Required: true},
			{Name: "username", Label: "Username", Type: "text", Required: true},
			{Name: "password", Label: "Password", Type: "password", Required: true, Secret: true},
			{Name: "site", Label: "Site name", Type: "text", Required: true},
		},
		DefaultFields: []WidgetField{
			{Label: "Connected access points", Path: "connectedAccessPoints"},
			{Label: "Clients", Path: "clients"},
		},
		FieldHelp: "Shows connected access point and client counts for the selected site. Alerts and performance metrics are omitted. Supports Omada Controller versions 3 through 6.",
	}, fetchOmadaWidgetData)
}

func fetchOmadaWidgetData(ctx context.Context, widget WidgetConfig) (WidgetData, error) {
	root, err := widgetAdapterRootURL(widget)
	if err != nil {
		return WidgetData{}, errors.New("Omada endpoint is invalid")
	}
	username := strings.TrimSpace(widget.Options["username"])
	password := widget.Options["password"]
	siteName := strings.TrimSpace(widget.Options["site"])
	if username == "" || password == "" || siteName == "" {
		return WidgetData{}, errors.New("Omada username, password, and site name are required")
	}
	jar, err := cookiejar.New(nil)
	if err != nil {
		return WidgetData{}, errors.New("Could not create an Omada session")
	}
	client := newWidgetMiscClient(jar)
	request := func(method, path string, body []byte, headers http.Header) ([]byte, error) {
		endpoint, err := widgetMiscURL(root, path)
		if err != nil {
			return nil, errors.New("Omada API endpoint is invalid")
		}
		return widgetMiscRequestWithClient(ctx, client, widget, method, endpoint, body, headers)
	}

	infoBody, err := request(http.MethodGet, "/api/info", nil, http.Header{"Content-Type": []string{"application/json"}})
	if err != nil {
		return WidgetData{}, err
	}
	var info struct {
		ErrorCode int `json:"errorCode"`
		Result    struct {
			ControllerID      string `json:"omadacId"`
			ControllerVersion string `json:"controllerVer"`
		} `json:"result"`
	}
	if err := decodeWidgetAdapterJSON(infoBody, &info); err != nil || info.ErrorCode != 0 {
		return WidgetData{}, errors.New("Omada controller information response is invalid")
	}
	versionParts := strings.Split(info.Result.ControllerVersion, ".")
	if len(versionParts) == 0 {
		return WidgetData{}, errors.New("Omada controller version is missing")
	}
	major, err := strconv.Atoi(versionParts[0])
	if err != nil || major < 3 || major > 6 {
		return WidgetData{}, fmt.Errorf("Omada Controller version %q is unsupported", info.Result.ControllerVersion)
	}
	if major >= 5 && info.Result.ControllerID == "" {
		return WidgetData{}, errors.New("Omada controller information did not contain a controller ID")
	}

	loginPath := "/api/v2/login"
	loginRequest := map[string]any{"username": username, "password": password}
	if major == 3 {
		loginPath = "/api/user/login?ajax"
		loginRequest = map[string]any{
			"method": "login",
			"params": map[string]string{"name": username, "password": password},
		}
	} else if major >= 5 {
		loginPath = "/" + url.PathEscape(info.Result.ControllerID) + loginPath
	}
	loginBody, err := json.Marshal(loginRequest)
	if err != nil {
		return WidgetData{}, errors.New("Could not create an Omada login request")
	}
	loginResponse, err := request(http.MethodPost, loginPath, loginBody,
		http.Header{"Content-Type": []string{"application/json"}})
	if err != nil {
		return WidgetData{}, err
	}
	var login struct {
		ErrorCode int `json:"errorCode"`
		Result    struct {
			Token string `json:"token"`
		} `json:"result"`
	}
	if err := decodeWidgetAdapterJSON(loginResponse, &login); err != nil || login.ErrorCode != 0 || login.Result.Token == "" {
		return WidgetData{}, errors.New("Omada login failed")
	}
	token := login.Result.Token
	headers := http.Header{
		"Csrf-Token":   []string{token},
		"Content-Type": []string{"application/json"},
	}

	sitesPath := "/api/v2/sites?token=" + url.QueryEscape(token) + "&currentPage=1&currentPageSize=1000"
	sitesMethod := http.MethodGet
	var sitesRequest []byte
	if major == 3 {
		sitesPath = "/web/v1/controller?ajax=&token=" + url.QueryEscape(token)
		sitesMethod = http.MethodPost
		sitesRequest, err = json.Marshal(map[string]any{
			"method": "getUserSites", "params": map[string]string{"userName": username},
		})
		headers = http.Header{"Content-Type": []string{"application/json"}}
	} else if major >= 5 {
		sitesPath = "/" + url.PathEscape(info.Result.ControllerID) + sitesPath
	}
	if err != nil {
		return WidgetData{}, errors.New("Could not create an Omada site request")
	}
	sitesBody, err := request(sitesMethod, sitesPath, sitesRequest, headers)
	if err != nil {
		return WidgetData{}, err
	}
	var sites struct {
		ErrorCode int `json:"errorCode"`
		Result    struct {
			Data []struct {
				ID   string `json:"id"`
				Key  string `json:"key"`
				Name string `json:"name"`
			} `json:"data"`
			SiteList []struct {
				Name     string `json:"name"`
				SiteName string `json:"siteName"`
			} `json:"siteList"`
		} `json:"result"`
	}
	if err := decodeWidgetAdapterJSON(sitesBody, &sites); err != nil || sites.ErrorCode != 0 {
		return WidgetData{}, errors.New("Omada site list response is invalid")
	}
	var siteID string
	if major == 3 {
		for _, site := range sites.Result.SiteList {
			if site.Name == siteName {
				siteID = site.SiteName
				break
			}
		}
	} else {
		for _, site := range sites.Result.Data {
			if site.Name == siteName {
				siteID = site.Key
				if major >= 5 {
					siteID = site.ID
				}
				break
			}
		}
	}
	if siteID == "" {
		return WidgetData{}, fmt.Errorf("Omada site %q was not found", siteName)
	}

	if major == 3 {
		switchRequest, err := json.Marshal(map[string]any{
			"method": "switchSite",
			"params": map[string]string{"siteName": siteID, "userName": username},
		})
		if err != nil {
			return WidgetData{}, errors.New("Could not create an Omada site selection request")
		}
		switchBody, err := request(http.MethodPost, "/web/v1/controller?ajax=&token="+url.QueryEscape(token),
			switchRequest, headers)
		if err != nil {
			return WidgetData{}, err
		}
		var switchResponse struct {
			ErrorCode int `json:"errorCode"`
		}
		if err := decodeWidgetAdapterJSON(switchBody, &switchResponse); err != nil || switchResponse.ErrorCode != 0 {
			return WidgetData{}, errors.New("Omada site selection failed")
		}
	}

	statsPath := "/api/v2/sites/" + url.PathEscape(siteID) + "/dashboard/overviewDiagram?token=" + url.QueryEscape(token) + "&currentPage=1&currentPageSize=1000"
	statsMethod := http.MethodGet
	var statsRequest []byte
	if major == 3 {
		statsPath = "/web/v1/controller?getGlobalStat=&token=" + url.QueryEscape(token)
		statsMethod = http.MethodPost
		statsRequest, err = json.Marshal(map[string]string{"method": "getGlobalStat"})
		headers = http.Header{"Content-Type": []string{"application/json"}}
	} else if major >= 5 {
		statsPath = "/" + url.PathEscape(info.Result.ControllerID) + statsPath
	}
	if err != nil {
		return WidgetData{}, errors.New("Could not create Omada statistics request")
	}
	statsBody, err := request(statsMethod, statsPath, statsRequest, headers)
	if err != nil {
		return WidgetData{}, err
	}
	var stats struct {
		ErrorCode int `json:"errorCode"`
		Result    struct {
			ClientCount           json.Number `json:"totalClientNum"`
			ConnectedAccessPoints json.Number `json:"connectedApNum"`
			ActiveUsers           json.Number `json:"activeUser"`
			ConnectedAP           json.Number `json:"connectedAp"`
		} `json:"result"`
	}
	if err := decodeWidgetAdapterJSON(statsBody, &stats); err != nil || stats.ErrorCode != 0 {
		return WidgetData{}, errors.New("Omada site statistics response is invalid")
	}
	clientValue, accessPointValue := stats.Result.ClientCount, stats.Result.ConnectedAccessPoints
	if major == 3 {
		clientValue, accessPointValue = stats.Result.ActiveUsers, stats.Result.ConnectedAP
	}
	clientCount, err := numericFloat(clientValue)
	if err != nil || clientCount < 0 {
		return WidgetData{}, errors.New("Omada client count is invalid")
	}
	accessPointCount, err := numericFloat(accessPointValue)
	if err != nil || accessPointCount < 0 {
		return WidgetData{}, errors.New("Omada access point count is invalid")
	}
	values := map[string]any{
		"clients":               clientCount,
		"connectedAccessPoints": accessPointCount,
	}
	return widgetDataFromRoot(values, widget.Fields, nil), nil
}

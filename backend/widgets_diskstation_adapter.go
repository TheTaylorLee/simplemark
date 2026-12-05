package main

import (
	"context"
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
		Type:     "diskstation",
		Name:     "DiskStation",
		Category: "Storage",
		Options: []WidgetOption{
			{Name: "endpoint", Label: "Synology DSM URL", Type: "url", Required: true},
			{Name: "username", Label: "DSM username", Type: "text", Required: true},
			{Name: "password", Label: "DSM password", Type: "password", Required: true, Secret: true},
			{Name: "volume", Label: "Volume (optional, e.g. volume_1)", Type: "text"},
		},
		DefaultFields: []WidgetField{
			{Label: "Volume available", Path: "volumeAvailable"},
		},
		FieldHelp: "Shows free space for the selected volume (or the first volume). Device health, uptime, CPU, and memory monitoring are omitted.",
	}, fetchDiskStationWidgetData)
}

func fetchDiskStationWidgetData(ctx context.Context, widget WidgetConfig) (WidgetData, error) {
	root, err := widgetAdapterRootURL(widget)
	if err != nil {
		return WidgetData{}, errors.New("DiskStation API endpoint is invalid")
	}
	jar, err := cookiejar.New(nil)
	if err != nil {
		return WidgetData{}, errors.New("Could not create DiskStation session")
	}
	client := newWidgetMiscClient(jar)
	infoURL, err := widgetMiscURL(root, "/webapi/query.cgi?api=SYNO.API.Info&version=1&method=query&query=SYNO.API.Auth,SYNO.Core.System")
	if err != nil {
		return WidgetData{}, errors.New("DiskStation API endpoint is invalid")
	}
	infoBody, err := widgetMiscRequestWithClient(ctx, client, widget, http.MethodGet, infoURL, nil, nil)
	if err != nil {
		return WidgetData{}, err
	}
	var apiInfo struct {
		Success bool `json:"success"`
		Data    map[string]struct {
			Path       string `json:"path"`
			MaxVersion int    `json:"maxVersion"`
		} `json:"data"`
	}
	if err := decodeWidgetAdapterJSON(infoBody, &apiInfo); err != nil || !apiInfo.Success {
		return WidgetData{}, errors.New("DiskStation API discovery response is invalid")
	}
	authAPI, authOK := apiInfo.Data["SYNO.API.Auth"]
	systemAPI, systemOK := apiInfo.Data["SYNO.Core.System"]
	if !authOK || !systemOK || authAPI.Path == "" || systemAPI.Path == "" || authAPI.MaxVersion < 1 || systemAPI.MaxVersion < 1 {
		return WidgetData{}, errors.New("DiskStation does not provide the required APIs")
	}
	authURL, err := widgetMiscURL(root, "/webapi/"+strings.TrimLeft(authAPI.Path, "/"))
	if err != nil {
		return WidgetData{}, errors.New("DiskStation authentication endpoint is invalid")
	}
	authParsed, err := url.Parse(authURL)
	if err != nil {
		return WidgetData{}, errors.New("DiskStation authentication endpoint is invalid")
	}
	authQuery := authParsed.Query()
	authQuery.Set("api", "SYNO.API.Auth")
	authQuery.Set("version", strconv.Itoa(authAPI.MaxVersion))
	authQuery.Set("method", "login")
	authQuery.Set("account", widget.Options["username"])
	authQuery.Set("passwd", widget.Options["password"])
	authQuery.Set("session", "Simplemark")
	authQuery.Set("format", "cookie")
	authParsed.RawQuery = authQuery.Encode()
	authBody, err := widgetMiscRequestWithClient(ctx, client, widget, http.MethodGet, authParsed.String(), nil, nil)
	if err != nil {
		return WidgetData{}, err
	}
	var auth struct {
		Success bool `json:"success"`
	}
	if err := decodeWidgetAdapterJSON(authBody, &auth); err != nil || !auth.Success {
		return WidgetData{}, errors.New("DiskStation authentication failed")
	}
	requestSystemInfo := func(systemType string) (map[string]any, error) {
		endpoint, err := widgetMiscURL(root, "/webapi/"+strings.TrimLeft(systemAPI.Path, "/"))
		if err != nil {
			return nil, errors.New("DiskStation system API endpoint is invalid")
		}
		parsed, err := url.Parse(endpoint)
		if err != nil {
			return nil, errors.New("DiskStation system API endpoint is invalid")
		}
		query := parsed.Query()
		query.Set("api", "SYNO.Core.System")
		query.Set("version", strconv.Itoa(systemAPI.MaxVersion))
		query.Set("method", "info")
		if systemType != "" {
			query.Set("type", systemType)
		}
		parsed.RawQuery = query.Encode()
		body, err := widgetMiscRequestWithClient(ctx, client, widget, http.MethodGet, parsed.String(), nil, nil)
		if err != nil {
			return nil, err
		}
		var response struct {
			Success bool           `json:"success"`
			Data    map[string]any `json:"data"`
		}
		if err := decodeWidgetAdapterJSON(body, &response); err != nil || !response.Success {
			return nil, errors.New("DiskStation system information response is invalid")
		}
		return response.Data, nil
	}
	storageInfo, err := requestSystemInfo("storage")
	if err != nil {
		return WidgetData{}, err
	}
	volumeList, ok := storageInfo["vol_info"].([]any)
	if !ok || len(volumeList) == 0 {
		return WidgetData{}, errors.New("DiskStation has no volume information")
	}
	selectedVolume := strings.TrimSpace(widget.Options["volume"])
	var volume map[string]any
	for _, entry := range volumeList {
		candidate, ok := entry.(map[string]any)
		if !ok {
			continue
		}
		if selectedVolume == "" && volume == nil {
			volume = candidate
		}
		if selectedVolume != "" && candidate["name"] == selectedVolume {
			volume = candidate
			break
		}
	}
	if volume == nil {
		return WidgetData{}, fmt.Errorf("DiskStation volume %q was not found", selectedVolume)
	}
	total, err := numericFloat(volume["total_size"])
	if err != nil {
		return WidgetData{}, errors.New("DiskStation volume size is invalid")
	}
	used, err := numericFloat(volume["used_size"])
	if err != nil || total < used {
		return WidgetData{}, errors.New("DiskStation volume usage is invalid")
	}
	values := map[string]any{
		"volumeAvailable": formatDownloadAdapterSize(total - used),
	}
	return widgetDataFromRoot(values, widget.Fields, nil), nil
}

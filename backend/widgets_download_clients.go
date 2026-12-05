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
		Type:     "deluge",
		Name:     "Deluge",
		Category: "Downloads",
		Options: []WidgetOption{
			{Name: "endpoint", Label: "Deluge URL", Type: "url", Required: true},
			{Name: "password", Label: "Web UI password", Type: "password", Secret: true},
			{Name: "enable_leech_progress", Label: "Show leech progress", Type: "checkbox", Default: "false"},
		},
		DefaultFields: []WidgetField{
			{Label: "Leeching", Path: "leech"},
			{Label: "Download rate", Path: "download"},
			{Label: "Seeding", Path: "seed"},
			{Label: "Upload rate", Path: "upload"},
		},
	}, fetchDelugeWidgetData)

	registerWidgetAdapter(WidgetDefinition{
		Type:     "downloadstation",
		Name:     "DownloadStation",
		Category: "Downloads",
		Options: []WidgetOption{
			{Name: "endpoint", Label: "Synology DSM URL", Type: "url", Required: true},
			{Name: "username", Label: "Username", Type: "text", Required: true},
			{Name: "password", Label: "Password", Type: "password", Required: true, Secret: true},
		},
		DefaultFields: []WidgetField{
			{Label: "Leeching", Path: "leech"},
			{Label: "Download rate", Path: "download"},
			{Label: "Seeding", Path: "seed"},
			{Label: "Upload rate", Path: "upload"},
		},
		FieldHelp: "The Download Station API does not support accounts protected by two-factor authentication.",
	}, fetchDownloadStationWidgetData)

	registerWidgetAdapter(WidgetDefinition{
		Type:     "flood",
		Name:     "Flood",
		Category: "Downloads",
		Options: []WidgetOption{
			{Name: "endpoint", Label: "Flood URL", Type: "url", Required: true},
			{Name: "username", Label: "Username", Type: "text"},
			{Name: "password", Label: "Password", Type: "password", Secret: true},
		},
		DefaultFields: []WidgetField{
			{Label: "Leeching", Path: "leech"},
			{Label: "Download rate", Path: "download"},
			{Label: "Seeding", Path: "seed"},
			{Label: "Upload rate", Path: "upload"},
		},
	}, fetchFloodWidgetData)

	registerWidgetAdapter(WidgetDefinition{
		Type:     "pyload",
		Name:     "PyLoad",
		Category: "Downloads",
		Options: []WidgetOption{
			{Name: "endpoint", Label: "PyLoad URL", Type: "url", Required: true},
			{Name: "username", Label: "Username", Type: "text"},
			{Name: "password", Label: "Password", Type: "password", Secret: true},
			{Name: "key", Label: "API key (overrides username/password)", Type: "password", Secret: true},
		},
		DefaultFields: []WidgetField{
			{Label: "Speed", Path: "speed"},
			{Label: "Active", Path: "active"},
			{Label: "Queue", Path: "queue"},
			{Label: "Total", Path: "total"},
		},
	}, fetchPyLoadWidgetData)

	registerWidgetAdapter(WidgetDefinition{
		Type:     "rutorrent",
		Name:     "ruTorrent",
		Category: "Downloads",
		Options: []WidgetOption{
			{Name: "endpoint", Label: "ruTorrent URL", Type: "url", Required: true},
			{Name: "username", Label: "Username (optional)", Type: "text"},
			{Name: "password", Label: "Password (optional)", Type: "password", Secret: true},
		},
		DefaultFields: []WidgetField{
			{Label: "Active", Path: "active"},
			{Label: "Upload rate", Path: "upload"},
			{Label: "Download rate", Path: "download"},
		},
		FieldHelp: "Requires ruTorrent's httprpc plugin to be enabled.",
	}, fetchRuTorrentWidgetData)
}

func fetchDelugeWidgetData(ctx context.Context, widget WidgetConfig) (WidgetData, error) {
	root, err := widgetAdapterRootURL(widget)
	if err != nil {
		return WidgetData{}, errors.New("Deluge API endpoint is invalid")
	}
	endpoint, err := widgetMiscURL(root, "/json")
	if err != nil {
		return WidgetData{}, errors.New("Deluge API endpoint is invalid")
	}
	jar, err := cookiejar.New(nil)
	if err != nil {
		return WidgetData{}, errors.New("Could not create Deluge API session")
	}
	client := newWidgetMiscClient(jar)
	request := func(method string, id int, params []any) ([]byte, int, error) {
		body, err := json.Marshal(map[string]any{"method": method, "params": params, "id": id})
		if err != nil {
			return nil, 0, errors.New("Could not create Deluge API request")
		}
		status, responseBody, err := widgetMiscDo(ctx, client, widget, http.MethodPost, endpoint, body,
			http.Header{"Content-Type": []string{"application/json"}})
		return responseBody, status, err
	}
	fields := []string{"queue", "name", "total_remaining", "state", "progress", "download_payload_rate", "upload_payload_rate"}
	body, status, err := request("web.update_ui", 1, []any{fields, map[string]any{}})
	if err != nil {
		return WidgetData{}, err
	}
	var response struct {
		Result map[string]any `json:"result"`
		Error  *struct {
			Code int `json:"code"`
		} `json:"error"`
	}
	if status < 200 || status >= 300 {
		return WidgetData{}, fmt.Errorf("Deluge returned HTTP %d", status)
	}
	if err := decodeWidgetAdapterJSON(body, &response); err != nil {
		return WidgetData{}, errors.New("Deluge API response must be valid JSON")
	}
	if response.Error != nil && response.Error.Code == 1 {
		loginBody, loginStatus, err := request("auth.login", 2, []any{widget.Options["password"]})
		if err != nil {
			return WidgetData{}, err
		}
		var login struct {
			Result bool `json:"result"`
			Error  any  `json:"error"`
		}
		if loginStatus < 200 || loginStatus >= 300 || decodeWidgetAdapterJSON(loginBody, &login) != nil || !login.Result || login.Error != nil {
			return WidgetData{}, errors.New("Deluge authentication failed")
		}
		body, status, err = request("web.update_ui", 3, []any{fields, map[string]any{}})
		if err != nil {
			return WidgetData{}, err
		}
		if status < 200 || status >= 300 {
			return WidgetData{}, fmt.Errorf("Deluge returned HTTP %d", status)
		}
		response = struct {
			Result map[string]any `json:"result"`
			Error  *struct {
				Code int `json:"code"`
			} `json:"error"`
		}{}
		if err := decodeWidgetAdapterJSON(body, &response); err != nil {
			return WidgetData{}, errors.New("Deluge API response must be valid JSON")
		}
	}
	if response.Error != nil {
		return WidgetData{}, errors.New("Deluge API request failed")
	}
	torrents, ok := response.Result["torrents"].(map[string]any)
	if !ok {
		return WidgetData{}, errors.New("Deluge response did not contain torrent data")
	}
	var leech, seed, downloadRate, uploadRate float64
	items := make([]WidgetValue, 0)
	for _, value := range torrents {
		torrent, ok := value.(map[string]any)
		if !ok {
			return WidgetData{}, errors.New("Deluge returned an invalid torrent")
		}
		remaining, err := numericFloat(torrent["total_remaining"])
		if err != nil {
			return WidgetData{}, errors.New("Deluge returned an invalid remaining size")
		}
		download, err := numericFloat(torrent["download_payload_rate"])
		if err != nil {
			return WidgetData{}, errors.New("Deluge returned an invalid download rate")
		}
		upload, err := numericFloat(torrent["upload_payload_rate"])
		if err != nil {
			return WidgetData{}, errors.New("Deluge returned an invalid upload rate")
		}
		if remaining == 0 {
			seed++
		} else {
			leech++
		}
		if optionBool(widget, "enable_leech_progress", false) && torrent["state"] == "Downloading" {
			progress, err := numericFloat(torrent["progress"])
			if err != nil {
				return WidgetData{}, errors.New("Deluge returned an invalid torrent progress")
			}
			name, _ := torrent["name"].(string)
			items = append(items, WidgetValue{
				Label: name, Value: fmt.Sprintf("%.1f%%", progress), Progress: progress,
			})
		}
		downloadRate += download
		uploadRate += upload
	}
	rootData := map[string]any{
		"leech": leech, "download": formatDownloadAdapterRate(downloadRate),
		"seed": seed, "upload": formatDownloadAdapterRate(uploadRate),
	}
	data := widgetDataFromRoot(rootData, widget.Fields, items)
	if len(items) > 0 {
		data.Layout = "leech-progress"
	}
	return data, nil
}

func fetchDownloadStationWidgetData(ctx context.Context, widget WidgetConfig) (WidgetData, error) {
	root, err := widgetAdapterRootURL(widget)
	if err != nil {
		return WidgetData{}, errors.New("Download Station API endpoint is invalid")
	}
	infoURL, err := widgetMiscURL(root, "/webapi/query.cgi?api=SYNO.API.Info&version=1&method=query&query=SYNO.DownloadStation.Task,SYNO.API.Auth")
	if err != nil {
		return WidgetData{}, errors.New("Download Station API endpoint is invalid")
	}
	infoBody, err := widgetMiscRequest(ctx, widget, http.MethodGet, infoURL, nil, nil)
	if err != nil {
		return WidgetData{}, err
	}
	var info struct {
		Success bool `json:"success"`
		Data    map[string]struct {
			Path       string `json:"path"`
			MaxVersion int    `json:"maxVersion"`
		} `json:"data"`
	}
	if err := decodeWidgetAdapterJSON(infoBody, &info); err != nil || !info.Success {
		return WidgetData{}, errors.New("Download Station API information response is invalid")
	}
	taskAPI, taskOK := info.Data["SYNO.DownloadStation.Task"]
	authAPI, authOK := info.Data["SYNO.API.Auth"]
	if !taskOK || !authOK || taskAPI.Path == "" || authAPI.Path == "" || taskAPI.MaxVersion < 1 || authAPI.MaxVersion < 1 {
		return WidgetData{}, errors.New("Download Station does not provide the required APIs")
	}
	authPath := "/webapi/" + strings.TrimLeft(authAPI.Path, "/")
	authURL, err := widgetMiscURL(root, authPath)
	if err != nil {
		return WidgetData{}, errors.New("Download Station authentication endpoint is invalid")
	}
	authQuery, _ := url.Parse(authURL)
	authParams := authQuery.Query()
	authParams.Set("api", "SYNO.API.Auth")
	authParams.Set("version", strconv.Itoa(authAPI.MaxVersion))
	authParams.Set("method", "login")
	authParams.Set("account", widget.Options["username"])
	authParams.Set("passwd", widget.Options["password"])
	authParams.Set("session", "DownloadStation")
	authParams.Set("format", "sid")
	authQuery.RawQuery = authParams.Encode()
	authBody, err := widgetMiscRequest(ctx, widget, http.MethodGet, authQuery.String(), nil, nil)
	if err != nil {
		return WidgetData{}, err
	}
	var auth struct {
		Success bool `json:"success"`
		Data    struct {
			SID string `json:"sid"`
		} `json:"data"`
	}
	if err := decodeWidgetAdapterJSON(authBody, &auth); err != nil || !auth.Success || auth.Data.SID == "" {
		return WidgetData{}, errors.New("Download Station authentication failed")
	}
	taskPath := "/webapi/" + strings.TrimLeft(taskAPI.Path, "/")
	taskURL, err := widgetMiscURL(root, taskPath)
	if err != nil {
		return WidgetData{}, errors.New("Download Station task endpoint is invalid")
	}
	taskQuery, _ := url.Parse(taskURL)
	taskParams := taskQuery.Query()
	taskParams.Set("api", "SYNO.DownloadStation.Task")
	taskParams.Set("version", strconv.Itoa(taskAPI.MaxVersion))
	taskParams.Set("method", "list")
	taskParams.Set("additional", "transfer")
	taskParams.Set("_sid", auth.Data.SID)
	taskQuery.RawQuery = taskParams.Encode()
	taskBody, err := widgetMiscRequest(ctx, widget, http.MethodGet, taskQuery.String(), nil, nil)
	if err != nil {
		return WidgetData{}, err
	}
	var tasksResponse struct {
		Success bool `json:"success"`
		Data    struct {
			Tasks []struct {
				Size       json.Number `json:"size"`
				Additional struct {
					Transfer struct {
						Downloaded   json.Number `json:"size_downloaded"`
						DownloadRate json.Number `json:"speed_download"`
						UploadRate   json.Number `json:"speed_upload"`
					} `json:"transfer"`
				} `json:"additional"`
			} `json:"tasks"`
		} `json:"data"`
	}
	if err := decodeWidgetAdapterJSON(taskBody, &tasksResponse); err != nil || !tasksResponse.Success {
		return WidgetData{}, errors.New("Download Station task response is invalid")
	}
	var leech, seed, downloadRate, uploadRate float64
	for _, task := range tasksResponse.Data.Tasks {
		size, err := numericFloat(task.Size)
		if err != nil {
			return WidgetData{}, errors.New("Download Station returned an invalid task size")
		}
		downloaded, err := numericFloat(task.Additional.Transfer.Downloaded)
		if err != nil {
			return WidgetData{}, errors.New("Download Station returned an invalid downloaded size")
		}
		rateDown, err := numericFloat(task.Additional.Transfer.DownloadRate)
		if err != nil {
			return WidgetData{}, errors.New("Download Station returned an invalid download rate")
		}
		rateUp, err := numericFloat(task.Additional.Transfer.UploadRate)
		if err != nil {
			return WidgetData{}, errors.New("Download Station returned an invalid upload rate")
		}
		if downloaded == size {
			seed++
		} else {
			leech++
		}
		downloadRate += rateDown
		uploadRate += rateUp
	}
	rootData := map[string]any{
		"leech": leech, "download": formatDownloadAdapterRate(downloadRate),
		"seed": seed, "upload": formatDownloadAdapterRate(uploadRate),
	}
	return widgetDataFromRoot(rootData, widget.Fields, nil), nil
}

func fetchFloodWidgetData(ctx context.Context, widget WidgetConfig) (WidgetData, error) {
	root, err := widgetAdapterRootURL(widget)
	if err != nil {
		return WidgetData{}, errors.New("Flood API endpoint is invalid")
	}
	jar, err := cookiejar.New(nil)
	if err != nil {
		return WidgetData{}, errors.New("Could not create Flood API session")
	}
	client := newWidgetMiscClient(jar)
	torrentsURL, err := widgetMiscURL(root, "/api/torrents")
	if err != nil {
		return WidgetData{}, errors.New("Flood API endpoint is invalid")
	}
	status, body, err := widgetMiscDo(ctx, client, widget, http.MethodGet, torrentsURL, nil, nil)
	if err != nil {
		return WidgetData{}, err
	}
	if status == http.StatusUnauthorized {
		loginURL, err := widgetMiscURL(root, "/api/auth/authenticate")
		if err != nil {
			return WidgetData{}, errors.New("Flood authentication endpoint is invalid")
		}
		loginBody, err := json.Marshal(map[string]string{
			"username": widget.Options["username"],
			"password": widget.Options["password"],
		})
		if err != nil {
			return WidgetData{}, errors.New("Could not create Flood login request")
		}
		loginStatus, _, err := widgetMiscDo(ctx, client, widget, http.MethodPost, loginURL, loginBody,
			http.Header{"Content-Type": []string{"application/json"}})
		if err != nil {
			return WidgetData{}, err
		}
		if loginStatus != http.StatusOK {
			return WidgetData{}, fmt.Errorf("Flood authentication returned HTTP %d", loginStatus)
		}
		status, body, err = widgetMiscDo(ctx, client, widget, http.MethodGet, torrentsURL, nil, nil)
		if err != nil {
			return WidgetData{}, err
		}
	}
	if status < 200 || status >= 300 {
		return WidgetData{}, fmt.Errorf("Flood returned HTTP %d", status)
	}
	var response struct {
		Torrents map[string]struct {
			DownRate float64 `json:"downRate"`
			UpRate   float64 `json:"upRate"`
			Status   string  `json:"status"`
		} `json:"torrents"`
	}
	if err := decodeWidgetAdapterJSON(body, &response); err != nil {
		return WidgetData{}, errors.New("Flood torrent response must be valid JSON")
	}
	var leech, seed, downloadRate, uploadRate float64
	for _, torrent := range response.Torrents {
		downloadRate += torrent.DownRate
		uploadRate += torrent.UpRate
		if strings.Contains(torrent.Status, "complete") {
			seed++
		}
		if strings.Contains(torrent.Status, "downloading") {
			leech++
		}
	}
	rootData := map[string]any{
		"leech": leech, "download": formatDownloadAdapterRate(downloadRate),
		"seed": seed, "upload": formatDownloadAdapterRate(uploadRate),
	}
	return widgetDataFromRoot(rootData, widget.Fields, nil), nil
}

func fetchPyLoadWidgetData(ctx context.Context, widget WidgetConfig) (WidgetData, error) {
	root, err := widgetAdapterRootURL(widget)
	if err != nil {
		return WidgetData{}, errors.New("PyLoad API endpoint is invalid")
	}
	endpoint, err := widgetMiscURL(root, "/api/statusServer")
	if err != nil {
		return WidgetData{}, errors.New("PyLoad API endpoint is invalid")
	}
	headers := make(http.Header)
	if key := widget.Options["key"]; key != "" {
		headers.Set("X-API-Key", key)
	} else if username := widget.Options["username"]; username != "" {
		headers.Set("Authorization", basicWidgetAuthorization(username, widget.Options["password"]))
	}
	body, err := widgetMiscRequest(ctx, widget, http.MethodGet, endpoint, nil, headers)
	if err != nil {
		return WidgetData{}, err
	}
	var response struct {
		Speed  json.Number `json:"speed"`
		Active json.Number `json:"active"`
		Queue  json.Number `json:"queue"`
		Total  json.Number `json:"total"`
	}
	if err := decodeWidgetAdapterJSON(body, &response); err != nil {
		return WidgetData{}, errors.New("PyLoad status response must be valid JSON")
	}
	speed, err := numericFloat(response.Speed)
	if err != nil {
		return WidgetData{}, errors.New("PyLoad returned an invalid speed")
	}
	active, err := numericFloat(response.Active)
	if err != nil {
		return WidgetData{}, errors.New("PyLoad returned an invalid active count")
	}
	queue, err := numericFloat(response.Queue)
	if err != nil {
		return WidgetData{}, errors.New("PyLoad returned an invalid queue count")
	}
	total, err := numericFloat(response.Total)
	if err != nil {
		return WidgetData{}, errors.New("PyLoad returned an invalid total count")
	}
	rootData := map[string]any{
		"speed": formatDownloadAdapterRate(speed), "active": active, "queue": queue, "total": total,
	}
	return widgetDataFromRoot(rootData, widget.Fields, nil), nil
}

func fetchRuTorrentWidgetData(ctx context.Context, widget WidgetConfig) (WidgetData, error) {
	root, err := widgetAdapterRootURL(widget)
	if err != nil {
		return WidgetData{}, errors.New("ruTorrent API endpoint is invalid")
	}
	endpoint, err := widgetMiscURL(root, "/plugins/httprpc/action.php")
	if err != nil {
		return WidgetData{}, errors.New("ruTorrent API endpoint is invalid")
	}
	headers := http.Header{"Content-Type": []string{"application/x-www-form-urlencoded"}}
	if username := widget.Options["username"]; username != "" {
		headers.Set("Authorization", basicWidgetAuthorization(username, widget.Options["password"]))
	}
	body, err := widgetMiscRequest(ctx, widget, http.MethodPost, endpoint, []byte("mode=list"), headers)
	if err != nil {
		return WidgetData{}, err
	}
	var response struct {
		Torrents map[string][]json.RawMessage `json:"t"`
	}
	if err := decodeWidgetAdapterJSON(body, &response); err != nil {
		return WidgetData{}, errors.New("ruTorrent response must be valid JSON")
	}
	var active, uploadRate, downloadRate float64
	for _, torrent := range response.Torrents {
		if len(torrent) <= 12 {
			return WidgetData{}, errors.New("ruTorrent returned an incomplete torrent record")
		}
		state, err := downloadClientRawString(torrent[3])
		if err != nil {
			return WidgetData{}, errors.New("ruTorrent returned an invalid torrent state")
		}
		if state == "1" {
			active++
		}
		upload, err := downloadClientRawNumber(torrent[11])
		if err != nil {
			return WidgetData{}, errors.New("ruTorrent returned an invalid upload rate")
		}
		download, err := downloadClientRawNumber(torrent[12])
		if err != nil {
			return WidgetData{}, errors.New("ruTorrent returned an invalid download rate")
		}
		uploadRate += upload
		downloadRate += download
	}
	rootData := map[string]any{
		"active": active, "upload": formatDownloadAdapterRate(uploadRate),
		"download": formatDownloadAdapterRate(downloadRate),
	}
	return widgetDataFromRoot(rootData, widget.Fields, nil), nil
}

func downloadClientRawString(raw json.RawMessage) (string, error) {
	var value any
	if err := decodeWidgetAdapterJSON(raw, &value); err != nil {
		return "", err
	}
	return fmt.Sprint(value), nil
}

func downloadClientRawNumber(raw json.RawMessage) (float64, error) {
	var value any
	if err := decodeWidgetAdapterJSON(raw, &value); err != nil {
		return 0, err
	}
	if text, ok := value.(string); ok {
		return strconv.ParseFloat(text, 64)
	}
	return numericFloat(value)
}

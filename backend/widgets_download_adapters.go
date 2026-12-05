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
	"strings"
	"time"
)

const (
	transmissionWidgetType = "transmission"
	nzbgetWidgetType       = "nzbget"
)

func init() {
	registerWidgetAdapter(WidgetDefinition{
		Type:     transmissionWidgetType,
		Name:     "Transmission",
		Category: "Downloads",
		Options: []WidgetOption{
			{Name: "endpoint", Label: "Transmission URL", Type: "url", Required: true},
			{Name: "username", Label: "Username", Type: "text"},
			{Name: "password", Label: "Password", Type: "password", Secret: true},
			{Name: "rpc_path", Label: "RPC path", Type: "text"},
		},
		DefaultFields: []WidgetField{
			{Label: "Leeching", Path: "leech"},
			{Label: "Download rate", Path: "download"},
			{Label: "Seeding", Path: "seed"},
			{Label: "Upload rate", Path: "upload"},
		},
		FieldHelp: "Shows leeching and completed torrent counts plus download and upload rates. RPC path defaults to /transmission/ and can be changed to match Transmission's rpc-url setting.",
	}, fetchTransmissionWidgetData)

	registerWidgetAdapter(WidgetDefinition{
		Type:     nzbgetWidgetType,
		Name:     "NZBGet",
		Category: "Downloads",
		Options: []WidgetOption{
			{Name: "endpoint", Label: "NZBGet URL", Type: "url", Required: true},
			{Name: "username", Label: "Username", Type: "text"},
			{Name: "password", Label: "Password", Type: "password", Secret: true},
		},
		DefaultFields: []WidgetField{
			{Label: "Download rate", Path: "rate"},
			{Label: "Remaining", Path: "remaining"},
			{Label: "Downloaded", Path: "downloaded"},
		},
		FieldHelp: "Shows the current download rate, queued remaining size, and data downloaded since the server started.",
	}, fetchNZBGetWidgetData)
}

func fetchTransmissionWidgetData(ctx context.Context, widget WidgetConfig) (WidgetData, error) {
	endpoint, err := transmissionRPCURL(widget.Options["endpoint"], widget.Options["rpc_path"])
	if err != nil {
		return WidgetData{}, errors.New("Widget API endpoint is invalid")
	}

	requestBody, err := json.Marshal(map[string]any{
		"method": "torrent-get",
		"arguments": map[string]any{
			"fields": []string{"percentDone", "status", "rateDownload", "rateUpload"},
		},
	})
	if err != nil {
		return WidgetData{}, errors.New("Could not create Transmission API request")
	}

	body, status, headers, err := downloadAdapterPost(ctx, widget, endpoint, requestBody)
	if err != nil {
		return WidgetData{}, err
	}
	if status == http.StatusConflict {
		sessionID := headers.Get("X-Transmission-Session-Id")
		if sessionID == "" {
			return WidgetData{}, errors.New("Transmission did not provide an RPC session ID")
		}
		body, status, _, err = downloadAdapterPostWithHeader(ctx, widget, endpoint, requestBody, "X-Transmission-Session-Id", sessionID)
		if err != nil {
			return WidgetData{}, err
		}
	}
	if status < 200 || status >= 300 {
		return WidgetData{}, fmt.Errorf("Transmission returned HTTP %d", status)
	}

	var response struct {
		Result    string `json:"result"`
		Arguments struct {
			Torrents []map[string]any `json:"torrents"`
		} `json:"arguments"`
	}
	if err := decodeDownloadJSON(body, &response); err != nil {
		return WidgetData{}, errors.New("Transmission API must return valid JSON")
	}
	if response.Result != "success" {
		return WidgetData{}, errors.New("Transmission API request failed")
	}

	var leeching, seeding, downloadRate, uploadRate int64
	for _, torrent := range response.Arguments.Torrents {
		percentDone, err := numericFloat(torrent["percentDone"])
		if err != nil {
			return WidgetData{}, errors.New("Transmission returned an invalid torrent completion value")
		}
		torrentDownloadRate, err := numericFloat(torrent["rateDownload"])
		if err != nil {
			return WidgetData{}, errors.New("Transmission returned an invalid download rate")
		}
		torrentUploadRate, err := numericFloat(torrent["rateUpload"])
		if err != nil {
			return WidgetData{}, errors.New("Transmission returned an invalid upload rate")
		}
		if percentDone == 1 {
			seeding++
		} else {
			leeching++
		}
		downloadRate += int64(torrentDownloadRate)
		uploadRate += int64(torrentUploadRate)
	}

	root := map[string]any{
		"leech":    leeching,
		"download": formatDownloadAdapterRate(float64(downloadRate)),
		"seed":     seeding,
		"upload":   formatDownloadAdapterRate(float64(uploadRate)),
	}
	return widgetDataFromRoot(root, widget.Fields, nil), nil
}

func fetchNZBGetWidgetData(ctx context.Context, widget WidgetConfig) (WidgetData, error) {
	endpoint, err := downloadAdapterEndpoint(widget.Options["endpoint"], "/jsonrpc")
	if err != nil {
		return WidgetData{}, errors.New("Widget API endpoint is invalid")
	}

	requestBody, err := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"method":  "status",
		"params":  nil,
		"id":      1,
	})
	if err != nil {
		return WidgetData{}, errors.New("Could not create NZBGet API request")
	}
	body, status, _, err := downloadAdapterPost(ctx, widget, endpoint, requestBody)
	if err != nil {
		return WidgetData{}, err
	}
	if status < 200 || status >= 300 {
		return WidgetData{}, fmt.Errorf("NZBGet returned HTTP %d", status)
	}

	var response struct {
		Result map[string]any `json:"result"`
		Error  *struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := decodeDownloadJSON(body, &response); err != nil {
		return WidgetData{}, errors.New("NZBGet API must return valid JSON")
	}
	if response.Error != nil {
		return WidgetData{}, errors.New("NZBGet API request failed")
	}

	rate, err := numericFloat(response.Result["DownloadRate"])
	if err != nil {
		return WidgetData{}, errors.New("NZBGet returned an invalid download rate")
	}
	remainingMB, err := numericFloat(response.Result["RemainingSizeMB"])
	if err != nil {
		return WidgetData{}, errors.New("NZBGet returned an invalid remaining size")
	}
	downloadedMB, err := numericFloat(response.Result["DownloadedSizeMB"])
	if err != nil {
		return WidgetData{}, errors.New("NZBGet returned an invalid downloaded size")
	}

	root := map[string]any{
		"rate":       formatDownloadAdapterRate(rate),
		"remaining":  formatDownloadAdapterSize(remainingMB * 1024 * 1024),
		"downloaded": formatDownloadAdapterSize(downloadedMB * 1024 * 1024),
	}
	return widgetDataFromRoot(root, widget.Fields, nil), nil
}

func transmissionRPCURL(endpoint, rpcPath string) (string, error) {
	if strings.TrimSpace(rpcPath) == "" {
		rpcPath = "/transmission/"
	}
	if !strings.HasPrefix(rpcPath, "/") {
		rpcPath = "/" + rpcPath
	}
	rpcPath = strings.TrimRight(rpcPath, "/") + "/rpc"
	return downloadAdapterEndpoint(endpoint, rpcPath)
}

func downloadAdapterEndpoint(endpoint, apiPath string) (string, error) {
	parsed, err := url.Parse(strings.TrimSpace(endpoint))
	if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.User != nil {
		return "", errors.New("invalid endpoint")
	}
	parsed.Path = strings.TrimRight(parsed.Path, "/") + apiPath
	parsed.RawPath = ""
	return parsed.String(), nil
}

func downloadAdapterPost(ctx context.Context, widget WidgetConfig, endpoint string, body []byte) ([]byte, int, http.Header, error) {
	return downloadAdapterPostWithHeader(ctx, widget, endpoint, body, "", "")
}

func downloadAdapterPostWithHeader(ctx context.Context, widget WidgetConfig, endpoint string, body []byte, headerName, headerValue string) ([]byte, int, http.Header, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, 0, nil, errors.New("Could not create widget API request")
	}
	request.Header.Set("Accept", "application/json")
	request.Header.Set("Content-Type", "application/json")
	if username := widget.Options["username"]; username != "" {
		request.SetBasicAuth(username, widget.Options["password"])
	}
	if headerName != "" {
		request.Header.Set(headerName, headerValue)
	}

	client := &http.Client{
		Timeout: 8 * time.Second,
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	response, err := client.Do(request)
	if err != nil {
		return nil, 0, nil, fmt.Errorf("Could not connect to %s", widget.Name)
	}
	defer response.Body.Close()
	responseBody, err := io.ReadAll(io.LimitReader(response.Body, maxWidgetResponseBytes+1))
	if err != nil {
		return nil, 0, nil, fmt.Errorf("Could not read a response from %s", widget.Name)
	}
	if len(responseBody) > maxWidgetResponseBytes {
		return nil, 0, nil, errors.New("Widget API response is too large")
	}
	return responseBody, response.StatusCode, response.Header.Clone(), nil
}

func decodeDownloadJSON(body []byte, target any) error {
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.UseNumber()
	return decoder.Decode(target)
}

func formatDownloadAdapterRate(rate float64) string {
	return formatDownloadAdapterValue(rate, "B/s", "KiB/s", "MiB/s", "GiB/s")
}

func formatDownloadAdapterSize(size float64) string {
	return formatDownloadAdapterValue(size, "B", "KiB", "MiB", "GiB")
}

func formatDownloadAdapterValue(value float64, units ...string) string {
	if math.IsNaN(value) || math.IsInf(value, 0) || value < 0 {
		return "—"
	}
	unit := 0
	for value >= 1024 && unit < len(units)-1 {
		value /= 1024
		unit++
	}
	if unit == 0 || value == math.Trunc(value) {
		return fmt.Sprintf("%.0f %s", value, units[unit])
	}
	return fmt.Sprintf("%.1f %s", value, units[unit])
}

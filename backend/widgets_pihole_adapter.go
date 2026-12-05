package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

func init() {
	registerWidgetAdapter(WidgetDefinition{
		Type:     "pihole",
		Name:     "Pi-hole",
		Category: "Network",
		Options: []WidgetOption{
			{Name: "endpoint", Label: "Pi-hole URL", Type: "url", Required: true},
			{Name: "version", Label: "Pi-hole API version", Type: "select", Choices: []string{"5", "6"}},
			{Name: "api_key", Label: "API key / password", Type: "password", Secret: true},
		},
		DefaultFields: []WidgetField{
			{Label: "Queries", Path: "queries"},
			{Label: "Blocked", Path: "blocked"},
			{Label: "Blocked %", Path: "blocked_percent"},
			{Label: "Gravity", Path: "gravity"},
		},
		FieldHelp: "Available fields: queries, blocked, blocked_percent, and gravity. Version defaults to 5; choose 6 for Pi-hole v6 or newer. The v6 API uses its password or app password.",
	}, fetchPiHoleWidgetData)
}

func fetchPiHoleWidgetData(ctx context.Context, widget WidgetConfig) (WidgetData, error) {
	baseURL, err := piHoleBaseURL(widget.Options["endpoint"])
	if err != nil {
		return WidgetData{}, errors.New("Widget API endpoint is invalid")
	}

	version := widget.Options["version"]
	if version == "" {
		version = "5"
	}
	switch version {
	case "5":
		return fetchPiHoleV5Data(ctx, widget, baseURL)
	case "6":
		return fetchPiHoleV6Data(ctx, widget, baseURL)
	default:
		return WidgetData{}, errors.New("Pi-hole API version must be 5 or 6")
	}
}

func fetchPiHoleV5Data(ctx context.Context, widget WidgetConfig, baseURL *url.URL) (WidgetData, error) {
	apiURL := *baseURL
	apiURL.Path = strings.TrimRight(apiURL.Path, "/") + "/admin/api.php"
	query := apiURL.Query()
	query.Set("summaryRaw", "")
	if key := widget.Options["api_key"]; key != "" {
		query.Set("auth", key)
	}
	apiURL.RawQuery = query.Encode()

	requestWidget := widget
	requestWidget.Options = make(map[string]string, len(widget.Options))
	for key, value := range widget.Options {
		requestWidget.Options[key] = value
	}
	delete(requestWidget.Options, "api_key")
	body, err := fetchWidgetResponse(ctx, requestWidget, apiURL.String())
	if err != nil {
		return WidgetData{}, err
	}
	var response map[string]any
	if err := decodePiHoleJSON(body, &response); err != nil {
		return WidgetData{}, errors.New("Pi-hole API must return valid JSON")
	}
	return piHoleWidgetData(response, widget.Fields, false)
}

func fetchPiHoleV6Data(ctx context.Context, widget WidgetConfig, baseURL *url.URL) (WidgetData, error) {
	var sessionID string
	if password := widget.Options["api_key"]; password != "" {
		authURL := *baseURL
		authURL.Path = strings.TrimRight(authURL.Path, "/") + "/api/auth"
		payload, err := json.Marshal(map[string]string{"password": password})
		if err != nil {
			return WidgetData{}, errors.New("Could not create Pi-hole authentication request")
		}
		body, err := piHoleRequest(ctx, http.MethodPost, authURL.String(), payload, "")
		if err != nil {
			return WidgetData{}, err
		}
		var response struct {
			Session struct {
				SID string `json:"sid"`
			} `json:"session"`
		}
		if err := decodePiHoleJSON(body, &response); err != nil || response.Session.SID == "" {
			return WidgetData{}, errors.New("Pi-hole authentication did not return a session")
		}
		sessionID = response.Session.SID
	}

	statsURL := *baseURL
	statsURL.Path = strings.TrimRight(statsURL.Path, "/") + "/api/stats/summary"
	body, err := piHoleRequest(ctx, http.MethodGet, statsURL.String(), nil, sessionID)
	if err != nil {
		return WidgetData{}, err
	}
	var response map[string]any
	if err := decodePiHoleJSON(body, &response); err != nil {
		return WidgetData{}, errors.New("Pi-hole API must return valid JSON")
	}
	return piHoleWidgetData(response, widget.Fields, true)
}

func piHoleBaseURL(rawURL string) (*url.URL, error) {
	parsed, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" || parsed.User != nil {
		return nil, errors.New("invalid Pi-hole URL")
	}
	return parsed, nil
}

func piHoleRequest(ctx context.Context, method, endpoint string, body []byte, sessionID string) ([]byte, error) {
	request, err := http.NewRequestWithContext(ctx, method, endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, errors.New("Could not create Pi-hole API request")
	}
	request.Header.Set("Accept", "application/json")
	if method == http.MethodPost {
		request.Header.Set("Content-Type", "application/json")
	}
	if sessionID != "" {
		request.Header.Set("X-FTL-SID", sessionID)
	}
	client := &http.Client{
		Timeout: 8 * time.Second,
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	response, err := client.Do(request)
	if err != nil {
		return nil, errors.New("Could not connect to Pi-hole")
	}
	defer response.Body.Close()
	if response.StatusCode < http.StatusOK || response.StatusCode >= http.StatusMultipleChoices {
		return nil, fmt.Errorf("Pi-hole returned HTTP %d", response.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, maxWidgetResponseBytes+1))
	if err != nil {
		return nil, errors.New("Could not read a response from Pi-hole")
	}
	if len(data) > maxWidgetResponseBytes {
		return nil, errors.New("Widget API response is too large")
	}
	return data, nil
}

func decodePiHoleJSON(body []byte, target any) error {
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.UseNumber()
	return decoder.Decode(target)
}

func piHoleWidgetData(response map[string]any, fields []WidgetField, version6 bool) (WidgetData, error) {
	var queries, blocked, percent, gravity any
	if version6 {
		queryData, _ := response["queries"].(map[string]any)
		gravityData, _ := response["gravity"].(map[string]any)
		queries = queryData["total"]
		blocked = queryData["blocked"]
		percent = queryData["percent_blocked"]
		gravity = gravityData["domains_being_blocked"]
	} else {
		queries = response["dns_queries_today"]
		blocked = response["ads_blocked_today"]
		percent = response["ads_percentage_today"]
		gravity = response["domains_being_blocked"]
	}
	values := map[string]any{
		"queries":         piHoleCount(queries),
		"blocked":         piHoleCount(blocked),
		"blocked_percent": piHolePercent(percent),
		"gravity":         piHoleCount(gravity),
	}
	return widgetDataFromRoot(values, fields, nil), nil
}

func piHoleCount(value any) string {
	number, err := numericFloat(value)
	if err != nil {
		return "—"
	}
	count := strconv.FormatInt(int64(number), 10)
	if len(count) <= 3 {
		return count
	}
	var formatted strings.Builder
	first := len(count) % 3
	if first == 0 {
		first = 3
	}
	formatted.WriteString(count[:first])
	for index := first; index < len(count); index += 3 {
		formatted.WriteByte(',')
		formatted.WriteString(count[index : index+3])
	}
	return formatted.String()
}

func piHolePercent(value any) string {
	number, err := numericFloat(value)
	if err != nil {
		return "—"
	}
	return strconv.FormatFloat(number, 'f', -1, 64) + "%"
}

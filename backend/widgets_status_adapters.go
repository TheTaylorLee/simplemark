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
	"strings"
	"time"
)

const gotifyWidgetType = "gotify"

func init() {
	registerWidgetAdapter(WidgetDefinition{
		Type:     gotifyWidgetType,
		Name:     "Gotify",
		Category: "Notifications",
		Options: []WidgetOption{
			{Name: "endpoint", Label: "Gotify URL", Type: "url", Required: true},
			{Name: "key", Label: "Client token", Type: "password", Required: true, Secret: true},
		},
		DefaultFields: []WidgetField{
			{Label: "Applications", Path: "apps"},
			{Label: "Clients", Path: "clients"},
			{Label: "Messages", Path: "messages"},
		},
		FieldHelp: "Shows the number of applications, clients, and recent messages, using a Gotify client token.",
	}, fetchGotifyWidgetData)
}

func fetchGotifyWidgetData(ctx context.Context, widget WidgetConfig) (WidgetData, error) {
	if strings.TrimSpace(widget.Options["key"]) == "" {
		return WidgetData{}, errors.New("Gotify client token is required")
	}
	baseURL, err := statusAdapterBaseURL(widget.Options["endpoint"])
	if err != nil {
		return WidgetData{}, errors.New("Widget API endpoint is invalid")
	}

	counts := make(map[string]any, 3)
	for _, resource := range []string{"application", "client", "message"} {
		requestURL := *baseURL
		requestURL.Path = strings.TrimRight(requestURL.Path, "/") + "/" + resource
		requestURL.RawPath = ""
		body, err := statusAdapterRequest(ctx, widget, http.MethodGet, requestURL.String(), nil, http.Header{
			"X-Gotify-Key": []string{widget.Options["key"]},
		})
		if err != nil {
			return WidgetData{}, err
		}
		var response any
		if err := decodeStatusAdapterJSON(body, &response); err != nil {
			return WidgetData{}, errors.New("Gotify API must return valid JSON")
		}
		switch resource {
		case "application":
			counts["apps"] = statusAdapterListCount(response, "")
		case "client":
			counts["clients"] = statusAdapterListCount(response, "")
		case "message":
			counts["messages"] = statusAdapterListCount(response, "messages")
		}
	}
	return widgetDataFromRoot(counts, widget.Fields, nil), nil
}

func statusAdapterBaseURL(raw string) (*url.URL, error) {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.User != nil {
		return nil, errors.New("invalid endpoint")
	}
	return parsed, nil
}

func statusAdapterRequest(ctx context.Context, widget WidgetConfig, method, endpoint string, body io.Reader, headers http.Header) ([]byte, error) {
	request, err := http.NewRequestWithContext(ctx, method, endpoint, body)
	if err != nil {
		return nil, errors.New("Could not create widget API request")
	}
	request.Header.Set("Accept", "application/json")
	for name, values := range headers {
		for _, value := range values {
			request.Header.Add(name, value)
		}
	}
	client := &http.Client{
		Timeout: 8 * time.Second,
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	response, err := client.Do(request)
	if err != nil {
		name := widget.Name
		if name == "" {
			name = "widget"
		}
		return nil, fmt.Errorf("Could not connect to %s", name)
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		name := widget.Name
		if name == "" {
			name = "Widget API"
		}
		return nil, fmt.Errorf("%s returned HTTP %d", name, response.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, maxWidgetResponseBytes+1))
	if err != nil {
		return nil, errors.New("Could not read a widget API response")
	}
	if len(data) > maxWidgetResponseBytes {
		return nil, errors.New("Widget API response is too large")
	}
	return data, nil
}

func decodeStatusAdapterJSON(data []byte, target any) error {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	return decoder.Decode(target)
}

func statusAdapterListCount(value any, key string) int {
	if key != "" {
		object, ok := value.(map[string]any)
		if !ok {
			return 0
		}
		value = object[key]
	}
	items, ok := value.([]any)
	if !ok {
		return 0
	}
	return len(items)
}

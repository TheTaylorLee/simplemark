package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/cookiejar"
	"strings"
)

func init() {
	registerWidgetAdapter(WidgetDefinition{
		Type:     "dispatcharr",
		Name:     "Dispatcharr",
		Category: "Media",
		Options: []WidgetOption{
			{Name: "endpoint", Label: "Dispatcharr URL", Type: "url", Required: true},
			{Name: "username", Label: "Username", Type: "text", Required: true},
			{Name: "password", Label: "Password", Type: "password", Required: true, Secret: true},
			{Name: "enable_active_streams", Label: "Show active streams", Type: "checkbox", Default: "false"},
		},
		DefaultFields: []WidgetField{
			{Label: "Channels", Path: "channels"},
			{Label: "Active streams", Path: "streams"},
		},
		FieldHelp: "Shows the configured channel count and active stream count. Active stream details are optional.",
	}, fetchDispatcharrWidgetData)

	registerWidgetAdapter(WidgetDefinition{
		Type:     "dockhand",
		Name:     "Dockhand",
		Category: "Containers",
		Options: []WidgetOption{
			{Name: "endpoint", Label: "Dockhand URL", Type: "url", Required: true},
			{Name: "environment", Label: "Environment (optional)", Type: "text"},
			{Name: "username", Label: "Username (optional)", Type: "text"},
			{Name: "password", Label: "Password (optional)", Type: "password", Secret: true},
			{Name: "key", Label: "API key (optional)", Type: "password", Secret: true},
		},
		DefaultFields: []WidgetField{
			{Label: "Running", Path: "running"},
			{Label: "Total", Path: "total"},
			{Label: "Images", Path: "images"},
			{Label: "Stacks", Path: "stacks"},
		},
		FieldHelp: "Available fields: running, stopped, paused, total, images, volumes, events_today, pending_updates, and stacks. CPU and memory metrics are intentionally not exposed.",
	}, fetchDockhandWidgetData)
}

func fetchDispatcharrWidgetData(ctx context.Context, widget WidgetConfig) (WidgetData, error) {
	root, err := widgetAdapterRootURL(widget)
	if err != nil {
		return WidgetData{}, errors.New("Dispatcharr API endpoint is invalid")
	}
	username, password := strings.TrimSpace(widget.Options["username"]), widget.Options["password"]
	if username == "" || password == "" {
		return WidgetData{}, errors.New("Dispatcharr username and password are required")
	}
	tokenURL, err := widgetMiscURL(root, "/api/accounts/token/")
	if err != nil {
		return WidgetData{}, errors.New("Dispatcharr API endpoint is invalid")
	}
	loginBody, err := json.Marshal(map[string]string{"username": username, "password": password})
	if err != nil {
		return WidgetData{}, errors.New("Could not create Dispatcharr login request")
	}
	loginResponse, err := widgetMiscRequest(ctx, widget, http.MethodPost, tokenURL, loginBody,
		http.Header{"Content-Type": []string{"application/json"}})
	if err != nil {
		return WidgetData{}, err
	}
	var login struct {
		Access string `json:"access"`
	}
	if err := decodeWidgetAdapterJSON(loginResponse, &login); err != nil || login.Access == "" {
		return WidgetData{}, errors.New("Dispatcharr login response did not contain an access token")
	}
	headers := http.Header{"Authorization": []string{"Bearer " + login.Access}}
	channelsURL, err := widgetMiscURL(root, "/api/channels/channels/")
	if err != nil {
		return WidgetData{}, errors.New("Dispatcharr API endpoint is invalid")
	}
	channelsBody, err := widgetMiscRequest(ctx, widget, http.MethodGet, channelsURL, nil, headers)
	if err != nil {
		return WidgetData{}, err
	}
	var channels []json.RawMessage
	if err := decodeWidgetAdapterJSON(channelsBody, &channels); err != nil {
		return WidgetData{}, errors.New("Dispatcharr channels response must be a JSON array")
	}
	streamsURL, err := widgetMiscURL(root, "/proxy/ts/status")
	if err != nil {
		return WidgetData{}, errors.New("Dispatcharr API endpoint is invalid")
	}
	streamsBody, err := widgetMiscRequest(ctx, widget, http.MethodGet, streamsURL, nil, headers)
	if err != nil {
		return WidgetData{}, err
	}
	var streams map[string]any
	if err := decodeWidgetAdapterJSON(streamsBody, &streams); err != nil {
		return WidgetData{}, errors.New("Dispatcharr stream status response must be valid JSON")
	}
	streamCount, err := numericFloat(streams["count"])
	if err != nil || streamCount < 0 {
		return WidgetData{}, errors.New("Dispatcharr stream count is invalid")
	}
	values := map[string]any{"channels": len(channels), "streams": streamCount}
	items := make([]WidgetValue, 0)
	if optionBool(widget, "enable_active_streams", false) {
		activeStreams, _ := streams["channels"].([]any)
		for _, rawStream := range activeStreams {
			activeStream, ok := rawStream.(map[string]any)
			if !ok {
				continue
			}
			title, _ := activeStream["channel_name"].(string)
			if title == "" {
				title, _ = activeStream["stream_name"].(string)
			}
			if title == "" {
				continue
			}
			clients, _ := activeStream["clients"].([]any)
			item := WidgetValue{Label: title, Value: fmt.Sprintf("Clients: %d", len(clients))}
			if bitrate, exists := activeStream["avg_bitrate"]; exists && bitrate != nil {
				item.Additional = fmt.Sprintf("Average bitrate: %v", bitrate)
			}
			items = append(items, item)
		}
	}
	data := widgetDataFromRoot(values, widget.Fields, items)
	if len(items) > 0 {
		data.Layout = "active-streams"
	}
	return data, nil
}

func fetchDockhandWidgetData(ctx context.Context, widget WidgetConfig) (WidgetData, error) {
	root, err := widgetAdapterRootURL(widget)
	if err != nil {
		return WidgetData{}, errors.New("Dockhand API endpoint is invalid")
	}
	key := strings.TrimSpace(widget.Options["key"])
	username, password := widget.Options["username"], widget.Options["password"]
	client := newWidgetMiscClient(nil)
	headers := make(http.Header)
	if key != "" {
		headers.Set("Authorization", "Bearer "+key)
	} else {
		if username == "" || password == "" {
			return WidgetData{}, errors.New("Dockhand API key or both username and password are required")
		}
		jar, err := cookiejar.New(nil)
		if err != nil {
			return WidgetData{}, errors.New("Could not create Dockhand session")
		}
		client = newWidgetMiscClient(jar)
		loginURL, err := widgetMiscURL(root, "/api/auth/login")
		if err != nil {
			return WidgetData{}, errors.New("Dockhand API endpoint is invalid")
		}
		loginBody, err := json.Marshal(map[string]string{"username": username, "password": password})
		if err != nil {
			return WidgetData{}, errors.New("Could not create Dockhand login request")
		}
		status, _, err := widgetMiscDo(ctx, client, widget, http.MethodPost, loginURL, loginBody,
			http.Header{"Content-Type": []string{"application/json"}})
		if err != nil {
			return WidgetData{}, err
		}
		if status != http.StatusOK {
			return WidgetData{}, fmt.Errorf("Dockhand login returned HTTP %d", status)
		}
	}
	statsURL, err := widgetMiscURL(root, "/api/dashboard/stats")
	if err != nil {
		return WidgetData{}, errors.New("Dockhand API endpoint is invalid")
	}
	body, err := widgetMiscRequestWithClient(ctx, client, widget, http.MethodGet, statsURL, nil, headers)
	if err != nil {
		return WidgetData{}, err
	}
	var environments []map[string]any
	if err := decodeWidgetAdapterJSON(body, &environments); err != nil {
		return WidgetData{}, errors.New("Dockhand stats response must be a JSON array")
	}
	if wanted := strings.TrimSpace(widget.Options["environment"]); wanted != "" {
		matched := false
		for _, environment := range environments {
			if strings.EqualFold(fmt.Sprint(environment["name"]), wanted) || fmt.Sprint(environment["id"]) == wanted {
				environments = []map[string]any{environment}
				matched = true
				break
			}
		}
		if !matched {
			return WidgetData{}, errors.New("Dockhand environment was not found")
		}
	}
	counts := map[string]float64{}
	for _, environment := range environments {
		for _, metric := range []struct {
			path string
			name string
		}{
			{"containers.running", "running"}, {"containers.stopped", "stopped"},
			{"containers.paused", "paused"}, {"containers.total", "total"},
			{"containers.pendingUpdates", "pending_updates"}, {"images.total", "images"},
			{"volumes.total", "volumes"}, {"events.today", "events_today"},
			{"stacks.running", "stacks_running"}, {"stacks.total", "stacks_total"},
		} {
			value, exists := jsonPathValue(environment, metric.path)
			if !exists || value == nil {
				continue
			}
			number, err := numericFloat(value)
			if err != nil {
				return WidgetData{}, fmt.Errorf("Dockhand %s value is invalid", metric.name)
			}
			counts[metric.name] += number
		}
	}
	if len(environments) == 0 {
		return WidgetData{}, errors.New("Dockhand returned no environments")
	}
	if _, exists := counts["stopped"]; !exists {
		counts["stopped"] = counts["total"] - counts["running"]
	}
	var stacksValue any = counts["stacks_running"]
	if _, hasTotal := counts["stacks_total"]; hasTotal {
		stacksValue = fmt.Sprintf("%.0f / %.0f", counts["stacks_running"], counts["stacks_total"])
	}
	values := map[string]any{
		"running": counts["running"], "stopped": counts["stopped"], "paused": counts["paused"],
		"total": counts["total"], "images": counts["images"], "volumes": counts["volumes"],
		"events_today": counts["events_today"], "pending_updates": counts["pending_updates"],
		"stacks": stacksValue,
	}
	return widgetDataFromRoot(values, widget.Fields, nil), nil
}

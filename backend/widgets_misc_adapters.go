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
	"net/http/cookiejar"
	"net/url"
	"strconv"
	"strings"
	"time"
)

func init() {
	registerWidgetAdapter(WidgetDefinition{
		Type:     "jellystat",
		Name:     "Jellystat",
		Category: "Media",
		Options: []WidgetOption{
			{Name: "endpoint", Label: "Jellystat URL", Type: "url", Required: true},
			{Name: "key", Label: "API key", Type: "password", Required: true, Secret: true},
			{Name: "days", Label: "History window in days", Type: "number"},
		},
		DefaultFields: []WidgetField{
			{Label: "Songs", Path: "songs"},
			{Label: "Movies", Path: "movies"},
			{Label: "Episodes", Path: "episodes"},
			{Label: "Other", Path: "other"},
		},
		FieldHelp: "Shows plays by library type over the configured history window (30 days by default).",
	}, fetchJellystatWidgetData)

	registerWidgetAdapter(WidgetDefinition{
		Type:     "linkwarden",
		Name:     "Linkwarden",
		Category: "General",
		Options: []WidgetOption{
			{Name: "endpoint", Label: "Linkwarden URL", Type: "url", Required: true},
			{Name: "key", Label: "Access token", Type: "password", Required: true, Secret: true},
		},
		DefaultFields: []WidgetField{
			{Label: "Links", Path: "links"},
			{Label: "Collections", Path: "collections"},
			{Label: "Tags", Path: "tags"},
		},
		FieldHelp: "Counts links across collections, collections, and tags.",
	}, fetchLinkwardenWidgetData)

	registerWidgetAdapter(WidgetDefinition{
		Type:     "tandoor",
		Name:     "Tandoor",
		Category: "Home",
		Options: []WidgetOption{
			{Name: "endpoint", Label: "Tandoor URL", Type: "url", Required: true},
			{Name: "key", Label: "Read-scope API token", Type: "password", Required: true, Secret: true},
		},
		DefaultFields: []WidgetField{
			{Label: "Users", Path: "users"},
			{Label: "Recipes", Path: "recipes"},
			{Label: "Keywords", Path: "keywords"},
		},
		FieldHelp: "Uses the Tandoor space and keyword APIs; configure a read-scope API token.",
	}, fetchTandoorWidgetData)

	registerWidgetAdapter(WidgetDefinition{
		Type:     "tubearchivist",
		Name:     "Tube Archivist",
		Category: "Media",
		Options: []WidgetOption{
			{Name: "endpoint", Label: "Tube Archivist URL", Type: "url", Required: true},
			{Name: "key", Label: "API key", Type: "password", Required: true, Secret: true},
		},
		DefaultFields: []WidgetField{
			{Label: "Pending downloads", Path: "downloads"},
			{Label: "Videos", Path: "videos"},
			{Label: "Channels", Path: "channels"},
			{Label: "Playlists", Path: "playlists"},
		},
		FieldHelp: "Available fields: downloads, videos, channels, and playlists. Requires Tube Archivist 0.4.4 or newer.",
	}, fetchTubeArchivistWidgetData)

	registerWidgetAdapter(WidgetDefinition{
		Type:     "changedetectionio",
		Name:     "ChangeDetection.io",
		Category: "System",
		Options: []WidgetOption{
			{Name: "endpoint", Label: "ChangeDetection.io URL", Type: "url", Required: true},
			{Name: "key", Label: "API key", Type: "password", Required: true, Secret: true},
		},
		DefaultFields: []WidgetField{
			{Label: "Changes detected", Path: "diffsDetected"},
			{Label: "Watched pages", Path: "totalObserved"},
		},
		FieldHelp: "Shows diffsDetected and totalObserved from the watch API.",
	}, fetchChangeDetectionWidgetData)

	registerWidgetAdapter(WidgetDefinition{
		Type:     "freshrss",
		Name:     "FreshRSS",
		Category: "General",
		Options: []WidgetOption{
			{Name: "endpoint", Label: "FreshRSS URL", Type: "url", Required: true},
			{Name: "username", Label: "Username", Type: "text", Required: true},
			{Name: "password", Label: "API password", Type: "password", Required: true, Secret: true},
		},
		DefaultFields: []WidgetField{
			{Label: "Unread", Path: "unread"},
			{Label: "Subscriptions", Path: "subscriptions"},
		},
		FieldHelp: "Available fields: unread and subscriptions. Use the FreshRSS API password.",
	}, fetchFreshRSSWidgetData)

	registerWidgetAdapter(WidgetDefinition{
		Type:     "frigate",
		Name:     "Frigate",
		Category: "Home",
		Options: []WidgetOption{
			{Name: "endpoint", Label: "Frigate URL", Type: "url", Required: true},
			{Name: "username", Label: "Username", Type: "text"},
			{Name: "password", Label: "Password", Type: "password", Secret: true},
			{Name: "enableRecentEvents", Label: "Show recent events", Type: "select", Choices: []string{"false", "true"}},
		},
		DefaultFields: []WidgetField{
			{Label: "Cameras", Path: "cameras"},
			{Label: "Version", Path: "version"},
		},
		FieldHelp: "Available fields: cameras and version. System uptime and health monitoring are omitted. Enable recent events to show the latest five detections.",
	}, fetchFrigateWidgetData)
}

func fetchJellystatWidgetData(ctx context.Context, widget WidgetConfig) (WidgetData, error) {
	apiRoot, err := widgetAdapterRootURL(widget)
	if err != nil {
		return WidgetData{}, errors.New("Jellystat API endpoint is invalid")
	}
	days := strings.TrimSpace(widget.Options["days"])
	if days == "" {
		days = "30"
	}
	if _, err := strconv.Atoi(days); err != nil {
		return WidgetData{}, errors.New("Jellystat history window must be a positive number of days")
	}
	dayCount, _ := strconv.Atoi(days)
	if dayCount < 1 || dayCount > 3650 {
		return WidgetData{}, errors.New("Jellystat history window must be between 1 and 3650 days")
	}
	requestURL, err := widgetMiscURL(apiRoot, "/stats/getViewsByLibraryType?days="+url.QueryEscape(days))
	if err != nil {
		return WidgetData{}, errors.New("Jellystat API endpoint is invalid")
	}
	body, err := widgetMiscRequest(ctx, widget, http.MethodGet, requestURL, nil, http.Header{
		"X-API-Token": []string{widget.Options["key"]},
	})
	if err != nil {
		return WidgetData{}, err
	}
	var response map[string]any
	if err := decodeWidgetAdapterJSON(body, &response); err != nil {
		return WidgetData{}, errors.New("Jellystat response must be valid JSON")
	}
	root := map[string]any{
		"songs":    response["Audio"],
		"movies":   response["Movie"],
		"episodes": response["Series"],
		"other":    response["Other"],
	}
	return widgetDataFromRoot(root, widget.Fields, nil), nil
}

func fetchLinkwardenWidgetData(ctx context.Context, widget WidgetConfig) (WidgetData, error) {
	apiRoot, err := widgetAdapterRootURL(widget)
	if err != nil {
		return WidgetData{}, errors.New("Linkwarden API endpoint is invalid")
	}
	headers := http.Header{"Authorization": []string{"Bearer " + widget.Options["key"]}}
	collectionsURL, err := widgetMiscURL(apiRoot, "/api/v1/collections")
	if err != nil {
		return WidgetData{}, errors.New("Linkwarden API endpoint is invalid")
	}
	collectionsBody, err := widgetMiscRequest(ctx, widget, http.MethodGet, collectionsURL, nil, headers)
	if err != nil {
		return WidgetData{}, err
	}
	var collectionsResponse any
	if err := decodeWidgetAdapterJSON(collectionsBody, &collectionsResponse); err != nil {
		return WidgetData{}, errors.New("Linkwarden collections response must be valid JSON")
	}
	collections := linkwardenArray(collectionsResponse, "response")
	collectionCount, linkCount := len(collections), 0
	for _, entry := range collections {
		object, ok := entry.(map[string]any)
		if !ok {
			continue
		}
		counts, ok := object["_count"].(map[string]any)
		if !ok {
			continue
		}
		if count, err := numericFloat(counts["links"]); err == nil && count > 0 {
			linkCount += int(count)
		}
	}
	tagsURL, err := widgetMiscURL(apiRoot, "/api/v1/tags")
	if err != nil {
		return WidgetData{}, errors.New("Linkwarden API endpoint is invalid")
	}
	tagsBody, err := widgetMiscRequest(ctx, widget, http.MethodGet, tagsURL, nil, headers)
	if err != nil {
		return WidgetData{}, err
	}
	var tagsResponse any
	if err := decodeWidgetAdapterJSON(tagsBody, &tagsResponse); err != nil {
		return WidgetData{}, errors.New("Linkwarden tags response must be valid JSON")
	}
	root := map[string]any{
		"links":       linkCount,
		"collections": collectionCount,
		"tags":        len(linkwardenArray(tagsResponse, "tags")),
	}
	return widgetDataFromRoot(root, widget.Fields, nil), nil
}

func fetchTandoorWidgetData(ctx context.Context, widget WidgetConfig) (WidgetData, error) {
	apiRoot, err := widgetAdapterRootURL(widget)
	if err != nil {
		return WidgetData{}, errors.New("Tandoor API endpoint is invalid")
	}
	headers := http.Header{"Authorization": []string{"Bearer " + widget.Options["key"]}}
	spaceURL, err := widgetMiscURL(apiRoot, "/api/space/")
	if err != nil {
		return WidgetData{}, errors.New("Tandoor API endpoint is invalid")
	}
	spaceBody, err := widgetMiscRequest(ctx, widget, http.MethodGet, spaceURL, nil, headers)
	if err != nil {
		return WidgetData{}, err
	}
	var spaceResponse any
	if err := decodeWidgetAdapterJSON(spaceBody, &spaceResponse); err != nil {
		return WidgetData{}, errors.New("Tandoor space response must be valid JSON")
	}
	spaces := linkwardenArray(spaceResponse, "results")
	if spaces == nil {
		spaces, _ = spaceResponse.([]any)
	}
	if len(spaces) == 0 {
		return WidgetData{}, errors.New("Tandoor space response did not contain a space")
	}
	space, ok := spaces[0].(map[string]any)
	if !ok {
		return WidgetData{}, errors.New("Tandoor space response is invalid")
	}
	keywordsURL, err := widgetMiscURL(apiRoot, "/api/keyword/")
	if err != nil {
		return WidgetData{}, errors.New("Tandoor API endpoint is invalid")
	}
	keywordsBody, err := widgetMiscRequest(ctx, widget, http.MethodGet, keywordsURL, nil, headers)
	if err != nil {
		return WidgetData{}, err
	}
	var keywords map[string]any
	if err := decodeWidgetAdapterJSON(keywordsBody, &keywords); err != nil {
		return WidgetData{}, errors.New("Tandoor keyword response must be valid JSON")
	}
	root := map[string]any{
		"users":    space["user_count"],
		"recipes":  space["recipe_count"],
		"keywords": keywords["count"],
	}
	return widgetDataFromRoot(root, widget.Fields, nil), nil
}

func fetchTubeArchivistWidgetData(ctx context.Context, widget WidgetConfig) (WidgetData, error) {
	apiRoot, err := widgetAdapterRootURL(widget)
	if err != nil {
		return WidgetData{}, errors.New("Tube Archivist API endpoint is invalid")
	}
	headers := http.Header{"Authorization": []string{"Token " + widget.Options["key"]}}
	resources := []struct {
		name string
		path string
	}{
		{name: "downloads", path: "/api/stats/download"},
		{name: "videos", path: "/api/stats/video"},
		{name: "channels", path: "/api/stats/channel"},
		{name: "playlists", path: "/api/stats/playlist"},
	}
	root := make(map[string]any, len(resources))
	for _, resource := range resources {
		requestURL, err := widgetMiscURL(apiRoot, resource.path)
		if err != nil {
			return WidgetData{}, errors.New("Tube Archivist API endpoint is invalid")
		}
		body, err := widgetMiscRequest(ctx, widget, http.MethodGet, requestURL, nil, headers)
		if err != nil {
			return WidgetData{}, err
		}
		var result map[string]any
		if err := decodeWidgetAdapterJSON(body, &result); err != nil {
			return WidgetData{}, errors.New("Tube Archivist statistics response must be valid JSON")
		}
		if resource.name == "downloads" {
			root[resource.name] = result["pending"]
		} else {
			root[resource.name] = result["doc_count"]
		}
	}
	return widgetDataFromRoot(root, widget.Fields, nil), nil
}

func linkwardenArray(value any, wrappedKey string) []any {
	if object, ok := value.(map[string]any); ok {
		if wrapped, exists := object[wrappedKey]; exists {
			value = wrapped
		} else if data, ok := object["data"].(map[string]any); ok && wrappedKey == "tags" {
			value = data["tags"]
		}
	}
	items, _ := value.([]any)
	return items
}

func fetchChangeDetectionWidgetData(ctx context.Context, widget WidgetConfig) (WidgetData, error) {
	apiRoot, err := widgetAdapterRootURL(widget)
	if err != nil {
		return WidgetData{}, errors.New("ChangeDetection.io API endpoint is invalid")
	}
	apiURL, err := widgetMiscURL(apiRoot, "/api/v1/watch")
	if err != nil {
		return WidgetData{}, errors.New("ChangeDetection.io API endpoint is invalid")
	}
	body, err := widgetMiscRequest(ctx, widget, http.MethodGet, apiURL, nil, http.Header{
		"X-API-Key": []string{widget.Options["key"]},
	})
	if err != nil {
		return WidgetData{}, err
	}
	var watches map[string]struct {
		LastChanged float64 `json:"last_changed"`
		Viewed      bool    `json:"viewed"`
	}
	if err := decodeWidgetAdapterJSON(body, &watches); err != nil {
		return WidgetData{}, errors.New("ChangeDetection.io response must be valid JSON")
	}
	diffsDetected := 0
	for _, watch := range watches {
		if watch.LastChanged > 0 && !watch.Viewed {
			diffsDetected++
		}
	}
	root := map[string]any{
		"diffsDetected": diffsDetected,
		"totalObserved": len(watches),
	}
	return widgetDataFromRoot(root, widget.Fields, nil), nil
}

func fetchFreshRSSWidgetData(ctx context.Context, widget WidgetConfig) (WidgetData, error) {
	apiRoot, err := widgetAdapterRootURL(widget)
	if err != nil {
		return WidgetData{}, errors.New("FreshRSS API endpoint is invalid")
	}
	client := newWidgetMiscClient(nil)
	loginURL, err := widgetMiscURL(apiRoot, "/api/greader.php/accounts/ClientLogin?output=json")
	if err != nil {
		return WidgetData{}, errors.New("FreshRSS API endpoint is invalid")
	}
	loginBody := url.Values{
		"Email":  {widget.Options["username"]},
		"Passwd": {widget.Options["password"]},
	}.Encode()
	status, body, err := widgetMiscDo(ctx, client, widget, http.MethodPost, loginURL, []byte(loginBody), http.Header{
		"Content-Type": []string{"application/x-www-form-urlencoded"},
	})
	if err != nil {
		return WidgetData{}, err
	}
	if status < 200 || status >= 300 {
		return WidgetData{}, fmt.Errorf("%s returned HTTP %d", widget.Name, status)
	}
	token := ""
	for _, line := range strings.Split(string(body), "\n") {
		if strings.HasPrefix(line, "Auth=") {
			token = strings.TrimSpace(strings.TrimPrefix(line, "Auth="))
			break
		}
	}
	if token == "" {
		return WidgetData{}, errors.New("FreshRSS login response did not contain an authentication token")
	}
	headers := http.Header{"Authorization": []string{"GoogleLogin auth=" + token}}
	subscriptionsURL, err := widgetMiscURL(apiRoot, "/api/greader.php/reader/api/0/subscription/list?output=json")
	if err != nil {
		return WidgetData{}, errors.New("FreshRSS API endpoint is invalid")
	}
	subscriptionsBody, err := widgetMiscRequestWithClient(ctx, client, widget, http.MethodGet, subscriptionsURL, nil, headers)
	if err != nil {
		return WidgetData{}, err
	}
	var subscriptions struct {
		Subscriptions []json.RawMessage `json:"subscriptions"`
	}
	if err := decodeWidgetAdapterJSON(subscriptionsBody, &subscriptions); err != nil {
		return WidgetData{}, errors.New("FreshRSS subscription response must be valid JSON")
	}
	unreadURL, err := widgetMiscURL(apiRoot, "/api/greader.php/reader/api/0/unread-count?output=json")
	if err != nil {
		return WidgetData{}, errors.New("FreshRSS API endpoint is invalid")
	}
	unreadBody, err := widgetMiscRequestWithClient(ctx, client, widget, http.MethodGet, unreadURL, nil, headers)
	if err != nil {
		return WidgetData{}, err
	}
	var unread struct {
		Max float64 `json:"max"`
	}
	if err := decodeWidgetAdapterJSON(unreadBody, &unread); err != nil {
		return WidgetData{}, errors.New("FreshRSS unread-count response must be valid JSON")
	}
	root := map[string]any{
		"unread":        unread.Max,
		"subscriptions": len(subscriptions.Subscriptions),
	}
	return widgetDataFromRoot(root, widget.Fields, nil), nil
}

func fetchFrigateWidgetData(ctx context.Context, widget WidgetConfig) (WidgetData, error) {
	apiRoot, err := widgetAdapterRootURL(widget)
	if err != nil {
		return WidgetData{}, errors.New("Frigate API endpoint is invalid")
	}
	jar, err := cookiejar.New(nil)
	if err != nil {
		return WidgetData{}, errors.New("Could not initialize Frigate session")
	}
	client := newWidgetMiscClient(jar)
	statsURL, err := widgetMiscURL(apiRoot, "/api/stats")
	if err != nil {
		return WidgetData{}, errors.New("Frigate API endpoint is invalid")
	}
	status, body, err := widgetMiscDo(ctx, client, widget, http.MethodGet, statsURL, nil, nil)
	if err != nil {
		return WidgetData{}, err
	}
	if status == http.StatusUnauthorized && widget.Options["username"] != "" && widget.Options["password"] != "" {
		loginURL, err := widgetMiscURL(apiRoot, "/api/login")
		if err != nil {
			return WidgetData{}, errors.New("Frigate API endpoint is invalid")
		}
		loginBody, err := json.Marshal(map[string]string{
			"user":     widget.Options["username"],
			"password": widget.Options["password"],
		})
		if err != nil {
			return WidgetData{}, errors.New("Could not create Frigate login request")
		}
		loginStatus, _, err := widgetMiscDo(ctx, client, widget, http.MethodPost, loginURL, loginBody, http.Header{
			"Content-Type": []string{"application/json"},
		})
		if err != nil {
			return WidgetData{}, err
		}
		if loginStatus < 200 || loginStatus >= 300 {
			return WidgetData{}, fmt.Errorf("%s login returned HTTP %d", widget.Name, loginStatus)
		}
		status, body, err = widgetMiscDo(ctx, client, widget, http.MethodGet, statsURL, nil, nil)
		if err != nil {
			return WidgetData{}, err
		}
	}
	if status < 200 || status >= 300 {
		return WidgetData{}, fmt.Errorf("%s returned HTTP %d", widget.Name, status)
	}
	var stats struct {
		Cameras map[string]json.RawMessage `json:"cameras"`
		Service struct {
			Version string `json:"version"`
		} `json:"service"`
	}
	if err := decodeWidgetAdapterJSON(body, &stats); err != nil {
		return WidgetData{}, errors.New("Frigate stats response must be valid JSON")
	}
	root := map[string]any{
		"cameras": len(stats.Cameras),
		"version": stats.Service.Version,
	}
	var items []WidgetValue
	if widget.Options["enableRecentEvents"] == "true" {
		eventsURL, err := widgetMiscURL(apiRoot, "/api/events")
		if err != nil {
			return WidgetData{}, errors.New("Frigate API endpoint is invalid")
		}
		eventsBody, err := widgetMiscRequestWithClient(ctx, client, widget, http.MethodGet, eventsURL, nil, nil)
		if err != nil {
			return WidgetData{}, err
		}
		var events []struct {
			ID        string         `json:"id"`
			Camera    string         `json:"camera"`
			Label     string         `json:"label"`
			StartTime float64        `json:"start_time"`
			Data      map[string]any `json:"data"`
		}
		if err := decodeWidgetAdapterJSON(eventsBody, &events); err != nil {
			return WidgetData{}, errors.New("Frigate events response must be valid JSON")
		}
		if len(events) > 5 {
			events = events[:5]
		}
		items = make([]WidgetValue, 0, len(events))
		for _, event := range events {
			label := time.Unix(int64(event.StartTime), 0).Format("Jan 2, 15:04")
			value := event.Camera + " (" + event.Label + ")"
			if score, ok := numericFloat(event.Data["score"]); ok == nil && !math.IsNaN(score) && !math.IsInf(score, 0) {
				value += fmt.Sprintf(" %.0f%%", score*100)
			}
			items = append(items, WidgetValue{Label: label, Value: value})
		}
	}
	return widgetDataFromRoot(root, widget.Fields, items), nil
}

func widgetMiscURL(root *url.URL, path string) (string, error) {
	parsedPath, err := url.Parse(path)
	if err != nil {
		return "", err
	}
	result := *root
	result.Path = strings.TrimRight(result.Path, "/") + parsedPath.Path
	result.RawPath = ""
	result.RawQuery = parsedPath.RawQuery
	result.Fragment = ""
	return result.String(), nil
}

func newWidgetMiscClient(jar http.CookieJar) *http.Client {
	return &http.Client{
		Timeout: 8 * time.Second,
		Jar:     jar,
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}

func widgetMiscRequest(ctx context.Context, widget WidgetConfig, method, endpoint string, body []byte, headers http.Header) ([]byte, error) {
	return widgetMiscRequestWithClient(ctx, newWidgetMiscClient(nil), widget, method, endpoint, body, headers)
}

func widgetMiscRequestWithClient(ctx context.Context, client *http.Client, widget WidgetConfig, method, endpoint string, body []byte, headers http.Header) ([]byte, error) {
	status, responseBody, err := widgetMiscDo(ctx, client, widget, method, endpoint, body, headers)
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		return nil, fmt.Errorf("%s returned HTTP %d", widget.Name, status)
	}
	return responseBody, nil
}

func widgetMiscDo(ctx context.Context, client *http.Client, widget WidgetConfig, method, endpoint string, body []byte, headers http.Header) (int, []byte, error) {
	request, err := http.NewRequestWithContext(ctx, method, endpoint, bytes.NewReader(body))
	if err != nil {
		return 0, nil, errors.New("Could not create widget API request")
	}
	request.Header.Set("Accept", "application/json")
	for name, values := range headers {
		for _, value := range values {
			request.Header.Add(name, value)
		}
	}
	response, err := client.Do(request)
	if err != nil {
		name := widget.Name
		if name == "" {
			name = "widget"
		}
		return 0, nil, fmt.Errorf("Could not connect to %s", name)
	}
	defer response.Body.Close()
	responseBody, err := io.ReadAll(io.LimitReader(response.Body, maxWidgetResponseBytes+1))
	if err != nil {
		return response.StatusCode, nil, errors.New("Could not read a widget API response")
	}
	if len(responseBody) > maxWidgetResponseBytes {
		return response.StatusCode, nil, errors.New("Widget API response is too large")
	}
	return response.StatusCode, responseBody, nil
}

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

func init() {
	for _, widgetType := range []string{"photoprism", "kavita", "komga"} {
		basicAuthWidgetTypes[widgetType] = true
	}

	registerWidgetAdapter(WidgetDefinition{
		Type:     "photoprism",
		Name:     "PhotoPrism",
		Category: "Media",
		Options: []WidgetOption{
			{Name: "endpoint", Label: "PhotoPrism URL", Type: "url", Required: true},
			{Name: "username", Label: "Username", Type: "text"},
			{Name: "password", Label: "Password or app password", Type: "password", Secret: true},
		},
		DefaultFields: []WidgetField{
			{Label: "Albums", Path: "albums"},
			{Label: "Photos", Path: "photos"},
			{Label: "Videos", Path: "videos"},
			{Label: "People", Path: "people"},
		},
		FieldHelp: "Available fields: albums, photos, videos, and people. Authenticate with username/password or enter a PhotoPrism app password as the password without a username.",
	}, fetchPhotoPrismAdapterData)

	registerWidgetAdapter(WidgetDefinition{
		Type:     "kavita",
		Name:     "Kavita",
		Category: "Media",
		Options: []WidgetOption{
			{Name: "endpoint", Label: "Kavita URL", Type: "url", Required: true},
			{Name: "username", Label: "Username", Type: "text"},
			{Name: "password", Label: "Password or API key", Type: "password", Secret: true},
		},
		DefaultFields: []WidgetField{
			{Label: "Series", Path: "seriesCount"},
			{Label: "Files", Path: "totalFiles"},
		},
		FieldHelp: "Available fields: seriesCount and totalFiles. Use an admin username/password or enter an API key as the password without a username.",
	}, fetchKavitaAdapterData)

	registerWidgetAdapter(WidgetDefinition{
		Type:     "komga",
		Name:     "Komga",
		Category: "Media",
		Options: []WidgetOption{
			{Name: "endpoint", Label: "Komga URL", Type: "url", Required: true},
			{Name: "username", Label: "Username", Type: "text"},
			{Name: "password", Label: "Password or API key", Type: "password", Secret: true},
			{Name: "version", Label: "Komga API version", Type: "select", Choices: []string{"1", "2"}},
		},
		DefaultFields: []WidgetField{
			{Label: "Libraries", Path: "libraries"},
			{Label: "Series", Path: "series"},
			{Label: "Books", Path: "books"},
		},
		FieldHelp: "Available fields: libraries, series, and books. API version 1 uses the standard endpoints; select version 2 for Komga v2. Authenticate with username/password or enter an API key as the password without a username.",
	}, fetchKomgaAdapterData)

	registerWidgetAdapter(WidgetDefinition{
		Type:     "navidrome",
		Name:     "Navidrome",
		Category: "Media",
		Options: []WidgetOption{
			{Name: "endpoint", Label: "Navidrome URL", Type: "url", Required: true},
			{Name: "user", Label: "Username", Type: "text", Required: true},
			{Name: "api_key", Label: "Subsonic token (MD5 password + salt)", Type: "password", Required: true, Secret: true},
			{Name: "salt", Label: "Token salt", Type: "text", Required: true},
		},
		DefaultFields: []WidgetField{
			{Label: "Now playing", Path: "nowPlaying"},
			{Label: "Track", Path: "track"},
			{Label: "Artist", Path: "artist"},
			{Label: "Album", Path: "album"},
		},
		FieldHelp: "Available fields: nowPlaying, track, artist, and album. The token must be the Subsonic MD5 digest of the account password followed by the configured salt.",
	}, fetchNavidromeAdapterData)
}

func fetchPhotoPrismAdapterData(ctx context.Context, widget WidgetConfig) (WidgetData, error) {
	root, err := mediaAdapterRootURL(widget)
	if err != nil {
		return WidgetData{}, errors.New("PhotoPrism API endpoint is invalid")
	}
	endpoint := mediaAdapterURL(root, "/api/v1/session")

	payload := map[string]string{}
	if username := widget.Options["username"]; username != "" {
		payload["username"] = username
		payload["password"] = widget.Options["password"]
	} else if key := widget.Options["password"]; key != "" {
		payload["authToken"] = key
	} else {
		return WidgetData{}, errors.New("PhotoPrism username/password or app password is required")
	}
	body, _ := json.Marshal(payload)
	headers := make(http.Header)
	requestWidget := widget
	requestWidget.Options = map[string]string{"endpoint": widget.Options["endpoint"]}
	if widget.Options["username"] == "" {
		headers.Set("Authorization", "Bearer "+widget.Options["password"])
	}
	response, err := mediaAdapterRequest(ctx, requestWidget, http.MethodPost, endpoint, "application/json", body, headers)
	if err != nil {
		return WidgetData{}, err
	}
	var result struct {
		Config struct {
			Count map[string]any `json:"count"`
		} `json:"config"`
	}
	if err := decodeMediaAdapterJSON(response, &result); err != nil {
		return WidgetData{}, errors.New("PhotoPrism session response must be JSON")
	}
	if result.Config.Count == nil {
		return WidgetData{}, errors.New("PhotoPrism session response did not contain counts")
	}
	return widgetDataFromRoot(result.Config.Count, widget.Fields, nil), nil
}

func fetchKavitaAdapterData(ctx context.Context, widget WidgetConfig) (WidgetData, error) {
	root, err := mediaAdapterRootURL(widget)
	if err != nil {
		return WidgetData{}, errors.New("Kavita API endpoint is invalid")
	}
	if widget.Options["username"] == "" && widget.Options["password"] == "" {
		return WidgetData{}, errors.New("Kavita username/password or API key is required")
	}
	loginPayload := map[string]string{"username": "", "password": "", "apiKey": ""}
	if widget.Options["username"] != "" {
		loginPayload["username"] = widget.Options["username"]
		loginPayload["password"] = widget.Options["password"]
	} else {
		loginPayload["apiKey"] = widget.Options["password"]
	}
	body, _ := json.Marshal(loginPayload)
	loginWidget := widget
	loginWidget.Options = map[string]string{"endpoint": widget.Options["endpoint"]}
	loginResponse, err := mediaAdapterRequest(ctx, loginWidget, http.MethodPost,
		mediaAdapterURL(root, "/api/Account/login"), "application/json", body, nil)
	if err != nil {
		return WidgetData{}, err
	}
	var session struct {
		Token string `json:"token"`
	}
	if err := decodeMediaAdapterJSON(loginResponse, &session); err != nil || session.Token == "" {
		return WidgetData{}, errors.New("Kavita login response did not contain a token")
	}

	statsURL := mediaAdapterURL(root, "/api/Stats/server/stats")
	statsWidget := widget
	statsWidget.Options = map[string]string{"api_key": session.Token}
	statsResponse, err := fetchWidgetResponse(ctx, statsWidget, statsURL)
	if err != nil {
		return WidgetData{}, err
	}
	var stats map[string]any
	if err := decodeMediaAdapterJSON(statsResponse, &stats); err != nil {
		return WidgetData{}, errors.New("Kavita server statistics response must be JSON")
	}
	return widgetDataFromRoot(stats, widget.Fields, nil), nil
}

func fetchKomgaAdapterData(ctx context.Context, widget WidgetConfig) (WidgetData, error) {
	root, err := mediaAdapterRootURL(widget)
	if err != nil {
		return WidgetData{}, errors.New("Komga API endpoint is invalid")
	}
	apiVersion := widget.Options["version"]
	if apiVersion == "" {
		apiVersion = "1"
	}
	if apiVersion != "1" && apiVersion != "2" {
		return WidgetData{}, errors.New("Komga API version must be 1 or 2")
	}

	libraryResponse, err := komgaAdapterCall(ctx, widget, mediaAdapterURL(root, "/api/v1/libraries"), http.MethodGet, nil)
	if err != nil {
		return WidgetData{}, err
	}
	var libraries []struct {
		Unavailable bool `json:"unavailable"`
	}
	if err := decodeMediaAdapterJSON(libraryResponse, &libraries); err != nil {
		return WidgetData{}, errors.New("Komga libraries response must be a JSON array")
	}
	libraryCount := 0
	for _, library := range libraries {
		if !library.Unavailable {
			libraryCount++
		}
	}

	seriesPath, booksPath := "/api/v1/series", "/api/v1/books"
	method := http.MethodGet
	var requestBody []byte
	if apiVersion == "2" {
		seriesPath, booksPath = "/api/v1/series/list", "/api/v1/books/list"
		method = http.MethodPost
		requestBody = []byte("{}")
	}
	seriesResponse, err := komgaAdapterCall(ctx, widget, mediaAdapterURL(root, seriesPath), method, requestBody)
	if err != nil {
		return WidgetData{}, err
	}
	seriesCount, err := komgaAdapterTotalElements(seriesResponse, "series")
	if err != nil {
		return WidgetData{}, err
	}
	booksResponse, err := komgaAdapterCall(ctx, widget, mediaAdapterURL(root, booksPath), method, requestBody)
	if err != nil {
		return WidgetData{}, err
	}
	bookCount, err := komgaAdapterTotalElements(booksResponse, "books")
	if err != nil {
		return WidgetData{}, err
	}
	values := map[string]any{"libraries": libraryCount, "series": seriesCount, "books": bookCount}
	return widgetDataFromRoot(values, widget.Fields, nil), nil
}

func fetchNavidromeAdapterData(ctx context.Context, widget WidgetConfig) (WidgetData, error) {
	root, err := mediaAdapterRootURL(widget)
	if err != nil {
		return WidgetData{}, errors.New("Navidrome API endpoint is invalid")
	}
	if strings.TrimSpace(widget.Options["user"]) == "" || strings.TrimSpace(widget.Options["api_key"]) == "" ||
		strings.TrimSpace(widget.Options["salt"]) == "" {
		return WidgetData{}, errors.New("Navidrome username, token, and salt are required")
	}
	endpoint := mediaAdapterURL(root, "/rest/getNowPlaying.view")
	parsed, err := url.Parse(endpoint)
	if err != nil {
		return WidgetData{}, errors.New("Navidrome API endpoint is invalid")
	}
	query := parsed.Query()
	query.Set("u", widget.Options["user"])
	query.Set("t", widget.Options["api_key"])
	query.Set("s", widget.Options["salt"])
	query.Set("v", "1.16.1")
	query.Set("c", "simplemark")
	query.Set("f", "json")
	parsed.RawQuery = query.Encode()
	requestWidget := widget
	requestWidget.Options = map[string]string{}
	response, err := fetchWidgetResponse(ctx, requestWidget, parsed.String())
	if err != nil {
		return WidgetData{}, err
	}
	var result struct {
		Response struct {
			Status     string `json:"status"`
			NowPlaying struct {
				Entry json.RawMessage `json:"entry"`
			} `json:"nowPlaying"`
		} `json:"subsonic-response"`
	}
	if err := decodeMediaAdapterJSON(response, &result); err != nil {
		return WidgetData{}, errors.New("Navidrome response must be JSON")
	}
	if result.Response.Status != "ok" {
		return WidgetData{}, errors.New("Navidrome Subsonic API request failed")
	}
	entries, err := navidromeEntries(result.Response.NowPlaying.Entry)
	if err != nil {
		return WidgetData{}, errors.New("Navidrome now-playing response is invalid")
	}
	values := map[string]any{"nowPlaying": len(entries)}
	if len(entries) > 0 {
		values["track"] = entries[0]["title"]
		values["artist"] = entries[0]["artist"]
		values["album"] = entries[0]["album"]
	}
	return widgetDataFromRoot(values, widget.Fields, nil), nil
}

func mediaAdapterRootURL(widget WidgetConfig) (*url.URL, error) {
	root, err := url.Parse(strings.TrimSpace(widget.Options["endpoint"]))
	if err != nil || root.Host == "" || root.User != nil ||
		(root.Scheme != "http" && root.Scheme != "https") {
		return nil, errors.New("invalid endpoint")
	}
	root.RawQuery = ""
	root.Fragment = ""
	return root, nil
}

func mediaAdapterURL(root *url.URL, path string) string {
	endpoint := *root
	endpoint.Path = strings.TrimRight(endpoint.Path, "/") + path
	endpoint.RawPath = ""
	endpoint.RawQuery = ""
	endpoint.Fragment = ""
	return endpoint.String()
}

func decodeMediaAdapterJSON(body []byte, target any) error {
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.UseNumber()
	return decoder.Decode(target)
}

func mediaAdapterRequest(ctx context.Context, widget WidgetConfig, method, endpoint, contentType string, body []byte, headers http.Header) ([]byte, error) {
	var requestBody io.Reader
	if body != nil {
		requestBody = bytes.NewReader(body)
	}
	request, err := http.NewRequestWithContext(ctx, method, endpoint, requestBody)
	if err != nil {
		return nil, errors.New("Could not create widget API request")
	}
	request.Header.Set("Accept", "application/json")
	if contentType != "" {
		request.Header.Set("Content-Type", contentType)
	}
	for name, values := range headers {
		for _, value := range values {
			request.Header.Add(name, value)
		}
	}
	if widget.Options["username"] != "" {
		request.SetBasicAuth(widget.Options["username"], widget.Options["password"])
	}
	client := &http.Client{Timeout: 8 * time.Second, CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
		return http.ErrUseLastResponse
	}}
	response, err := client.Do(request)
	if err != nil {
		return nil, fmt.Errorf("Could not connect to %s", widget.Name)
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return nil, fmt.Errorf("%s returned HTTP %d", widget.Name, response.StatusCode)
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

func komgaAdapterCall(ctx context.Context, widget WidgetConfig, endpoint, method string, body []byte) ([]byte, error) {
	if widget.Options["username"] != "" {
		if method == http.MethodGet {
			return fetchWidgetResponse(ctx, widget, endpoint)
		}
		return mediaAdapterRequest(ctx, widget, method, endpoint, "application/json", body, nil)
	}
	headers := make(http.Header)
	if key := widget.Options["password"]; key != "" {
		headers.Set("X-API-Key", key)
	}
	return mediaAdapterRequest(ctx, widget, method, endpoint, "application/json", body, headers)
}

func komgaAdapterTotalElements(body []byte, metric string) (int64, error) {
	var result map[string]any
	if err := decodeMediaAdapterJSON(body, &result); err != nil {
		return 0, fmt.Errorf("Komga %s response must be JSON", metric)
	}
	total, err := numericFloat(result["totalElements"])
	if err != nil {
		return 0, fmt.Errorf("Komga %s response did not contain a valid totalElements value", metric)
	}
	return int64(total), nil
}

func navidromeEntries(raw json.RawMessage) ([]map[string]any, error) {
	if len(raw) == 0 || bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		return nil, nil
	}
	var entries []map[string]any
	if err := decodeMediaAdapterJSON(raw, &entries); err == nil {
		return entries, nil
	}
	var entry map[string]any
	if err := decodeMediaAdapterJSON(raw, &entry); err != nil {
		return nil, err
	}
	return []map[string]any{entry}, nil
}

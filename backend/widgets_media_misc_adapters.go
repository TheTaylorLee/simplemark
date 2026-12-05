package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
)

func init() {
	registerWidgetAdapter(WidgetDefinition{
		Type:     "atsumeru",
		Name:     "Atsumeru",
		Category: "Media",
		Options: []WidgetOption{
			{Name: "endpoint", Label: "Atsumeru URL", Type: "url", Required: true},
			{Name: "username", Label: "Username", Type: "text", Required: true},
			{Name: "password", Label: "Password", Type: "password", Required: true, Secret: true},
		},
		DefaultFields: []WidgetField{
			{Label: "Series", Path: "series"},
			{Label: "Archives", Path: "archives"},
			{Label: "Chapters", Path: "chapters"},
			{Label: "Categories", Path: "categories"},
		},
		FieldHelp: "Shows the server's total series, archives, chapters, and categories.",
	}, fetchAtsumeruWidgetData)

	registerWidgetAdapter(WidgetDefinition{
		Type:     "booklore",
		Name:     "Booklore",
		Category: "Media",
		Options: []WidgetOption{
			{Name: "endpoint", Label: "Booklore URL", Type: "url", Required: true},
			{Name: "username", Label: "Username", Type: "text", Required: true},
			{Name: "password", Label: "Password", Type: "password", Required: true, Secret: true},
		},
		DefaultFields: []WidgetField{
			{Label: "Libraries", Path: "libraries"},
			{Label: "Books", Path: "books"},
			{Label: "Reading", Path: "reading"},
			{Label: "Finished", Path: "finished"},
		},
		FieldHelp: "Authenticates to Booklore and shows libraries, books, currently reading, and finished counts.",
	}, fetchBookloreWidgetData)

	registerWidgetAdapter(WidgetDefinition{
		Type:     "calibre-web",
		Name:     "Calibre-Web",
		Category: "Media",
		Options: []WidgetOption{
			{Name: "endpoint", Label: "Calibre-Web URL", Type: "url", Required: true},
			{Name: "username", Label: "Username", Type: "text"},
			{Name: "password", Label: "Password", Type: "password", Secret: true},
		},
		DefaultFields: []WidgetField{
			{Label: "Books", Path: "books"},
			{Label: "Authors", Path: "authors"},
			{Label: "Categories", Path: "categories"},
			{Label: "Series", Path: "series"},
		},
		FieldHelp: "Requires Calibre-Web 0.6.21 or newer. Credentials are optional for public OPDS stats.",
	}, fetchCalibreWebWidgetData)

	registerWidgetAdapter(WidgetDefinition{
		Type:     "filebrowser",
		Name:     "Filebrowser",
		Category: "Storage",
		Options: []WidgetOption{
			{Name: "endpoint", Label: "Filebrowser URL", Type: "url", Required: true},
			{Name: "username", Label: "Username", Type: "text", Required: true},
			{Name: "password", Label: "Password", Type: "password", Secret: true},
			{Name: "authHeader", Label: "Proxy authentication header (optional)", Type: "text"},
		},
		DefaultFields: []WidgetField{
			{Label: "Available", Path: "available"},
			{Label: "Used", Path: "used"},
			{Label: "Total", Path: "total"},
		},
		FieldHelp: "With proxy-header authentication, set the header name and use the username as the header value.",
	}, fetchFilebrowserWidgetData)

	registerWidgetAdapter(WidgetDefinition{
		Type:     "hdhomerun",
		Name:     "HDHomeRun",
		Category: "Media",
		Options: []WidgetOption{
			{Name: "endpoint", Label: "HDHomeRun device URL", Type: "url", Required: true},
			{Name: "tuner", Label: "Tuner index", Type: "number"},
		},
		DefaultFields: []WidgetField{
			{Label: "Channels", Path: "channels"},
			{Label: "HD channels", Path: "hd"},
		},
		FieldHelp: "Available fields: channels, hd, tunerCount, channelNumber, channelNetwork, signalStrength, signalQuality, symbolQuality, networkRate, and clientIP.",
	}, fetchHDHomeRunWidgetData)

	registerWidgetAdapter(WidgetDefinition{
		Type:     "channelsdvrserver",
		Name:     "Channels DVR Server",
		Category: "Media",
		Options: []WidgetOption{
			{Name: "endpoint", Label: "Channels DVR Server URL", Type: "url", Required: true},
		},
		DefaultFields: []WidgetField{
			{Label: "Shows", Path: "shows"},
			{Label: "Recordings", Path: "recordings"},
			{Label: "Scheduled", Path: "scheduled"},
			{Label: "Passes", Path: "passes"},
		},
		FieldHelp: "Shows counts for series, recordings, scheduled jobs, and recording passes.",
	}, fetchChannelsDVRWidgetData)

	registerWidgetAdapter(WidgetDefinition{
		Type:     "kopia",
		Name:     "Kopia",
		Category: "Storage",
		Options: []WidgetOption{
			{Name: "endpoint", Label: "Kopia URL", Type: "url", Required: true},
			{Name: "username", Label: "Username", Type: "text", Required: true},
			{Name: "password", Label: "Password", Type: "password", Required: true, Secret: true},
			{Name: "snapshotHost", Label: "Snapshot host (optional)", Type: "text"},
			{Name: "snapshotPath", Label: "Snapshot path (optional)", Type: "text"},
		},
		DefaultFields: []WidgetField{
			{Label: "Size", Path: "size"},
			{Label: "Last run", Path: "lastrun"},
			{Label: "Next run", Path: "nextrun"},
		},
		FieldHelp: "Optionally filter the backup source by snapshot host or path. Backup health and run outcomes are omitted.",
	}, fetchKopiaWidgetData)
}

func fetchAtsumeruWidgetData(ctx context.Context, widget WidgetConfig) (WidgetData, error) {
	apiRoot, err := widgetAdapterRootURL(widget)
	if err != nil {
		return WidgetData{}, errors.New("Atsumeru API endpoint is invalid")
	}
	requestURL, err := widgetMiscURL(apiRoot, "/api/server/info")
	if err != nil {
		return WidgetData{}, errors.New("Atsumeru API endpoint is invalid")
	}
	body, err := widgetMiscRequest(ctx, widget, http.MethodGet, requestURL, nil, http.Header{
		"Authorization": []string{basicWidgetAuthorization(widget.Options["username"], widget.Options["password"])},
	})
	if err != nil {
		return WidgetData{}, err
	}
	var response struct {
		Stats map[string]any `json:"stats"`
	}
	if err := decodeWidgetAdapterJSON(body, &response); err != nil {
		return WidgetData{}, errors.New("Atsumeru server info response must be valid JSON")
	}
	root := map[string]any{
		"series":     response.Stats["total_series"],
		"archives":   response.Stats["total_archives"],
		"chapters":   response.Stats["total_chapters"],
		"categories": response.Stats["total_categories"],
	}
	return widgetDataFromRoot(root, widget.Fields, nil), nil
}

func fetchBookloreWidgetData(ctx context.Context, widget WidgetConfig) (WidgetData, error) {
	apiRoot, err := widgetAdapterRootURL(widget)
	if err != nil {
		return WidgetData{}, errors.New("Booklore API endpoint is invalid")
	}
	loginURL, err := widgetMiscURL(apiRoot, "/api/v1/auth/login")
	if err != nil {
		return WidgetData{}, errors.New("Booklore API endpoint is invalid")
	}
	loginBody, err := json.Marshal(map[string]string{
		"username": widget.Options["username"],
		"password": widget.Options["password"],
	})
	if err != nil {
		return WidgetData{}, errors.New("Could not create Booklore login request")
	}
	loginResponse, err := widgetMiscRequest(ctx, widget, http.MethodPost, loginURL, loginBody, http.Header{
		"Content-Type": []string{"application/json"},
	})
	if err != nil {
		return WidgetData{}, err
	}
	var login struct {
		AccessToken string `json:"accessToken"`
	}
	if err := decodeWidgetAdapterJSON(loginResponse, &login); err != nil || login.AccessToken == "" {
		return WidgetData{}, errors.New("Booklore login response did not contain an access token")
	}
	headers := http.Header{"Authorization": []string{"Bearer " + login.AccessToken}}
	librariesURL, err := widgetMiscURL(apiRoot, "/api/v1/libraries")
	if err != nil {
		return WidgetData{}, errors.New("Booklore API endpoint is invalid")
	}
	librariesBody, err := widgetMiscRequest(ctx, widget, http.MethodGet, librariesURL, nil, headers)
	if err != nil {
		return WidgetData{}, err
	}
	var libraries []json.RawMessage
	if err := decodeWidgetAdapterJSON(librariesBody, &libraries); err != nil {
		return WidgetData{}, errors.New("Booklore libraries response must be valid JSON")
	}
	booksURL, err := widgetMiscURL(apiRoot, "/api/v1/books")
	if err != nil {
		return WidgetData{}, errors.New("Booklore API endpoint is invalid")
	}
	booksBody, err := widgetMiscRequest(ctx, widget, http.MethodGet, booksURL, nil, headers)
	if err != nil {
		return WidgetData{}, err
	}
	var books []struct {
		ReadStatus string `json:"readStatus"`
	}
	if err := decodeWidgetAdapterJSON(booksBody, &books); err != nil {
		return WidgetData{}, errors.New("Booklore books response must be valid JSON")
	}
	reading, finished := 0, 0
	for _, book := range books {
		switch strings.ToUpper(book.ReadStatus) {
		case "READING":
			reading++
		case "READ":
			finished++
		}
	}
	root := map[string]any{
		"libraries": len(libraries),
		"books":     len(books),
		"reading":   reading,
		"finished":  finished,
	}
	return widgetDataFromRoot(root, widget.Fields, nil), nil
}

func fetchCalibreWebWidgetData(ctx context.Context, widget WidgetConfig) (WidgetData, error) {
	apiRoot, err := widgetAdapterRootURL(widget)
	if err != nil {
		return WidgetData{}, errors.New("Calibre-Web API endpoint is invalid")
	}
	requestURL, err := widgetMiscURL(apiRoot, "/opds/stats")
	if err != nil {
		return WidgetData{}, errors.New("Calibre-Web API endpoint is invalid")
	}
	headers := http.Header(nil)
	if widget.Options["username"] != "" || widget.Options["password"] != "" {
		headers = http.Header{"Authorization": []string{
			basicWidgetAuthorization(widget.Options["username"], widget.Options["password"]),
		}}
	}
	body, err := widgetMiscRequest(ctx, widget, http.MethodGet, requestURL, nil, headers)
	if err != nil {
		return WidgetData{}, err
	}
	var response map[string]any
	if err := decodeWidgetAdapterJSON(body, &response); err != nil {
		return WidgetData{}, errors.New("Calibre-Web stats response must be valid JSON")
	}
	return widgetDataFromRoot(response, widget.Fields, nil), nil
}

func fetchFilebrowserWidgetData(ctx context.Context, widget WidgetConfig) (WidgetData, error) {
	apiRoot, err := widgetAdapterRootURL(widget)
	if err != nil {
		return WidgetData{}, errors.New("Filebrowser API endpoint is invalid")
	}
	loginURL, err := widgetMiscURL(apiRoot, "/api/login")
	if err != nil {
		return WidgetData{}, errors.New("Filebrowser API endpoint is invalid")
	}
	loginBody, err := json.Marshal(map[string]string{
		"username": widget.Options["username"],
		"password": widget.Options["password"],
	})
	if err != nil {
		return WidgetData{}, errors.New("Could not create Filebrowser login request")
	}
	loginHeaders := http.Header{"Content-Type": []string{"application/json"}}
	if authHeader := strings.TrimSpace(widget.Options["authHeader"]); authHeader != "" {
		loginHeaders.Set(authHeader, widget.Options["username"])
	}
	token, err := widgetMiscRequest(ctx, widget, http.MethodPost, loginURL, loginBody, loginHeaders)
	if err != nil {
		return WidgetData{}, err
	}
	usageURL, err := widgetMiscURL(apiRoot, "/api/usage")
	if err != nil {
		return WidgetData{}, errors.New("Filebrowser API endpoint is invalid")
	}
	body, err := widgetMiscRequest(ctx, widget, http.MethodGet, usageURL, nil, http.Header{
		"X-AUTH": []string{strings.TrimSpace(string(token))},
	})
	if err != nil {
		return WidgetData{}, err
	}
	var usage map[string]any
	if err := decodeWidgetAdapterJSON(body, &usage); err != nil {
		return WidgetData{}, errors.New("Filebrowser usage response must be valid JSON")
	}
	total, _ := numericFloat(usage["total"])
	used, _ := numericFloat(usage["used"])
	root := map[string]any{
		"available": widgetHumanBytes(total - used),
		"used":      widgetHumanBytes(used),
		"total":     widgetHumanBytes(total),
	}
	return widgetDataFromRoot(root, widget.Fields, nil), nil
}

func fetchHDHomeRunWidgetData(ctx context.Context, widget WidgetConfig) (WidgetData, error) {
	apiRoot, err := widgetAdapterRootURL(widget)
	if err != nil {
		return WidgetData{}, errors.New("HDHomeRun API endpoint is invalid")
	}
	lineupURL, err := widgetMiscURL(apiRoot, "/lineup.json")
	if err != nil {
		return WidgetData{}, errors.New("HDHomeRun API endpoint is invalid")
	}
	lineupBody, err := widgetMiscRequest(ctx, widget, http.MethodGet, lineupURL, nil, nil)
	if err != nil {
		return WidgetData{}, err
	}
	var lineup []struct {
		HD int `json:"HD"`
	}
	if err := decodeWidgetAdapterJSON(lineupBody, &lineup); err != nil {
		return WidgetData{}, errors.New("HDHomeRun lineup response must be valid JSON")
	}
	statusURL, err := widgetMiscURL(apiRoot, "/status.json")
	if err != nil {
		return WidgetData{}, errors.New("HDHomeRun API endpoint is invalid")
	}
	statusBody, err := widgetMiscRequest(ctx, widget, http.MethodGet, statusURL, nil, nil)
	if err != nil {
		return WidgetData{}, err
	}
	var tuners []map[string]any
	if err := decodeWidgetAdapterJSON(statusBody, &tuners); err != nil {
		return WidgetData{}, errors.New("HDHomeRun tuner status response must be valid JSON")
	}
	hdChannels := 0
	for _, channel := range lineup {
		if channel.HD == 1 {
			hdChannels++
		}
	}
	activeTuners := 0
	for _, tuner := range tuners {
		if tuner["VctNumber"] != nil {
			activeTuners++
		}
	}
	tunerIndex := 0
	if raw := strings.TrimSpace(widget.Options["tuner"]); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed < 0 {
			return WidgetData{}, errors.New("HDHomeRun tuner index must be a non-negative number")
		}
		tunerIndex = parsed
	}
	root := map[string]any{
		"channels":       len(lineup),
		"hd":             hdChannels,
		"tunerCount":     fmt.Sprintf("%d / %d", activeTuners, len(tuners)),
		"channelNumber":  nil,
		"channelNetwork": nil,
		"signalStrength": nil,
		"signalQuality":  nil,
		"symbolQuality":  nil,
		"networkRate":    nil,
		"clientIP":       nil,
	}
	if tunerIndex < len(tuners) {
		tuner := tuners[tunerIndex]
		root["channelNumber"] = tuner["VctNumber"]
		root["channelNetwork"] = tuner["VctName"]
		root["signalStrength"] = tuner["SignalStrengthPercent"]
		root["signalQuality"] = tuner["SignalQualityPercent"]
		root["symbolQuality"] = tuner["SymbolQualityPercent"]
		root["networkRate"] = tuner["NetworkRate"]
		root["clientIP"] = tuner["TargetIP"]
	}
	return widgetDataFromRoot(root, widget.Fields, nil), nil
}

func fetchChannelsDVRWidgetData(ctx context.Context, widget WidgetConfig) (WidgetData, error) {
	apiRoot, err := widgetAdapterRootURL(widget)
	if err != nil {
		return WidgetData{}, errors.New("Channels DVR API endpoint is invalid")
	}
	requestURL, err := widgetMiscURL(apiRoot, "/dvr")
	if err != nil {
		return WidgetData{}, errors.New("Channels DVR API endpoint is invalid")
	}
	body, err := widgetMiscRequest(ctx, widget, http.MethodGet, requestURL, nil, nil)
	if err != nil {
		return WidgetData{}, err
	}
	var response struct {
		Stats map[string]any `json:"stats"`
	}
	if err := decodeWidgetAdapterJSON(body, &response); err != nil {
		return WidgetData{}, errors.New("Channels DVR status response must be valid JSON")
	}
	root := map[string]any{
		"shows":      response.Stats["groups"],
		"recordings": response.Stats["files"],
		"scheduled":  response.Stats["jobs"],
		"passes":     response.Stats["rules"],
	}
	return widgetDataFromRoot(root, widget.Fields, nil), nil
}

func fetchKopiaWidgetData(ctx context.Context, widget WidgetConfig) (WidgetData, error) {
	apiRoot, err := widgetAdapterRootURL(widget)
	if err != nil {
		return WidgetData{}, errors.New("Kopia API endpoint is invalid")
	}
	requestURL, err := widgetMiscURL(apiRoot, "/api/v1/sources")
	if err != nil {
		return WidgetData{}, errors.New("Kopia API endpoint is invalid")
	}
	body, err := widgetMiscRequest(ctx, widget, http.MethodGet, requestURL, nil, http.Header{
		"Authorization": []string{basicWidgetAuthorization(widget.Options["username"], widget.Options["password"])},
	})
	if err != nil {
		return WidgetData{}, err
	}
	var response struct {
		Sources []struct {
			Source struct {
				Host string `json:"host"`
				Path string `json:"path"`
			} `json:"source"`
			NextSnapshotTime string `json:"nextSnapshotTime"`
			LastSnapshot     struct {
				StartTime string `json:"startTime"`
				Stats     struct {
					TotalSize int64 `json:"totalSize"`
				} `json:"stats"`
			} `json:"lastSnapshot"`
		} `json:"sources"`
	}
	if err := decodeWidgetAdapterJSON(body, &response); err != nil {
		return WidgetData{}, errors.New("Kopia sources response must be valid JSON")
	}
	selected := -1
	for index, source := range response.Sources {
		if widget.Options["snapshotHost"] != "" && source.Source.Host != widget.Options["snapshotHost"] {
			continue
		}
		if widget.Options["snapshotPath"] != "" && source.Source.Path != widget.Options["snapshotPath"] {
			continue
		}
		selected = index
		break
	}
	if selected < 0 {
		return WidgetData{}, errors.New("Kopia did not return a matching snapshot source")
	}
	source := response.Sources[selected]
	lastRun := "Not available"
	if source.LastSnapshot.StartTime != "" {
		lastRun = widgetRelativeTimestamp(source.LastSnapshot.StartTime, time.Now())
	}
	nextRun := "Not scheduled"
	if source.NextSnapshotTime != "" {
		nextRun = widgetRelativeTimestamp(source.NextSnapshotTime, time.Now())
	}
	root := map[string]any{
		"size":    widgetHumanBytes(float64(source.LastSnapshot.Stats.TotalSize)),
		"lastrun": lastRun,
		"nextrun": nextRun,
	}
	return widgetDataFromRoot(root, widget.Fields, nil), nil
}

func validWidgetHTTPHeaderName(value string) bool {
	if len(value) == 0 || len(value) > 128 {
		return false
	}
	for _, char := range value {
		if char >= 'a' && char <= 'z' || char >= 'A' && char <= 'Z' || char >= '0' && char <= '9' {
			continue
		}
		switch char {
		case '!', '#', '$', '%', '&', '\'', '*', '+', '-', '.', '^', '_', '`', '|', '~':
			continue
		default:
			return false
		}
	}
	return true
}

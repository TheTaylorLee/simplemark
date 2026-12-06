package main

import (
	"context"
	"errors"
	"net/http"
	"strings"
)

func init() {
	registerWidgetAdapter(WidgetDefinition{
		Type:     "tracearr",
		Name:     "Tracearr",
		Category: "Media",
		Options: []WidgetOption{
			{Name: "endpoint", Label: "Tracearr URL", Type: "url", Required: true},
			{Name: "api_key", Label: "API key", Type: "password", Secret: true, Required: true},
			{Name: "view", Label: "View", Type: "select", Choices: []string{"details", "summary", "both"}},
		},
		DefaultFields: []WidgetField{
			{Label: "Streams", Path: "streams"},
			{Label: "Transcodes", Path: "transcodes"},
			{Label: "Direct play", Path: "directplay"},
		},
		FieldHelp: "Shows active streams and playback counts. Bandwidth metrics are omitted.",
	}, fetchTracearrWidgetData)
}

func fetchTracearrWidgetData(ctx context.Context, widget WidgetConfig) (WidgetData, error) {
	root, err := widgetAdapterRootURL(widget)
	if err != nil {
		return WidgetData{}, errors.New("Tracearr endpoint is invalid")
	}
	root.Path = strings.TrimRight(root.Path, "/") + "/api/v1/public/streams"
	root.RawQuery = ""
	root.Fragment = ""
	body, err := widgetMiscRequest(ctx, widget, http.MethodGet, root.String(), nil, http.Header{
		"Authorization": []string{"Bearer " + widget.Options["api_key"]},
	})
	if err != nil {
		return WidgetData{}, err
	}

	var response struct {
		Data []struct {
			MediaType  string  `json:"mediaType"`
			MediaTitle string  `json:"mediaTitle"`
			ShowTitle  string  `json:"showTitle"`
			State      string  `json:"state"`
			Username   string  `json:"username"`
			ServerName string  `json:"serverName"`
			ProgressMs float64 `json:"progressMs"`
			DurationMs float64 `json:"durationMs"`
		} `json:"data"`
		Summary struct {
			Total       int `json:"total"`
			Transcodes  int `json:"transcodes"`
			DirectPlays int `json:"directPlays"`
		} `json:"summary"`
	}
	if err := decodeWidgetAdapterJSON(body, &response); err != nil {
		return WidgetData{}, errors.New("Tracearr streams response is invalid")
	}
	rootData := map[string]any{
		"streams":    response.Summary.Total,
		"transcodes": response.Summary.Transcodes,
		"directplay": response.Summary.DirectPlays,
	}
	var items []WidgetValue
	if widget.Options["view"] != "summary" {
		for _, stream := range response.Data {
			title := strings.TrimSpace(stream.MediaTitle)
			if stream.MediaType == "episode" && stream.ShowTitle != "" {
				title = strings.TrimSpace(stream.ShowTitle + " - " + title)
			}
			if title == "" {
				title = "Unknown stream"
			}
			label := strings.TrimSpace(stream.State)
			if label == "" {
				label = "Playing"
			}
			username := strings.TrimSpace(stream.Username)
			if username == "" {
				username = "Unknown user"
			}
			server := strings.TrimSpace(stream.ServerName)
			if server == "" {
				server = "Unknown server"
			}
			var progress float64
			if stream.DurationMs > 0 {
				progress = max(0, min(100, stream.ProgressMs/stream.DurationMs*100))
			}
			items = append(items, WidgetValue{
				Label: label, Value: title, Additional: username + " · " + server, Progress: progress,
			})
		}
	}
	if widget.Options["view"] != "summary" && widget.Options["view"] != "both" {
		return WidgetData{Items: items, Layout: "tracearr-streams"}, nil
	}
	data := widgetDataFromRoot(rootData, widget.Fields, items)
	data.Layout = "tracearr-streams"
	return data, nil
}

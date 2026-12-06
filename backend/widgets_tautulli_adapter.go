package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
)

func init() {
	registerWidgetAdapter(WidgetDefinition{
		Type:     "plex-tautulli",
		Name:     "Plex & Tautulli",
		Category: "Media",
		Options: []WidgetOption{
			{Name: "endpoint", Label: "Tautulli URL", Type: "url", Required: true},
			{Name: "api_key", Label: "Tautulli API key", Type: "password", Required: true, Secret: true},
			{Name: "show_user", Label: "Include user names", Type: "checkbox", Default: "false"},
			{Name: "show_episode_number", Label: "Include episode numbers", Type: "checkbox", Default: "false"},
			{Name: "expand_one_stream_to_two_rows", Label: "Expand a single stream to two rows", Type: "checkbox", Default: "true"},
		},
		DefaultFields: []WidgetField{
			{Label: "Active streams", Path: "activeStreams"},
		},
		FieldHelp: "Shows active Plex playback sessions from Tautulli. Optional controls reveal usernames and episode numbers.",
	}, fetchTautulliWidgetData)
}

func fetchTautulliWidgetData(ctx context.Context, widget WidgetConfig) (WidgetData, error) {
	root, err := widgetAdapterRootURL(widget)
	if err != nil {
		return WidgetData{}, errors.New("Tautulli API endpoint is invalid")
	}
	key := strings.TrimSpace(widget.Options["api_key"])
	if key == "" {
		return WidgetData{}, errors.New("Tautulli API key is required")
	}
	endpoint, err := widgetMiscURL(root, "/api/v2")
	if err != nil {
		return WidgetData{}, errors.New("Tautulli API endpoint is invalid")
	}
	parsed, err := url.Parse(endpoint)
	if err != nil {
		return WidgetData{}, errors.New("Tautulli API endpoint is invalid")
	}
	query := parsed.Query()
	query.Set("apikey", key)
	query.Set("cmd", "get_activity")
	parsed.RawQuery = query.Encode()
	body, err := widgetMiscRequest(ctx, widget, http.MethodGet, parsed.String(), nil, nil)
	if err != nil {
		return WidgetData{}, err
	}
	var response struct {
		Response struct {
			Result string `json:"result"`
			Data   struct {
				Sessions []struct {
					SessionKey       string `json:"session_key"`
					MediaType        string `json:"media_type"`
					ParentMediaIndex int    `json:"parent_media_index"`
					MediaIndex       int    `json:"media_index"`
					Title            string `json:"title"`
					GrandparentTitle string `json:"grandparent_title"`
					FullTitle        string `json:"full_title"`
					FriendlyName     string `json:"friendly_name"`
					State            string `json:"state"`
					ViewOffset       int64  `json:"view_offset"`
					Duration         int64  `json:"duration"`
					ProgressPercent  int    `json:"progress_percent"`
				} `json:"sessions"`
			} `json:"data"`
		} `json:"response"`
	}
	if err := decodeWidgetAdapterJSON(body, &response); err != nil || response.Response.Result != "success" {
		return WidgetData{}, errors.New("Tautulli activity response was unsuccessful")
	}
	showUser := optionBool(widget, "show_user", false)
	showEpisode := optionBool(widget, "show_episode_number", false)
	expandSingle := optionBool(widget, "expand_one_stream_to_two_rows", true)
	items := make([]WidgetValue, 0, len(response.Response.Data.Sessions))
	for _, session := range response.Response.Data.Sessions {
		title := strings.TrimSpace(session.FullTitle)
		if session.MediaType == "episode" && showEpisode {
			title = fmt.Sprintf("%s: S%02dE%02d - %s", session.GrandparentTitle, session.ParentMediaIndex, session.MediaIndex, session.Title)
		}
		if title == "" {
			title = session.Title
		}
		if showUser && session.FriendlyName != "" {
			title += " (" + session.FriendlyName + ")"
		}
		if title == "" {
			title = "Unknown media"
		}
		state := session.State
		if state == "" {
			state = "playing"
		}
		item := WidgetValue{
			Label: title,
			Value: fmt.Sprintf("%s · %d%% · %s", state, session.ProgressPercent, tautulliPlaybackPosition(session.ViewOffset, session.Duration)),
		}
		if expandSingle && len(response.Response.Data.Sessions) == 1 {
			item.Progress = float64(session.ProgressPercent)
			item.Position = formatTautulliMilliseconds(session.ViewOffset)
			item.Duration = formatTautulliMilliseconds(session.Duration)
			item.Additional = state
		}
		items = append(items, item)
	}
	fields := map[string]any{"activeStreams": len(items)}
	data := widgetDataFromRoot(fields, widget.Fields, items)
	if expandSingle && len(items) == 1 {
		data.Layout = "expanded-stream"
	}
	return data, nil
}

func tautulliPlaybackPosition(offset, duration int64) string {
	return formatTautulliMilliseconds(offset) + " / " + formatTautulliMilliseconds(duration)
}

func formatTautulliMilliseconds(milliseconds int64) string {
	seconds := milliseconds / 1000
	hours := seconds / 3600
	minutes := (seconds % 3600) / 60
	seconds %= 60
	if hours > 0 {
		return fmt.Sprintf("%d:%02d:%02d", hours, minutes, seconds)
	}
	return fmt.Sprintf("%02d:%02d", minutes, seconds)
}

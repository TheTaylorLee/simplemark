package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
)

func init() {
	registerWidgetAdapter(WidgetDefinition{
		Type:     "bookorbit",
		Name:     "BookOrbit",
		Category: "Media",
		Options: []WidgetOption{
			{Name: "endpoint", Label: "BookOrbit URL", Type: "url", Required: true},
			{Name: "key", Label: "API key (optional)", Type: "password", Secret: true},
			{Name: "username", Label: "Username (optional)", Type: "text"},
			{Name: "password", Label: "Password (optional)", Type: "password", Secret: true},
		},
		DefaultFields: []WidgetField{
			{Label: "Books", Path: "books"},
			{Label: "Authors", Path: "authors"},
			{Label: "Reading", Path: "reading"},
			{Label: "Finished", Path: "finished"},
		},
		FieldHelp: "Available fields: books, authors, series, storage, reading, and finished. API key authentication requires BookOrbit 3.8.0 or newer.",
	}, fetchBookOrbitWidgetData)
}

func fetchBookOrbitWidgetData(ctx context.Context, widget WidgetConfig) (WidgetData, error) {
	root, err := widgetAdapterRootURL(widget)
	if err != nil {
		return WidgetData{}, errors.New("BookOrbit API endpoint is invalid")
	}
	key := strings.TrimSpace(widget.Options["key"])
	username, password := widget.Options["username"], widget.Options["password"]
	if key == "" && (username == "" || password == "") {
		return WidgetData{}, errors.New("BookOrbit API key or both username and password are required")
	}
	headers := make(http.Header)
	if key != "" {
		headers.Set("X-API-Key", key)
	} else {
		loginURL, err := widgetMiscURL(root, "/api/v1/auth/login")
		if err != nil {
			return WidgetData{}, errors.New("BookOrbit API endpoint is invalid")
		}
		loginBody, err := json.Marshal(map[string]string{
			"username": username, "password": password, "clientKind": "native", "deviceLabel": "Simplemark",
		})
		if err != nil {
			return WidgetData{}, errors.New("Could not create BookOrbit login request")
		}
		loginResponse, err := widgetMiscRequest(ctx, widget, http.MethodPost, loginURL, loginBody,
			http.Header{"Content-Type": []string{"application/json"}})
		if err != nil {
			return WidgetData{}, err
		}
		var login struct {
			AccessToken string `json:"accessToken"`
		}
		if err := decodeWidgetAdapterJSON(loginResponse, &login); err != nil || login.AccessToken == "" {
			return WidgetData{}, errors.New("BookOrbit login response did not contain an access token")
		}
		headers.Set("Authorization", "Bearer "+login.AccessToken)
	}
	libraryURL, err := widgetMiscURL(root, "/api/v1/statistics/summary")
	if err != nil {
		return WidgetData{}, errors.New("BookOrbit API endpoint is invalid")
	}
	libraryBody, err := widgetMiscRequest(ctx, widget, http.MethodGet, libraryURL, nil, headers)
	if err != nil {
		return WidgetData{}, err
	}
	var library map[string]any
	if err := decodeWidgetAdapterJSON(libraryBody, &library); err != nil {
		return WidgetData{}, errors.New("BookOrbit library statistics must be valid JSON")
	}
	readingURL, err := widgetMiscURL(root, "/api/v1/user-statistics/summary")
	if err != nil {
		return WidgetData{}, errors.New("BookOrbit API endpoint is invalid")
	}
	readingBody, err := widgetMiscRequest(ctx, widget, http.MethodGet, readingURL, nil, headers)
	if err != nil {
		return WidgetData{}, err
	}
	var reading map[string]any
	if err := decodeWidgetAdapterJSON(readingBody, &reading); err != nil {
		return WidgetData{}, errors.New("BookOrbit reading statistics must be valid JSON")
	}
	values := map[string]any{
		"books": library["totalBooks"], "authors": library["totalAuthors"],
		"series": library["totalSeries"], "storage": library["totalStorageBytes"],
		"reading": reading["inProgressBooks"], "finished": reading["completedBooks"],
	}
	return widgetDataFromRoot(values, widget.Fields, nil), nil
}

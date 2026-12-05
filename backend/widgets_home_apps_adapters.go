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

func init() {
	registerWidgetAdapter(WidgetDefinition{
		Type:     "homebox",
		Name:     "HomeBox",
		Category: "Home",
		Options: []WidgetOption{
			{Name: "endpoint", Label: "HomeBox URL", Type: "url", Required: true},
			{Name: "username", Label: "Username", Type: "text", Required: true},
			{Name: "password", Label: "Password", Type: "password", Required: true, Secret: true},
		},
		DefaultFields: []WidgetField{
			{Label: "Items", Path: "items"},
			{Label: "Locations", Path: "locations"},
			{Label: "Total value", Path: "totalValue"},
		},
		FieldHelp: "Available fields: items, totalWithWarranty, locations, labels, users, and totalValue.",
	}, fetchHomeboxAdapterData)

	registerWidgetAdapter(WidgetDefinition{
		Type:     "wallos",
		Name:     "Wallos",
		Category: "Finance",
		Options: []WidgetOption{
			{Name: "endpoint", Label: "Wallos URL", Type: "url", Required: true},
			{Name: "api_key", Label: "API key", Type: "password", Required: true, Secret: true},
		},
		DefaultFields: []WidgetField{
			{Label: "Active subscriptions", Path: "activeSubscriptions"},
			{Label: "Next renewal", Path: "nextRenewingSubscription"},
			{Label: "This month", Path: "thisMonthlyCost"},
			{Label: "Next month", Path: "nextMonthlyCost"},
		},
		FieldHelp: "Available fields: activeSubscriptions, nextRenewingSubscription, previousMonthlyCost, thisMonthlyCost, and nextMonthlyCost.",
	}, fetchWallosAdapterData)
}

func fetchHomeboxAdapterData(ctx context.Context, widget WidgetConfig) (WidgetData, error) {
	apiRoot, err := widgetAdapterRootURL(widget)
	if err != nil {
		return WidgetData{}, errors.New("HomeBox API endpoint is invalid")
	}

	loginValues := url.Values{
		"username": {widget.Options["username"]},
		"password": {widget.Options["password"]},
	}
	loginURL := widgetAdapterURL(apiRoot, "/api/v1/users/login")
	loginBody, err := homeboxAdapterRequest(ctx, http.MethodPost, loginURL, "", "application/x-www-form-urlencoded", strings.NewReader(loginValues.Encode()))
	if err != nil {
		return WidgetData{}, err
	}
	var loginResponse struct {
		Token string `json:"token"`
	}
	if err := decodeWidgetAdapterJSON(loginBody, &loginResponse); err != nil {
		return WidgetData{}, errors.New("HomeBox login response must be JSON")
	}
	if loginResponse.Token == "" {
		return WidgetData{}, errors.New("HomeBox login response did not contain a token")
	}

	statsBody, err := homeboxAdapterRequest(ctx, http.MethodGet, widgetAdapterURL(apiRoot, "/api/v1/groups/statistics"), loginResponse.Token, "", nil)
	if err != nil {
		return WidgetData{}, err
	}
	var stats map[string]any
	if err := decodeWidgetAdapterJSON(statsBody, &stats); err != nil {
		return WidgetData{}, errors.New("HomeBox statistics response must be JSON")
	}
	groupsBody, err := homeboxAdapterRequest(ctx, http.MethodGet, widgetAdapterURL(apiRoot, "/api/v1/groups"), loginResponse.Token, "", nil)
	if err != nil {
		return WidgetData{}, err
	}
	var group map[string]any
	if err := decodeWidgetAdapterJSON(groupsBody, &group); err != nil {
		return WidgetData{}, errors.New("HomeBox groups response must be JSON")
	}

	root := map[string]any{
		"items":             homeboxNumericMetric(stats["totalItems"]),
		"locations":         homeboxNumericMetric(stats["totalLocations"]),
		"labels":            homeboxNumericMetric(stats["totalLabels"]),
		"totalWithWarranty": homeboxNumericMetric(stats["totalWithWarranty"]),
		"totalValue":        homeboxNumericMetric(stats["totalItemPrice"]),
		"users":             homeboxNumericMetric(stats["totalUsers"]),
		"currencyCode":      group["currency"],
	}
	return widgetDataFromRoot(root, widget.Fields, nil), nil
}

func fetchWallosAdapterData(ctx context.Context, widget WidgetConfig) (WidgetData, error) {
	apiRoot, err := widgetAdapterRootURL(widget)
	if err != nil {
		return WidgetData{}, errors.New("Wallos API endpoint is invalid")
	}

	root := make(map[string]any, 5)
	needsSubscriptions := widgetAdapterHasField(widget.Fields, "activeSubscriptions") ||
		widgetAdapterHasField(widget.Fields, "nextRenewingSubscription")
	if needsSubscriptions {
		query := url.Values{"state": {"0"}, "sort": {"next_payment"}}
		response, err := fetchWallosEndpoint(ctx, widget, apiRoot, "subscriptions/get_subscriptions.php", query)
		if err != nil {
			return WidgetData{}, err
		}
		var result struct {
			Subscriptions []struct {
				Name string `json:"name"`
			} `json:"subscriptions"`
		}
		if err := decodeWidgetAdapterJSON(response, &result); err != nil {
			return WidgetData{}, errors.New("Wallos subscriptions response must be JSON")
		}
		root["activeSubscriptions"] = len(result.Subscriptions)
		if len(result.Subscriptions) > 0 {
			root["nextRenewingSubscription"] = result.Subscriptions[0].Name
		}
	}

	now := time.Now()
	for _, field := range widget.Fields {
		offset := 0
		switch field.Path {
		case "previousMonthlyCost":
			offset = -1
		case "thisMonthlyCost":
			offset = 0
		case "nextMonthlyCost":
			offset = 1
		default:
			continue
		}
		monthDate := time.Date(now.Year(), now.Month()+time.Month(offset), 1, 0, 0, 0, 0, now.Location())
		query := url.Values{
			"month": {fmt.Sprint(int(monthDate.Month()))},
			"year":  {fmt.Sprint(monthDate.Year())},
		}
		response, err := fetchWallosEndpoint(ctx, widget, apiRoot, "subscriptions/get_monthly_cost.php", query)
		if err != nil {
			return WidgetData{}, err
		}
		var result struct {
			LocalizedMonthlyCost any `json:"localized_monthly_cost"`
		}
		if err := decodeWidgetAdapterJSON(response, &result); err != nil {
			return WidgetData{}, errors.New("Wallos monthly cost response must be JSON")
		}
		root[field.Path] = result.LocalizedMonthlyCost
	}

	return widgetDataFromRoot(root, widget.Fields, nil), nil
}

func fetchWallosEndpoint(ctx context.Context, widget WidgetConfig, apiRoot *url.URL, path string, query url.Values) ([]byte, error) {
	endpoint := widgetAdapterURL(apiRoot, "/api/"+path)
	parsed, err := url.Parse(endpoint)
	if err != nil {
		return nil, errors.New("Wallos API endpoint is invalid")
	}
	query.Set("api_key", widget.Options["api_key"])
	parsed.RawQuery = query.Encode()
	requestWidget := widget
	requestWidget.Options = make(map[string]string, len(widget.Options))
	for key, value := range widget.Options {
		if key != "api_key" {
			requestWidget.Options[key] = value
		}
	}
	return fetchWidgetResponse(ctx, requestWidget, parsed.String())
}

func homeboxAdapterRequest(ctx context.Context, method, endpoint, token, contentType string, body io.Reader) ([]byte, error) {
	request, err := http.NewRequestWithContext(ctx, method, endpoint, body)
	if err != nil {
		return nil, errors.New("Could not create HomeBox API request")
	}
	request.Header.Set("Accept", "application/json")
	if contentType != "" {
		request.Header.Set("Content-Type", contentType)
	}
	if token != "" {
		request.Header.Set("Authorization", token)
	}

	client := &http.Client{
		Timeout: 8 * time.Second,
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	response, err := client.Do(request)
	if err != nil {
		return nil, errors.New("Could not connect to HomeBox")
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return nil, fmt.Errorf("HomeBox returned HTTP %d", response.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, maxWidgetResponseBytes+1))
	if err != nil {
		return nil, errors.New("Could not read a response from HomeBox")
	}
	if len(data) > maxWidgetResponseBytes {
		return nil, errors.New("Widget API response is too large")
	}
	return data, nil
}

func widgetAdapterRootURL(widget WidgetConfig) (*url.URL, error) {
	root, err := url.Parse(strings.TrimRight(widget.Options["endpoint"], "/"))
	if err != nil || root.Host == "" || (root.Scheme != "http" && root.Scheme != "https") {
		return nil, errors.New("invalid endpoint")
	}
	root.RawQuery = ""
	root.Fragment = ""
	return root, nil
}

func widgetAdapterURL(root *url.URL, path string) string {
	result := *root
	result.Path = strings.TrimRight(result.Path, "/") + path
	result.RawPath = ""
	result.RawQuery = ""
	result.Fragment = ""
	return result.String()
}

func decodeWidgetAdapterJSON(body []byte, target any) error {
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.UseNumber()
	return decoder.Decode(target)
}

func homeboxNumericMetric(value any) any {
	number, err := numericFloat(value)
	if err != nil || math.IsNaN(number) || math.IsInf(number, 0) {
		return value
	}
	return number
}

func widgetAdapterHasField(fields []WidgetField, path string) bool {
	for _, field := range fields {
		if field.Path == path {
			return true
		}
	}
	return false
}

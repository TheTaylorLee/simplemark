package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

func init() {
	registerWidgetAdapter(WidgetDefinition{
		Type:     "arcane",
		Name:     "Arcane",
		Category: "Containers",
		Options: []WidgetOption{
			{Name: "endpoint", Label: "Arcane URL", Type: "url", Required: true},
			{Name: "environment", Label: "Environment ID", Type: "text", Default: "0"},
			{Name: "key", Label: "API key", Type: "password", Required: true, Secret: true},
			{Name: "api_version", Label: "Arcane API version", Type: "select", Default: "1", Choices: []string{"1", "2"}},
		},
		DefaultFields: []WidgetField{
			{Label: "Running", Path: "running"},
			{Label: "Stopped", Path: "stopped"},
			{Label: "Total", Path: "total"},
			{Label: "Image updates", Path: "image_updates"},
		},
		FieldHelp: "Shows container and image counts. Environment ID defaults to 0; API version defaults to 1. Use version 2 for Arcane v3.0.0 and newer.",
	}, fetchArcaneWidgetData)

	registerWidgetAdapter(WidgetDefinition{
		Type:     "backrest",
		Name:     "Backrest",
		Category: "System",
		Options: []WidgetOption{
			{Name: "endpoint", Label: "Backrest URL", Type: "url", Required: true},
			{Name: "username", Label: "Username (optional)", Type: "text"},
			{Name: "password", Label: "Password (optional)", Type: "password", Secret: true},
		},
		DefaultFields: []WidgetField{
			{Label: "Backup plans", Path: "num_plans"},
			{Label: "Successful backups (30 days)", Path: "num_success_30"},
			{Label: "Bytes added (30 days)", Path: "bytes_added_30"},
		},
		FieldHelp: "Shows backup plan count, successful backups, and bytes added. Backup failure and health monitoring are omitted.",
	}, fetchBackrestWidgetData)

	registerWidgetAdapter(WidgetDefinition{
		Type:     "coin-market-cap",
		Name:     "Coin Market Cap",
		Category: "Finance",
		Options: []WidgetOption{
			{Name: "symbol", Label: "Cryptocurrency symbol", Type: "text", Required: true},
			{Name: "key", Label: "CoinMarketCap API key", Type: "password", Required: true, Secret: true},
			{Name: "currency", Label: "Currency (optional)", Type: "text"},
			{Name: "interval", Label: "Change interval", Type: "select", Choices: []string{"1h", "24h", "7d", "30d"}},
		},
		DefaultFields: []WidgetField{
			{Label: "Price", Path: "price"},
			{Label: "Change", Path: "change"},
			{Label: "Market cap", Path: "market_cap"},
			{Label: "Volume", Path: "volume"},
		},
		FieldHelp: "Shows the selected cryptocurrency quote in one currency. Change interval defaults to 24h.",
	}, fetchCoinMarketCapWidgetData)
}

func fetchArcaneWidgetData(ctx context.Context, widget WidgetConfig) (WidgetData, error) {
	root, err := widgetAdapterRootURL(widget)
	if err != nil {
		return WidgetData{}, errors.New("Arcane API endpoint is invalid")
	}
	environment := strings.TrimSpace(widget.Options["environment"])
	if environment == "" {
		environment = "0"
	}
	if strings.TrimSpace(widget.Options["key"]) == "" {
		return WidgetData{}, errors.New("Arcane API key is required")
	}
	version := strings.TrimSpace(widget.Options["api_version"])
	if version == "" {
		version = "1"
	}
	prefix := "/api/environments"
	if version == "2" {
		prefix = "/api/agents"
	} else {
		version = "1"
	}
	headers := http.Header{"X-API-Key": []string{widget.Options["key"]}}
	load := func(resource string) (map[string]any, error) {
		endpoint, err := widgetMiscPathURL(root, prefix, environment, "/"+resource)
		if err != nil {
			return nil, errors.New("Arcane API endpoint is invalid")
		}
		body, err := widgetMiscRequest(ctx, widget, http.MethodGet, endpoint, nil, headers)
		if err != nil {
			return nil, err
		}
		var response map[string]any
		if err := decodeWidgetAdapterJSON(body, &response); err != nil {
			return nil, errors.New("Arcane response must be valid JSON")
		}
		if data, ok := response["data"].(map[string]any); ok {
			return data, nil
		}
		return response, nil
	}
	var containersPath, imagesPath, updatesPath string
	if version == "2" {
		containersPath, imagesPath, updatesPath = "containers/counts", "images/counts", "images/updates/summary"
	} else {
		containersPath, imagesPath, updatesPath = "containers/counts", "images/counts", "image-updates/summary"
	}
	containers, err := load(containersPath)
	if err != nil {
		return WidgetData{}, err
	}
	images, err := load(imagesPath)
	if err != nil {
		return WidgetData{}, err
	}
	updates, err := load(updatesPath)
	if err != nil {
		return WidgetData{}, err
	}
	values := map[string]any{
		"running":       containers["runningContainers"],
		"stopped":       containers["stoppedContainers"],
		"total":         containers["totalContainers"],
		"images":        images["totalImages"],
		"images_used":   images["imagesInuse"],
		"images_unused": images["imagesUnused"],
		"image_updates": updates["imagesWithUpdates"],
	}
	return widgetDataFromRoot(values, widget.Fields, nil), nil
}

func fetchBackrestWidgetData(ctx context.Context, widget WidgetConfig) (WidgetData, error) {
	root, err := widgetAdapterRootURL(widget)
	if err != nil {
		return WidgetData{}, errors.New("Backrest API endpoint is invalid")
	}
	endpoint, err := widgetMiscURL(root, "/v1.Backrest/GetSummaryDashboard")
	if err != nil {
		return WidgetData{}, errors.New("Backrest API endpoint is invalid")
	}
	headers := http.Header{"Content-Type": []string{"application/json"}}
	username, password := widget.Options["username"], widget.Options["password"]
	if username != "" || password != "" {
		if username == "" || password == "" {
			return WidgetData{}, errors.New("Backrest username and password must both be provided")
		}
		headers.Set("Authorization", basicWidgetAuthorization(username, password))
	}
	body, err := widgetMiscRequest(ctx, widget, http.MethodPost, endpoint, []byte(`{}`), headers)
	if err != nil {
		return WidgetData{}, err
	}
	var response struct {
		PlanSummaries []map[string]any `json:"planSummaries"`
	}
	if err := decodeWidgetAdapterJSON(body, &response); err != nil || response.PlanSummaries == nil {
		return WidgetData{}, errors.New("Backrest summary response did not contain plan summaries")
	}
	var success30, bytes30 float64
	for _, plan := range response.PlanSummaries {
		var err error
		if success, exists := plan["backupsSuccessLast30days"]; exists {
			success30, err = addNumericWidgetValue(success30, success)
			if err != nil {
				return WidgetData{}, errors.New("Backrest success count is invalid")
			}
		}
		if added, exists := plan["bytesAddedLast30days"]; exists {
			bytes30, err = addNumericWidgetValue(bytes30, added)
			if err != nil {
				return WidgetData{}, errors.New("Backrest byte count is invalid")
			}
		}
	}
	values := map[string]any{
		"num_plans": len(response.PlanSummaries), "num_success_30": success30,
		"bytes_added_30": formatWidgetInteger(bytes30),
	}
	return widgetDataFromRoot(values, widget.Fields, nil), nil
}

func addNumericWidgetValue(total float64, value any) (float64, error) {
	number, err := numericFloat(value)
	if err != nil {
		return 0, err
	}
	return total + number, nil
}

func formatWidgetInteger(value float64) string {
	return strconv.FormatFloat(value, 'f', 0, 64)
}

func fetchCoinMarketCapWidgetData(ctx context.Context, widget WidgetConfig) (WidgetData, error) {
	root, err := url.Parse("https://pro-api.coinmarketcap.com")
	if err != nil {
		return WidgetData{}, errors.New("CoinMarketCap API endpoint is invalid")
	}
	return fetchCoinMarketCapWidgetDataAtRoot(ctx, widget, root)
}

func fetchCoinMarketCapWidgetDataAtRoot(ctx context.Context, widget WidgetConfig, root *url.URL) (WidgetData, error) {
	symbol := strings.TrimSpace(widget.Options["symbol"])
	key := strings.TrimSpace(widget.Options["key"])
	if symbol == "" || key == "" {
		return WidgetData{}, errors.New("CoinMarketCap symbol and API key are required")
	}
	currency := strings.ToUpper(strings.TrimSpace(widget.Options["currency"]))
	if currency == "" {
		currency = "USD"
	}
	interval := widget.Options["interval"]
	if interval != "1h" && interval != "24h" && interval != "7d" && interval != "30d" {
		interval = "24h"
	}
	endpoint, err := widgetMiscURL(root, "/v1/cryptocurrency/quotes/latest")
	if err != nil {
		return WidgetData{}, errors.New("CoinMarketCap API endpoint is invalid")
	}
	parsed, err := url.Parse(endpoint)
	if err != nil {
		return WidgetData{}, errors.New("CoinMarketCap API endpoint is invalid")
	}
	query := parsed.Query()
	query.Set("symbol", symbol)
	query.Set("convert", currency)
	parsed.RawQuery = query.Encode()
	body, err := widgetMiscRequest(ctx, widget, http.MethodGet, parsed.String(), nil,
		http.Header{"X-CMC_PRO_API_KEY": []string{key}})
	if err != nil {
		return WidgetData{}, err
	}
	var response struct {
		Data map[string]struct {
			Symbol string `json:"symbol"`
			Quote  map[string]struct {
				Price     float64 `json:"price"`
				MarketCap float64 `json:"market_cap"`
				Volume    float64 `json:"volume_24h"`
				Change1H  float64 `json:"percent_change_1h"`
				Change24H float64 `json:"percent_change_24h"`
				Change7D  float64 `json:"percent_change_7d"`
				Change30D float64 `json:"percent_change_30d"`
			} `json:"quote"`
		} `json:"data"`
	}
	if err := decodeWidgetAdapterJSON(body, &response); err != nil {
		return WidgetData{}, errors.New("CoinMarketCap quote response must be valid JSON")
	}
	coin, ok := response.Data[symbol]
	if !ok {
		return WidgetData{}, errors.New("CoinMarketCap did not return the configured symbol")
	}
	quote, ok := coin.Quote[currency]
	if !ok {
		return WidgetData{}, errors.New("CoinMarketCap did not return the configured currency")
	}
	change := quote.Change24H
	switch interval {
	case "1h":
		change = quote.Change1H
	case "7d":
		change = quote.Change7D
	case "30d":
		change = quote.Change30D
	}
	values := map[string]any{
		"price":      fmt.Sprintf("%s %.2f", currency, quote.Price),
		"change":     fmt.Sprintf("%+.2f%%", change),
		"market_cap": fmt.Sprintf("%s %.0f", currency, quote.MarketCap),
		"volume":     fmt.Sprintf("%s %.0f", currency, quote.Volume),
	}
	return widgetDataFromRoot(values, widget.Fields, nil), nil
}

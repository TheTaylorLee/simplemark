package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strings"
	"sync"
)

func init() {
	registerWidgetAdapter(WidgetDefinition{
		Type:     "jackett",
		Name:     "Jackett",
		Category: "Media",
		Options: []WidgetOption{
			{Name: "endpoint", Label: "Jackett URL", Type: "url", Required: true},
			{Name: "key", Label: "API key", Type: "password", Required: true, Secret: true},
			{Name: "password", Label: "Admin password (optional)", Type: "password", Secret: true},
		},
		DefaultFields: []WidgetField{
			{Label: "Configured indexers", Path: "configured"},
			{Label: "Errored indexers", Path: "errored"},
		},
		FieldHelp: "Shows configured indexer and error counts.",
	}, fetchJackettWidgetData)

	registerWidgetAdapter(WidgetDefinition{
		Type:     "stash",
		Name:     "Stash",
		Category: "Media",
		Options: []WidgetOption{
			{Name: "endpoint", Label: "Stash URL", Type: "url", Required: true},
			{Name: "key", Label: "API key (optional)", Type: "password", Secret: true},
		},
		DefaultFields: []WidgetField{
			{Label: "Scenes", Path: "scene_count"},
			{Label: "Images", Path: "image_count"},
		},
		FieldHelp: "Available fields: scene_count, scenes_played, total_play_count, total_play_duration, scenes_size, scenes_duration, image_count, images_size, gallery_count, performer_count, studio_count, movie_count, tag_count, and total_o_count.",
	}, fetchStashWidgetData)

	registerWidgetAdapter(WidgetDefinition{
		Type:     "tdarr",
		Name:     "Tdarr",
		Category: "Media",
		Options: []WidgetOption{
			{Name: "endpoint", Label: "Tdarr URL", Type: "url", Required: true},
			{Name: "key", Label: "API key (optional)", Type: "password", Secret: true},
		},
		DefaultFields: []WidgetField{
			{Label: "Queue", Path: "queue"},
			{Label: "Processed", Path: "processed"},
			{Label: "Errored", Path: "errored"},
			{Label: "Space saved (GB)", Path: "saved"},
		},
		FieldHelp: "Shows queue, processed, errored, and saved-space totals.",
	}, fetchTdarrWidgetData)

	registerWidgetAdapter(WidgetDefinition{
		Type:     "xteve",
		Name:     "xTeVe",
		Category: "Media",
		Options: []WidgetOption{
			{Name: "endpoint", Label: "xTeVe URL", Type: "url", Required: true},
			{Name: "username", Label: "Username (optional)", Type: "text"},
			{Name: "password", Label: "Password (optional)", Type: "password", Secret: true},
		},
		DefaultFields: []WidgetField{
			{Label: "All streams", Path: "streams.all"},
			{Label: "Active streams", Path: "streams.active"},
			{Label: "xEPG streams", Path: "streams.xepg"},
		},
		FieldHelp: "Shows all, active, and xEPG stream counts.",
	}, fetchXTeVeWidgetData)

	registerWidgetAdapter(WidgetDefinition{
		Type:     "peanut",
		Name:     "PeaNUT",
		Category: "System",
		Options: []WidgetOption{
			{Name: "endpoint", Label: "PeaNUT URL", Type: "url", Required: true},
			{Name: "ups_name", Label: "UPS name", Type: "text"},
			{Name: "username", Label: "Username (optional)", Type: "text"},
			{Name: "password", Label: "Password (optional)", Type: "password", Secret: true},
		},
		DefaultFields: []WidgetField{
			{Label: "UPS name", Path: "upsName"},
			{Label: "Model", Path: "model"},
		},
		FieldHelp: "Shows UPS identity from the PeaNUT device API. Battery, load, and health monitoring are omitted.",
	}, fetchPeaNUTWidgetData)

	registerWidgetAdapter(WidgetDefinition{
		Type:     "stocks",
		Name:     "Stocks",
		Category: "Finance",
		Options: []WidgetOption{
			{Name: "symbol", Label: "Stock symbol", Type: "text", Default: "NASDAQ", Required: true},
			{Name: "color_percent", Label: "Show percentage gains in green and losses in red", Type: "checkbox"},
			{Name: "refresh_minutes", Label: "Refresh interval (minutes)", Type: "number", Default: "30", Min: 1, Max: 1440, Step: 1, Tooltip: "Enter 1 to 1440 minutes. Leave blank for 30 minutes."},
			{Name: "api_key", Label: "Finnhub API key", Type: "password", Required: true, Secret: true},
		},
		DefaultFields: []WidgetField{
			{Label: "Price", Path: "price"},
			{Label: "Change", Path: "change"},
			{Label: "Change percent", Path: "changePercent"},
			{Label: "US market", Path: "market"},
		},
		FieldHelp: "NASDAQ represents the Nasdaq Composite (^IXIC). Change percent shows today's change.",
	}, fetchStocksWidgetData)
}

func fetchJackettWidgetData(ctx context.Context, widget WidgetConfig) (WidgetData, error) {
	root, err := widgetAdapterRootURL(widget)
	if err != nil {
		return WidgetData{}, errors.New("Jackett API endpoint is invalid")
	}
	client := newWidgetMiscClient(nil)
	if password := widget.Options["password"]; password != "" {
		jar, err := cookiejar.New(nil)
		if err != nil {
			return WidgetData{}, errors.New("Could not create Jackett session")
		}
		client = newWidgetMiscClient(jar)
		loginURL, err := widgetMiscURL(root, "/UI/Dashboard")
		if err != nil {
			return WidgetData{}, errors.New("Jackett API endpoint is invalid")
		}
		loginBody := "password=" + url.QueryEscape(password)
		status, _, err := widgetMiscDo(ctx, client, widget, http.MethodPost, loginURL, []byte(loginBody),
			http.Header{"Content-Type": []string{"application/x-www-form-urlencoded"}})
		if err != nil {
			return WidgetData{}, err
		}
		if status != http.StatusOK {
			return WidgetData{}, fmt.Errorf("Jackett login returned HTTP %d", status)
		}
	}
	indexersURL, err := widgetMiscURL(root, "/api/v2.0/indexers")
	if err != nil {
		return WidgetData{}, errors.New("Jackett API endpoint is invalid")
	}
	parsed, err := url.Parse(indexersURL)
	if err != nil {
		return WidgetData{}, errors.New("Jackett API endpoint is invalid")
	}
	query := parsed.Query()
	query.Set("apikey", widget.Options["key"])
	query.Set("configured", "true")
	parsed.RawQuery = query.Encode()
	body, err := widgetMiscRequestWithClient(ctx, client, widget, http.MethodGet, parsed.String(), nil, nil)
	if err != nil {
		return WidgetData{}, err
	}
	var indexers []struct {
		LastError string `json:"last_error"`
	}
	if err := decodeWidgetAdapterJSON(body, &indexers); err != nil {
		return WidgetData{}, errors.New("Jackett indexer response must be a JSON array")
	}
	errored := 0
	for _, indexer := range indexers {
		if strings.TrimSpace(indexer.LastError) != "" {
			errored++
		}
	}
	rootData := map[string]any{"configured": len(indexers), "errored": errored}
	return widgetDataFromRoot(rootData, widget.Fields, nil), nil
}

func fetchStashWidgetData(ctx context.Context, widget WidgetConfig) (WidgetData, error) {
	root, err := widgetAdapterRootURL(widget)
	if err != nil {
		return WidgetData{}, errors.New("Stash API endpoint is invalid")
	}
	endpoint, err := widgetMiscURL(root, "/graphql")
	if err != nil {
		return WidgetData{}, errors.New("Stash API endpoint is invalid")
	}
	query := `{"query":"{ stats { scene_count scenes_played total_play_count total_play_duration scenes_size scenes_duration image_count images_size gallery_count performer_count studio_count movie_count tag_count total_o_count } }"}`
	headers := http.Header{"Content-Type": []string{"application/json"}}
	if key := widget.Options["key"]; key != "" {
		parsed, err := url.Parse(endpoint)
		if err != nil {
			return WidgetData{}, errors.New("Stash API endpoint is invalid")
		}
		queryParams := parsed.Query()
		queryParams.Set("apikey", key)
		parsed.RawQuery = queryParams.Encode()
		endpoint = parsed.String()
	}
	body, err := widgetMiscRequest(ctx, widget, http.MethodPost, endpoint, []byte(query), headers)
	if err != nil {
		return WidgetData{}, err
	}
	var response struct {
		Data struct {
			Stats map[string]any `json:"stats"`
		} `json:"data"`
		Errors []json.RawMessage `json:"errors"`
	}
	if err := decodeWidgetAdapterJSON(body, &response); err != nil {
		return WidgetData{}, errors.New("Stash stats response must be valid JSON")
	}
	if len(response.Errors) > 0 || response.Data.Stats == nil {
		return WidgetData{}, errors.New("Stash stats response did not contain statistics")
	}
	return widgetDataFromRoot(response.Data.Stats, widget.Fields, nil), nil
}

func fetchTdarrWidgetData(ctx context.Context, widget WidgetConfig) (WidgetData, error) {
	root, err := widgetAdapterRootURL(widget)
	if err != nil {
		return WidgetData{}, errors.New("Tdarr API endpoint is invalid")
	}
	endpoint, err := widgetMiscURL(root, "/api/v2/cruddb")
	if err != nil {
		return WidgetData{}, errors.New("Tdarr API endpoint is invalid")
	}
	body := []byte(`{"data":{"collection":"StatisticsJSONDB","mode":"getById","docID":"statistics"}}`)
	headers := http.Header{"Content-Type": []string{"application/json"}}
	if key := widget.Options["key"]; key != "" {
		headers.Set("x-api-key", key)
	}
	responseBody, err := widgetMiscRequest(ctx, widget, http.MethodPost, endpoint, body, headers)
	if err != nil {
		return WidgetData{}, err
	}
	var response map[string]any
	if err := decodeWidgetAdapterJSON(responseBody, &response); err != nil {
		return WidgetData{}, errors.New("Tdarr statistics response must be valid JSON")
	}
	count := func(name string) (float64, error) {
		for _, suffix := range []string{"ViewableCount", "Count"} {
			if value, ok := response[name+suffix]; ok {
				if number, err := numericFloat(value); err == nil && number != 0 {
					return number, nil
				}
			}
		}
		return 0, nil
	}
	queue1, err := count("table1")
	if err != nil {
		return WidgetData{}, errors.New("Tdarr queue count is invalid")
	}
	queue4, err := count("table4")
	if err != nil {
		return WidgetData{}, errors.New("Tdarr queue count is invalid")
	}
	processed2, err := count("table2")
	if err != nil {
		return WidgetData{}, errors.New("Tdarr processed count is invalid")
	}
	processed5, err := count("table5")
	if err != nil {
		return WidgetData{}, errors.New("Tdarr processed count is invalid")
	}
	errored3, err := count("table3")
	if err != nil {
		return WidgetData{}, errors.New("Tdarr error count is invalid")
	}
	errored6, err := count("table6")
	if err != nil {
		return WidgetData{}, errors.New("Tdarr error count is invalid")
	}
	savedGB := 0.0
	if value, exists := response["sizeDiff"]; exists {
		savedGB, err = numericFloat(value)
		if err != nil {
			return WidgetData{}, errors.New("Tdarr saved-space value is invalid")
		}
	}
	rootData := map[string]any{
		"queue":     queue1 + queue4,
		"processed": processed2 + processed5,
		"errored":   errored3 + errored6,
		"saved":     fmt.Sprintf("%.2f", savedGB),
	}
	return widgetDataFromRoot(rootData, widget.Fields, nil), nil
}

func fetchXTeVeWidgetData(ctx context.Context, widget WidgetConfig) (WidgetData, error) {
	root, err := widgetAdapterRootURL(widget)
	if err != nil {
		return WidgetData{}, errors.New("xTeVe API endpoint is invalid")
	}
	endpoint, err := widgetMiscURL(root, "/api/")
	if err != nil {
		return WidgetData{}, errors.New("xTeVe API endpoint is invalid")
	}
	client := newWidgetMiscClient(nil)
	payload := map[string]any{"cmd": "status"}
	username, password := widget.Options["username"], widget.Options["password"]
	if username != "" || password != "" {
		if username == "" || password == "" {
			return WidgetData{}, errors.New("xTeVe username and password must both be provided")
		}
		loginBody, err := json.Marshal(map[string]string{"cmd": "login", "username": username, "password": password})
		if err != nil {
			return WidgetData{}, errors.New("Could not create xTeVe login request")
		}
		loginResponse, err := widgetMiscRequestWithClient(ctx, client, widget, http.MethodPost, endpoint, loginBody,
			http.Header{"Content-Type": []string{"application/json"}})
		if err != nil {
			return WidgetData{}, err
		}
		var login struct {
			Status bool   `json:"status"`
			Token  string `json:"token"`
		}
		if err := decodeWidgetAdapterJSON(loginResponse, &login); err != nil || !login.Status || login.Token == "" {
			return WidgetData{}, errors.New("xTeVe login response did not contain a valid token")
		}
		payload["token"] = login.Token
	}
	requestBody, err := json.Marshal(payload)
	if err != nil {
		return WidgetData{}, errors.New("Could not create xTeVe status request")
	}
	responseBody, err := widgetMiscRequestWithClient(ctx, client, widget, http.MethodPost, endpoint, requestBody,
		http.Header{"Content-Type": []string{"application/json"}})
	if err != nil {
		return WidgetData{}, err
	}
	var response map[string]any
	if err := decodeWidgetAdapterJSON(responseBody, &response); err != nil {
		return WidgetData{}, errors.New("xTeVe status response must be valid JSON")
	}
	streams, ok := response["streams"].(map[string]any)
	if !ok {
		streams = make(map[string]any, 3)
		for _, name := range []string{"all", "active", "xepg"} {
			if value, exists := response["streams."+name]; exists {
				streams[name] = value
			}
		}
	}
	if len(streams) == 0 {
		return WidgetData{}, errors.New("xTeVe status response did not contain stream counts")
	}
	rootData := map[string]any{"streams": streams}
	return widgetDataFromRoot(rootData, widget.Fields, nil), nil
}

func fetchPeaNUTWidgetData(ctx context.Context, widget WidgetConfig) (WidgetData, error) {
	root, err := widgetAdapterRootURL(widget)
	if err != nil {
		return WidgetData{}, errors.New("PeaNUT API endpoint is invalid")
	}
	upsName := strings.TrimSpace(widget.Options["ups_name"])
	if upsName == "" {
		upsName = "ups"
	}
	endpoint, err := widgetMiscPathURL(root, "/api/v1/devices", upsName, "")
	if err != nil {
		return WidgetData{}, errors.New("PeaNUT UPS name is invalid")
	}
	headers := make(http.Header)
	username, password := widget.Options["username"], widget.Options["password"]
	if username != "" || password != "" {
		if username == "" || password == "" {
			return WidgetData{}, errors.New("PeaNUT username and password must both be provided")
		}
		headers.Set("Authorization", basicWidgetAuthorization(username, password))
	}
	body, err := widgetMiscRequest(ctx, widget, http.MethodGet, endpoint, nil, headers)
	if err != nil {
		return WidgetData{}, err
	}
	var response map[string]any
	if err := decodeWidgetAdapterJSON(body, &response); err != nil {
		return WidgetData{}, errors.New("PeaNUT device response must be valid JSON")
	}
	model := response["device.model"]
	if model == nil {
		model = response["device_model"]
	}
	rootData := map[string]any{"upsName": upsName, "model": model}
	return widgetDataFromRoot(rootData, widget.Fields, nil), nil
}

func fetchStocksWidgetData(ctx context.Context, widget WidgetConfig) (WidgetData, error) {
	root, err := url.Parse("https://finnhub.io")
	if err != nil {
		return WidgetData{}, errors.New("Finnhub API endpoint is invalid")
	}
	return fetchStocksWidgetDataAtRoot(ctx, widget, root)
}

func finnhubSymbol(symbol string) string {
	if symbol == "NASDAQ" {
		return "^IXIC"
	}
	return symbol
}

func stockSymbols(raw string) ([]string, error) {
	symbols := strings.Split(raw, ",")
	if len(symbols) > 20 {
		return nil, errors.New("Stocks supports up to 20 symbols")
	}
	seen := make(map[string]bool)
	for i, value := range symbols {
		symbol := strings.ToUpper(strings.TrimSpace(value))
		if symbol == "" || seen[finnhubSymbol(symbol)] {
			return nil, errors.New("Enter a different stock symbol in each row")
		}
		symbols[i] = symbol
		seen[finnhubSymbol(symbol)] = true
	}
	return symbols, nil
}

type stockTable struct {
	Headers      []string   `json:"headers"`
	Rows         [][]string `json:"rows"`
	ColorPercent bool       `json:"colorPercent"`
}

// Older saved cards can include historical columns that are no longer available.
func stockFields(saved []WidgetField) []WidgetField {
	defaults := widgetDefinitionByType["stocks"].DefaultFields
	var fields []WidgetField
	for _, field := range saved {
		for _, supported := range defaults {
			if field.Path == supported.Path {
				fields = append(fields, field)
				break
			}
		}
	}
	if len(fields) == 0 {
		return defaults
	}
	return fields
}

func fetchStocksWidgetDataAtRoot(ctx context.Context, widget WidgetConfig, root *url.URL) (WidgetData, error) {
	symbols, err := stockSymbols(widget.Options["symbol"])
	if err != nil {
		return WidgetData{}, err
	}
	apiKey := strings.TrimSpace(widget.Options["api_key"])
	if apiKey == "" {
		return WidgetData{}, errors.New("Finnhub API key is required")
	}
	fields := stockFields(widget.Fields)
	market := "Unavailable"
	for _, field := range fields {
		if field.Path == "market" {
			market = stockMarketStatus(ctx, widget, root, apiKey)
			break
		}
	}
	table := stockTable{Headers: []string{"Symbol"}, Rows: make([][]string, len(symbols)), ColorPercent: widget.Options["color_percent"] == "true"}
	for _, field := range fields {
		table.Headers = append(table.Headers, field.Label)
	}
	var wg sync.WaitGroup
	slots := make(chan struct{}, 4)
	for i, symbol := range symbols {
		slots <- struct{}{}
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer func() { <-slots }()
			values, quoteErr := stockQuote(ctx, widget, root, apiKey, finnhubSymbol(symbol))
			if quoteErr != nil {
				values = map[string]string{"price": "Unavailable"}
			}
			row := []string{symbol}
			for _, field := range fields {
				value := values[field.Path]
				if field.Path == "market" {
					value = market
				}
				if value == "" {
					value = "—"
				}
				row = append(row, value)
			}
			table.Rows[i] = row
		}()
	}
	wg.Wait()
	return WidgetData{Stocks: &table}, nil
}

func stockQuote(ctx context.Context, widget WidgetConfig, root *url.URL, apiKey, symbol string) (map[string]string, error) {
	quoteURL, err := widgetMiscURL(root, "/api/v1/quote")
	if err != nil {
		return nil, errors.New("Finnhub API endpoint is invalid")
	}
	parsedQuoteURL, err := url.Parse(quoteURL)
	if err != nil {
		return nil, errors.New("Finnhub API endpoint is invalid")
	}
	quoteQuery := parsedQuoteURL.Query()
	quoteQuery.Set("symbol", symbol)
	quoteQuery.Set("token", apiKey)
	parsedQuoteURL.RawQuery = quoteQuery.Encode()
	quoteBody, err := widgetMiscRequest(ctx, widget, http.MethodGet, parsedQuoteURL.String(), nil, nil)
	if err != nil {
		return nil, err
	}
	var quote struct {
		Current float64 `json:"c"`
		Change  float64 `json:"d"`
		Percent float64 `json:"dp"`
	}
	if err := decodeWidgetAdapterJSON(quoteBody, &quote); err != nil {
		return nil, errors.New("Finnhub quote response must be valid JSON")
	}
	if quote.Current == 0 && quote.Change == 0 && quote.Percent == 0 {
		return nil, errors.New("Finnhub quote response did not contain stock data")
	}
	values := map[string]string{
		"price":         fmt.Sprintf("$%.2f", quote.Current),
		"change":        fmt.Sprintf("%+.2f", quote.Change),
		"changePercent": fmt.Sprintf("%+.2f%%", quote.Percent),
	}
	return values, nil
}

func stockMarketStatus(ctx context.Context, widget WidgetConfig, root *url.URL, apiKey string) string {
	marketURL, err := widgetMiscURL(root, "/api/v1/stock/market-status")
	if err != nil {
		return "Unavailable"
	}
	parsedMarketURL, err := url.Parse(marketURL)
	if err != nil {
		return "Unavailable"
	}
	marketQuery := parsedMarketURL.Query()
	marketQuery.Set("exchange", "US")
	marketQuery.Set("token", apiKey)
	parsedMarketURL.RawQuery = marketQuery.Encode()
	marketBody, err := widgetMiscRequest(ctx, widget, http.MethodGet, parsedMarketURL.String(), nil, nil)
	if err != nil {
		return "Unavailable"
	}
	var market struct {
		IsOpen bool `json:"isOpen"`
	}
	if err := decodeWidgetAdapterJSON(marketBody, &market); err != nil {
		return "Unavailable"
	}
	marketStatus := "Closed"
	if market.IsOpen {
		marketStatus = "Open"
	}
	return marketStatus
}

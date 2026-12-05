package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"
)

func init() {
	registerWidgetAdapter(WidgetDefinition{
		Type:     "mastodon",
		Name:     "Mastodon",
		Category: "Social",
		Options: []WidgetOption{
			{Name: "endpoint", Label: "Mastodon instance URL", Type: "url", Required: true},
		},
		DefaultFields: []WidgetField{
			{Label: "Users", Path: "user_count"},
			{Label: "Posts", Path: "status_count"},
			{Label: "Domains", Path: "domain_count"},
		},
		FieldHelp: "Reads public instance totals; authentication is not required.",
	}, fetchMastodonWidgetData)

	registerWidgetAdapter(WidgetDefinition{
		Type:     "autobrr",
		Name:     "Autobrr",
		Category: "Media",
		Options: []WidgetOption{
			{Name: "endpoint", Label: "Autobrr URL", Type: "url", Required: true},
			{Name: "key", Label: "Read-only API key", Type: "password", Required: true, Secret: true},
		},
		DefaultFields: []WidgetField{
			{Label: "Approved pushes", Path: "approvedPushes"},
			{Label: "Rejected pushes", Path: "rejectedPushes"},
			{Label: "Filters", Path: "filters"},
			{Label: "Indexers", Path: "indexers"},
		},
		FieldHelp: "Shows push totals, filter count, and indexer count using a read-only API key.",
	}, fetchAutobrrWidgetData)

	registerWidgetAdapter(WidgetDefinition{
		Type:     "ghostfolio",
		Name:     "Ghostfolio",
		Category: "Finance",
		Options: []WidgetOption{
			{Name: "endpoint", Label: "Ghostfolio URL", Type: "url", Required: true},
			{Name: "key", Label: "Bearer token", Type: "password", Required: true, Secret: true},
		},
		DefaultFields: []WidgetField{
			{Label: "Today", Path: "gross_percent_today"},
			{Label: "1 year", Path: "gross_percent_1y"},
			{Label: "All time", Path: "gross_percent_max"},
		},
		FieldHelp: "Available fields: gross_percent_today, gross_percent_1y, gross_percent_max, and net_worth. Net worth is fetched only if selected.",
	}, fetchGhostfolioWidgetData)

	registerWidgetAdapter(WidgetDefinition{
		Type:     "firefly",
		Name:     "Firefly III",
		Category: "Finance",
		Options: []WidgetOption{
			{Name: "endpoint", Label: "Firefly III URL", Type: "url", Required: true},
			{Name: "key", Label: "Personal access token", Type: "password", Required: true, Secret: true},
		},
		DefaultFields: []WidgetField{
			{Label: "Net worth", Path: "networth"},
			{Label: "Budget", Path: "budget"},
		},
		FieldHelp: "Shows net worth and available budget for the current month.",
	}, fetchFireflyWidgetData)
}

func fetchMastodonWidgetData(ctx context.Context, widget WidgetConfig) (WidgetData, error) {
	apiRoot, err := widgetAdapterRootURL(widget)
	if err != nil {
		return WidgetData{}, errors.New("Mastodon API endpoint is invalid")
	}
	requestURL, err := widgetMiscURL(apiRoot, "/api/v1/instance")
	if err != nil {
		return WidgetData{}, errors.New("Mastodon API endpoint is invalid")
	}
	body, err := widgetMiscRequest(ctx, widget, http.MethodGet, requestURL, nil, nil)
	if err != nil {
		return WidgetData{}, err
	}
	var response struct {
		Stats map[string]any `json:"stats"`
	}
	if err := decodeWidgetAdapterJSON(body, &response); err != nil {
		return WidgetData{}, errors.New("Mastodon instance response must be valid JSON")
	}
	root := map[string]any{
		"user_count":   response.Stats["user_count"],
		"status_count": response.Stats["status_count"],
		"domain_count": response.Stats["domain_count"],
	}
	return widgetDataFromRoot(root, widget.Fields, nil), nil
}

func fetchAutobrrWidgetData(ctx context.Context, widget WidgetConfig) (WidgetData, error) {
	apiRoot, err := widgetAdapterRootURL(widget)
	if err != nil {
		return WidgetData{}, errors.New("Autobrr API endpoint is invalid")
	}
	headers := http.Header{"X-API-Token": []string{widget.Options["key"]}}
	statsURL, err := widgetMiscURL(apiRoot, "/api/release/stats")
	if err != nil {
		return WidgetData{}, errors.New("Autobrr API endpoint is invalid")
	}
	statsBody, err := widgetMiscRequest(ctx, widget, http.MethodGet, statsURL, nil, headers)
	if err != nil {
		return WidgetData{}, err
	}
	var stats map[string]any
	if err := decodeWidgetAdapterJSON(statsBody, &stats); err != nil {
		return WidgetData{}, errors.New("Autobrr release statistics response must be valid JSON")
	}
	filtersURL, err := widgetMiscURL(apiRoot, "/api/filters")
	if err != nil {
		return WidgetData{}, errors.New("Autobrr API endpoint is invalid")
	}
	filtersBody, err := widgetMiscRequest(ctx, widget, http.MethodGet, filtersURL, nil, headers)
	if err != nil {
		return WidgetData{}, err
	}
	var filters []json.RawMessage
	if err := decodeWidgetAdapterJSON(filtersBody, &filters); err != nil {
		return WidgetData{}, errors.New("Autobrr filters response must be valid JSON")
	}
	indexersURL, err := widgetMiscURL(apiRoot, "/api/release/indexers")
	if err != nil {
		return WidgetData{}, errors.New("Autobrr API endpoint is invalid")
	}
	indexersBody, err := widgetMiscRequest(ctx, widget, http.MethodGet, indexersURL, nil, headers)
	if err != nil {
		return WidgetData{}, err
	}
	var indexers []json.RawMessage
	if err := decodeWidgetAdapterJSON(indexersBody, &indexers); err != nil {
		return WidgetData{}, errors.New("Autobrr indexers response must be valid JSON")
	}
	root := map[string]any{
		"approvedPushes": stats["push_approved_count"],
		"rejectedPushes": stats["push_rejected_count"],
		"filters":        len(filters),
		"indexers":       len(indexers),
	}
	return widgetDataFromRoot(root, widget.Fields, nil), nil
}

func fetchGhostfolioWidgetData(ctx context.Context, widget WidgetConfig) (WidgetData, error) {
	apiRoot, err := widgetAdapterRootURL(widget)
	if err != nil {
		return WidgetData{}, errors.New("Ghostfolio API endpoint is invalid")
	}
	headers := http.Header{"Authorization": []string{"Bearer " + widget.Options["key"]}}
	requests := []struct {
		path string
		name string
	}{
		{path: "/api/v2/portfolio/performance?range=1d", name: "gross_percent_today"},
		{path: "/api/v2/portfolio/performance?range=1y", name: "gross_percent_1y"},
		{path: "/api/v2/portfolio/performance?range=max", name: "gross_percent_max"},
	}
	root := make(map[string]any, 4)
	for _, entry := range requests {
		requestURL, err := widgetMiscURL(apiRoot, entry.path)
		if err != nil {
			return WidgetData{}, errors.New("Ghostfolio API endpoint is invalid")
		}
		body, err := widgetMiscRequest(ctx, widget, http.MethodGet, requestURL, nil, headers)
		if err != nil {
			return WidgetData{}, err
		}
		var response struct {
			Performance map[string]any `json:"performance"`
		}
		if err := decodeWidgetAdapterJSON(body, &response); err != nil {
			return WidgetData{}, errors.New("Ghostfolio performance response must be valid JSON")
		}
		value := response.Performance["netPerformancePercentageWithCurrencyEffect"]
		if value == nil {
			value = response.Performance["grossPerformancePercentage"]
		}
		if value == nil {
			value = response.Performance["currentGrossPerformancePercent"]
		}
		percentage, err := numericFloat(value)
		if err != nil {
			return WidgetData{}, errors.New("Ghostfolio performance response is missing a percentage")
		}
		sign := ""
		if percentage > 0 {
			sign = "+"
		}
		root[entry.name] = fmt.Sprintf("%s%.2f%%", sign, percentage*100)
		if entry.name == "gross_percent_today" {
			root["net_worth_raw"] = response.Performance["currentNetWorth"]
		}
	}
	if widgetAdapterHasField(widget.Fields, "net_worth") {
		userURL, err := widgetMiscURL(apiRoot, "/api/v1/user")
		if err != nil {
			return WidgetData{}, errors.New("Ghostfolio API endpoint is invalid")
		}
		userBody, err := widgetMiscRequest(ctx, widget, http.MethodGet, userURL, nil, headers)
		if err != nil {
			return WidgetData{}, err
		}
		var userInfo struct {
			Settings struct {
				BaseCurrency string `json:"baseCurrency"`
				Currency     string `json:"currency"`
			} `json:"settings"`
		}
		if err := decodeWidgetAdapterJSON(userBody, &userInfo); err != nil {
			return WidgetData{}, errors.New("Ghostfolio user response must be valid JSON")
		}
		netWorth, err := numericFloat(root["net_worth_raw"])
		if err != nil {
			return WidgetData{}, errors.New("Ghostfolio performance response is missing net worth")
		}
		currency := userInfo.Settings.BaseCurrency
		if currency == "" {
			currency = userInfo.Settings.Currency
		}
		root["net_worth"] = fmt.Sprintf("%.2f %s", netWorth, currency)
	}
	return widgetDataFromRoot(root, widget.Fields, nil), nil
}

func fetchFireflyWidgetData(ctx context.Context, widget WidgetConfig) (WidgetData, error) {
	apiRoot, err := widgetAdapterRootURL(widget)
	if err != nil {
		return WidgetData{}, errors.New("Firefly API endpoint is invalid")
	}
	now := time.Now().UTC()
	start := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC).Format("2006-01-02")
	end := time.Date(now.Year(), now.Month()+1, 0, 0, 0, 0, 0, time.UTC).Format("2006-01-02")
	headers := http.Header{"Authorization": []string{"Bearer " + widget.Options["key"]}}
	summaryURL, err := fireflyURL(apiRoot, "/api/v1/summary/basic", start, end)
	if err != nil {
		return WidgetData{}, errors.New("Firefly API endpoint is invalid")
	}
	summaryBody, err := widgetMiscRequest(ctx, widget, http.MethodGet, summaryURL, nil, headers)
	if err != nil {
		return WidgetData{}, err
	}
	var summary map[string]any
	if err := decodeWidgetAdapterJSON(summaryBody, &summary); err != nil {
		return WidgetData{}, errors.New("Firefly summary response must be valid JSON")
	}
	summaryKeys := make([]string, 0, len(summary))
	for key := range summary {
		if strings.Contains(key, "net-worth-in") {
			summaryKeys = append(summaryKeys, key)
		}
	}
	sort.Strings(summaryKeys)
	if len(summaryKeys) == 0 {
		return WidgetData{}, errors.New("Firefly summary response is missing net worth")
	}
	netWorth, ok := summary[summaryKeys[0]].(map[string]any)
	if !ok || netWorth["value_parsed"] == nil {
		return WidgetData{}, errors.New("Firefly net worth response is invalid")
	}
	budgetsURL, err := fireflyURL(apiRoot, "/api/v1/available-budgets", start, end)
	if err != nil {
		return WidgetData{}, errors.New("Firefly API endpoint is invalid")
	}
	budgetsBody, err := widgetMiscRequest(ctx, widget, http.MethodGet, budgetsURL, nil, headers)
	if err != nil {
		return WidgetData{}, err
	}
	var budgets struct {
		Data []struct {
			Type       string `json:"type"`
			Attributes struct {
				Amount         any    `json:"amount"`
				CurrencySymbol string `json:"currency_symbol"`
				SpentInBudgets []struct {
					Sum any `json:"sum"`
				} `json:"spent_in_budgets"`
			} `json:"attributes"`
		} `json:"data"`
	}
	if err := decodeWidgetAdapterJSON(budgetsBody, &budgets); err != nil {
		return WidgetData{}, errors.New("Firefly budgets response must be valid JSON")
	}
	budgetValue := ""
	if len(budgets.Data) > 0 && budgets.Data[0].Type == "available_budgets" {
		amount, amountErr := numericFloat(budgets.Data[0].Attributes.Amount)
		spent := 0.0
		if len(budgets.Data[0].Attributes.SpentInBudgets) > 0 {
			spent, _ = numericFloat(budgets.Data[0].Attributes.SpentInBudgets[0].Sum)
			spent = -spent
		}
		if amountErr == nil {
			currency := budgets.Data[0].Attributes.CurrencySymbol
			budgetValue = fmt.Sprintf("%s %.2f / %s %.2f", currency, spent, currency, amount)
		}
	}
	root := map[string]any{
		"networth": netWorth["value_parsed"],
		"budget":   budgetValue,
	}
	return widgetDataFromRoot(root, widget.Fields, nil), nil
}

func fireflyURL(root *url.URL, path, start, end string) (string, error) {
	requestURL, err := url.Parse(widgetAdapterURL(root, path))
	if err != nil {
		return "", err
	}
	query := url.Values{
		"start": []string{start},
		"end":   []string{end},
	}
	requestURL.RawQuery = query.Encode()
	return requestURL.String(), nil
}

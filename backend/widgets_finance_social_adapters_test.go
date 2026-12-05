package main

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestMastodonWidgetAdapterReadsPublicInstanceStats(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/instance" {
			t.Errorf("Mastodon path = %q", r.URL.Path)
		}
		_, _ = fmt.Fprint(w, `{"stats":{"user_count":500,"status_count":1200,"domain_count":35}}`)
	}))
	defer server.Close()

	widget := WidgetConfig{
		Type: "mastodon", Name: "Mastodon",
		Fields: []WidgetField{
			{Label: "Users", Path: "user_count"}, {Label: "Posts", Path: "status_count"},
			{Label: "Domains", Path: "domain_count"},
		},
		Options: map[string]string{"endpoint": server.URL},
	}
	data, err := fetchMastodonWidgetData(context.Background(), widget)
	if err != nil {
		t.Fatalf("fetchMastodonWidgetData returned error: %v", err)
	}
	assertMiscAdapterFieldValues(t, data.Fields, []string{"500", "1200", "35"})
}

func TestAutobrrWidgetAdapterUsesReadOnlyTokenAndMapsCounts(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("X-API-Token"); got != "autobrr-readonly-token" {
			t.Errorf("X-API-Token = %q", got)
		}
		switch r.URL.Path {
		case "/api/release/stats":
			_, _ = fmt.Fprint(w, `{"push_approved_count":21,"push_rejected_count":3}`)
		case "/api/filters":
			_, _ = fmt.Fprint(w, `[{"id":1},{"id":2}]`)
		case "/api/release/indexers":
			_, _ = fmt.Fprint(w, `[{"id":1},{"id":2},{"id":3}]`)
		default:
			t.Errorf("unexpected Autobrr path %q", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	widget := WidgetConfig{
		Type: "autobrr", Name: "Autobrr",
		Fields: []WidgetField{
			{Label: "Approved", Path: "approvedPushes"}, {Label: "Rejected", Path: "rejectedPushes"},
			{Label: "Filters", Path: "filters"}, {Label: "Indexers", Path: "indexers"},
		},
		Options: map[string]string{"endpoint": server.URL, "key": "autobrr-readonly-token"},
	}
	data, err := fetchAutobrrWidgetData(context.Background(), widget)
	if err != nil {
		t.Fatalf("fetchAutobrrWidgetData returned error: %v", err)
	}
	assertMiscAdapterFieldValues(t, data.Fields, []string{"21", "3", "2", "3"})
}

func TestGhostfolioWidgetAdapterFetchesPerformanceAndOptionalNetWorth(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer ghostfolio-bearer" {
			t.Errorf("Authorization = %q", got)
		}
		switch r.URL.Path {
		case "/api/v2/portfolio/performance":
			values := map[string]string{"1d": "0.025", "1y": "0.11", "max": "0.45"}
			value, ok := values[r.URL.Query().Get("range")]
			if !ok {
				t.Errorf("unexpected Ghostfolio range %q", r.URL.Query().Get("range"))
				http.NotFound(w, r)
				return
			}
			_, _ = fmt.Fprintf(w, `{"performance":{"netPerformancePercentageWithCurrencyEffect":%s,"currentNetWorth":1250.5}}`, value)
		case "/api/v1/user":
			_, _ = fmt.Fprint(w, `{"settings":{"baseCurrency":"USD"}}`)
		default:
			t.Errorf("unexpected Ghostfolio path %q", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	widget := WidgetConfig{
		Type: "ghostfolio", Name: "Ghostfolio",
		Fields: []WidgetField{
			{Label: "Today", Path: "gross_percent_today"}, {Label: "1 year", Path: "gross_percent_1y"},
			{Label: "All time", Path: "gross_percent_max"}, {Label: "Net worth", Path: "net_worth"},
		},
		Options: map[string]string{"endpoint": server.URL, "key": "ghostfolio-bearer"},
	}
	data, err := fetchGhostfolioWidgetData(context.Background(), widget)
	if err != nil {
		t.Fatalf("fetchGhostfolioWidgetData returned error: %v", err)
	}
	assertMiscAdapterFieldValues(t, data.Fields, []string{"+2.50%", "+11.00%", "+45.00%", "1250.50 USD"})
}

func TestFireflyWidgetAdapterMapsCurrentMonthSummaryAndBudget(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer firefly-personal-token" {
			t.Errorf("Authorization = %q", got)
		}
		if r.URL.Query().Get("start") == "" || r.URL.Query().Get("end") == "" {
			t.Errorf("Firefly date range query = %q", r.URL.RawQuery)
		}
		switch r.URL.Path {
		case "/api/v1/summary/basic":
			_, _ = fmt.Fprint(w, `{
				"net-worth-in-USD":{"value_parsed":"5025.75"},
				"spent-in-USD":{"value_parsed":"100.00"}
			}`)
		case "/api/v1/available-budgets":
			_, _ = fmt.Fprint(w, `{"data":[{
				"type":"available_budgets",
				"attributes":{
					"amount":"200.00","currency_symbol":"$",
					"spent_in_budgets":[{"sum":"-45.50"}]
				}
			}]}`)
		default:
			t.Errorf("unexpected Firefly path %q", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	widget := WidgetConfig{
		Type: "firefly", Name: "Firefly III",
		Fields:  []WidgetField{{Label: "Net worth", Path: "networth"}, {Label: "Budget", Path: "budget"}},
		Options: map[string]string{"endpoint": server.URL, "key": "firefly-personal-token"},
	}
	data, err := fetchFireflyWidgetData(context.Background(), widget)
	if err != nil {
		t.Fatalf("fetchFireflyWidgetData returned error: %v", err)
	}
	assertMiscAdapterFieldValues(t, data.Fields, []string{"5025.75", "$ 45.50 / $ 200.00"})
}

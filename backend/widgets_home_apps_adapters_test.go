package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestHomeboxAdapterRequestsAndMetrics(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/users/login":
			if r.Method != http.MethodPost {
				t.Errorf("login method = %s, want POST", r.Method)
			}
			if got := r.Header.Get("Content-Type"); got != "application/x-www-form-urlencoded" {
				t.Errorf("login Content-Type = %q", got)
			}
			if err := r.ParseForm(); err != nil {
				t.Errorf("parse login form: %v", err)
			}
			if got := r.Form.Get("username"); got != "homebox-user" {
				t.Errorf("login username = %q", got)
			}
			if got := r.Form.Get("password"); got != "homebox-password" {
				t.Errorf("login password = %q", got)
			}
			_, _ = fmt.Fprint(w, `{"token":"session-token","expiresAt":"2030-01-01T00:00:00Z"}`)
		case "/api/v1/groups/statistics":
			assertHomeboxToken(t, r)
			_, _ = fmt.Fprint(w, `{"totalItems":12,"totalLocations":3,"totalLabels":4,"totalWithWarranty":5,"totalItemPrice":123.45,"totalUsers":2}`)
		case "/api/v1/groups":
			assertHomeboxToken(t, r)
			_, _ = fmt.Fprint(w, `{"currency":"USD"}`)
		default:
			t.Errorf("unexpected HomeBox path %q", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	widget := WidgetConfig{
		Type: "homebox",
		Name: "HomeBox",
		Fields: []WidgetField{
			{Label: "Items", Path: "items"},
			{Label: "Locations", Path: "locations"},
			{Label: "Total value", Path: "totalValue"},
			{Label: "With warranty", Path: "totalWithWarranty"},
		},
		Options: map[string]string{
			"endpoint": server.URL,
			"username": "homebox-user",
			"password": "homebox-password",
		},
	}
	data, err := fetchWidgetData(httptest.NewRequest(http.MethodGet, "/", nil), widget)
	if err != nil {
		t.Fatalf("fetchWidgetData returned error: %v", err)
	}
	assertWidgetFieldValues(t, data.Fields, []string{"12", "3", "123.45", "5"})
}

func TestWallosAdapterRequestsAndMetrics(t *testing.T) {
	requests := make(map[string]url.Values)
	var monthlyQueries []url.Values
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.URL.Query().Get("api_key"); got != "wallos-secret" {
			t.Errorf("api_key query = %q", got)
		}
		if got := r.Header.Get("Authorization"); got != "" {
			t.Errorf("unexpected Wallos Authorization header %q", got)
		}
		requests[r.URL.Path] = r.URL.Query()
		switch r.URL.Path {
		case "/api/subscriptions/get_subscriptions.php":
			if got := r.URL.Query().Get("state"); got != "0" {
				t.Errorf("subscription state = %q, want 0", got)
			}
			if got := r.URL.Query().Get("sort"); got != "next_payment" {
				t.Errorf("subscription sort = %q, want next_payment", got)
			}
			_, _ = fmt.Fprint(w, `{"subscriptions":[{"name":"Internet"},{"name":"Music"}]}`)
		case "/api/subscriptions/get_monthly_cost.php":
			monthlyQueries = append(monthlyQueries, r.URL.Query())
			switch r.URL.Query().Get("month") {
			case "1", "2", "3", "4", "5", "6", "7", "8", "9", "10", "11", "12":
			default:
				t.Errorf("invalid Wallos month %q", r.URL.Query().Get("month"))
			}
			if _, err := time.Parse("2006", r.URL.Query().Get("year")); err != nil {
				t.Errorf("invalid Wallos year %q", r.URL.Query().Get("year"))
			}
			_, _ = fmt.Fprint(w, `{"localized_monthly_cost":"$42.50","currency_symbol":"$"}`)
		default:
			t.Errorf("unexpected Wallos path %q", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	widget := WidgetConfig{
		Type: "wallos",
		Name: "Wallos",
		Fields: []WidgetField{
			{Label: "Active subscriptions", Path: "activeSubscriptions"},
			{Label: "Next renewal", Path: "nextRenewingSubscription"},
			{Label: "This month", Path: "thisMonthlyCost"},
			{Label: "Next month", Path: "nextMonthlyCost"},
		},
		Options: map[string]string{
			"endpoint": server.URL,
			"api_key":  "wallos-secret",
		},
	}
	started := time.Now()
	data, err := fetchWidgetData(httptest.NewRequest(http.MethodGet, "/", nil), widget)
	if err != nil {
		t.Fatalf("fetchWidgetData returned error: %v", err)
	}
	finished := time.Now()
	if len(requests) != 2 {
		t.Errorf("got %d distinct Wallos request paths, want 2", len(requests))
	}
	if _, ok := requests["/api/subscriptions/get_subscriptions.php"]; !ok {
		t.Error("did not request subscriptions endpoint")
	}
	if _, ok := requests["/api/subscriptions/get_monthly_cost.php"]; !ok {
		t.Error("did not request monthly cost endpoint")
	}
	if len(monthlyQueries) != 2 {
		t.Errorf("got %d monthly cost requests, want 2", len(monthlyQueries))
	} else {
		expected := make(map[string]bool)
		for _, reference := range []time.Time{started, finished} {
			for offset := 0; offset <= 1; offset++ {
				date := time.Date(reference.Year(), reference.Month()+time.Month(offset), 1, 0, 0, 0, 0, reference.Location())
				expected[fmt.Sprintf("%d-%d", date.Year(), int(date.Month()))] = true
			}
		}
		for _, query := range monthlyQueries {
			key := query.Get("year") + "-" + query.Get("month")
			if !expected[key] {
				t.Errorf("unexpected Wallos monthly period %q", key)
			}
		}
	}
	assertWidgetFieldValues(t, data.Fields, []string{"2", "Internet", "$42.50", "$42.50"})
}

func TestHomeAppsAdapterDefinitions(t *testing.T) {
	for _, widgetType := range []string{"homebox", "wallos"} {
		definition, ok := widgetDefinitionByType[widgetType]
		if !ok {
			t.Fatalf("no definition registered for %s", widgetType)
		}
		if len(definition.DefaultFields) == 0 || len(definition.DefaultFields) > 4 {
			t.Errorf("%s has %d default fields, want 1–4", widgetType, len(definition.DefaultFields))
		}
		for _, option := range definition.Options {
			if option.Required && option.Name == "endpoint" {
				continue
			}
			if option.Required && option.Name != "username" && option.Name != "password" && option.Name != "api_key" {
				t.Errorf("%s has unexpected required option %q", widgetType, option.Name)
			}
		}

		options := map[string]string{"endpoint": "http://example.test"}
		if widgetType == "homebox" {
			options["username"] = "user"
			options["password"] = "password"
		} else {
			options["api_key"] = "key"
		}
		if err := validateWidgetConfig(WidgetConfig{
			Type: widgetType, Name: definition.Name, Width: 4, Height: 1,
			Fields: definition.DefaultFields, Options: options,
		}); err != nil {
			t.Errorf("%s definition options fail widget validation: %v", widgetType, err)
		}
	}
}

func assertHomeboxToken(t *testing.T, r *http.Request) {
	t.Helper()
	if got := r.Header.Get("Authorization"); got != "session-token" {
		t.Errorf("HomeBox Authorization = %q, want raw session token", got)
	}
}

func assertWidgetFieldValues(t *testing.T, fields []WidgetValue, want []string) {
	t.Helper()
	if len(fields) != len(want) {
		t.Fatalf("got %d widget fields, want %d", len(fields), len(want))
	}
	for i := range want {
		if strings.TrimSpace(fields[i].Value) != want[i] {
			t.Errorf("field %d (%s) = %q, want %q", i, fields[i].Label, fields[i].Value, want[i])
		}
	}
}

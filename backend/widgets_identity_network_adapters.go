package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"strings"
	"time"
)

func init() {
	registerWidgetAdapter(WidgetDefinition{
		Type:     "argocd",
		Name:     "ArgoCD",
		Category: "Development",
		Options: []WidgetOption{
			{Name: "endpoint", Label: "ArgoCD URL", Type: "url", Required: true},
			{Name: "key", Label: "Read-only API token", Type: "password", Required: true, Secret: true},
		},
		DefaultFields: []WidgetField{
			{Label: "Applications", Path: "apps"},
		},
		FieldHelp: "Shows the application count only. Sync and health monitoring are omitted.",
	}, fetchArgoCDWidgetData)

	registerWidgetAdapter(WidgetDefinition{
		Type:     "authentik",
		Name:     "Authentik",
		Category: "Security",
		Options: []WidgetOption{
			{Name: "endpoint", Label: "Authentik URL", Type: "url", Required: true},
			{Name: "key", Label: "API token", Type: "password", Required: true, Secret: true},
			{Name: "version", Label: "Authentik API version", Type: "select", Choices: []string{"1", "2"}},
		},
		DefaultFields: []WidgetField{
			{Label: "Users", Path: "users"},
			{Label: "Logins (24h)", Path: "loginsLast24H"},
			{Label: "Failed logins (24h)", Path: "failedLoginsLast24H"},
			{Label: "Authorizations (24h)", Path: "authorizationsLast24H"},
		},
		FieldHelp: "Version 1 supports users and login counts. Version 2 additionally supports authorization counts; choose the API version matching your Authentik release.",
	}, fetchAuthentikWidgetData)

	registerWidgetAdapter(WidgetDefinition{
		Type:     "ombi",
		Name:     "Ombi",
		Category: "Media",
		Options: []WidgetOption{
			{Name: "endpoint", Label: "Ombi URL", Type: "url", Required: true},
			{Name: "key", Label: "API key", Type: "password", Required: true, Secret: true},
		},
		DefaultFields: []WidgetField{
			{Label: "Pending", Path: "pending"},
			{Label: "Approved", Path: "approved"},
			{Label: "Available", Path: "available"},
		},
		FieldHelp: "Available fields: pending, approved, and available.",
	}, fetchOmbiWidgetData)

	registerWidgetAdapter(WidgetDefinition{
		Type:     "nextdns",
		Name:     "NextDNS",
		Category: "Network",
		Options: []WidgetOption{
			{Name: "profile", Label: "Profile ID", Type: "text", Required: true},
			{Name: "key", Label: "API key", Type: "password", Required: true, Secret: true},
		},
		FieldHelp: "Shows query totals for each status returned by the NextDNS analytics API.",
	}, fetchNextDNSWidgetData)

	registerWidgetAdapter(WidgetDefinition{
		Type:     "tailscale",
		Name:     "Tailscale",
		Category: "Network",
		Options: []WidgetOption{
			{Name: "deviceid", Label: "Device ID (ends in CNTRL)", Type: "text", Required: true},
			{Name: "key", Label: "API access token", Type: "password", Required: true, Secret: true},
		},
		DefaultFields: []WidgetField{
			{Label: "Address", Path: "address"},
			{Label: "Expires", Path: "expires"},
		},
		FieldHelp: "Available fields: address, expires, user, hostname, name, client_version, os, created, and tags. Device connectivity and health flags are omitted.",
	}, fetchTailscaleWidgetData)

	registerWidgetAdapter(WidgetDefinition{
		Type:     "headscale",
		Name:     "Headscale",
		Category: "Network",
		Options: []WidgetOption{
			{Name: "endpoint", Label: "Headscale URL", Type: "url", Required: true},
			{Name: "nodeId", Label: "Node ID", Type: "text", Required: true},
			{Name: "key", Label: "API access token", Type: "password", Required: true, Secret: true},
		},
		DefaultFields: []WidgetField{
			{Label: "Name", Path: "name"},
			{Label: "Address", Path: "address"},
		},
		FieldHelp: "Shows the node name and address. Connectivity and health monitoring are omitted.",
	}, fetchHeadscaleWidgetData)

	registerWidgetAdapter(WidgetDefinition{
		Type:     "mailcow",
		Name:     "Mailcow",
		Category: "Email",
		Options: []WidgetOption{
			{Name: "endpoint", Label: "Mailcow URL", Type: "url", Required: true},
			{Name: "key", Label: "Read-only API key", Type: "password", Required: true, Secret: true},
		},
		DefaultFields: []WidgetField{
			{Label: "Domains", Path: "domains"},
			{Label: "Mailboxes", Path: "mailboxes"},
			{Label: "Messages", Path: "mails"},
			{Label: "Storage", Path: "storage"},
		},
		FieldHelp: "Available fields: domains, mailboxes, mails, and storage.",
	}, fetchMailcowWidgetData)
}

func fetchArgoCDWidgetData(ctx context.Context, widget WidgetConfig) (WidgetData, error) {
	apiRoot, err := widgetAdapterRootURL(widget)
	if err != nil {
		return WidgetData{}, errors.New("ArgoCD API endpoint is invalid")
	}
	requestURL, err := widgetMiscURL(apiRoot, "/api/v1/applications")
	if err != nil {
		return WidgetData{}, errors.New("ArgoCD API endpoint is invalid")
	}
	body, err := widgetMiscRequest(ctx, widget, http.MethodGet, requestURL, nil, http.Header{
		"Authorization": []string{"Bearer " + widget.Options["key"]},
	})
	if err != nil {
		return WidgetData{}, err
	}
	var response struct {
		Items []json.RawMessage `json:"items"`
	}
	if err := decodeWidgetAdapterJSON(body, &response); err != nil {
		return WidgetData{}, errors.New("ArgoCD applications response must be valid JSON")
	}
	root := map[string]any{"apps": len(response.Items)}
	return widgetDataFromRoot(root, widget.Fields, nil), nil
}

func fetchAuthentikWidgetData(ctx context.Context, widget WidgetConfig) (WidgetData, error) {
	apiRoot, err := widgetAdapterRootURL(widget)
	if err != nil {
		return WidgetData{}, errors.New("Authentik API endpoint is invalid")
	}
	headers := http.Header{"Authorization": []string{"Bearer " + widget.Options["key"]}}
	usersURL, err := widgetMiscURL(apiRoot, "/api/v3/core/users/?page_size=1")
	if err != nil {
		return WidgetData{}, errors.New("Authentik API endpoint is invalid")
	}
	usersBody, err := widgetMiscRequest(ctx, widget, http.MethodGet, usersURL, nil, headers)
	if err != nil {
		return WidgetData{}, err
	}
	var users struct {
		Pagination struct {
			Count int `json:"count"`
		} `json:"pagination"`
	}
	if err := decodeWidgetAdapterJSON(usersBody, &users); err != nil {
		return WidgetData{}, errors.New("Authentik users response must be valid JSON")
	}
	root := map[string]any{"users": users.Pagination.Count}
	if widget.Options["version"] == "2" {
		eventsURL, err := widgetMiscURL(apiRoot, "/api/v3/events/events/volume/?actions=login&actions=login_failed&actions=authorize_application&history_days=1")
		if err != nil {
			return WidgetData{}, errors.New("Authentik API endpoint is invalid")
		}
		eventsBody, err := widgetMiscRequest(ctx, widget, http.MethodGet, eventsURL, nil, headers)
		if err != nil {
			return WidgetData{}, err
		}
		var events []struct {
			Action string  `json:"action"`
			Count  float64 `json:"count"`
		}
		if err := decodeWidgetAdapterJSON(eventsBody, &events); err != nil {
			return WidgetData{}, errors.New("Authentik events response must be valid JSON")
		}
		logins, failed, authorizations := 0.0, 0.0, 0.0
		for _, event := range events {
			switch event.Action {
			case "login":
				logins += event.Count
			case "login_failed":
				failed += event.Count
			case "authorize_application":
				authorizations += event.Count
			}
		}
		root["loginsLast24H"] = logins
		root["failedLoginsLast24H"] = failed
		root["authorizationsLast24H"] = authorizations
	} else {
		for _, entry := range []struct {
			action string
			path   string
			output string
		}{
			{action: "login", path: "loginsLast24H"},
			{action: "login_failed", path: "failedLoginsLast24H"},
		} {
			requestURL, err := widgetMiscURL(apiRoot, "/api/v3/events/events/per_month/?action="+url.QueryEscape(entry.action))
			if err != nil {
				return WidgetData{}, errors.New("Authentik API endpoint is invalid")
			}
			body, err := widgetMiscRequest(ctx, widget, http.MethodGet, requestURL, nil, headers)
			if err != nil {
				return WidgetData{}, err
			}
			var samples []struct {
				XCord int64   `json:"x_cord"`
				YCord float64 `json:"y_cord"`
			}
			if err := decodeWidgetAdapterJSON(body, &samples); err != nil {
				return WidgetData{}, errors.New("Authentik event history must be valid JSON")
			}
			cutoff := time.Now().Add(-24 * time.Hour).UnixMilli()
			count := 0.0
			for _, sample := range samples {
				if sample.XCord >= cutoff {
					count += sample.YCord
				}
			}
			root[entry.path] = count
		}
		root["authorizationsLast24H"] = 0
	}
	return widgetDataFromRoot(root, widget.Fields, nil), nil
}

func fetchOmbiWidgetData(ctx context.Context, widget WidgetConfig) (WidgetData, error) {
	apiRoot, err := widgetAdapterRootURL(widget)
	if err != nil {
		return WidgetData{}, errors.New("Ombi API endpoint is invalid")
	}
	requestURL, err := widgetMiscURL(apiRoot, "/api/v1/Request/count")
	if err != nil {
		return WidgetData{}, errors.New("Ombi API endpoint is invalid")
	}
	body, err := widgetMiscRequest(ctx, widget, http.MethodGet, requestURL, nil, http.Header{
		"X-API-Key": []string{widget.Options["key"]},
	})
	if err != nil {
		return WidgetData{}, err
	}
	var response map[string]any
	if err := decodeWidgetAdapterJSON(body, &response); err != nil {
		return WidgetData{}, errors.New("Ombi request count response must be valid JSON")
	}
	root := map[string]any{
		"pending":   response["pending"],
		"approved":  response["approved"],
		"available": response["available"],
	}
	return widgetDataFromRoot(root, widget.Fields, nil), nil
}

func fetchNextDNSWidgetData(ctx context.Context, widget WidgetConfig) (WidgetData, error) {
	apiRoot, _ := url.Parse("https://api.nextdns.io")
	return fetchNextDNSWidgetDataFromRoot(ctx, widget, apiRoot)
}

func fetchNextDNSWidgetDataFromRoot(ctx context.Context, widget WidgetConfig, apiRoot *url.URL) (WidgetData, error) {
	profile := strings.TrimSpace(widget.Options["profile"])
	requestURL, err := widgetMiscPathURL(apiRoot, "/profiles", profile, "/analytics/status")
	if err != nil {
		return WidgetData{}, errors.New("NextDNS API endpoint is invalid")
	}
	body, err := widgetMiscRequest(ctx, widget, http.MethodGet, requestURL, nil, http.Header{
		"X-Api-Key": []string{widget.Options["key"]},
	})
	if err != nil {
		return WidgetData{}, err
	}
	var response struct {
		Data []struct {
			Status  string `json:"status"`
			Queries any    `json:"queries"`
		} `json:"data"`
	}
	if err := decodeWidgetAdapterJSON(body, &response); err != nil {
		return WidgetData{}, errors.New("NextDNS analytics response must be valid JSON")
	}
	items := make([]WidgetValue, 0, len(response.Data))
	for _, entry := range response.Data {
		items = append(items, WidgetValue{Label: entry.Status, Value: fmt.Sprint(entry.Queries)})
	}
	return WidgetData{Items: items}, nil
}

func fetchTailscaleWidgetData(ctx context.Context, widget WidgetConfig) (WidgetData, error) {
	apiRoot, _ := url.Parse("https://api.tailscale.com")
	return fetchTailscaleWidgetDataFromRoot(ctx, widget, apiRoot)
}

func fetchTailscaleWidgetDataFromRoot(ctx context.Context, widget WidgetConfig, apiRoot *url.URL) (WidgetData, error) {
	deviceID := strings.TrimSpace(widget.Options["deviceid"])
	requestURL, err := widgetMiscPathURL(apiRoot, "/api/v2/device", deviceID, "")
	if err != nil {
		return WidgetData{}, errors.New("Tailscale API endpoint is invalid")
	}
	body, err := widgetMiscRequest(ctx, widget, http.MethodGet, requestURL, nil, http.Header{
		"Authorization": []string{"Bearer " + widget.Options["key"]},
	})
	if err != nil {
		return WidgetData{}, err
	}
	var device struct {
		Addresses         []string `json:"addresses"`
		KeyExpiryDisabled bool     `json:"keyExpiryDisabled"`
		Expires           string   `json:"expires"`
		User              string   `json:"user"`
		Hostname          string   `json:"hostname"`
		Name              string   `json:"name"`
		ClientVersion     string   `json:"clientVersion"`
		OS                string   `json:"os"`
		Created           string   `json:"created"`
		Tags              []string `json:"tags"`
	}
	if err := decodeWidgetAdapterJSON(body, &device); err != nil {
		return WidgetData{}, errors.New("Tailscale device response must be valid JSON")
	}
	address := ""
	if len(device.Addresses) > 0 {
		address = device.Addresses[0]
	}
	expiry := "Never"
	if !device.KeyExpiryDisabled {
		expiry = widgetRelativeTimestamp(device.Expires, time.Now())
	}
	version := device.ClientVersion
	if version == "" {
		version = "-"
	}
	tags := strings.Join(device.Tags, ", ")
	if tags == "" {
		tags = "-"
	}
	root := map[string]any{
		"address":        address,
		"expires":        expiry,
		"user":           device.User,
		"hostname":       device.Hostname,
		"name":           device.Name,
		"client_version": version,
		"os":             device.OS,
		"created":        device.Created,
		"tags":           tags,
	}
	return widgetDataFromRoot(root, widget.Fields, nil), nil
}

func fetchHeadscaleWidgetData(ctx context.Context, widget WidgetConfig) (WidgetData, error) {
	apiRoot, err := widgetAdapterRootURL(widget)
	if err != nil {
		return WidgetData{}, errors.New("Headscale API endpoint is invalid")
	}
	nodeID := strings.TrimSpace(widget.Options["nodeId"])
	requestURL, err := widgetMiscPathURL(apiRoot, "/api/v1/node", nodeID, "")
	if err != nil {
		return WidgetData{}, errors.New("Headscale API endpoint is invalid")
	}
	body, err := widgetMiscRequest(ctx, widget, http.MethodGet, requestURL, nil, http.Header{
		"Authorization": []string{"Bearer " + widget.Options["key"]},
	})
	if err != nil {
		return WidgetData{}, err
	}
	var response struct {
		Node struct {
			GivenName   string   `json:"givenName"`
			IPAddresses []string `json:"ipAddresses"`
		} `json:"node"`
	}
	if err := decodeWidgetAdapterJSON(body, &response); err != nil {
		return WidgetData{}, errors.New("Headscale node response must be valid JSON")
	}
	address := ""
	if len(response.Node.IPAddresses) > 0 {
		address = response.Node.IPAddresses[0]
	}
	root := map[string]any{
		"name":    response.Node.GivenName,
		"address": address,
	}
	return widgetDataFromRoot(root, widget.Fields, nil), nil
}

func fetchMailcowWidgetData(ctx context.Context, widget WidgetConfig) (WidgetData, error) {
	apiRoot, err := widgetAdapterRootURL(widget)
	if err != nil {
		return WidgetData{}, errors.New("Mailcow API endpoint is invalid")
	}
	requestURL, err := widgetMiscURL(apiRoot, "/api/v1/get/domain/all")
	if err != nil {
		return WidgetData{}, errors.New("Mailcow API endpoint is invalid")
	}
	body, err := widgetMiscRequest(ctx, widget, http.MethodGet, requestURL, nil, http.Header{
		"X-API-Key": []string{widget.Options["key"]},
	})
	if err != nil {
		return WidgetData{}, err
	}
	var domains []struct {
		Mailboxes any `json:"mboxes_in_domain"`
		Messages  any `json:"msgs_total"`
		Bytes     any `json:"bytes_total"`
	}
	if err := decodeWidgetAdapterJSON(body, &domains); err != nil {
		return WidgetData{}, errors.New("Mailcow domains response must be valid JSON")
	}
	mailboxes, messages, bytes := 0.0, 0.0, 0.0
	for _, domain := range domains {
		if value, err := numericFloat(domain.Mailboxes); err == nil {
			mailboxes += value
		}
		if value, err := numericFloat(domain.Messages); err == nil {
			messages += value
		}
		if value, err := numericFloat(domain.Bytes); err == nil {
			bytes += value
		}
	}
	root := map[string]any{
		"domains":   len(domains),
		"mailboxes": mailboxes,
		"mails":     messages,
		"storage":   widgetHumanBytes(bytes),
	}
	return widgetDataFromRoot(root, widget.Fields, nil), nil
}

func widgetRelativeTimestamp(value string, now time.Time) string {
	timestamp, err := time.Parse(time.RFC3339, value)
	if err != nil {
		return "-"
	}
	delta := now.Sub(timestamp)
	future := delta < 0
	if future {
		delta = -delta
	}
	if delta < 10*time.Second {
		return "Now"
	}
	var unitDuration time.Duration
	var unit string
	switch {
	case delta >= 365*24*time.Hour:
		unitDuration, unit = 365*24*time.Hour, "year"
	case delta >= 7*24*time.Hour:
		unitDuration, unit = 7*24*time.Hour, "week"
	case delta >= 24*time.Hour:
		unitDuration, unit = 24*time.Hour, "day"
	case delta >= time.Hour:
		unitDuration, unit = time.Hour, "hour"
	case delta >= time.Minute:
		unitDuration, unit = time.Minute, "minute"
	default:
		unitDuration, unit = time.Second, "second"
	}
	amount := int64(math.Ceil(float64(delta) / float64(unitDuration)))
	if amount != 1 {
		unit += "s"
	}
	direction := "ago"
	if future {
		direction = "from now"
	}
	return fmt.Sprintf("%d %s %s", amount, unit, direction)
}

func widgetBooleanText(value bool) string {
	if value {
		return "Yes"
	}
	return "No"
}

func widgetHumanBytes(value float64) string {
	if value <= 0 {
		return "0 B"
	}
	units := []string{"B", "KB", "MB", "GB", "TB"}
	unit := 0
	for value >= 1000 && unit < len(units)-1 {
		value /= 1000
		unit++
	}
	return fmt.Sprintf("%.1f %s", value, units[unit])
}

func widgetMiscPathURL(root *url.URL, prefix, segment, suffix string) (string, error) {
	parsedSuffix, err := url.Parse(suffix)
	if err != nil {
		return "", err
	}
	result := *root
	result.Path = strings.TrimRight(root.Path, "/") + prefix + "/" + segment + parsedSuffix.Path
	result.RawPath = strings.TrimRight(root.EscapedPath(), "/") + prefix + "/" + url.PathEscape(segment) + parsedSuffix.EscapedPath()
	result.RawQuery = parsedSuffix.RawQuery
	result.Fragment = ""
	return result.String(), nil
}

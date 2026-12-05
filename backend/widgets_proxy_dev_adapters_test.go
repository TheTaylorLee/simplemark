package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
)

func TestTraefikWidgetAdapterMapsOverviewCounts(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		username, password, ok := r.BasicAuth()
		if !ok || username != "traefik-user" || password != "traefik-password" {
			t.Errorf("Traefik basic auth = %q, %q, %v", username, password, ok)
		}
		if r.URL.Path != "/api/overview" {
			t.Errorf("Traefik path = %q", r.URL.Path)
		}
		_, _ = fmt.Fprint(w, `{"http":{
			"routers":{"total":8},"services":{"total":5},"middlewares":{"total":3}
		}}`)
	}))
	defer server.Close()

	widget := WidgetConfig{
		Type: "traefik", Name: "Traefik",
		Fields: []WidgetField{
			{Label: "Routers", Path: "routers"}, {Label: "Services", Path: "services"},
			{Label: "Middleware", Path: "middleware"},
		},
		Options: map[string]string{
			"endpoint": server.URL, "username": "traefik-user", "password": "traefik-password",
		},
	}
	data, err := fetchTraefikWidgetData(context.Background(), widget)
	if err != nil {
		t.Fatalf("fetchTraefikWidgetData returned error: %v", err)
	}
	assertMiscAdapterFieldValues(t, data.Fields, []string{"8", "5", "3"})
}

func TestNginxProxyManagerWidgetAdapterLogsInAndCountsHosts(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/tokens":
			var credentials map[string]string
			if err := json.NewDecoder(r.Body).Decode(&credentials); err != nil {
				t.Errorf("decode NPM login body: %v", err)
			}
			if credentials["identity"] != "viewer" || credentials["secret"] != "viewer-secret" {
				t.Errorf("NPM credentials = %#v", credentials)
			}
			_, _ = fmt.Fprint(w, `{"token":"npm-token"}`)
		case "/api/nginx/proxy-hosts":
			if r.Header.Get("Authorization") != "Bearer npm-token" {
				t.Errorf("NPM Authorization = %q", r.Header.Get("Authorization"))
			}
			_, _ = fmt.Fprint(w, `[{"enabled":true},{"enabled":false},{"enabled":true}]`)
		default:
			t.Errorf("unexpected NPM path %q", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	widget := WidgetConfig{
		Type: "nginx-proxy-manager", Name: "Nginx Proxy Manager",
		Fields: []WidgetField{
			{Label: "Enabled", Path: "enabled"}, {Label: "Disabled", Path: "disabled"},
			{Label: "Total", Path: "total"},
		},
		Options: map[string]string{"endpoint": server.URL, "username": "viewer", "password": "viewer-secret"},
	}
	data, err := fetchNginxProxyManagerWidgetData(context.Background(), widget)
	if err != nil {
		t.Fatalf("fetchNginxProxyManagerWidgetData returned error: %v", err)
	}
	assertMiscAdapterFieldValues(t, data.Fields, []string{"2", "1", "3"})
}

func TestAzureDevOpsWidgetAdapterMapsPipelineAndPullRequestTotals(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Basic "+base64StringForTest("$:azure-token") {
			t.Errorf("Azure DevOps Authorization = %q", r.Header.Get("Authorization"))
		}
		switch r.URL.Path {
		case "/org/project/_apis/build/Builds":
			if r.URL.Query().Get("definitions") != "42" || r.URL.Query().Get("branchName") != "refs/heads/main" ||
				r.URL.Query().Get("api-version") != "7.1" {
				t.Errorf("Azure pipeline query = %s", r.URL.RawQuery)
			}
			_, _ = fmt.Fprint(w, `{"count":1,"value":[{"result":"succeeded","status":"completed"}]}`)
		case "/org/project/_apis/git/repositories/repo/id/pullrequests":
			if r.URL.Query().Get("searchCriteria.status") != "active" {
				t.Errorf("Azure PR query = %s", r.URL.RawQuery)
			}
			_, _ = fmt.Fprint(w, `{"count":3,"value":[
				{"createdBy":{"uniqueName":"user@example.com"},"reviewers":[{"vote":5}]},
				{"createdBy":{"uniqueName":"user@example.com"},"reviewers":[{"vote":0}]},
				{"createdBy":{"uniqueName":"other@example.com"},"reviewers":[{"vote":10}]}
			]}`)
		default:
			t.Errorf("unexpected Azure DevOps escaped path %q", r.URL.EscapedPath())
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	widget := WidgetConfig{
		Type: "azuredevops", Name: "Azure DevOps", Width: 4, Height: 1,
		Fields: []WidgetField{
			{Label: "Result", Path: "result"}, {Label: "Total PRs", Path: "totalPrs"},
			{Label: "My PRs", Path: "myPrs"}, {Label: "Approved", Path: "approved"},
		},
		Options: map[string]string{
			"organization": "org", "project": "project", "definitionId": "42",
			"branchName": "refs/heads/main", "userEmail": "user@example.com",
			"repositoryId": "repo/id", "key": "azure-token",
		},
	}
	if err := validateWidgetConfig(widget); err != nil {
		t.Fatalf("Azure DevOps config should not require a configurable endpoint: %v", err)
	}
	root, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	data, err := fetchAzureDevOpsWidgetDataAtRoot(context.Background(), widget, root)
	if err != nil {
		t.Fatalf("fetchAzureDevOpsWidgetDataAtRoot returned error: %v", err)
	}
	assertMiscAdapterFieldValues(t, data.Fields, []string{"succeeded", "3", "2", "1"})
}

func base64StringForTest(value string) string {
	return base64.StdEncoding.EncodeToString([]byte(value))
}

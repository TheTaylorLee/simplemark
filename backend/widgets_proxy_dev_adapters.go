package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"
)

func init() {
	registerWidgetAdapter(WidgetDefinition{
		Type:     "traefik",
		Name:     "Traefik",
		Category: "Network",
		Options: []WidgetOption{
			{Name: "endpoint", Label: "Traefik URL", Type: "url", Required: true},
			{Name: "username", Label: "Username (optional)", Type: "text"},
			{Name: "password", Label: "Password (optional)", Type: "password", Secret: true},
		},
		DefaultFields: []WidgetField{
			{Label: "Routers", Path: "routers"},
			{Label: "Services", Path: "services"},
			{Label: "Middleware", Path: "middleware"},
		},
	}, fetchTraefikWidgetData)

	registerWidgetAdapter(WidgetDefinition{
		Type:     "nginx-proxy-manager",
		Name:     "Nginx Proxy Manager",
		Category: "Network",
		Options: []WidgetOption{
			{Name: "endpoint", Label: "Nginx Proxy Manager URL", Type: "url", Required: true},
			{Name: "username", Label: "View-only username", Type: "text", Required: true},
			{Name: "password", Label: "View-only password", Type: "password", Required: true, Secret: true},
		},
		DefaultFields: []WidgetField{
			{Label: "Enabled", Path: "enabled"},
			{Label: "Disabled", Path: "disabled"},
			{Label: "Total", Path: "total"},
		},
		FieldHelp: "Use a view-only Nginx Proxy Manager account.",
	}, fetchNginxProxyManagerWidgetData)

	registerWidgetAdapter(WidgetDefinition{
		Type:     "azuredevops",
		Name:     "Azure DevOps",
		Category: "Development",
		Options: []WidgetOption{
			{Name: "organization", Label: "Organization", Type: "text", Required: true},
			{Name: "project", Label: "Project", Type: "text", Required: true},
			{Name: "definitionId", Label: "Pipeline definition ID", Type: "text", Required: true},
			{Name: "branchName", Label: "Branch name (optional)", Type: "text"},
			{Name: "userEmail", Label: "Pull request owner email (optional)", Type: "text"},
			{Name: "repositoryId", Label: "Pull request repository ID (optional)", Type: "text"},
			{Name: "key", Label: "Personal access token", Type: "password", Required: true, Secret: true},
		},
		DefaultFields: []WidgetField{
			{Label: "Pipeline result", Path: "result"},
			{Label: "Pipeline status", Path: "status"},
		},
		FieldHelp: "Configure both owner email and repository ID to also display open pull request totals, your PRs, and approved PRs.",
	}, fetchAzureDevOpsWidgetData)
}

func fetchTraefikWidgetData(ctx context.Context, widget WidgetConfig) (WidgetData, error) {
	root, err := widgetAdapterRootURL(widget)
	if err != nil {
		return WidgetData{}, errors.New("Traefik API endpoint is invalid")
	}
	endpoint, err := widgetMiscURL(root, "/api/overview")
	if err != nil {
		return WidgetData{}, errors.New("Traefik API endpoint is invalid")
	}
	var headers http.Header
	if username := widget.Options["username"]; username != "" {
		headers = http.Header{"Authorization": []string{
			basicWidgetAuthorization(username, widget.Options["password"]),
		}}
	}
	body, err := widgetMiscRequest(ctx, widget, http.MethodGet, endpoint, nil, headers)
	if err != nil {
		return WidgetData{}, err
	}
	var overview struct {
		HTTP struct {
			Routers struct {
				Total int `json:"total"`
			} `json:"routers"`
			Services struct {
				Total int `json:"total"`
			} `json:"services"`
			Middlewares struct {
				Total int `json:"total"`
			} `json:"middlewares"`
		} `json:"http"`
	}
	if err := decodeWidgetAdapterJSON(body, &overview); err != nil {
		return WidgetData{}, errors.New("Traefik overview response must be valid JSON")
	}
	rootData := map[string]any{
		"routers": overview.HTTP.Routers.Total, "services": overview.HTTP.Services.Total,
		"middleware": overview.HTTP.Middlewares.Total,
	}
	return widgetDataFromRoot(rootData, widget.Fields, nil), nil
}

func fetchNginxProxyManagerWidgetData(ctx context.Context, widget WidgetConfig) (WidgetData, error) {
	root, err := widgetAdapterRootURL(widget)
	if err != nil {
		return WidgetData{}, errors.New("Nginx Proxy Manager API endpoint is invalid")
	}
	loginURL, err := widgetMiscURL(root, "/api/tokens")
	if err != nil {
		return WidgetData{}, errors.New("Nginx Proxy Manager API endpoint is invalid")
	}
	loginBody, err := json.Marshal(map[string]string{
		"identity": widget.Options["username"],
		"secret":   widget.Options["password"],
	})
	if err != nil {
		return WidgetData{}, errors.New("Could not create Nginx Proxy Manager login request")
	}
	loginResponse, err := widgetMiscRequest(ctx, widget, http.MethodPost, loginURL, loginBody,
		http.Header{"Content-Type": []string{"application/json"}})
	if err != nil {
		return WidgetData{}, err
	}
	var login struct {
		Token string `json:"token"`
	}
	if err := decodeWidgetAdapterJSON(loginResponse, &login); err != nil || login.Token == "" {
		return WidgetData{}, errors.New("Nginx Proxy Manager login response did not contain a token")
	}
	hostsURL, err := widgetMiscURL(root, "/api/nginx/proxy-hosts")
	if err != nil {
		return WidgetData{}, errors.New("Nginx Proxy Manager API endpoint is invalid")
	}
	hostsBody, err := widgetMiscRequest(ctx, widget, http.MethodGet, hostsURL, nil,
		http.Header{"Authorization": []string{"Bearer " + login.Token}})
	if err != nil {
		return WidgetData{}, err
	}
	var hosts []struct {
		Enabled bool `json:"enabled"`
	}
	if err := decodeWidgetAdapterJSON(hostsBody, &hosts); err != nil {
		return WidgetData{}, errors.New("Nginx Proxy Manager proxy hosts response must be valid JSON")
	}
	enabled := 0
	for _, host := range hosts {
		if host.Enabled {
			enabled++
		}
	}
	rootData := map[string]any{"enabled": enabled, "disabled": len(hosts) - enabled, "total": len(hosts)}
	return widgetDataFromRoot(rootData, widget.Fields, nil), nil
}

func fetchAzureDevOpsWidgetData(ctx context.Context, widget WidgetConfig) (WidgetData, error) {
	root, err := url.Parse("https://dev.azure.com")
	if err != nil {
		return WidgetData{}, errors.New("Azure DevOps API endpoint is invalid")
	}
	return fetchAzureDevOpsWidgetDataAtRoot(ctx, widget, root)
}

func fetchAzureDevOpsWidgetDataAtRoot(ctx context.Context, widget WidgetConfig, root *url.URL) (WidgetData, error) {
	for _, option := range []string{"organization", "project", "definitionId", "key"} {
		if strings.TrimSpace(widget.Options[option]) == "" {
			return WidgetData{}, errors.New("Azure DevOps organization, project, pipeline definition ID, and token are required")
		}
	}
	orgURL, err := widgetMiscPathURL(root, "", widget.Options["organization"], "")
	if err != nil {
		return WidgetData{}, errors.New("Azure DevOps organization is invalid")
	}
	projectRoot, err := url.Parse(orgURL)
	if err != nil {
		return WidgetData{}, errors.New("Azure DevOps API endpoint is invalid")
	}
	projectURL, err := widgetMiscPathURL(projectRoot, "", widget.Options["project"], "")
	if err != nil {
		return WidgetData{}, errors.New("Azure DevOps project is invalid")
	}
	projectRoot, err = url.Parse(projectURL)
	if err != nil {
		return WidgetData{}, errors.New("Azure DevOps API endpoint is invalid")
	}
	pipelineURL, err := widgetMiscURL(projectRoot, "/_apis/build/Builds")
	if err != nil {
		return WidgetData{}, errors.New("Azure DevOps API endpoint is invalid")
	}
	pipelineParsed, err := url.Parse(pipelineURL)
	if err != nil {
		return WidgetData{}, errors.New("Azure DevOps API endpoint is invalid")
	}
	pipelineQuery := pipelineParsed.Query()
	pipelineQuery.Set("definitions", widget.Options["definitionId"])
	pipelineQuery.Set("api-version", "7.1")
	if branch := widget.Options["branchName"]; branch != "" {
		pipelineQuery.Set("branchName", branch)
	}
	pipelineParsed.RawQuery = pipelineQuery.Encode()
	headers := http.Header{
		"Authorization": []string{basicWidgetAuthorization("$", widget.Options["key"])},
		"Accept":        []string{"application/json"},
	}
	pipelineBody, err := widgetMiscRequest(ctx, widget, http.MethodGet, pipelineParsed.String(), nil, headers)
	if err != nil {
		return WidgetData{}, err
	}
	var pipeline struct {
		Value []struct {
			Result string `json:"result"`
			Status string `json:"status"`
		} `json:"value"`
	}
	if err := decodeWidgetAdapterJSON(pipelineBody, &pipeline); err != nil {
		return WidgetData{}, errors.New("Azure DevOps pipeline response must be valid JSON")
	}
	result, status := "", ""
	if len(pipeline.Value) > 0 {
		result, status = pipeline.Value[0].Result, pipeline.Value[0].Status
	}
	rootData := map[string]any{"result": result, "status": status}
	email, repositoryID := strings.TrimSpace(widget.Options["userEmail"]), strings.TrimSpace(widget.Options["repositoryId"])
	if (email == "") != (repositoryID == "") {
		return WidgetData{}, errors.New("Azure DevOps pull request email and repository ID must both be configured")
	}
	if email != "" {
		repositoryURL, err := widgetMiscPathURL(projectRoot, "/_apis/git/repositories", repositoryID, "/pullrequests")
		if err != nil {
			return WidgetData{}, errors.New("Azure DevOps repository ID is invalid")
		}
		prURL, err := url.Parse(repositoryURL)
		if err != nil {
			return WidgetData{}, errors.New("Azure DevOps pull request endpoint is invalid")
		}
		prQuery := prURL.Query()
		prQuery.Set("searchCriteria.status", "active")
		prQuery.Set("api-version", "7.1")
		prURL.RawQuery = prQuery.Encode()
		prBody, err := widgetMiscRequest(ctx, widget, http.MethodGet, prURL.String(), nil, headers)
		if err != nil {
			return WidgetData{}, err
		}
		var pullRequests struct {
			Count json.Number `json:"count"`
			Value []struct {
				CreatedBy struct {
					UniqueName string `json:"uniqueName"`
				} `json:"createdBy"`
				Reviewers []struct {
					Vote int `json:"vote"`
				} `json:"reviewers"`
			} `json:"value"`
		}
		if err := decodeWidgetAdapterJSON(prBody, &pullRequests); err != nil {
			return WidgetData{}, errors.New("Azure DevOps pull request response must be valid JSON")
		}
		total, err := numericFloat(pullRequests.Count)
		if err != nil {
			total = float64(len(pullRequests.Value))
		}
		myPRs, approved := 0, 0
		for _, pullRequest := range pullRequests.Value {
			if !strings.EqualFold(pullRequest.CreatedBy.UniqueName, email) {
				continue
			}
			myPRs++
			for _, reviewer := range pullRequest.Reviewers {
				if reviewer.Vote == 5 || reviewer.Vote == 10 {
					approved++
					break
				}
			}
		}
		rootData["totalPrs"] = total
		rootData["myPrs"] = myPRs
		rootData["approved"] = approved
	}
	return widgetDataFromRoot(rootData, widget.Fields, nil), nil
}

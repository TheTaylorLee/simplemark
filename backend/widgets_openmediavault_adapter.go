package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/cookiejar"
	"strconv"
	"strings"
	"time"
)

func init() {
	registerWidgetAdapter(WidgetDefinition{
		Type:     "openmediavault",
		Name:     "OpenMediaVault",
		Category: "Storage",
		Options: []WidgetOption{
			{Name: "endpoint", Label: "OpenMediaVault URL", Type: "url", Required: true},
			{Name: "username", Label: "Username", Type: "text", Required: true},
			{Name: "password", Label: "Password", Type: "password", Required: true, Secret: true},
			{Name: "method", Label: "Data method", Type: "select", Default: "downloader.getDownloadList", Choices: []string{"services.getStatus", "smart.getListBg", "downloader.getDownloadList"}},
		},
		DefaultFields: []WidgetField{
			{Label: "Downloading", Path: "downloading"},
			{Label: "Total downloads", Path: "total"},
		},
		FieldHelp: "Method fields: services.getStatus (running, stopped, total), smart.getListBg (passed, failed), or downloader.getDownloadList (downloading, total). The default method preserves the download-queue view.",
	}, fetchOpenMediaVaultWidgetData)
}

func fetchOpenMediaVaultWidgetData(ctx context.Context, widget WidgetConfig) (WidgetData, error) {
	root, err := widgetAdapterRootURL(widget)
	if err != nil {
		return WidgetData{}, errors.New("OpenMediaVault endpoint is invalid")
	}
	username := strings.TrimSpace(widget.Options["username"])
	password := widget.Options["password"]
	if username == "" || password == "" {
		return WidgetData{}, errors.New("OpenMediaVault username and password are required")
	}
	endpoint, err := widgetMiscURL(root, "/rpc.php")
	if err != nil {
		return WidgetData{}, errors.New("OpenMediaVault API endpoint is invalid")
	}
	jar, err := cookiejar.New(nil)
	if err != nil {
		return WidgetData{}, errors.New("Could not create an OpenMediaVault session")
	}
	client := newWidgetMiscClient(jar)
	rpc := func(service, method string, params map[string]any) ([]byte, error) {
		body, err := json.Marshal(map[string]any{
			"service": service,
			"method":  method,
			"params":  params,
		})
		if err != nil {
			return nil, errors.New("Could not create an OpenMediaVault RPC request")
		}
		headers := http.Header{"Content-Type": []string{"application/json"}}
		status, response, err := widgetMiscDo(ctx, client, widget, http.MethodPost, endpoint, body, headers)
		if err != nil {
			return nil, err
		}
		if status < 200 || status >= 300 {
			return nil, errors.New("OpenMediaVault RPC request was rejected")
		}
		return response, nil
	}
	loginBody, err := rpc("session", "login", map[string]any{"username": username, "password": password})
	if err != nil {
		return WidgetData{}, err
	}
	var login struct {
		Response struct {
			Authenticated bool   `json:"authenticated"`
			Status        string `json:"status"`
		} `json:"response"`
	}
	if err := decodeWidgetAdapterJSON(loginBody, &login); err != nil ||
		(!login.Response.Authenticated && login.Response.Status != "authenticated") {
		return WidgetData{}, errors.New("OpenMediaVault login failed")
	}
	method := strings.TrimSpace(widget.Options["method"])
	if method == "" {
		method = "downloader.getDownloadList"
	}
	service, rpcMethod, ok := strings.Cut(method, ".")
	if !ok || (method != "services.getStatus" && method != "smart.getListBg" && method != "downloader.getDownloadList") {
		return WidgetData{}, errors.New("OpenMediaVault method is invalid")
	}
	queueBody, err := rpc(service, rpcMethod, map[string]any{"limit": -1, "start": 0})
	if err != nil {
		return WidgetData{}, err
	}
	if method == "smart.getListBg" {
		var background struct {
			Response string `json:"response"`
		}
		if err := decodeWidgetAdapterJSON(queueBody, &background); err != nil || background.Response == "" {
			return WidgetData{}, errors.New("OpenMediaVault SMART response is invalid")
		}
		var outputBody []byte
		for position := 0; position < 50; position++ {
			outputBody, err = rpc("exec", "getOutput", map[string]any{"pos": position, "filename": background.Response})
			if err != nil {
				return WidgetData{}, err
			}
			var output struct {
				Response struct {
					Running       bool            `json:"running"`
					OutputPending bool            `json:"outputPending"`
					Position      json.Number     `json:"pos"`
					Output        json.RawMessage `json:"output"`
				} `json:"response"`
			}
			if err := decodeWidgetAdapterJSON(outputBody, &output); err != nil {
				return WidgetData{}, errors.New("OpenMediaVault SMART output is invalid")
			}
			if output.Response.Running || output.Response.OutputPending {
				if next, err := strconv.Atoi(output.Response.Position.String()); err == nil {
					position = next - 1
				}
				timer := time.NewTimer(500 * time.Millisecond)
				select {
				case <-ctx.Done():
					timer.Stop()
					return WidgetData{}, ctx.Err()
				case <-timer.C:
				}
				continue
			}
			if len(output.Response.Output) == 0 || string(output.Response.Output) == "null" {
				return WidgetData{}, errors.New("OpenMediaVault SMART output is empty")
			}
			outputBody = output.Response.Output
			var outputText string
			if json.Unmarshal(output.Response.Output, &outputText) == nil {
				outputBody = []byte(outputText)
			}
			break
		}
		var result struct {
			Data []struct {
				Monitor       bool   `json:"monitor"`
				OverallStatus string `json:"overallstatus"`
			} `json:"data"`
		}
		if err := decodeWidgetAdapterJSON(outputBody, &result); err != nil || result.Data == nil {
			return WidgetData{}, errors.New("OpenMediaVault SMART data is invalid")
		}
		passed, failed := 0, 0
		for _, disk := range result.Data {
			if !disk.Monitor {
				continue
			}
			if disk.OverallStatus == "GOOD" {
				passed++
			} else {
				failed++
			}
		}
		return widgetDataFromRoot(map[string]any{"passed": passed, "failed": failed}, widget.Fields, nil), nil
	}
	var response struct {
		Response struct {
			Data []struct {
				Downloading bool `json:"downloading"`
				Running     bool `json:"running"`
			} `json:"data"`
		} `json:"response"`
	}
	if err := decodeWidgetAdapterJSON(queueBody, &response); err != nil || response.Response.Data == nil {
		return WidgetData{}, errors.New("OpenMediaVault response is invalid")
	}
	if method == "services.getStatus" {
		running := 0
		for _, item := range response.Response.Data {
			if item.Running {
				running++
			}
		}
		values := map[string]any{"running": running, "stopped": len(response.Response.Data) - running, "total": len(response.Response.Data)}
		return widgetDataFromRoot(values, widget.Fields, nil), nil
	}
	downloading := 0
	for _, download := range response.Response.Data {
		if download.Downloading {
			downloading++
		}
	}
	values := map[string]any{"downloading": downloading, "total": len(response.Response.Data)}
	return widgetDataFromRoot(values, widget.Fields, nil), nil
}

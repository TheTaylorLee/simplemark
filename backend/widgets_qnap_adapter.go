package main

import (
	"context"
	"encoding/base64"
	"encoding/xml"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

func init() {
	registerWidgetAdapter(WidgetDefinition{
		Type:     "qnap",
		Name:     "QNAP",
		Category: "Storage",
		Options: []WidgetOption{
			{Name: "endpoint", Label: "QNAP URL", Type: "url", Required: true},
			{Name: "username", Label: "Username", Type: "text", Required: true},
			{Name: "password", Label: "Password", Type: "password", Required: true, Secret: true},
			{Name: "volume", Label: "Volume label (optional)", Type: "text"},
		},
		DefaultFields: []WidgetField{
			{Label: "Volume total", Path: "volumeTotal"},
			{Label: "Volume used", Path: "volumeUsed"},
			{Label: "Volume free", Path: "volumeFree"},
		},
		FieldHelp: "Shows aggregate volume capacity only. CPU, memory, and temperature monitoring are omitted.",
	}, fetchQNAPWidgetData)
}

type qnapXMLNode struct {
	XMLName  xml.Name
	Text     string        `xml:",chardata"`
	Children []qnapXMLNode `xml:",any"`
}

func fetchQNAPWidgetData(ctx context.Context, widget WidgetConfig) (WidgetData, error) {
	root, err := widgetAdapterRootURL(widget)
	if err != nil {
		return WidgetData{}, errors.New("QNAP endpoint is invalid")
	}
	username := strings.TrimSpace(widget.Options["username"])
	password := widget.Options["password"]
	if username == "" || password == "" {
		return WidgetData{}, errors.New("QNAP username and password are required")
	}
	loginURL, err := widgetMiscURL(root, "/cgi-bin/authLogin.cgi")
	if err != nil {
		return WidgetData{}, errors.New("QNAP login endpoint is invalid")
	}
	loginForm := url.Values{
		"user": {username},
		"pwd":  {base64.StdEncoding.EncodeToString([]byte(password))},
	}
	loginBody, err := widgetMiscRequest(ctx, widget, http.MethodPost, loginURL, []byte(loginForm.Encode()),
		http.Header{"Content-Type": []string{"application/x-www-form-urlencoded"}})
	if err != nil {
		return WidgetData{}, err
	}
	loginXML, err := decodeQNAPXML(loginBody)
	if err != nil {
		return WidgetData{}, errors.New("QNAP login response is invalid")
	}
	session := qnapFindText(loginXML, "authSid")
	if session == "" {
		return WidgetData{}, errors.New("QNAP login response did not contain a session")
	}
	queryURL, err := widgetMiscURL(root, "/cgi-bin/management/chartReq.cgi?chart_func=disk_usage&disk_select=all&include=all")
	if err != nil {
		return WidgetData{}, errors.New("QNAP volume endpoint is invalid")
	}
	parsed, err := url.Parse(queryURL)
	if err != nil {
		return WidgetData{}, errors.New("QNAP volume endpoint is invalid")
	}
	query := parsed.Query()
	query.Set("sid", session)
	parsed.RawQuery = query.Encode()
	volumeBody, err := widgetMiscRequest(ctx, widget, http.MethodGet, parsed.String(), nil, nil)
	if err != nil {
		return WidgetData{}, err
	}
	volumeXML, err := decodeQNAPXML(volumeBody)
	if err != nil {
		return WidgetData{}, errors.New("QNAP volume response is invalid")
	}
	usage := qnapFindNodes(volumeXML, "volumeUse")
	if len(usage) == 0 {
		if node := qnapFindNode(volumeXML, "volumeUseList"); node != nil {
			usage = qnapFindNodes(*node, "volumeUse")
		}
	}
	if len(usage) == 0 {
		return WidgetData{}, errors.New("QNAP response did not contain volume usage")
	}
	selectedVolume := strings.TrimSpace(widget.Options["volume"])
	selectedValue := ""
	if selectedVolume != "" {
		for _, volume := range qnapFindNodes(volumeXML, "volume") {
			if qnapFindText(volume, "volumeLabel") == selectedVolume {
				selectedValue = qnapFindText(volume, "volumeValue")
				break
			}
		}
		if selectedValue == "" {
			return WidgetData{}, errors.New("QNAP selected volume was not found")
		}
	}
	var total, free int64
	for _, volume := range usage {
		if selectedValue != "" && qnapFindText(volume, "volumeValue") != selectedValue {
			continue
		}
		volumeTotal, err := strconv.ParseInt(qnapFindText(volume, "total_size"), 10, 64)
		if err != nil || volumeTotal < 0 {
			return WidgetData{}, errors.New("QNAP volume total size is invalid")
		}
		volumeFree, err := strconv.ParseInt(qnapFindText(volume, "free_size"), 10, 64)
		if err != nil || volumeFree < 0 || volumeFree > volumeTotal {
			return WidgetData{}, errors.New("QNAP volume free size is invalid")
		}
		const maxInt64 = int64(^uint64(0) >> 1)
		if volumeTotal > maxInt64-total || volumeFree > maxInt64-free {
			return WidgetData{}, errors.New("QNAP volume sizes exceed supported limits")
		}
		total += volumeTotal
		free += volumeFree
	}
	if selectedValue != "" && total == 0 {
		return WidgetData{}, errors.New("QNAP selected volume usage was not found")
	}
	values := map[string]any{
		"volumeTotal": formatDownloadAdapterSize(float64(total)),
		"volumeUsed":  formatDownloadAdapterSize(float64(total - free)),
		"volumeFree":  formatDownloadAdapterSize(float64(free)),
	}
	return widgetDataFromRoot(values, widget.Fields, nil), nil
}

func decodeQNAPXML(body []byte) (qnapXMLNode, error) {
	var root qnapXMLNode
	if err := xml.Unmarshal(body, &root); err != nil {
		return qnapXMLNode{}, err
	}
	return root, nil
}

func qnapFindNode(node qnapXMLNode, name string) *qnapXMLNode {
	if node.XMLName.Local == name {
		return &node
	}
	for index := range node.Children {
		if found := qnapFindNode(node.Children[index], name); found != nil {
			return found
		}
	}
	return nil
}

func qnapFindNodes(node qnapXMLNode, name string) []qnapXMLNode {
	var matches []qnapXMLNode
	if node.XMLName.Local == name {
		matches = append(matches, node)
	}
	for _, child := range node.Children {
		matches = append(matches, qnapFindNodes(child, name)...)
	}
	return matches
}

func qnapFindText(node qnapXMLNode, name string) string {
	found := qnapFindNode(node, name)
	if found == nil {
		return ""
	}
	return strings.TrimSpace(found.Text)
}

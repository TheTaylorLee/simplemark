package main

import (
	"context"
	"encoding/xml"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
)

func init() {
	registerWidgetAdapter(WidgetDefinition{
		Type:     "fritzbox",
		Name:     "Fritz!Box",
		Category: "Network",
		Options: []WidgetOption{
			{Name: "endpoint", Label: "Fritz!Box URL", Type: "url", Required: true},
		},
		DefaultFields: []WidgetField{
			{Label: "External IPv4", Path: "externalIPAddress"},
			{Label: "Received", Path: "received"},
			{Label: "Sent", Path: "sent"},
		},
		FieldHelp: "Available fields: externalIPAddress, externalIPv6Address, externalIPv6Prefix, received, and sent. Connection health, uptime, and link-performance fields are omitted.",
	}, fetchFritzBoxWidgetData)
}

func fetchFritzBoxWidgetData(ctx context.Context, widget WidgetConfig) (WidgetData, error) {
	root, err := widgetAdapterRootURL(widget)
	if err != nil {
		return WidgetData{}, errors.New("Fritz!Box endpoint is invalid")
	}
	port := "49000"
	if root.Scheme == "https" {
		port = "49443"
	}
	apiRoot := *root
	apiRoot.Host = net.JoinHostPort(root.Hostname(), port)
	apiRoot.Path = ""
	apiRoot.RawQuery = ""
	apiRoot.Fragment = ""
	return fetchFritzBoxWidgetDataAtRoot(ctx, widget, &apiRoot)
}

func fetchFritzBoxWidgetDataAtRoot(ctx context.Context, widget WidgetConfig, apiRoot *url.URL) (WidgetData, error) {
	requests := []struct {
		service string
		action  string
		path    string
		targets []string
	}{
		{
			service: "WANIPConnection",
			action:  "GetExternalIPAddress",
			path:    "/igdupnp/control/WANIPConn1",
			targets: []string{"externalIPAddress"},
		},
		{
			service: "WANIPConnection",
			action:  "X_AVM_DE_GetExternalIPv6Address",
			path:    "/igdupnp/control/WANIPConn1",
			targets: []string{"externalIPv6Address"},
		},
		{
			service: "WANIPConnection",
			action:  "X_AVM_DE_GetIPv6Prefix",
			path:    "/igdupnp/control/WANIPConn1",
			targets: []string{"externalIPv6Prefix"},
		},
		{
			service: "WANCommonInterfaceConfig",
			action:  "GetAddonInfos",
			path:    "/igdupnp/control/WANCommonIFC1",
			targets: []string{"received", "sent"},
		},
	}
	values := make(map[string]any)
	for _, request := range requests {
		needed := false
		for _, field := range widget.Fields {
			for _, target := range request.targets {
				if field.Path == target {
					needed = true
					break
				}
			}
		}
		if !needed {
			continue
		}
		response, err := fetchFritzBoxSOAP(ctx, widget, apiRoot, request.service, request.action, request.path)
		if err != nil {
			return WidgetData{}, err
		}
		for _, target := range request.targets {
			switch target {
			case "externalIPAddress":
				values[target] = response["NewExternalIPAddress"]
			case "externalIPv6Address":
				values[target] = response["NewExternalIPv6Address"]
			case "externalIPv6Prefix":
				prefix, length := response["NewIPv6Prefix"], response["NewPrefixLength"]
				if prefix != "" && length != "" {
					values[target] = prefix + "/" + length
				} else {
					values[target] = prefix
				}
			case "received":
				values[target] = response["NewX_AVM_DE_TotalBytesReceived64"]
			case "sent":
				values[target] = response["NewX_AVM_DE_TotalBytesSent64"]
			}
		}
	}
	return widgetDataFromRoot(values, widget.Fields, nil), nil
}

func fetchFritzBoxSOAP(ctx context.Context, widget WidgetConfig, root *url.URL, service, action, path string) (map[string]string, error) {
	endpoint, err := widgetMiscURL(root, path)
	if err != nil {
		return nil, errors.New("Fritz!Box SOAP endpoint is invalid")
	}
	body := "<?xml version='1.0' encoding='utf-8'?>" +
		"<s:Envelope s:encodingStyle='http://schemas.xmlsoap.org/soap/encoding/' xmlns:s='http://schemas.xmlsoap.org/soap/envelope/'>" +
		"<s:Body><u:" + action + " xmlns:u='urn:schemas-upnp-org:service:" + service + ":1' /></s:Body></s:Envelope>"
	response, err := widgetMiscRequest(ctx, widget, http.MethodPost, endpoint, []byte(body), http.Header{
		"Content-Type": []string{"text/xml; charset=utf-8"},
		"SoapAction":   []string{"urn:schemas-upnp-org:service:" + service + ":1#" + action},
	})
	if err != nil {
		return nil, err
	}
	values := make(map[string]string)
	decoder := xml.NewDecoder(strings.NewReader(string(response)))
	var elements []string
	for {
		token, err := decoder.Token()
		if err != nil {
			if errors.Is(err, io.EOF) {
				break
			}
			return nil, errors.New("Fritz!Box SOAP response is invalid")
		}
		switch value := token.(type) {
		case xml.StartElement:
			elements = append(elements, value.Name.Local)
		case xml.CharData:
			if len(elements) > 0 {
				name := elements[len(elements)-1]
				values[name] += string(value)
			}
		case xml.EndElement:
			if len(elements) == 0 {
				return nil, errors.New("Fritz!Box SOAP response is invalid")
			}
			elements = elements[:len(elements)-1]
		}
	}
	for name, value := range values {
		values[name] = strings.TrimSpace(value)
	}
	return values, nil
}

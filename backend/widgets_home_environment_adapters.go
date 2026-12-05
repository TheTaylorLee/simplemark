package main

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"math"
	"net/http"
	"strings"
)

func init() {
	registerWidgetAdapter(WidgetDefinition{
		Type:     "evcc",
		Name:     "EVCC",
		Category: "Home",
		Options: []WidgetOption{
			{Name: "endpoint", Label: "EVCC URL", Type: "url", Required: true},
		},
		DefaultFields: []WidgetField{
			{Label: "Solar power", Path: "pv_power"},
			{Label: "Grid power", Path: "grid_power"},
			{Label: "Home power", Path: "home_power"},
			{Label: "Charging power", Path: "charge_power"},
		},
		FieldHelp: "Shows solar, grid, home, and vehicle charging power in kilowatts.",
	}, fetchEVCCWidgetData)

	registerWidgetAdapter(WidgetDefinition{
		Type:     "lubelogger",
		Name:     "LubeLogger",
		Category: "Home",
		Options: []WidgetOption{
			{Name: "endpoint", Label: "LubeLogger URL", Type: "url", Required: true},
			{Name: "username", Label: "Username", Type: "text", Required: true},
			{Name: "password", Label: "Password", Type: "password", Required: true, Secret: true},
			{Name: "vehicleID", Label: "Vehicle ID (optional)", Type: "text"},
		},
		DefaultFields: []WidgetField{
			{Label: "Vehicles", Path: "vehicles"},
			{Label: "Service records", Path: "serviceRecords"},
			{Label: "Reminders", Path: "reminders"},
		},
		FieldHelp: "Available fields: vehicles, serviceRecords, reminders, vehicle, and nextReminder. Set a vehicle ID to show that vehicle's details.",
	}, fetchLubeLoggerWidgetData)

	registerWidgetAdapter(WidgetDefinition{
		Type:     "plantit",
		Name:     "Plant-it",
		Category: "Home",
		Options: []WidgetOption{
			{Name: "endpoint", Label: "Plant-it API URL", Type: "url", Required: true},
			{Name: "key", Label: "API key", Type: "password", Required: true, Secret: true},
		},
		DefaultFields: []WidgetField{
			{Label: "Events", Path: "events"},
			{Label: "Plants", Path: "plants"},
			{Label: "Photos", Path: "photos"},
			{Label: "Species", Path: "species"},
		},
		FieldHelp: "Available fields: events, plants, photos, and species.",
	}, fetchPlantItWidgetData)

	registerWidgetAdapter(WidgetDefinition{
		Type:     "opendtu",
		Name:     "OpenDTU",
		Category: "Home",
		Options: []WidgetOption{
			{Name: "endpoint", Label: "OpenDTU URL", Type: "url", Required: true},
		},
		DefaultFields: []WidgetField{
			{Label: "Today's yield", Path: "yieldDay"},
			{Label: "Relative power", Path: "relativePower"},
			{Label: "Power", Path: "absolutePower"},
			{Label: "Limit", Path: "limit"},
		},
		FieldHelp: "Reads current inverter yield and power from the OpenDTU live-data API.",
	}, fetchOpenDTUWidgetData)
}

func fetchEVCCWidgetData(ctx context.Context, widget WidgetConfig) (WidgetData, error) {
	apiRoot, err := widgetAdapterRootURL(widget)
	if err != nil {
		return WidgetData{}, errors.New("EVCC API endpoint is invalid")
	}
	requestURL, err := widgetMiscURL(apiRoot, "/api/state")
	if err != nil {
		return WidgetData{}, errors.New("EVCC API endpoint is invalid")
	}
	body, err := widgetMiscRequest(ctx, widget, http.MethodGet, requestURL, nil, nil)
	if err != nil {
		return WidgetData{}, err
	}
	var response map[string]any
	if err := decodeWidgetAdapterJSON(body, &response); err != nil {
		return WidgetData{}, errors.New("EVCC state response must be valid JSON")
	}
	if result, ok := response["result"].(map[string]any); ok {
		response = result
	}
	gridPower := response["gridPower"]
	if gridPower == nil {
		if grid, ok := response["grid"].(map[string]any); ok {
			gridPower = grid["power"]
		}
	}
	if gridPower == nil {
		gridPower = 0
	}
	chargePower := 0.0
	if loadpoints, ok := response["loadpoints"].([]any); ok {
		for _, raw := range loadpoints {
			if loadpoint, ok := raw.(map[string]any); ok {
				if value, err := numericFloat(loadpoint["chargePower"]); err == nil {
					chargePower += value
				}
			}
		}
	}
	root := map[string]any{
		"pv_power":     evccKilowatts(response["pvPower"]),
		"grid_power":   evccKilowatts(gridPower),
		"home_power":   evccKilowatts(response["homePower"]),
		"charge_power": evccKilowatts(chargePower),
	}
	return widgetDataFromRoot(root, widget.Fields, nil), nil
}

func fetchLubeLoggerWidgetData(ctx context.Context, widget WidgetConfig) (WidgetData, error) {
	apiRoot, err := widgetAdapterRootURL(widget)
	if err != nil {
		return WidgetData{}, errors.New("LubeLogger API endpoint is invalid")
	}
	requestURL, err := widgetMiscURL(apiRoot, "/api/vehicle/info")
	if err != nil {
		return WidgetData{}, errors.New("LubeLogger API endpoint is invalid")
	}
	body, err := widgetMiscRequest(ctx, widget, http.MethodGet, requestURL, nil, http.Header{
		"Authorization": []string{basicWidgetAuthorization(widget.Options["username"], widget.Options["password"])},
	})
	if err != nil {
		return WidgetData{}, err
	}
	var vehicles []map[string]any
	if err := decodeWidgetAdapterJSON(body, &vehicles); err != nil {
		return WidgetData{}, errors.New("LubeLogger vehicle response must be valid JSON")
	}
	vehicleID := strings.TrimSpace(widget.Options["vehicleID"])
	if vehicleID != "" {
		filtered := make([]map[string]any, 0, 1)
		for _, vehicle := range vehicles {
			data, _ := vehicle["vehicleData"].(map[string]any)
			if fmt.Sprint(data["id"]) == vehicleID {
				filtered = append(filtered, vehicle)
			}
		}
		vehicles = filtered
		if len(vehicles) == 0 {
			return WidgetData{}, errors.New("LubeLogger vehicle ID was not found")
		}
	}
	serviceRecords, reminders := 0, 0
	for _, vehicle := range vehicles {
		serviceRecords += lubeLoggerInt(vehicle["serviceRecordCount"])
		reminders += lubeLoggerInt(vehicle["veryUrgentReminderCount"])
		reminders += lubeLoggerInt(vehicle["urgentReminderCount"])
		reminders += lubeLoggerInt(vehicle["notUrgentReminderCount"])
	}
	root := map[string]any{
		"vehicles":       len(vehicles),
		"serviceRecords": serviceRecords,
		"reminders":      reminders,
		"vehicle":        "All vehicles",
		"nextReminder":   "None",
	}
	if vehicleID != "" {
		vehicleData, _ := vehicles[0]["vehicleData"].(map[string]any)
		year := fmt.Sprint(vehicleData["year"])
		model := fmt.Sprint(vehicleData["model"])
		root["vehicle"] = strings.TrimSpace(year + " " + model)
		if next, ok := vehicles[0]["nextReminder"].(map[string]any); ok {
			if dueDate, ok := next["dueDate"].(string); ok && dueDate != "" {
				root["nextReminder"] = dueDate
			}
		}
	}
	return widgetDataFromRoot(root, widget.Fields, nil), nil
}

func fetchPlantItWidgetData(ctx context.Context, widget WidgetConfig) (WidgetData, error) {
	apiRoot, err := widgetAdapterRootURL(widget)
	if err != nil {
		return WidgetData{}, errors.New("Plant-it API endpoint is invalid")
	}
	requestURL, err := widgetMiscURL(apiRoot, "/api/stats")
	if err != nil {
		return WidgetData{}, errors.New("Plant-it API endpoint is invalid")
	}
	body, err := widgetMiscRequest(ctx, widget, http.MethodGet, requestURL, nil, http.Header{
		"Key": []string{widget.Options["key"]},
	})
	if err != nil {
		return WidgetData{}, err
	}
	var response map[string]any
	if err := decodeWidgetAdapterJSON(body, &response); err != nil {
		return WidgetData{}, errors.New("Plant-it statistics response must be valid JSON")
	}
	root := map[string]any{
		"events":  response["diaryEntryCount"],
		"plants":  response["plantCount"],
		"photos":  response["imageCount"],
		"species": response["botanicalInfoCount"],
	}
	return widgetDataFromRoot(root, widget.Fields, nil), nil
}

func fetchOpenDTUWidgetData(ctx context.Context, widget WidgetConfig) (WidgetData, error) {
	apiRoot, err := widgetAdapterRootURL(widget)
	if err != nil {
		return WidgetData{}, errors.New("OpenDTU API endpoint is invalid")
	}
	requestURL, err := widgetMiscURL(apiRoot, "/api/livedata/status")
	if err != nil {
		return WidgetData{}, errors.New("OpenDTU API endpoint is invalid")
	}
	body, err := widgetMiscRequest(ctx, widget, http.MethodGet, requestURL, nil, nil)
	if err != nil {
		return WidgetData{}, err
	}
	var response struct {
		Total struct {
			YieldDay struct {
				Value any    `json:"v"`
				Unit  string `json:"u"`
			} `json:"YieldDay"`
			Power struct {
				Value any    `json:"v"`
				Unit  string `json:"u"`
			} `json:"Power"`
		} `json:"total"`
		Inverters []struct {
			LimitAbsolute float64 `json:"limit_absolute"`
		} `json:"inverters"`
	}
	if err := decodeWidgetAdapterJSON(body, &response); err != nil {
		return WidgetData{}, errors.New("OpenDTU live-data response must be valid JSON")
	}
	yield, err := numericFloat(response.Total.YieldDay.Value)
	if err != nil {
		return WidgetData{}, errors.New("OpenDTU response is missing today's yield")
	}
	power, err := numericFloat(response.Total.Power.Value)
	if err != nil {
		return WidgetData{}, errors.New("OpenDTU response is missing current power")
	}
	totalLimit := 0.0
	for _, inverter := range response.Inverters {
		totalLimit += inverter.LimitAbsolute
	}
	relative := 0.0
	if totalLimit > 0 {
		relative = power / totalLimit * 100
	}
	root := map[string]any{
		"yieldDay":      fmt.Sprintf("%.0f%s", math.Round(yield), response.Total.YieldDay.Unit),
		"relativePower": fmt.Sprintf("%.0f%%", math.Round(relative)),
		"absolutePower": fmt.Sprintf("%.0f%s", math.Round(power), response.Total.Power.Unit),
		"limit":         fmt.Sprintf("%.0fW", math.Round(totalLimit)),
	}
	return widgetDataFromRoot(root, widget.Fields, nil), nil
}

func evccKilowatts(value any) string {
	number, err := numericFloat(value)
	if floatValue, ok := value.(float64); ok {
		number, err = floatValue, nil
	}
	if err != nil || number <= 0 {
		return "0 kW"
	}
	return fmt.Sprintf("%.1f kW", number/1000)
}

func lubeLoggerInt(value any) int {
	number, err := numericFloat(value)
	if err != nil {
		return 0
	}
	return int(number)
}

func basicWidgetAuthorization(username, password string) string {
	return "Basic " + base64WidgetCredentials(username, password)
}

func base64WidgetCredentials(username, password string) string {
	return base64.StdEncoding.EncodeToString([]byte(username + ":" + password))
}

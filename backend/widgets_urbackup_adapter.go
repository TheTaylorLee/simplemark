package main

import (
	"context"
	"crypto/hmac"
	"crypto/md5"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

func init() {
	registerWidgetAdapter(WidgetDefinition{
		Type:     "urbackup",
		Name:     "UrBackup",
		Category: "Storage",
		Options: []WidgetOption{
			{Name: "endpoint", Label: "UrBackup URL", Type: "url", Required: true},
			{Name: "username", Label: "Username", Type: "text", Required: true},
			{Name: "password", Label: "Password", Type: "password", Required: true, Secret: true},
			{Name: "maxDays", Label: "Maximum backup age in days", Type: "number", Default: "3", Min: 1, Max: 365, Step: 1},
		},
		DefaultFields: []WidgetField{
			{Label: "Clients", Path: "clients"},
			{Label: "Storage used", Path: "totalUsed"},
		},
		FieldHelp: "Available fields: ok, errored, noRecent, clients, and totalUsed. maxDays defaults to 3 and controls when a backup is considered out of date.",
	}, fetchUrBackupWidgetData)
}

func fetchUrBackupWidgetData(ctx context.Context, widget WidgetConfig) (WidgetData, error) {
	root, err := widgetAdapterRootURL(widget)
	if err != nil {
		return WidgetData{}, errors.New("UrBackup endpoint is invalid")
	}
	username := strings.TrimSpace(widget.Options["username"])
	password := widget.Options["password"]
	if username == "" || password == "" {
		return WidgetData{}, errors.New("UrBackup username and password are required")
	}
	root.Path = "/x"
	root.RawQuery = ""
	root.Fragment = ""
	request := func(action string, values url.Values) ([]byte, error) {
		endpoint := *root
		query := endpoint.Query()
		query.Set("a", action)
		endpoint.RawQuery = query.Encode()
		body, err := widgetMiscRequest(ctx, widget, http.MethodPost, endpoint.String(), []byte(values.Encode()),
			http.Header{"Content-Type": []string{"application/x-www-form-urlencoded"}})
		if err != nil {
			return nil, err
		}
		return body, nil
	}
	saltBody, err := request("salt", url.Values{"username": {username}})
	if err != nil {
		return WidgetData{}, err
	}
	var salt struct {
		Salt    string      `json:"salt"`
		Rounds  json.Number `json:"pbkdf2_rounds"`
		Random  string      `json:"rnd"`
		Session string      `json:"ses"`
	}
	if err := decodeWidgetAdapterJSON(saltBody, &salt); err != nil ||
		salt.Salt == "" || salt.Random == "" || salt.Session == "" {
		return WidgetData{}, errors.New("UrBackup authentication challenge is invalid")
	}
	rounds, err := strconv.Atoi(salt.Rounds.String())
	if err != nil || rounds < 1 || rounds > 1_000_000 {
		return WidgetData{}, errors.New("UrBackup authentication challenge has an invalid iteration count")
	}
	hashedPassword, err := urBackupPasswordHash(salt.Salt, password, salt.Random, rounds)
	if err != nil {
		return WidgetData{}, errors.New("Could not derive the UrBackup password hash")
	}
	loginBody, err := request("login", url.Values{
		"username": {username}, "password": {hashedPassword}, "ses": {salt.Session},
	})
	if err != nil {
		return WidgetData{}, err
	}
	var login struct {
		Success bool `json:"success"`
	}
	if err := decodeWidgetAdapterJSON(loginBody, &login); err != nil || !login.Success {
		return WidgetData{}, errors.New("UrBackup login failed")
	}
	maxDays := 3
	if rawDays := strings.TrimSpace(widget.Options["maxDays"]); rawDays != "" {
		maxDays, err = strconv.Atoi(rawDays)
		if err != nil || maxDays < 1 || maxDays > 365 {
			return WidgetData{}, errors.New("UrBackup maxDays must be between 1 and 365")
		}
	}
	statusBody, err := request("status", url.Values{"ses": {salt.Session}})
	if err != nil {
		return WidgetData{}, err
	}
	var status struct {
		Clients []struct {
			DeletePending    any `json:"delete_pending"`
			FileOK           any `json:"file_ok"`
			ImageOK          any `json:"image_ok"`
			ImageUnsupported any `json:"image_not_supported"`
			ImageDisabled    any `json:"image_disabled"`
			LastBackup       any `json:"lastbackup"`
			LastImageBackup  any `json:"lastbackup_image"`
		} `json:"status"`
	}
	if err := decodeWidgetAdapterJSON(statusBody, &status); err != nil || status.Clients == nil {
		return WidgetData{}, errors.New("UrBackup client status response is invalid")
	}
	now := time.Now().Unix()
	recentAfter := now - int64(maxDays)*24*60*60
	okCount, erroredCount, noRecentCount, clientCount := 0, 0, 0, 0
	for _, client := range status.Clients {
		if urBackupTruthy(client.DeletePending) {
			continue
		}
		clientCount++
		fileRecent := urBackupTimestamp(client.LastBackup) > recentAfter
		imageExcluded := urBackupTruthy(client.ImageDisabled) || urBackupTruthy(client.ImageUnsupported)
		imageRecent := imageExcluded || urBackupTimestamp(client.LastImageBackup) > recentAfter
		if !fileRecent || !imageRecent {
			noRecentCount++
		} else if urBackupTruthy(client.FileOK) && (urBackupTruthy(client.ImageOK) || imageExcluded) {
			okCount++
		} else {
			erroredCount++
		}
	}
	values := map[string]any{
		"ok": okCount, "errored": erroredCount, "noRecent": noRecentCount, "clients": clientCount,
	}
	if len(widget.Fields) == 0 || widgetAdapterHasField(widget.Fields, "totalUsed") || widgetAdapterHasField(widget.Fields, "clients") {
		usageBody, err := request("usage", url.Values{"ses": {salt.Session}})
		if err != nil {
			return WidgetData{}, err
		}
		var usage struct {
			Usage []struct {
				Used json.Number `json:"used"`
			} `json:"usage"`
		}
		if err := decodeWidgetAdapterJSON(usageBody, &usage); err != nil || usage.Usage == nil {
			return WidgetData{}, errors.New("UrBackup storage usage response is invalid")
		}
		var total int64
		for _, client := range usage.Usage {
			used, err := strconv.ParseInt(client.Used.String(), 10, 64)
			if err != nil || used < 0 {
				return WidgetData{}, errors.New("UrBackup returned an invalid storage size")
			}
			const maxInt64 = int64(^uint64(0) >> 1)
			if used > maxInt64-total {
				return WidgetData{}, errors.New("UrBackup storage size exceeds supported limits")
			}
			total += used
		}
		values["clients"] = len(usage.Usage)
		if len(widget.Fields) == 0 || widgetAdapterHasField(widget.Fields, "totalUsed") {
			values["totalUsed"] = formatDownloadAdapterSize(float64(total))
		}
	}
	return widgetDataFromRoot(values, widget.Fields, nil), nil
}

func urBackupTimestamp(value any) int64 {
	switch typed := value.(type) {
	case json.Number:
		timestamp, _ := strconv.ParseInt(typed.String(), 10, 64)
		return timestamp
	case float64:
		return int64(typed)
	case int64:
		return typed
	case int:
		return int64(typed)
	case string:
		timestamp, _ := strconv.ParseInt(typed, 10, 64)
		return timestamp
	}
	return 0
}

func urBackupTruthy(value any) bool {
	switch typed := value.(type) {
	case bool:
		return typed
	case json.Number:
		number, _ := strconv.ParseFloat(typed.String(), 64)
		return number != 0
	case float64:
		return typed != 0
	case int:
		return typed != 0
	case int64:
		return typed != 0
	case string:
		if typed == "0" {
			return false
		}
		return typed == "1" || strings.EqualFold(typed, "true")
	default:
		return false
	}
}

func urBackupPasswordHash(salt, password, random string, rounds int) (string, error) {
	first := md5.Sum([]byte(salt + password))
	passwordKey := first[:]
	mac := hmac.New(sha256.New, passwordKey)
	_, _ = mac.Write([]byte(salt))
	_, _ = mac.Write([]byte{0, 0, 0, 1})
	value := mac.Sum(nil)
	result := append([]byte(nil), value...)
	for iteration := 1; iteration < rounds; iteration++ {
		mac = hmac.New(sha256.New, passwordKey)
		_, _ = mac.Write(value)
		value = mac.Sum(nil)
		for index := range result {
			result[index] ^= value[index]
		}
	}
	final := md5.Sum([]byte(random + hex.EncodeToString(result)))
	return hex.EncodeToString(final[:]), nil
}

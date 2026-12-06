package main

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

func init() {
	registerWidgetAdapter(WidgetDefinition{
		Type:     "jdownloader",
		Name:     "JDownloader",
		Category: "Downloads",
		Options: []WidgetOption{
			{Name: "username", Label: "MyJDownloader email", Type: "text", Required: true},
			{Name: "password", Label: "MyJDownloader password", Type: "password", Required: true, Secret: true},
			{Name: "client", Label: "Device name", Type: "text", Required: true},
		},
		DefaultFields: []WidgetField{
			{Label: "Downloads", Path: "downloadCount"},
			{Label: "Total size", Path: "totalBytes"},
			{Label: "Remaining", Path: "bytesRemaining"},
		},
		FieldHelp: "Shows package count and download sizes. Download speed is omitted.",
	}, fetchJDownloaderWidgetData)
}

func fetchJDownloaderWidgetData(ctx context.Context, widget WidgetConfig) (WidgetData, error) {
	root, err := url.Parse("https://api.jdownloader.org")
	if err != nil {
		return WidgetData{}, errors.New("JDownloader API endpoint is invalid")
	}
	return fetchJDownloaderWidgetDataAtRoot(ctx, widget, root)
}

func fetchJDownloaderWidgetDataAtRoot(ctx context.Context, widget WidgetConfig, root *url.URL) (WidgetData, error) {
	email := strings.TrimSpace(widget.Options["username"])
	password := widget.Options["password"]
	deviceName := strings.TrimSpace(widget.Options["client"])
	if email == "" || password == "" || deviceName == "" {
		return WidgetData{}, errors.New("JDownloader email, password, and device name are required")
	}

	loginSecret := sha256.Sum256([]byte(email + password + "server"))
	deviceSecret := sha256.Sum256([]byte(email + password + "device"))
	loginRID, err := jDownloaderRID()
	if err != nil {
		return WidgetData{}, errors.New("Could not create JDownloader request ID")
	}
	loginPath := "/my/connect?appKey=homepage&email=" + url.QueryEscape(email) + "&rid=" + loginRID
	loginBody, err := jDownloaderRequest(ctx, widget, root, loginPath, loginSecret[:], nil, loginSecret[:])
	if err != nil {
		return WidgetData{}, err
	}
	var login struct {
		RID          json.Number `json:"rid"`
		SessionToken string      `json:"sessiontoken"`
	}
	if err := decodeWidgetAdapterJSON(loginBody, &login); err != nil || login.SessionToken == "" || login.RID.String() != loginRID {
		return WidgetData{}, errors.New("JDownloader login response is invalid")
	}
	sessionBytes, err := hex.DecodeString(login.SessionToken)
	if err != nil {
		return WidgetData{}, errors.New("JDownloader returned an invalid session token")
	}
	serverToken := jDownloaderToken(loginSecret[:], sessionBytes)
	deviceToken := jDownloaderToken(deviceSecret[:], sessionBytes)

	devicesRID, err := jDownloaderRID()
	if err != nil {
		return WidgetData{}, errors.New("Could not create JDownloader request ID")
	}
	devicesPath := "/my/listdevices?sessiontoken=" + url.QueryEscape(login.SessionToken) + "&rid=" + devicesRID
	devicesBody, err := jDownloaderRequest(ctx, widget, root, devicesPath, serverToken, nil, serverToken)
	if err != nil {
		return WidgetData{}, err
	}
	var devices struct {
		RID  json.Number `json:"rid"`
		List []struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		} `json:"list"`
	}
	if err := decodeWidgetAdapterJSON(devicesBody, &devices); err != nil || devices.RID.String() != devicesRID {
		return WidgetData{}, errors.New("JDownloader device list response is invalid")
	}
	var deviceID string
	for _, device := range devices.List {
		if device.Name == deviceName {
			deviceID = device.ID
			break
		}
	}
	if deviceID == "" {
		return WidgetData{}, fmt.Errorf("JDownloader device %q was not found", deviceName)
	}

	queryRID, err := jDownloaderRID()
	if err != nil {
		return WidgetData{}, errors.New("Could not create JDownloader request ID")
	}
	packageOptions := map[string]any{
		"bytesLoaded": true, "bytesTotal": true, "finished": true, "speed": false,
		"maxResults": -1, "startAt": 0,
	}
	encodedOptions, err := json.Marshal(packageOptions)
	if err != nil {
		return WidgetData{}, errors.New("Could not create JDownloader package request")
	}
	requestBody, err := json.Marshal(map[string]any{
		"apiVer": 1, "rid": queryRID, "url": "/downloadsV2/queryPackages",
		"params": []string{string(encodedOptions)},
	})
	if err != nil {
		return WidgetData{}, errors.New("Could not create JDownloader package request")
	}
	encryptedRequest, err := jDownloaderEncrypt(requestBody, deviceToken)
	if err != nil {
		return WidgetData{}, errors.New("Could not encrypt JDownloader package request")
	}
	path := "/t_" + url.PathEscape(login.SessionToken) + "_" + url.PathEscape(deviceID) + "/downloadsV2/queryPackages"
	packagesBody, err := jDownloaderRequest(ctx, widget, root, path, nil, []byte(encryptedRequest), deviceToken)
	if err != nil {
		return WidgetData{}, err
	}
	var packages []struct {
		BytesLoaded json.Number `json:"bytesLoaded"`
		BytesTotal  json.Number `json:"bytesTotal"`
	}
	if err := decodeWidgetAdapterJSON(packagesBody, &packages); err != nil {
		return WidgetData{}, errors.New("JDownloader package response must be a JSON array")
	}
	var total, loaded int64
	for _, item := range packages {
		itemTotal, err := strconv.ParseInt(item.BytesTotal.String(), 10, 64)
		if err != nil || itemTotal < 0 {
			return WidgetData{}, errors.New("JDownloader returned an invalid package size")
		}
		itemLoaded, err := strconv.ParseInt(item.BytesLoaded.String(), 10, 64)
		if err != nil || itemLoaded < 0 || itemLoaded > itemTotal {
			return WidgetData{}, errors.New("JDownloader returned an invalid loaded size")
		}
		const maxInt64 = int64(^uint64(0) >> 1)
		if itemTotal > maxInt64-total || itemLoaded > maxInt64-loaded {
			return WidgetData{}, errors.New("JDownloader package sizes exceed supported limits")
		}
		total += itemTotal
		loaded += itemLoaded
	}
	values := map[string]any{
		"downloadCount":  len(packages),
		"totalBytes":     formatDownloadAdapterSize(float64(total)),
		"bytesRemaining": formatDownloadAdapterSize(float64(total - loaded)),
	}
	return widgetDataFromRoot(values, widget.Fields, nil), nil
}

func jDownloaderRequest(ctx context.Context, widget WidgetConfig, root *url.URL, path string, signingKey, body, decryptKey []byte) ([]byte, error) {
	endpoint, err := widgetMiscURL(root, path)
	if err != nil {
		return nil, errors.New("JDownloader API endpoint is invalid")
	}
	if signingKey != nil {
		parsed, err := url.Parse(endpoint)
		if err != nil {
			return nil, errors.New("JDownloader API endpoint is invalid")
		}
		signature := hmac.New(sha256.New, signingKey)
		_, _ = signature.Write([]byte(parsed.EscapedPath() + "?" + parsed.RawQuery))
		if parsed.RawQuery != "" {
			parsed.RawQuery += "&"
		}
		parsed.RawQuery += "signature=" + hex.EncodeToString(signature.Sum(nil))
		endpoint = parsed.String()
	}
	method := http.MethodPost
	headers := http.Header{"Content-Type": []string{"application/json"}}
	if body != nil {
		headers.Set("Content-Type", "text/plain")
	}
	response, err := widgetMiscRequest(ctx, widget, method, endpoint, body, headers)
	if err != nil {
		return nil, err
	}
	if len(decryptKey) == 0 {
		return nil, errors.New("JDownloader request signing key is missing")
	}
	return jDownloaderDecrypt(response, decryptKey)
}

func jDownloaderRID() (string, error) {
	rid, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 53))
	if err != nil {
		return "", err
	}
	return rid.String(), nil
}

func jDownloaderToken(secret, session []byte) []byte {
	token := make([]byte, 0, len(secret)+len(session))
	token = append(token, secret...)
	token = append(token, session...)
	sum := sha256.Sum256(token)
	return sum[:]
}

func jDownloaderEncrypt(plaintext, token []byte) (string, error) {
	if len(token) != 32 {
		return "", errors.New("JDownloader encryption token has an invalid length")
	}
	block, err := aes.NewCipher(token[16:])
	if err != nil {
		return "", err
	}
	padding := aes.BlockSize - len(plaintext)%aes.BlockSize
	padded := append(append([]byte(nil), plaintext...), make([]byte, padding)...)
	for index := len(plaintext); index < len(padded); index++ {
		padded[index] = byte(padding)
	}
	encrypted := make([]byte, len(padded))
	cipher.NewCBCEncrypter(block, token[:16]).CryptBlocks(encrypted, padded)
	return base64.StdEncoding.EncodeToString(encrypted), nil
}

func jDownloaderDecrypt(ciphertext, token []byte) ([]byte, error) {
	if len(token) != 32 {
		return nil, errors.New("JDownloader encryption token has an invalid length")
	}
	encrypted, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(ciphertext)))
	if err != nil || len(encrypted) == 0 || len(encrypted)%aes.BlockSize != 0 {
		return nil, errors.New("JDownloader encrypted response is invalid")
	}
	block, err := aes.NewCipher(token[16:])
	if err != nil {
		return nil, errors.New("JDownloader encryption token is invalid")
	}
	cipher.NewCBCDecrypter(block, token[:16]).CryptBlocks(encrypted, encrypted)
	padding := int(encrypted[len(encrypted)-1])
	if padding == 0 || padding > aes.BlockSize || padding > len(encrypted) {
		return nil, errors.New("JDownloader encrypted response has invalid padding")
	}
	for _, value := range encrypted[len(encrypted)-padding:] {
		if int(value) != padding {
			return nil, errors.New("JDownloader encrypted response has invalid padding")
		}
	}
	return encrypted[:len(encrypted)-padding], nil
}

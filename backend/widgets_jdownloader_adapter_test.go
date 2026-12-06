package main

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"testing"
)

func TestJDownloaderWidgetAdapterLoadsDownloadCountsAndSizes(t *testing.T) {
	email, password := "viewer@example.com", "secret"
	session := "0123456789abcdef0123456789abcdef"
	sessionBytes, _ := hex.DecodeString(session)
	loginSecret := sha256.Sum256([]byte(email + password + "server"))
	deviceSecret := sha256.Sum256([]byte(email + password + "device"))
	serverToken := jDownloaderToken(loginSecret[:], sessionBytes)
	deviceToken := jDownloaderToken(deviceSecret[:], sessionBytes)

	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		switch request.URL.Path {
		case "/my/connect":
			assertJDownloaderSignature(t, request, loginSecret[:])
			if request.URL.Query().Get("email") != email || request.URL.Query().Get("appKey") != "homepage" {
				t.Errorf("unexpected JDownloader login query: %s", request.URL.RawQuery)
			}
			fmt.Fprint(writer, mustEncryptJDownloaderResponse(t,
				fmt.Sprintf(`{"rid":%s,"sessiontoken":%q}`, request.URL.Query().Get("rid"), session),
				loginSecret[:]))
		case "/my/listdevices":
			assertJDownloaderSignature(t, request, serverToken)
			rid := request.URL.Query().Get("rid")
			fmt.Fprint(writer, mustEncryptJDownloaderResponse(t,
				fmt.Sprintf(`{"rid":%s,"list":[{"id":"device-1","name":"Downloads"}]}`, rid),
				serverToken))
		case "/t_" + session + "_device-1/downloadsV2/queryPackages":
			body, err := io.ReadAll(request.Body)
			if err != nil {
				t.Errorf("read encrypted package request: %v", err)
			}
			decoded, err := jDownloaderDecrypt(body, deviceToken)
			if err != nil {
				t.Errorf("decrypt package request: %v", err)
			}
			if !strings.Contains(string(decoded), "/downloadsV2/queryPackages") ||
				strings.Contains(string(decoded), `"speed":true`) {
				t.Errorf("unexpected package request: %s", decoded)
			}
			fmt.Fprint(writer, mustEncryptJDownloaderResponse(t,
				`[{"bytesLoaded":1024,"bytesTotal":2048},{"bytesLoaded":512,"bytesTotal":1024}]`,
				deviceToken))
		default:
			http.NotFound(writer, request)
		}
	}))
	defer server.Close()
	root, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}

	data, err := fetchJDownloaderWidgetDataAtRoot(context.Background(), WidgetConfig{
		Name:   "JDownloader",
		Fields: widgetDefinitionByType["jdownloader"].DefaultFields,
		Options: map[string]string{
			"username": email, "password": password, "client": "Downloads",
		},
	}, root)
	if err != nil {
		t.Fatal(err)
	}
	want := []WidgetValue{
		{Label: "Downloads", Value: "2"},
		{Label: "Total size", Value: "3 KiB"},
		{Label: "Remaining", Value: "1.5 KiB"},
	}
	if !reflect.DeepEqual(data.Fields, want) {
		t.Fatalf("unexpected JDownloader fields: %#v", data.Fields)
	}
}

func assertJDownloaderSignature(t *testing.T, request *http.Request, key []byte) {
	t.Helper()
	parts := strings.Split(request.URL.RawQuery, "&")
	var got string
	var signedParts []string
	for _, part := range parts {
		if strings.HasPrefix(part, "signature=") {
			got = strings.TrimPrefix(part, "signature=")
		} else {
			signedParts = append(signedParts, part)
		}
	}
	mac := hmac.New(sha256.New, key)
	_, _ = mac.Write([]byte(request.URL.EscapedPath() + "?" + strings.Join(signedParts, "&")))
	want := hex.EncodeToString(mac.Sum(nil))
	if got != want {
		t.Errorf("JDownloader signature = %q, want %q", got, want)
	}
}

func mustEncryptJDownloaderResponse(t *testing.T, response string, key []byte) string {
	t.Helper()
	encrypted, err := jDownloaderEncrypt([]byte(response), key)
	if err != nil {
		t.Errorf("encrypt JDownloader response: %v", err)
		return ""
	}
	return encrypted
}

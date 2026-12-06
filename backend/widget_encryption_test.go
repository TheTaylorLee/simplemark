package main

import (
	"strings"
	"testing"
)

func TestWidgetFieldEncryption(t *testing.T) {
	key, err := deriveWidgetKey("admin", "password", []byte("0123456789abcdef"))
	if err != nil {
		t.Fatal(err)
	}
	widgets := []WidgetConfig{{
		ID: "one", Type: "customapi", Href: "https://example.test/?token=href-secret",
		Options: map[string]string{
			"username": "service-user", "password": "service-pass",
			"endpoint":     "https://example.test/?token=url-secret",
			"headers":      `{"Authorization":"Bearer header-secret"}`,
			"request_body": `{"token":"body-secret"}`, "display": "block",
		},
	}}
	if err := transformWidgetFields(widgets, key, true); err != nil {
		t.Fatal(err)
	}
	for _, value := range append([]string{widgets[0].Href}, widgets[0].Options["username"], widgets[0].Options["password"],
		widgets[0].Options["endpoint"], widgets[0].Options["headers"], widgets[0].Options["request_body"]) {
		if !strings.HasPrefix(value, widgetEncryptionPrefix) || strings.Contains(value, "secret") {
			t.Fatalf("field was not encrypted: %q", value)
		}
	}
	if widgets[0].Options["display"] != "block" {
		t.Fatal("non-sensitive setting was modified")
	}
	if err := transformWidgetFields(widgets, key, false); err != nil {
		t.Fatal(err)
	}
	if widgets[0].Options["password"] != "service-pass" || widgets[0].Options["username"] != "service-user" ||
		widgets[0].Href != "https://example.test/?token=href-secret" {
		t.Fatalf("protected fields did not round-trip: %#v", widgets[0])
	}
}

func TestWidgetFieldEncryptionRejectsTampering(t *testing.T) {
	key := make([]byte, 32)
	aead, err := widgetFieldCipher(key)
	if err != nil {
		t.Fatal(err)
	}
	value, err := encryptWidgetField(aead, "secret", "widget:password")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := decryptWidgetField(aead, value, "other:password"); err == nil {
		t.Fatal("accepted ciphertext for the wrong field")
	}
	if _, err := decryptWidgetField(aead, "plaintext", "widget:password"); err == nil {
		t.Fatal("accepted plaintext as encrypted data")
	}
}

func TestUnknownWidgetFieldsAndReservedPrefixRoundTrip(t *testing.T) {
	key := make([]byte, 32)
	widgets := []WidgetConfig{
		{ID: "unknown", Type: "future-widget", Options: map[string]string{"credential": "future-secret"}},
		{ID: "known", Type: "customapi", Options: map[string]string{"display": widgetEncryptionPrefix + "literal"}},
	}
	if err := transformWidgetFields(widgets, key, true); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(widgets[0].Options["credential"], "future-secret") || widgets[1].Options["display"] == widgetEncryptionPrefix+"literal" {
		t.Fatal("unknown field or reserved prefix was not protected")
	}
	if err := transformWidgetFields(widgets, key, false); err != nil {
		t.Fatal(err)
	}
	if widgets[0].Options["credential"] != "future-secret" || widgets[1].Options["display"] != widgetEncryptionPrefix+"literal" {
		t.Fatal("protected values did not round-trip")
	}
}

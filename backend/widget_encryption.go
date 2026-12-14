package main

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"strings"

	"golang.org/x/crypto/argon2"
)

const widgetEncryptionPrefix = "simplemark-encrypted-v1:"

func (store *Store) encryptionKey() []byte {
	store.keyMu.RLock()
	defer store.keyMu.RUnlock()
	return append([]byte(nil), store.widgetKey...)
}

func (store *Store) setEncryptionKey(key []byte) {
	store.keyMu.Lock()
	defer store.keyMu.Unlock()
	clear(store.widgetKey)
	store.widgetKey = append([]byte(nil), key...)
}

func encodeWidgetFields(raw string, key []byte, encrypt bool) (string, error) {
	if raw == "" {
		return "", nil
	}
	var widgets []WidgetConfig
	if err := json.Unmarshal([]byte(raw), &widgets); err != nil {
		return "", fmt.Errorf("invalid widget configuration: %w", err)
	}
	if err := transformWidgetFields(widgets, key, encrypt); err != nil {
		return "", err
	}
	result, err := json.Marshal(widgets)
	if err != nil {
		return "", err
	}
	if len(result) > maxWidgetConfigBytes {
		return "", errors.New("encrypted widget configuration is too large")
	}
	return string(result), nil
}

func encryptedLoginUsername(username string, key []byte) (string, error) {
	aead, err := widgetFieldCipher(key)
	if err != nil {
		return "", err
	}
	return encryptWidgetField(aead, username, "login-username")
}

func decryptLoginUsername(username string, key []byte) (string, error) {
	aead, err := widgetFieldCipher(key)
	if err != nil {
		return "", err
	}
	return decryptWidgetField(aead, username, "login-username")
}

func newEncryptionKey(username, password string) ([]byte, string, error) {
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return nil, "", err
	}
	key, err := deriveWidgetKey(username, password, salt)
	if err != nil {
		return nil, "", err
	}
	return key, base64.RawStdEncoding.EncodeToString(salt), nil
}

func unlockEncryptionKey(username, password, encodedSalt string) ([]byte, error) {
	salt, err := base64.RawStdEncoding.DecodeString(encodedSalt)
	if err != nil {
		return nil, errors.New("invalid encryption salt")
	}
	return deriveWidgetKey(username, password, salt)
}

func clearProtectedWidgetFields(raw string) (string, error) {
	if raw == "" {
		return "", nil
	}
	var widgets []WidgetConfig
	if err := json.Unmarshal([]byte(raw), &widgets); err != nil {
		return "", fmt.Errorf("invalid widget configuration: %w", err)
	}
	for i := range widgets {
		widgets[i].Href = ""
		for name := range widgets[i].Options {
			if widgetFieldProtected(widgets[i].Type, name) || strings.HasPrefix(widgets[i].Options[name], widgetEncryptionPrefix) {
				widgets[i].Options[name] = ""
			}
		}
	}
	result, err := json.Marshal(widgets)
	return string(result), err
}

func deriveWidgetKey(username, password string, salt []byte) ([]byte, error) {
	if username == "" || password == "" || len(salt) != 16 {
		return nil, errors.New("invalid encryption credentials or salt")
	}
	// Length-prefix the username so different credential pairs cannot collide.
	input := fmt.Sprintf("%d:%s%s", len(username), username, password)
	return argon2.IDKey([]byte(input), salt, 3, 64*1024, 1, 32), nil
}

func widgetFieldProtected(widgetType, name string) bool {
	if widgetType == "disk-space" && legacyDiskSpaceVisibilityOption(name) {
		return false
	}
	lowerName := strings.ToLower(name)
	if name == "username" || name == "password" || name == "api_key" ||
		name == "headers" || name == "request_body" || name == "target" ||
		lowerName == "key" || strings.Contains(lowerName, "token") ||
		strings.Contains(lowerName, "secret") || strings.Contains(lowerName, "password") {
		return true
	}
	definition, exists := widgetDefinitionByType[widgetType]
	if !exists {
		return true
	}
	for _, option := range definition.Options {
		if option.Name == name {
			return option.Secret || option.Type == "password" || option.Type == "url"
		}
	}
	return true
}

func widgetFieldCipher(key []byte) (cipher.AEAD, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

func encryptWidgetField(aead cipher.AEAD, value, context string) (string, error) {
	if value == "" {
		return "", nil
	}
	nonce := make([]byte, aead.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", err
	}
	ciphertext := aead.Seal(nonce, nonce, []byte(value), []byte(context))
	return widgetEncryptionPrefix + base64.RawStdEncoding.EncodeToString(ciphertext), nil
}

func decryptWidgetField(aead cipher.AEAD, value, context string) (string, error) {
	if value == "" {
		return "", nil
	}
	if !strings.HasPrefix(value, widgetEncryptionPrefix) {
		return "", errors.New("protected widget field is not encrypted")
	}
	raw, err := base64.RawStdEncoding.DecodeString(strings.TrimPrefix(value, widgetEncryptionPrefix))
	if err != nil || len(raw) < aead.NonceSize()+aead.Overhead() {
		return "", errors.New("invalid encrypted widget field")
	}
	plaintext, err := aead.Open(nil, raw[:aead.NonceSize()], raw[aead.NonceSize():], []byte(context))
	if err != nil {
		return "", errors.New("could not authenticate encrypted widget field")
	}
	return string(plaintext), nil
}

func transformWidgetFields(widgets []WidgetConfig, key []byte, encrypt bool) error {
	aead, err := widgetFieldCipher(key)
	if err != nil {
		return err
	}
	transform := decryptWidgetField
	if encrypt {
		transform = encryptWidgetField
	}
	return visitProtectedWidgetFields(widgets, func(value, context string) (string, error) {
		return transform(aead, value, context)
	})
}

func visitProtectedWidgetFields(widgets []WidgetConfig, visit func(value, context string) (string, error)) error {
	for i := range widgets {
		widget := &widgets[i]
		context := fmt.Sprintf("%d:%s%d:%s", len(widget.ID), widget.ID, len(widget.Type), widget.Type)
		href, err := visit(widget.Href, context+":href")
		if err != nil {
			return fmt.Errorf("widget %q href: %w", widget.ID, err)
		}
		widget.Href = href
		for name, value := range widget.Options {
			if !widgetFieldProtected(widget.Type, name) && !strings.HasPrefix(value, widgetEncryptionPrefix) {
				continue
			}
			transformed, err := visit(value, context+":option:"+name)
			if err != nil {
				return fmt.Errorf("widget %q option %q: %w", widget.ID, name, err)
			}
			widget.Options[name] = transformed
		}
	}
	return nil
}

// recoverWidgetRecords keeps readable entries when saved widget JSON is damaged.
func recoverWidgetRecords(raw string) (widgets []WidgetConfig, damaged bool) {
	if raw == "" || json.Unmarshal([]byte(raw), &widgets) == nil {
		return widgets, false
	}
	widgets = []WidgetConfig{}
	decoder := json.NewDecoder(strings.NewReader(raw))
	if first, err := decoder.Token(); err != nil || first != json.Delim('[') {
		return widgets, true
	}
	for decoder.More() {
		var entry json.RawMessage
		if err := decoder.Decode(&entry); err != nil {
			break
		}
		var widget *WidgetConfig
		if err := json.Unmarshal(entry, &widget); err == nil && widget != nil {
			widgets = append(widgets, *widget)
		}
	}
	return widgets, true
}

// repairWidgetConfiguration only runs after the login credentials have been verified.
func repairWidgetConfiguration(state *AppState, key []byte) error {
	widgets, damaged := recoverWidgetRecords(state.Settings[widgetSettingsKey])
	aead, err := widgetFieldCipher(key)
	if err != nil {
		return err
	}
	cleared := 0
	if err := visitProtectedWidgetFields(widgets, func(value, context string) (string, error) {
		if _, err := decryptWidgetField(aead, value, context); err != nil {
			cleared++
			return "", nil
		}
		return value, nil
	}); err != nil {
		return err
	}
	if !damaged && cleared == 0 {
		return nil
	}
	raw, err := json.Marshal(widgets)
	if err != nil {
		return err
	}
	state.Settings[widgetSettingsKey] = string(raw)
	log.Printf("recovered widget configuration: damaged JSON: %t, unreadable protected fields cleared: %d", damaged, cleared)
	return nil
}

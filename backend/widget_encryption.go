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
	for i := range widgets {
		widget := &widgets[i]
		context := fmt.Sprintf("%d:%s%d:%s", len(widget.ID), widget.ID, len(widget.Type), widget.Type)
		widget.Href, err = transform(aead, widget.Href, context+":href")
		if err != nil {
			return fmt.Errorf("widget %q href: %w", widget.ID, err)
		}
		for name, value := range widget.Options {
			if !widgetFieldProtected(widget.Type, name) && !strings.HasPrefix(value, widgetEncryptionPrefix) {
				continue
			}
			widget.Options[name], err = transform(aead, value, context+":option:"+name)
			if err != nil {
				return fmt.Errorf("widget %q option %q: %w", widget.ID, name, err)
			}
		}
	}
	return nil
}

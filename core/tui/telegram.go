package tui

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net/url"
	"strconv"
	"strings"
)

// NewSecret returns a cryptographically random 16-byte MTProto secret.
func NewSecret() (string, error) {
	data := make([]byte, 16)
	if _, err := rand.Read(data); err != nil {
		return "", err
	}
	return hex.EncodeToString(data), nil
}

// TelegramLinks builds the two Telegram connection links without exposing
// the secret anywhere except in the explicitly requested result.
func TelegramLinks(values map[string]string) (string, string, error) {
	host := valueOr(values, "ZAPRETIFY_LISTEN_ADDR", "0.0.0.0")
	if host == "" || host == "0.0.0.0" {
		host = "127.0.0.1"
	}
	port := valueOr(values, "ZAPRETIFY_PORT", "1443")
	number, err := strconv.Atoi(port)
	if err != nil || number < 1 || number > 65535 {
		return "", "", fmt.Errorf("некорректный порт Telegram")
	}
	secret := strings.TrimSpace(values["ZAPRETIFY_SECRET"])
	lower := strings.ToLower(secret)
	if len(secret) == 34 && (strings.HasPrefix(lower, "dd") || strings.HasPrefix(lower, "ee")) {
		secret = secret[2:]
	}
	if len(secret) != 32 {
		return "", "", fmt.Errorf("секрет Telegram не задан")
	}
	if _, err := hex.DecodeString(secret); err != nil {
		return "", "", fmt.Errorf("секрет Telegram должен содержать 32 hex-символа")
	}
	query := "server=" + url.QueryEscape(host) + "&port=" + strconv.Itoa(number) + "&secret=dd" + secret
	return "tg://proxy?" + query, "https://t.me/proxy?" + query, nil
}

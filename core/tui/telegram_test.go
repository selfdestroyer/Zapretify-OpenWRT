package tui

import (
	"strings"
	"testing"
)

func TestTelegramLinks(t *testing.T) {
	values := map[string]string{
		"ZAPRETIFY_LISTEN_ADDR": "192.168.2.1",
		"ZAPRETIFY_PORT":        "1443",
		"ZAPRETIFY_SECRET":      "ee0123456789abcdef0123456789abcdef",
	}
	link, httpsLink, err := TelegramLinks(values)
	if err != nil {
		t.Fatal(err)
	}
	want := "server=192.168.2.1&port=1443&secret=dd0123456789abcdef0123456789abcdef"
	if link != "tg://proxy?"+want {
		t.Fatalf("unexpected Telegram link: %s", link)
	}
	if httpsLink != "https://t.me/proxy?"+want {
		t.Fatalf("unexpected HTTPS link: %s", httpsLink)
	}
	if strings.Contains(link, "secret=ddee") {
		t.Fatal("transport prefix was duplicated")
	}
}

func TestTelegramLinksRejectsInvalidSecret(t *testing.T) {
	_, _, err := TelegramLinks(map[string]string{
		"ZAPRETIFY_LISTEN_ADDR": "192.168.2.1",
		"ZAPRETIFY_PORT":        "1443",
		"ZAPRETIFY_SECRET":      "invalid",
	})
	if err == nil {
		t.Fatal("invalid secret was accepted")
	}
}

func TestNewSecret(t *testing.T) {
	first, err := NewSecret()
	if err != nil {
		t.Fatal(err)
	}
	second, err := NewSecret()
	if err != nil {
		t.Fatal(err)
	}
	if len(first) != 32 || len(second) != 32 {
		t.Fatalf("unexpected secret lengths: %d and %d", len(first), len(second))
	}
	if first == second {
		t.Fatal("two generated secrets are identical")
	}
}

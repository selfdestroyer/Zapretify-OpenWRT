package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSaveUCIValuesPreservesUnknownSettings(t *testing.T) {
	path := filepath.Join(t.TempDir(), "zapretify")
	original := "# main configuration\nconfig zapretify 'main'\n\toption secret '0123456789abcdef0123456789abcdef'\n\toption custom 'keep-me'\n"
	if err := os.WriteFile(path, []byte(original), 0600); err != nil {
		t.Fatal(err)
	}
	updates := map[string]string{
		"ZAPRETIFY_PORT":      "1444",
		"ZAPRETIFY_CF_IPV4":   "104.21.80.254",
		"ZAPRETIFY_STRATEGY":  "provider's strategy",
		"ZAPRETIFY_LISTS_DIR": "/etc/zapretify/lists",
	}
	if err := saveUCIValues(path, updates); err != nil {
		t.Fatal(err)
	}
	values, err := loadUCIValues(path)
	if err != nil {
		t.Fatal(err)
	}
	for env, want := range updates {
		if values[env] != want {
			t.Errorf("%s = %q, want %q", env, values[env], want)
		}
	}
	if values["ZAPRETIFY_SECRET"] != "0123456789abcdef0123456789abcdef" {
		t.Error("secret was not preserved")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	content := string(data)
	if !strings.Contains(content, "option custom 'keep-me'") || !strings.Contains(content, "# main configuration") {
		t.Fatalf("unknown settings or comments were lost:\n%s", content)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0600 {
		t.Fatalf("config permissions are %o, want 600", info.Mode().Perm())
	}
}

func TestLoadUCIValuesMissingFile(t *testing.T) {
	values, err := loadUCIValues(filepath.Join(t.TempDir(), "missing"))
	if err != nil || len(values) != 0 {
		t.Fatalf("values=%#v, err=%v", values, err)
	}
}

func TestNewManagerUCIMode(t *testing.T) {
	configPath := filepath.Join(t.TempDir(), "zapretify")
	servicePath := filepath.Join(t.TempDir(), "zapretify.init")
	t.Setenv("ZAPRETIFY_CONFIG", configPath)
	t.Setenv("ZAPRETIFY_SERVICE", servicePath)
	t.Setenv("ZAPRETIFY_UCI", "1")
	manager, err := NewManager()
	if err != nil {
		t.Fatal(err)
	}
	if !manager.serviceMode || manager.ConfigPath != configPath || manager.ServicePath != servicePath {
		t.Fatalf("unexpected manager: %#v", manager)
	}
}

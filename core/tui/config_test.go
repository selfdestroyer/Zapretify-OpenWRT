package tui

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSaveValuesPreservesUnknownSettings(t *testing.T) {
	path := filepath.Join(t.TempDir(), "zapretify.env")
	original := "# comment\nZAPRETIFY_SECRET=0123456789abcdef0123456789abcdef\nCUSTOM_VALUE=keep-me\n"
	if err := os.WriteFile(path, []byte(original), 0600); err != nil {
		t.Fatal(err)
	}
	if err := saveValues(path, map[string]string{
		"ZAPRETIFY_PORT":    "1444",
		"ZAPRETIFY_CF_IPV4": "104.21.80.254",
	}); err != nil {
		t.Fatal(err)
	}
	values, err := loadValues(path)
	if err != nil {
		t.Fatal(err)
	}
	if values["ZAPRETIFY_SECRET"] != "0123456789abcdef0123456789abcdef" {
		t.Fatal("secret was not preserved")
	}
	if values["CUSTOM_VALUE"] != "keep-me" {
		t.Fatal("unknown setting was not preserved")
	}
	if values["ZAPRETIFY_PORT"] != "1444" || values["ZAPRETIFY_CF_IPV4"] != "104.21.80.254" {
		t.Fatalf("updates were not saved: %#v", values)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0600 {
		t.Fatalf("config permissions are %o, want 600", info.Mode().Perm())
	}
}

func TestParseEnvLine(t *testing.T) {
	key, value, ok := parseEnvLine("export ZAPRETIFY_PORT=1443")
	if !ok || key != "ZAPRETIFY_PORT" || value != "1443" {
		t.Fatalf("unexpected parse result: %q %q %t", key, value, ok)
	}
	if _, _, ok := parseEnvLine("not an assignment"); ok {
		t.Fatal("invalid line was accepted")
	}
}

func TestTailLines(t *testing.T) {
	path := filepath.Join(t.TempDir(), "zapretify.log")
	if err := os.WriteFile(path, []byte("one\ntwo\n\nthree\nfour\n"), 0600); err != nil {
		t.Fatal(err)
	}
	lines, err := tailLines(path, 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(lines) != 2 || lines[0] != "three" || lines[1] != "four" {
		t.Fatalf("unexpected tail: %#v", lines)
	}
}

package tui

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
)

type uciOption struct {
	Env  string
	Name string
}

var uciOptions = []uciOption{
	{Env: "ZAPRETIFY_LISTEN_ADDR", Name: "listen_addr"},
	{Env: "ZAPRETIFY_PORT", Name: "port"},
	{Env: "ZAPRETIFY_SECRET", Name: "secret"},
	{Env: "ZAPRETIFY_LOG", Name: "log"},
	{Env: "ZAPRETIFY_DPI", Name: "dpi"},
	{Env: "ZAPRETIFY_STRATEGY", Name: "strategy"},
	{Env: "ZAPRETIFY_NFQWS", Name: "nfqws"},
	{Env: "ZAPRETIFY_DPI_HOSTLIST", Name: "dpi_hostlist"},
	{Env: "ZAPRETIFY_LISTS_DIR", Name: "lists_dir"},
	{Env: "ZAPRETIFY_STRATEGIES_DIR", Name: "strategies_dir"},
	{Env: "ZAPRETIFY_DPI_QUEUE", Name: "dpi_queue"},
	{Env: "ZAPRETIFY_CF_IPV4", Name: "cf_ipv4"},
	{Env: "ZAPRETIFY_CONSOLE_LOG", Name: "console_log"},
}

func uciEnvName(option string) (string, bool) {
	for _, mapping := range uciOptions {
		if mapping.Name == option {
			return mapping.Env, true
		}
	}
	return "", false
}

func uciOptionName(env string) (string, bool) {
	for _, mapping := range uciOptions {
		if mapping.Env == env {
			return mapping.Name, true
		}
	}
	return "", false
}

func parseUCIConfigLine(line string) (string, string, string, bool) {
	trimmed := strings.TrimSpace(line)
	if !strings.HasPrefix(trimmed, "option ") {
		return "", "", "", false
	}
	rest := strings.TrimSpace(strings.TrimPrefix(trimmed, "option "))
	name, rawValue, ok := strings.Cut(rest, " ")
	name = strings.TrimSpace(name)
	if !ok || name == "" {
		return "", "", "", false
	}
	env, known := uciEnvName(name)
	if !known {
		return "", "", "", false
	}
	return env, name, parseEnvValue(strings.TrimSpace(rawValue)), true
}

func loadUCIValues(path string) (map[string]string, error) {
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return map[string]string{}, nil
	}
	if err != nil {
		return nil, err
	}
	values := map[string]string{}
	for _, line := range strings.Split(string(data), "\n") {
		if env, _, value, ok := parseUCIConfigLine(line); ok {
			values[env] = value
		}
	}
	return values, nil
}

func saveUCIValues(path string, updates map[string]string) error {
	data, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	lines := strings.Split(string(data), "\n")
	if len(lines) == 1 && lines[0] == "" {
		lines = []string{"config zapretify 'main'", ""}
	}

	seen := map[string]bool{}
	for i, line := range lines {
		env, name, _, ok := parseUCIConfigLine(line)
		if !ok {
			continue
		}
		value, update := updates[env]
		if !update {
			continue
		}
		lines[i] = "\toption " + name + " '" + strings.ReplaceAll(value, "'", `'\''`) + "'"
		seen[env] = true
	}

	keys := make([]string, 0, len(updates))
	for env := range updates {
		name, known := uciOptionName(env)
		if !known {
			continue
		}
		if !seen[env] {
			keys = append(keys, name)
		}
	}
	sort.Strings(keys)
	for len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	for _, name := range keys {
		env, _ := uciEnvName(name)
		lines = append(lines, "\toption "+name+" '"+strings.ReplaceAll(updates[env], "'", `'\''`)+"'")
	}
	return writeAtomicConfig(path, []byte(strings.Join(lines, "\n")+"\n"))
}

func writeAtomicConfig(path string, content []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	file, err := os.CreateTemp(dir, ".zapretify-config-*")
	if err != nil {
		return err
	}
	tempPath := file.Name()
	defer os.Remove(tempPath)
	if err := file.Chmod(0600); err != nil {
		_ = file.Close()
		return err
	}
	if _, err := file.Write(content); err != nil {
		_ = file.Close()
		return err
	}
	if err := file.Sync(); err != nil {
		_ = file.Close()
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	return os.Rename(tempPath, path)
}

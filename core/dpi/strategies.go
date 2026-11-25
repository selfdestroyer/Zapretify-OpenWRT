package dpi

import (
	"embed"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

const (
	DefaultStrategyID    = "working"
	DefaultStrategiesDir = "/tmp/zapretify-strategies"
)

//go:embed strategies.json assets/bin/*
var strategyFiles embed.FS

type Strategy struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	RawArgs     string `json:"raw_args"`
}

type strategyCatalog struct {
	Version    string     `json:"version"`
	Strategies []Strategy `json:"strategies"`
}

var (
	catalogMu     sync.Mutex
	catalogLoaded bool
	catalog       []Strategy
	catalogErr    error
)

func StrategiesDir() string {
	if dir := strings.TrimSpace(os.Getenv("ZAPRETIFY_STRATEGIES_DIR")); dir != "" {
		return dir
	}
	return DefaultStrategiesDir
}

func ReloadStrategies() {
	catalogMu.Lock()
	defer catalogMu.Unlock()
	catalogLoaded = false
	catalog = nil
	catalogErr = nil
}

// Strategies returns the provider-proven profile first, followed by the latest
// downloaded Flowseal catalogue or the embedded fallback.
func Strategies() ([]Strategy, error) {
	catalogMu.Lock()
	defer catalogMu.Unlock()
	if !catalogLoaded {
		catalogLoaded = true
		catalog = nil
		catalogErr = nil
		data, err := os.ReadFile(filepath.Join(StrategiesDir(), "strategies.json"))
		if err != nil {
			data, err = strategyFiles.ReadFile("strategies.json")
		}
		if err != nil {
			catalogErr = err
			return nil, catalogErr
		}
		var parsed strategyCatalog
		if err := json.Unmarshal(data, &parsed); err != nil {
			catalogErr = fmt.Errorf("parse strategy catalogue: %w", err)
			return nil, catalogErr
		}
		catalog = append(catalog, Strategy{
			ID:          DefaultStrategyID,
			Name:        "Telegram (проверенная)",
			Description: "Текущий рабочий профиль: fake ×6, Google SNI и fooling ts.",
		})
		for _, strategy := range parsed.Strategies {
			if _, err := profileTokens(strategy.RawArgs, false); err != nil {
				catalogErr = fmt.Errorf("strategy %q: %w", strategy.ID, err)
				catalog = nil
				return nil, catalogErr
			}
			catalog = append(catalog, strategy)
		}
	}
	if catalogErr != nil {
		return nil, catalogErr
	}
	result := make([]Strategy, len(catalog))
	copy(result, catalog)
	return result, nil
}

func FindStrategy(id string) (Strategy, error) {
	strategies, err := Strategies()
	if err != nil {
		return Strategy{}, err
	}
	for _, strategy := range strategies {
		if strategy.ID == id {
			return strategy, nil
		}
	}
	return Strategy{}, fmt.Errorf("unknown DPI strategy %q", id)
}

func strategyArgs(strategy Strategy, hostlistPath, listsDir, binDir string) ([]string, error) {
	working := []string{
		"--dpi-desync=fake",
		"--dpi-desync-repeats=6",
		"--dpi-desync-fake-tls-mod=rnd,dupsid,sni=www.google.com",
		"--dpi-desync-fooling=ts",
	}
	generalDesync := working
	googleDesync := working
	if strategy.ID != DefaultStrategyID {
		general, err := profileTokens(strategy.RawArgs, false)
		if err != nil {
			return nil, fmt.Errorf("strategy %q: %w", strategy.ID, err)
		}
		google, err := profileTokens(strategy.RawArgs, true)
		if err != nil {
			google = general // ALT5 deliberately uses one IPv4 profile for all services.
		}
		generalDesync = desyncArgs(general, binDir)
		googleDesync = desyncArgs(google, binDir)
	}

	list := func(name string) string { return filepath.Join(listsDir, name) }
	args := []string{"--filter-tcp=443", "--hostlist=" + hostlistPath}
	args = append(args, generalDesync...)
	args = append(args,
		"--new", "--filter-tcp=443",
		"--hostlist="+list("list-general.txt"),
		"--hostlist="+list("list-general-user.txt"),
		"--hostlist-exclude="+list("list-exclude.txt"),
		"--hostlist-exclude="+list("list-exclude-user.txt"),
		"--ipset-exclude="+list("ipset-exclude.txt"),
		"--ipset-exclude="+list("ipset-exclude-user.txt"),
	)
	args = append(args, generalDesync...)
	args = append(args, "--new", "--filter-tcp=443", "--hostlist="+list("list-google.txt"))
	args = append(args, googleDesync...)
	args = append(args,
		"--new", "--filter-tcp=443",
		"--ipset="+list("ipset-all.txt"),
		"--hostlist-exclude="+list("list-exclude.txt"),
		"--hostlist-exclude="+list("list-exclude-user.txt"),
		"--ipset-exclude="+list("ipset-exclude.txt"),
		"--ipset-exclude="+list("ipset-exclude-user.txt"),
	)
	args = append(args, generalDesync...)
	return args, nil
}

func desyncArgs(profile []string, binDir string) []string {
	var args []string
	for _, arg := range profile {
		if !strings.HasPrefix(arg, "--dpi-desync") && !strings.HasPrefix(arg, "--ip-id=") {
			continue
		}
		arg = strings.ReplaceAll(arg, "%BIN%", strings.TrimRight(binDir, "/")+"/")
		args = append(args, arg)
	}
	return args
}

// profileTokens extracts either the general TCP/443 profile or the separate
// Google/YouTube profile. UDP, game and voice profiles stay disabled for now.
func profileTokens(raw string, google bool) ([]string, error) {
	for _, section := range strings.Split(raw, "--new") {
		if google {
			if !strings.Contains(section, "--filter-tcp=443") || !strings.Contains(section, "list-google.txt") {
				continue
			}
		} else {
			if !strings.Contains(section, "--filter-tcp=80,443") {
				continue
			}
			if !strings.Contains(section, "list-general.txt") && !strings.Contains(section, "filter-l3=ipv4") {
				continue
			}
		}
		tokens, err := splitArgs(unescapeCaret(section))
		if err != nil {
			return nil, err
		}
		return tokens, nil
	}
	if google {
		return nil, fmt.Errorf("no compatible Google TCP/443 profile")
	}
	return nil, fmt.Errorf("no compatible general TCP/443 profile")
}

func unescapeCaret(value string) string {
	var result strings.Builder
	quoted := false
	for i := 0; i < len(value); i++ {
		switch value[i] {
		case '"':
			quoted = !quoted
			result.WriteByte(value[i])
		case '^':
			if quoted {
				result.WriteByte(value[i])
			} else if i+1 < len(value) {
				i++
				result.WriteByte(value[i])
			}
		default:
			result.WriteByte(value[i])
		}
	}
	return result.String()
}

func splitArgs(value string) ([]string, error) {
	var args []string
	var current strings.Builder
	quoted := false
	for i := 0; i < len(value); i++ {
		switch value[i] {
		case '"':
			quoted = !quoted
		case ' ', '\t', '\r', '\n':
			if quoted {
				current.WriteByte(value[i])
			} else if current.Len() > 0 {
				args = append(args, current.String())
				current.Reset()
			}
		default:
			current.WriteByte(value[i])
		}
	}
	if quoted {
		return nil, fmt.Errorf("unclosed quote in strategy")
	}
	if current.Len() > 0 {
		args = append(args, current.String())
	}
	return args, nil
}

func extractAssets() (string, error) {
	dir, err := os.MkdirTemp("/tmp", "zapretify-dpi-")
	if err != nil {
		return "", fmt.Errorf("create DPI assets directory: %w", err)
	}
	ok := false
	defer func() {
		if !ok {
			_ = os.RemoveAll(dir)
		}
	}()
	err = fs.WalkDir(strategyFiles, "assets/bin", func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			return nil
		}
		data, err := strategyFiles.ReadFile(path)
		if err != nil {
			return err
		}
		target := filepath.Join(dir, filepath.Base(path))
		return os.WriteFile(target, data, 0600)
	})
	if err != nil {
		return "", fmt.Errorf("extract DPI assets: %w", err)
	}
	externalDir := filepath.Join(StrategiesDir(), "bin")
	entries, err := os.ReadDir(externalDir)
	if err != nil && !os.IsNotExist(err) {
		return "", fmt.Errorf("read downloaded DPI assets: %w", err)
	}
	for _, entry := range entries {
		if entry.IsDir() || filepath.Base(entry.Name()) != entry.Name() {
			continue
		}
		data, err := os.ReadFile(filepath.Join(externalDir, entry.Name()))
		if err != nil {
			return "", fmt.Errorf("read downloaded DPI asset %s: %w", entry.Name(), err)
		}
		if err := os.WriteFile(filepath.Join(dir, entry.Name()), data, 0600); err != nil {
			return "", fmt.Errorf("extract downloaded DPI asset %s: %w", entry.Name(), err)
		}
	}
	ok = true
	return dir, nil
}

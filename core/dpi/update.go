package dpi

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

var (
	strategyIndexURL     = "https://api.github.com/repos/Flowseal/zapret-discord-youtube/contents/"
	strategyRawBaseURL   = "https://raw.githubusercontent.com/Flowseal/zapret-discord-youtube/main/"
	upstreamAssetPattern = regexp.MustCompile(`%BIN%([A-Za-z0-9_.-]+)`)
)

type StrategyUpdateSummary struct {
	Added           []string
	Updated         []string
	Removed         []string
	Unchanged       []string
	AssetsAdded     []string
	AssetsUpdated   []string
	AssetsUnchanged []string
}

func (s StrategyUpdateSummary) Changed() bool {
	return len(s.Added) > 0 || len(s.Updated) > 0 || len(s.Removed) > 0 ||
		len(s.AssetsAdded) > 0 || len(s.AssetsUpdated) > 0
}

func (s StrategyUpdateSummary) String() string {
	if !s.Changed() {
		return "изменений нет"
	}
	parts := []string{fmt.Sprintf("стратегии: +%d / ~%d / −%d", len(s.Added), len(s.Updated), len(s.Removed))}
	if len(s.Unchanged) > 0 {
		parts = append(parts, fmt.Sprintf("без изменений: %d", len(s.Unchanged)))
	}
	if len(s.AssetsAdded) > 0 || len(s.AssetsUpdated) > 0 {
		parts = append(parts, fmt.Sprintf("payload: +%d / ~%d", len(s.AssetsAdded), len(s.AssetsUpdated)))
	}
	if names := s.Added; len(names) > 0 {
		parts = append(parts, "добавлены: "+previewNames(names, 3))
	}
	return strings.Join(parts, "; ")
}

func previewNames(names []string, limit int) string {
	if len(names) <= limit {
		return strings.Join(names, ", ")
	}
	return strings.Join(names[:limit], ", ") + fmt.Sprintf(" и ещё %d", len(names)-limit)
}

type githubContent struct {
	Name        string `json:"name"`
	DownloadURL string `json:"download_url"`
}

// UpdateStrategies downloads original Flowseal BAT profiles and their TCP payloads.
func UpdateStrategies(ctx context.Context, dir string) (StrategyUpdateSummary, error) {
	var summary StrategyUpdateSummary
	existing, err := Strategies()
	if err != nil {
		return summary, err
	}
	catalog, assets, err := downloadStrategyCatalog(ctx, existing)
	if err != nil {
		return summary, err
	}

	oldByID := map[string]Strategy{}
	for _, strategy := range existing {
		if strategy.ID != DefaultStrategyID {
			oldByID[strategy.ID] = strategy
		}
	}
	newByID := map[string]Strategy{}
	for _, strategy := range catalog.Strategies {
		newByID[strategy.ID] = strategy
		old, ok := oldByID[strategy.ID]
		switch {
		case !ok:
			summary.Added = append(summary.Added, strategy.ID)
		case old.RawArgs != strategy.RawArgs:
			summary.Updated = append(summary.Updated, strategy.ID)
		default:
			summary.Unchanged = append(summary.Unchanged, strategy.ID)
		}
	}
	for id := range oldByID {
		if _, ok := newByID[id]; !ok {
			summary.Removed = append(summary.Removed, id)
		}
	}
	sort.Strings(summary.Added)
	sort.Strings(summary.Updated)
	sort.Strings(summary.Removed)
	sort.Strings(summary.Unchanged)

	for name, data := range assets {
		external, readErr := os.ReadFile(filepath.Join(dir, "bin", name))
		switch {
		case os.IsNotExist(readErr):
			if embedded, err := strategyFiles.ReadFile("assets/bin/" + name); err == nil && bytes.Equal(embedded, data) {
				summary.AssetsUnchanged = append(summary.AssetsUnchanged, name)
			} else {
				summary.AssetsAdded = append(summary.AssetsAdded, name)
			}
		case readErr != nil:
			return summary, fmt.Errorf("read current payload %s: %w", name, readErr)
		case !bytes.Equal(external, data):
			summary.AssetsUpdated = append(summary.AssetsUpdated, name)
		default:
			summary.AssetsUnchanged = append(summary.AssetsUnchanged, name)
		}
	}
	sort.Strings(summary.AssetsAdded)
	sort.Strings(summary.AssetsUpdated)
	sort.Strings(summary.AssetsUnchanged)
	if !summary.Changed() {
		return summary, nil
	}
	if err := installStrategyCatalog(dir, catalog, assets); err != nil {
		return summary, err
	}
	ReloadStrategies()
	return summary, nil
}

func downloadStrategyCatalog(ctx context.Context, existing []Strategy) (strategyCatalog, map[string][]byte, error) {
	var result strategyCatalog
	client := &http.Client{Timeout: 25 * time.Second}
	data, err := downloadStrategyURL(ctx, client, strategyIndexURL, 2<<20)
	if err != nil {
		return result, nil, fmt.Errorf("получить каталог Flowseal: %w", err)
	}
	var files []githubContent
	if err := json.Unmarshal(data, &files); err != nil {
		return result, nil, fmt.Errorf("разобрать каталог Flowseal: %w", err)
	}
	descriptions := map[string]string{}
	for _, strategy := range existing {
		descriptions[strategy.ID] = strategy.Description
	}

	var ids []string
	byID := map[string]githubContent{}
	for _, file := range files {
		lower := strings.ToLower(file.Name)
		if !strings.HasPrefix(lower, "general") || !strings.HasSuffix(lower, ".bat") || file.DownloadURL == "" {
			continue
		}
		id := strings.TrimSuffix(file.Name, ".bat")
		ids = append(ids, id)
		byID[id] = file
	}
	if len(ids) == 0 {
		return result, nil, fmt.Errorf("в Flowseal не найдены general*.bat")
	}
	sort.Slice(ids, func(i, j int) bool {
		if ids[i] == "general" {
			return true
		}
		if ids[j] == "general" {
			return false
		}
		return ids[i] < ids[j]
	})

	required := map[string]struct{}{}
	for _, id := range ids {
		file := byID[id]
		bat, err := downloadStrategyURL(ctx, client, file.DownloadURL, 2<<20)
		if err != nil {
			return result, nil, fmt.Errorf("скачать %s: %w", file.Name, err)
		}
		raw, err := parseFlowsealBAT(bat)
		if err != nil {
			return result, nil, fmt.Errorf("%s: %w", file.Name, err)
		}
		general, err := profileTokens(raw, false)
		if err != nil {
			return result, nil, fmt.Errorf("%s: %w", file.Name, err)
		}
		google, _ := profileTokens(raw, true)
		for _, section := range []string{strings.Join(general, " "), strings.Join(google, " ")} {
			for _, match := range upstreamAssetPattern.FindAllStringSubmatch(section, -1) {
				required[match[1]] = struct{}{}
			}
		}
		description := descriptions[id]
		if description == "" {
			description = "Оригинальная стратегия Flowseal: " + id + "."
		}
		result.Strategies = append(result.Strategies, Strategy{
			ID: id, Name: flowsealStrategyName(id), Description: description, RawArgs: raw,
		})
	}
	if version, err := downloadStrategyURL(ctx, client, strategyRawBaseURL+".service/version.txt", 1024); err == nil {
		result.Version = strings.TrimSpace(string(version))
	}

	assets := map[string][]byte{}
	for name := range required {
		data, err := downloadStrategyURL(ctx, client, strategyRawBaseURL+"bin/"+url.PathEscape(name), 2<<20)
		if err != nil {
			return result, nil, fmt.Errorf("скачать payload %s: %w", name, err)
		}
		assets[name] = data
	}
	return result, assets, nil
}

func parseFlowsealBAT(data []byte) (string, error) {
	text := strings.ReplaceAll(string(data), "\r\n", "\n")
	var args strings.Builder
	found := false
	for _, line := range strings.Split(text, "\n") {
		if !found {
			index := strings.Index(line, "winws.exe\"")
			if index < 0 {
				continue
			}
			line = line[index+len("winws.exe\""):]
			found = true
		}
		line = strings.TrimSpace(line)
		continuation := strings.HasSuffix(line, "^")
		line = strings.TrimSpace(strings.TrimSuffix(line, "^"))
		args.WriteString(line)
		args.WriteByte(' ')
		if !continuation {
			break
		}
	}
	raw := strings.TrimSpace(args.String())
	if !found || raw == "" {
		return "", fmt.Errorf("не найдена команда winws.exe")
	}
	return raw, nil
}

func flowsealStrategyName(id string) string {
	if id == "general" {
		return "General"
	}
	if strings.HasPrefix(id, "general (") && strings.HasSuffix(id, ")") {
		return "General [" + strings.TrimSuffix(strings.TrimPrefix(id, "general ("), ")") + "]"
	}
	return id
}

func installStrategyCatalog(dir string, catalog strategyCatalog, assets map[string][]byte) error {
	parent := filepath.Dir(dir)
	if err := os.MkdirAll(parent, 0755); err != nil {
		return err
	}
	stage, err := os.MkdirTemp(parent, ".zapretify-strategies-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	if err := os.MkdirAll(filepath.Join(stage, "bin"), 0755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(catalog, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	if err := os.WriteFile(filepath.Join(stage, "strategies.json"), data, 0644); err != nil {
		return err
	}
	for name, payload := range assets {
		if filepath.Base(name) != name {
			return fmt.Errorf("unsafe payload name %q", name)
		}
		embedded, err := strategyFiles.ReadFile("assets/bin/" + name)
		if err == nil && bytes.Equal(embedded, payload) {
			continue
		}
		if err := os.WriteFile(filepath.Join(stage, "bin", name), payload, 0600); err != nil {
			return err
		}
	}

	backup := dir + ".previous"
	if _, err := os.Stat(dir); err == nil {
		if err := os.RemoveAll(backup); err != nil {
			return err
		}
		if err := os.Rename(dir, backup); err != nil {
			return err
		}
	} else if !os.IsNotExist(err) {
		return err
	}
	if err := os.Rename(stage, dir); err != nil {
		_ = os.Rename(backup, dir)
		return err
	}
	return os.RemoveAll(backup)
}

func downloadStrategyURL(ctx context.Context, client *http.Client, rawURL string, limit int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Zapretify-OpenWrt/0.0.10")
	req.Header.Set("Accept", "application/vnd.github+json, application/octet-stream, text/plain;q=0.9, */*;q=0.1")
	response, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d", response.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("ответ больше %d байт", limit)
	}
	if len(bytes.TrimSpace(data)) == 0 {
		return nil, fmt.Errorf("пустой ответ")
	}
	return data, nil
}

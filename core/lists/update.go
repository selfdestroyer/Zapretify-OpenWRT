package lists

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"sort"
	"strings"
	"time"
)

const (
	maxDownload     = 8 << 20
	ipsetBackupName = "ipset-all.txt.backup"
)

var UpstreamURLs = map[string]string{
	"list-general.txt":  "https://raw.githubusercontent.com/Flowseal/zapret-discord-youtube/main/lists/list-general.txt",
	"list-google.txt":   "https://raw.githubusercontent.com/Flowseal/zapret-discord-youtube/main/lists/list-google.txt",
	"list-exclude.txt":  "https://raw.githubusercontent.com/Flowseal/zapret-discord-youtube/main/lists/list-exclude.txt",
	"ipset-exclude.txt": "https://raw.githubusercontent.com/Flowseal/zapret-discord-youtube/main/lists/ipset-exclude.txt",
	ipsetBackupName:     "https://raw.githubusercontent.com/Flowseal/zapret-discord-youtube/main/.service/ipset-service.txt",
}

type UpdateSummary struct {
	Added          []string
	Updated        []string
	Unchanged      []string
	Failed         []string
	EntriesAdded   int
	EntriesRemoved int
}

func (s UpdateSummary) Changed() bool {
	return len(s.Added) > 0 || len(s.Updated) > 0 || s.EntriesAdded > 0 || s.EntriesRemoved > 0
}

func (s UpdateSummary) String() string {
	var parts []string
	if !s.Changed() {
		parts = append(parts, "изменений нет")
	} else {
		if len(s.Added) > 0 {
			parts = append(parts, fmt.Sprintf("новых файлов: %d", len(s.Added)))
		}
		if len(s.Updated) > 0 {
			parts = append(parts, fmt.Sprintf("обновлено файлов: %d", len(s.Updated)))
		}
		if s.EntriesAdded > 0 || s.EntriesRemoved > 0 {
			parts = append(parts, fmt.Sprintf("записи: +%d / −%d", s.EntriesAdded, s.EntriesRemoved))
		}
		if len(s.Unchanged) > 0 {
			parts = append(parts, fmt.Sprintf("без изменений: %d", len(s.Unchanged)))
		}
	}
	if len(s.Failed) > 0 {
		parts = append(parts, fmt.Sprintf("ошибок: %d (%s)", len(s.Failed), strings.Join(s.Failed, ", ")))
	}
	return strings.Join(parts, "; ")
}

// Update refreshes all domain lists and the IPSet backup regardless of its mode.
func Update(ctx context.Context, dir string) (UpdateSummary, error) {
	var summary UpdateSummary
	if err := Ensure(dir); err != nil {
		return summary, err
	}
	names := make([]string, 0, len(UpstreamURLs))
	for name := range UpstreamURLs {
		names = append(names, name)
	}
	mode := Mode(dir)
	summary, err := updateFiles(ctx, dir, names)
	if mode == ModeLoaded && len(summary.Failed) == 0 {
		if modeErr := SetMode(dir, mode); modeErr != nil {
			summary.Failed = append(summary.Failed, "ipset-all.txt")
			err = errors.Join(err, modeErr)
		}
	}
	return summary, err
}

func updateFiles(ctx context.Context, dir string, names []string) (UpdateSummary, error) {
	var summary UpdateSummary
	client := &http.Client{Timeout: 20 * time.Second}
	sort.Strings(names)
	var errs []error
	for _, name := range names {
		data, err := download(ctx, client, UpstreamURLs[name])
		if err == nil && name == ipsetBackupName && bytes.Contains(data, []byte("203.0.113.113")) {
			err = fmt.Errorf("upstream вернул заглушку вместо IPSet")
		}
		if err != nil {
			summary.Failed = append(summary.Failed, name)
			errs = append(errs, fmt.Errorf("%s: %w", name, err))
			continue
		}

		path := PathMust(dir, name)
		old, readErr := os.ReadFile(path)
		existed := readErr == nil
		if readErr != nil && !os.IsNotExist(readErr) {
			summary.Failed = append(summary.Failed, name)
			errs = append(errs, fmt.Errorf("%s: %w", name, readErr))
			continue
		}
		if existed && bytes.Equal(old, data) {
			summary.Unchanged = append(summary.Unchanged, name)
			continue
		}
		added, removed := entryDiff(old, data)
		if err := writeAtomic(path, data, 0644); err != nil {
			summary.Failed = append(summary.Failed, name)
			errs = append(errs, fmt.Errorf("%s: %w", name, err))
			continue
		}
		if existed {
			summary.Updated = append(summary.Updated, name)
		} else {
			summary.Added = append(summary.Added, name)
		}
		summary.EntriesAdded += added
		summary.EntriesRemoved += removed
	}
	return summary, errors.Join(errs...)
}

func entryDiff(before, after []byte) (int, int) {
	oldEntries := entrySet(before)
	newEntries := entrySet(after)
	var added, removed int
	for entry := range newEntries {
		if _, ok := oldEntries[entry]; !ok {
			added++
		}
	}
	for entry := range oldEntries {
		if _, ok := newEntries[entry]; !ok {
			removed++
		}
	}
	return added, removed
}

func entrySet(data []byte) map[string]struct{} {
	result := map[string]struct{}{}
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line != "" && !strings.HasPrefix(line, "#") {
			result[line] = struct{}{}
		}
	}
	return result
}

func PathMust(dir, name string) string {
	path, _ := Path(dir, name)
	return path
}

func download(ctx context.Context, client *http.Client, rawURL string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Zapretify-OpenWrt/0.0.10")
	response, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d", response.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, maxDownload+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxDownload {
		return nil, fmt.Errorf("файл больше 8 МиБ")
	}
	if len(bytes.TrimSpace(data)) == 0 {
		return nil, fmt.Errorf("пустой ответ")
	}
	return data, nil
}

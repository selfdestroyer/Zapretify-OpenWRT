package lists

import (
	"bufio"
	"embed"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

const (
	DefaultDir  = "/tmp/zapretify-lists"
	ModeNone    = "none"
	ModeLoaded  = "loaded"
	ModeAny     = "any"
	Placeholder = "203.0.113.113/32"
)

//go:embed assets/*.txt
var defaults embed.FS

type Definition struct {
	Title    string
	Filename string
	User     bool
	IP       bool
}

var Tabs = []Definition{
	{Title: "Мои сайты", Filename: "list-general-user.txt", User: true},
	{Title: "Мои исключения", Filename: "list-exclude-user.txt", User: true},
	{Title: "Мои IP", Filename: "ipset-exclude-user.txt", User: true, IP: true},
	{Title: "Основные", Filename: "list-general.txt"},
	{Title: "Google", Filename: "list-google.txt"},
	{Title: "Исключения", Filename: "list-exclude.txt"},
	{Title: "IP", Filename: "ipset-all.txt", IP: true},
	{Title: "IP-искл.", Filename: "ipset-exclude.txt", IP: true},
}

var allowedFiles = func() map[string]bool {
	result := map[string]bool{"ipset-all.txt.backup": true}
	for _, tab := range Tabs {
		result[tab.Filename] = true
	}
	return result
}()

func Path(dir, filename string) (string, error) {
	if !allowedFiles[filename] || filepath.Base(filename) != filename {
		return "", fmt.Errorf("неизвестный список %q", filename)
	}
	return filepath.Join(dir, filename), nil
}

func Ensure(dir string) error {
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	for _, tab := range Tabs {
		path, _ := Path(dir, tab.Filename)
		if _, err := os.Stat(path); err == nil {
			if tab.Filename == "list-general-user.txt" {
				entries, readErr := Entries(dir, tab.Filename)
				if readErr != nil {
					return readErr
				}
				if len(entries) == 1 && entries[0] == "domain.example.abc" {
					data, readErr := defaults.ReadFile("assets/" + tab.Filename)
					if readErr != nil {
						return readErr
					}
					if err := writeAtomic(path, data, 0644); err != nil {
						return err
					}
				}
			}
			continue
		} else if !os.IsNotExist(err) {
			return err
		}
		var data []byte
		if tab.Filename == "ipset-all.txt" {
			data = []byte(Placeholder + "\n")
		} else {
			var err error
			data, err = defaults.ReadFile("assets/" + tab.Filename)
			if err != nil {
				return err
			}
		}
		if err := os.WriteFile(path, data, 0644); err != nil {
			return err
		}
	}
	return nil
}

func Entries(dir, filename string) ([]string, error) {
	path, err := Path(dir, filename)
	if err != nil {
		return nil, err
	}
	file, err := os.Open(path)
	if os.IsNotExist(err) {
		return []string{}, nil
	}
	if err != nil {
		return nil, err
	}
	defer file.Close()
	var entries []string
	scanner := bufio.NewScanner(file)
	scanner.Buffer(make([]byte, 4096), 1024*1024)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line != "" && !strings.HasPrefix(line, "#") {
			entries = append(entries, line)
		}
	}
	return entries, scanner.Err()
}

func Count(dir, filename string) int {
	entries, err := Entries(dir, filename)
	if err != nil {
		return 0
	}
	return len(entries)
}

func Mode(dir string) string {
	data, err := os.ReadFile(filepath.Join(dir, "ipset-all.txt"))
	if err != nil || len(strings.TrimSpace(string(data))) == 0 {
		return ModeAny
	}
	if strings.Contains(string(data), "203.0.113.113") {
		return ModeNone
	}
	return ModeLoaded
}

func SetMode(dir, mode string) error {
	if err := Ensure(dir); err != nil {
		return err
	}
	var data []byte
	switch mode {
	case ModeNone:
		data = []byte(Placeholder + "\n")
	case ModeAny:
		data = []byte{}
	case ModeLoaded:
		var err error
		data, err = os.ReadFile(filepath.Join(dir, "ipset-all.txt.backup"))
		if err != nil {
			return fmt.Errorf("IPSet ещё не загружен: нажмите U для обновления баз")
		}
		if len(strings.TrimSpace(string(data))) == 0 || strings.Contains(string(data), "203.0.113.113") {
			return fmt.Errorf("загруженный IPSet пуст или содержит заглушку")
		}
	default:
		return fmt.Errorf("неизвестный режим IPSet %q", mode)
	}
	return writeAtomic(filepath.Join(dir, "ipset-all.txt"), data, 0644)
}

func NextMode(dir string) string {
	switch Mode(dir) {
	case ModeNone:
		return ModeLoaded
	case ModeLoaded:
		return ModeAny
	default:
		return ModeNone
	}
}

var domainPattern = regexp.MustCompile(`^[a-z0-9._-]+$`)

func normalizeEntry(value string, ip bool) (string, error) {
	value = strings.TrimSpace(value)
	if ip {
		if parsed := net.ParseIP(value); parsed != nil {
			return parsed.String(), nil
		}
		if _, network, err := net.ParseCIDR(value); err == nil {
			return network.String(), nil
		}
		return "", fmt.Errorf("нужен IP-адрес или подсеть CIDR")
	}
	if strings.Contains(value, "://") {
		parsed, err := url.Parse(value)
		if err != nil {
			return "", fmt.Errorf("некорректная ссылка")
		}
		value = parsed.Hostname()
	} else {
		value = strings.SplitN(value, "/", 2)[0]
	}
	value = strings.ToLower(strings.TrimSuffix(strings.TrimPrefix(strings.TrimSpace(value), "*."), "."))
	if !domainPattern.MatchString(value) || !strings.Contains(value, ".") || strings.Contains(value, "..") {
		return "", fmt.Errorf("нужен корректный домен, например example.org")
	}
	for _, label := range strings.Split(value, ".") {
		if label == "" || strings.HasPrefix(label, "-") || strings.HasSuffix(label, "-") {
			return "", fmt.Errorf("некорректный домен")
		}
	}
	return value, nil
}

func Add(dir, filename, value string) error {
	if err := Ensure(dir); err != nil {
		return err
	}
	var definition *Definition
	for i := range Tabs {
		if Tabs[i].Filename == filename && Tabs[i].User {
			definition = &Tabs[i]
			break
		}
	}
	if definition == nil {
		return fmt.Errorf("в этот список можно добавлять только вручную из пользовательских вкладок")
	}
	entry, err := normalizeEntry(value, definition.IP)
	if err != nil {
		return err
	}
	entries, err := Entries(dir, filename)
	if err != nil {
		return err
	}
	for _, current := range entries {
		if strings.EqualFold(current, entry) {
			return fmt.Errorf("%s уже есть в списке", entry)
		}
	}
	path, _ := Path(dir, filename)
	data, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	var lines []string
	for _, line := range strings.Split(string(data), "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "domain.example.abc" || trimmed == Placeholder {
			continue
		}
		lines = append(lines, line)
	}
	content := strings.TrimRight(strings.Join(lines, "\n"), "\n") + "\n" + entry + "\n"
	return writeAtomic(path, []byte(content), 0644)
}

func writeAtomic(path string, data []byte, mode os.FileMode) error {
	file, err := os.CreateTemp(filepath.Dir(path), ".zapretify-list-*")
	if err != nil {
		return err
	}
	temp := file.Name()
	defer os.Remove(temp)
	if err := file.Chmod(mode); err != nil {
		_ = file.Close()
		return err
	}
	if _, err := file.Write(data); err != nil {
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
	return os.Rename(temp, path)
}

package tui

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

type Manager struct {
	ExePath    string
	ConfigPath string
}

func NewManager() (*Manager, error) {
	exePath, err := os.Executable()
	if err != nil {
		return nil, err
	}
	if resolved, err := filepath.EvalSymlinks(exePath); err == nil {
		exePath = resolved
	}
	configPath := strings.TrimSpace(os.Getenv("ZAPRETIFY_CONFIG"))
	if configPath == "" {
		configPath = defaultConfigPath
	}
	return &Manager{ExePath: exePath, ConfigPath: configPath}, nil
}

func (m *Manager) Values() (map[string]string, error) {
	return loadValues(m.ConfigPath)
}

func (m *Manager) Save(updates map[string]string) error {
	return saveValues(m.ConfigPath, updates)
}

func (m *Manager) DaemonPID() int {
	return findProcess(m.ExePath, true)
}

func (m *Manager) NFQWSPID() int {
	values, err := m.Values()
	if err != nil {
		return 0
	}
	return findProcess(valueOr(values, "ZAPRETIFY_NFQWS", "/tmp/zapretify-nfqws"), false)
}

func findProcess(exePath string, daemonOnly bool) int {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return 0
	}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		pid, err := strconv.Atoi(entry.Name())
		if err != nil || pid == os.Getpid() {
			continue
		}
		base := filepath.Join("/proc", entry.Name())
		resolved, err := os.Readlink(filepath.Join(base, "exe"))
		if err != nil || resolved != exePath {
			continue
		}
		if daemonOnly {
			cmdline, err := os.ReadFile(filepath.Join(base, "cmdline"))
			if err != nil {
				continue
			}
			args := bytes.Split(bytes.TrimRight(cmdline, "\x00"), []byte{0})
			if len(args) == 0 || string(args[0]) != exePath {
				continue
			}
		}
		return pid
	}
	return 0
}

func (m *Manager) Start() error {
	if pid := m.DaemonPID(); pid != 0 {
		return fmt.Errorf("демон уже работает (PID %d)", pid)
	}
	values, err := m.Values()
	if err != nil {
		return err
	}
	if valueOr(values, "ZAPRETIFY_SECRET", "") == "" {
		return fmt.Errorf("в %s не задан ZAPRETIFY_SECRET", m.ConfigPath)
	}
	defaults := map[string]string{
		"ZAPRETIFY_LISTEN_ADDR":    "0.0.0.0",
		"ZAPRETIFY_PORT":           "1443",
		"ZAPRETIFY_DPI":            "1",
		"ZAPRETIFY_STRATEGY":       "working",
		"ZAPRETIFY_NFQWS":          "/tmp/zapretify-nfqws",
		"ZAPRETIFY_DPI_HOSTLIST":   "/tmp/zapretify-hosts.txt",
		"ZAPRETIFY_LISTS_DIR":      "/tmp/zapretify-lists",
		"ZAPRETIFY_STRATEGIES_DIR": "/tmp/zapretify-strategies",
		"ZAPRETIFY_DPI_QUEUE":      "200",
		"ZAPRETIFY_LOG":            "/tmp/zapretify-openwrt.log",
	}
	for key, fallback := range defaults {
		if valueOr(values, key, "") == "" {
			values[key] = fallback
		}
	}

	consolePath := valueOr(values, "ZAPRETIFY_CONSOLE_LOG", "/tmp/zapretify-openwrt-console.log")
	console, err := os.OpenFile(consolePath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
	if err != nil {
		return err
	}
	cmd := execCommand(m.ExePath)
	cmd.Env = mergedEnvironment(values)
	cmd.Stdout = console
	cmd.Stderr = console
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		_ = console.Close()
		return err
	}
	_ = console.Close()
	go func() { _ = cmd.Wait() }()
	if err := os.WriteFile(m.pidPath(), []byte(strconv.Itoa(cmd.Process.Pid)+"\n"), 0600); err != nil {
		return err
	}
	return nil
}

func (m *Manager) Stop() error {
	pid := m.DaemonPID()
	if pid == 0 {
		return nil
	}
	process, err := os.FindProcess(pid)
	if err != nil {
		return err
	}
	if err := process.Signal(syscall.SIGTERM); err != nil {
		return err
	}
	for i := 0; i < 25; i++ {
		time.Sleep(200 * time.Millisecond)
		if m.DaemonPID() == 0 {
			return nil
		}
	}
	return fmt.Errorf("демон PID %d не остановился за 5 секунд", pid)
}

func (m *Manager) Restart() error {
	if err := m.Stop(); err != nil {
		return err
	}
	return m.Start()
}

func (m *Manager) pidPath() string {
	return "/tmp/zapretify-openwrt.pid"
}

func mergedEnvironment(values map[string]string) []string {
	merged := map[string]string{}
	for _, entry := range os.Environ() {
		if key, value, ok := strings.Cut(entry, "="); ok {
			merged[key] = value
		}
	}
	for key, value := range values {
		merged[key] = value
	}
	env := make([]string, 0, len(merged))
	for key, value := range merged {
		env = append(env, key+"="+value)
	}
	return env
}

var execCommand = func(name string, args ...string) *exec.Cmd {
	return exec.Command(name, args...)
}

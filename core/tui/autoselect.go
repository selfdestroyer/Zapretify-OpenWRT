package tui

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/selfdestroyer/Zapretify-OpenWRT/core/dpi"
)

// RunAutoSelect runs the same benchmark as the terminal UI and persists
// progress for RPC clients such as LuCI.
func RunAutoSelect(ctx context.Context, statePath string) error {
	statePath = strings.TrimSpace(statePath)
	if statePath == "" {
		return fmt.Errorf("путь состояния автоподбора не задан")
	}
	manager, err := NewManager()
	if err != nil {
		return err
	}
	strategies, err := dpi.Strategies()
	if err != nil {
		return err
	}
	values, err := manager.Values()
	if err != nil {
		return err
	}
	benchmark := &strategyBenchmark{
		running:   true,
		total:     len(strategies),
		statePath: statePath,
		cancel:    func() {},
		done:      make(chan struct{}),
	}
	if err := benchmark.persist(); err != nil {
		return err
	}
	ui := &UI{manager: manager, benchmark: benchmark}
	originalID := valueOr(values, "ZAPRETIFY_STRATEGY", dpi.DefaultStrategyID)
	ui.runBenchmark(ctx, benchmark, strategies, originalID)
	return benchmark.persist()
}

func (b *strategyBenchmark) persist() error {
	if b.statePath == "" {
		return nil
	}
	data, err := json.MarshalIndent(b.snapshot(), "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	dir := filepath.Dir(b.statePath)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	file, err := os.CreateTemp(dir, ".zapretify-autoselect-*")
	if err != nil {
		return err
	}
	tempPath := file.Name()
	defer os.Remove(tempPath)
	if err := file.Chmod(0600); err != nil {
		_ = file.Close()
		return err
	}
	if _, err := file.Write(data); err != nil {
		_ = file.Close()
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	return os.Rename(tempPath, b.statePath)
}

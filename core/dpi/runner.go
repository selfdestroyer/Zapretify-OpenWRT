package dpi

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/selfdestroyer/Zapretify-OpenWRT/core/lists"
	"github.com/selfdestroyer/Zapretify-OpenWRT/core/logger"
)

const (
	tableName  = "zapretify"
	desyncMark = "0x40000000"
)

type Config struct {
	EnginePath   string
	HostlistPath string
	ListsDir     string
	Queue        int
	StrategyID   string
}

type Runner struct {
	mu   sync.Mutex
	cmd  *exec.Cmd
	done chan struct{}
}

func (r *Runner) Start(cfg Config) error {
	r.mu.Lock()
	if r.cmd != nil {
		r.mu.Unlock()
		return fmt.Errorf("DPI engine is already running")
	}
	r.mu.Unlock()

	if cfg.Queue < 0 || cfg.Queue > 65535 {
		return fmt.Errorf("invalid NFQUEUE number %d", cfg.Queue)
	}
	strategyID := strings.TrimSpace(cfg.StrategyID)
	if strategyID == "" {
		strategyID = DefaultStrategyID
	}
	strategy, err := FindStrategy(strategyID)
	if err != nil {
		return err
	}
	if strings.TrimSpace(cfg.ListsDir) == "" {
		cfg.ListsDir = lists.DefaultDir
	}
	if err := lists.Ensure(cfg.ListsDir); err != nil {
		return fmt.Errorf("prepare domain lists: %w", err)
	}
	info, err := os.Stat(cfg.EnginePath)
	if err != nil {
		return fmt.Errorf("nfqws is not accessible: %w", err)
	}
	if info.IsDir() || info.Mode()&0111 == 0 {
		return fmt.Errorf("nfqws is not an executable file: %s", cfg.EnginePath)
	}
	if _, err := exec.LookPath("nft"); err != nil {
		return fmt.Errorf("nft command is not available: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(cfg.HostlistPath), 0755); err != nil {
		return fmt.Errorf("create hostlist directory: %w", err)
	}
	if err := os.WriteFile(cfg.HostlistPath, []byte("pclead.co.uk\n"), 0644); err != nil {
		return fmt.Errorf("write Cloudflare hostlist: %w", err)
	}

	binDir := ""
	if strategy.ID != DefaultStrategyID {
		binDir, err = extractAssets()
		if err != nil {
			return err
		}
	}
	args, err := engineArgs(cfg, strategy, binDir)
	if err != nil {
		if binDir != "" {
			_ = os.RemoveAll(binDir)
		}
		return err
	}
	cmd := exec.Command(cfg.EnginePath, args...)
	writer := &engineLogWriter{}
	cmd.Stdout = writer
	cmd.Stderr = writer
	if err := cmd.Start(); err != nil {
		if binDir != "" {
			_ = os.RemoveAll(binDir)
		}
		return fmt.Errorf("start nfqws: %w", err)
	}

	done := make(chan struct{})
	r.mu.Lock()
	r.cmd = cmd
	r.done = done
	r.mu.Unlock()
	go func() {
		err := cmd.Wait()
		if binDir != "" {
			_ = os.RemoveAll(binDir)
		}
		close(done)
		r.mu.Lock()
		running := r.cmd == cmd
		if running {
			r.cmd = nil
			r.done = nil
		}
		r.mu.Unlock()
		if running {
			logger.Log("[dpi] nfqws завершился: %v", err)
		}
	}()

	select {
	case <-done:
		return fmt.Errorf("nfqws exited during startup; check strategy %q and NFQUEUE kernel modules", strategy.ID)
	case <-time.After(500 * time.Millisecond):
	}

	if err := applyNFT(cfg.Queue); err != nil {
		_ = r.Stop()
		return err
	}
	logger.Log("[dpi] DPI-обход активен: стратегия %s, nfqws PID %d, NFQUEUE %d, списки %s", strategy.ID, cmd.Process.Pid, cfg.Queue, cfg.ListsDir)
	return nil
}

func (r *Runner) Stop() error {
	r.mu.Lock()
	cmd := r.cmd
	done := r.done
	r.cmd = nil
	r.done = nil
	r.mu.Unlock()

	cleanupNFT()
	if cmd == nil || cmd.Process == nil {
		return nil
	}
	if err := cmd.Process.Kill(); err != nil && !strings.Contains(err.Error(), "process already finished") {
		return err
	}
	if done != nil {
		select {
		case <-done:
		case <-time.After(3 * time.Second):
			return fmt.Errorf("nfqws did not stop within 3 seconds")
		}
	}
	logger.Log("[dpi] DPI-обход остановлен")
	return nil
}

func engineArgs(cfg Config, strategy Strategy, binDir string) ([]string, error) {
	args, err := strategyArgs(strategy, cfg.HostlistPath, cfg.ListsDir, binDir)
	if err != nil {
		return nil, err
	}
	return append([]string{
		"--qnum=" + strconv.Itoa(cfg.Queue),
		"--dpi-desync-fwmark=" + desyncMark,
	}, args...), nil
}

func nftScript(queue int) string {
	var b strings.Builder
	b.WriteString("add table inet zapretify\n")
	b.WriteString("add chain inet zapretify predefrag { type filter hook output priority -401; policy accept; }\n")
	b.WriteString("add chain inet zapretify predefrag_nfqws\n")
	b.WriteString("add rule inet zapretify predefrag meta mark and 0x40000000 != 0 jump predefrag_nfqws\n")
	b.WriteString("add rule inet zapretify predefrag_nfqws ip frag-off & 0x1fff != 0 notrack\n")
	b.WriteString("add rule inet zapretify predefrag_nfqws tcp flags ! syn,rst,ack notrack\n")
	b.WriteString("add chain inet zapretify postrouting { type filter hook postrouting priority 99; policy accept; }\n")
	b.WriteString(fmt.Sprintf("add rule inet zapretify postrouting meta mark and 0x40000000 == 0 tcp dport 443 ct original packets 1-9 queue num %d bypass\n", queue))
	b.WriteString("add chain inet zapretify forward { type filter hook forward priority 99; policy accept; }\n")
	b.WriteString(fmt.Sprintf("add rule inet zapretify forward meta mark and 0x40000000 == 0 tcp dport 443 ct original packets 1-9 queue num %d bypass\n", queue))
	return b.String()
}

func applyNFT(queue int) error {
	cleanupNFT()
	cmd := exec.Command("nft", "-f", "-")
	cmd.Stdin = strings.NewReader(nftScript(queue))
	output, err := cmd.CombinedOutput()
	if err != nil {
		cleanupNFT()
		return fmt.Errorf("apply Zapretify nft rules: %w: %s", err, strings.TrimSpace(string(output)))
	}
	return nil
}

func cleanupNFT() {
	_ = exec.Command("nft", "delete", "table", "inet", tableName).Run()
}

type engineLogWriter struct {
	mu  sync.Mutex
	buf []byte
}

func (w *engineLogWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.buf = append(w.buf, p...)
	for {
		i := strings.IndexByte(string(w.buf), '\n')
		if i < 0 {
			break
		}
		line := strings.TrimSpace(string(w.buf[:i]))
		w.buf = w.buf[i+1:]
		if line != "" {
			logger.Log("[dpi] %s", line)
		}
	}
	if len(w.buf) > 64*1024 {
		logger.Log("[dpi] %s", string(w.buf))
		w.buf = nil
	}
	return len(p), nil
}

var _ io.Writer = (*engineLogWriter)(nil)

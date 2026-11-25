package dpi

import (
	"context"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/selfdestroyer/Zapretify-OpenWRT/core/logger"
)

const (
	tableName  = "zapretify"
	desyncMark = "0x40000000"
)

var cloudflareHosts = []string{
	"kws1.pclead.co.uk",
	"kws2.pclead.co.uk",
	"kws3.pclead.co.uk",
	"kws4.pclead.co.uk",
	"kws5.pclead.co.uk",
	"kws203.pclead.co.uk",
}

type Config struct {
	EnginePath   string
	HostlistPath string
	Queue        int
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

	ips, err := resolveCloudflareIPv4()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(cfg.HostlistPath), 0755); err != nil {
		return fmt.Errorf("create hostlist directory: %w", err)
	}
	if err := os.WriteFile(cfg.HostlistPath, []byte("pclead.co.uk\n"), 0644); err != nil {
		return fmt.Errorf("write Cloudflare hostlist: %w", err)
	}

	cmd := exec.Command(cfg.EnginePath, engineArgs(cfg)...)
	writer := &engineLogWriter{}
	cmd.Stdout = writer
	cmd.Stderr = writer
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("start nfqws: %w", err)
	}

	done := make(chan struct{})
	r.mu.Lock()
	r.cmd = cmd
	r.done = done
	r.mu.Unlock()
	go func() {
		err := cmd.Wait()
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
		return fmt.Errorf("nfqws exited during startup; check NFQUEUE kernel modules")
	case <-time.After(500 * time.Millisecond):
	}

	if err := applyNFT(cfg.Queue, ips); err != nil {
		_ = r.Stop()
		return err
	}
	logger.Log("[dpi] Cloudflare DPI-обход активен: nfqws PID %d, NFQUEUE %d, адресов IPv4: %d", cmd.Process.Pid, cfg.Queue, len(ips))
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

func engineArgs(cfg Config) []string {
	return []string{
		"--qnum=" + strconv.Itoa(cfg.Queue),
		"--dpi-desync-fwmark=" + desyncMark,
		"--filter-tcp=443",
		"--hostlist=" + cfg.HostlistPath,
		"--dpi-desync=fake",
		"--dpi-desync-repeats=6",
		"--dpi-desync-fake-tls-mod=rnd,dupsid,sni=www.google.com",
		"--dpi-desync-fooling=ts",
	}
}

func nftScript(queue int, ips []string) string {
	var b strings.Builder
	b.WriteString("add table inet zapretify\n")
	b.WriteString("add set inet zapretify cf4 { type ipv4_addr; flags interval; }\n")
	if len(ips) > 0 {
		b.WriteString("add element inet zapretify cf4 { ")
		b.WriteString(strings.Join(ips, ", "))
		b.WriteString(" }\n")
	}
	b.WriteString("add chain inet zapretify predefrag { type filter hook output priority -401; policy accept; }\n")
	b.WriteString("add chain inet zapretify predefrag_nfqws\n")
	b.WriteString("add rule inet zapretify predefrag meta mark and 0x40000000 != 0 jump predefrag_nfqws\n")
	b.WriteString("add rule inet zapretify predefrag_nfqws ip frag-off & 0x1fff != 0 notrack\n")
	b.WriteString("add rule inet zapretify predefrag_nfqws tcp flags ! syn,rst,ack notrack\n")
	b.WriteString("add chain inet zapretify postrouting { type filter hook postrouting priority 99; policy accept; }\n")
	b.WriteString(fmt.Sprintf("add rule inet zapretify postrouting meta mark and 0x40000000 == 0 ip daddr @cf4 tcp dport 443 ct original packets 1-9 queue num %d bypass\n", queue))
	return b.String()
}

func applyNFT(queue int, ips []string) error {
	cleanupNFT()
	cmd := exec.Command("nft", "-f", "-")
	cmd.Stdin = strings.NewReader(nftScript(queue, ips))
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

func resolveCloudflareIPv4() ([]string, error) {
	unique := make(map[string]struct{})
	var lastErr error
	for _, host := range cloudflareHosts {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		addresses, err := net.DefaultResolver.LookupIP(ctx, "ip4", host)
		cancel()
		if err != nil {
			lastErr = err
			continue
		}
		for _, ip := range addresses {
			if v4 := ip.To4(); v4 != nil {
				unique[v4.String()] = struct{}{}
			}
		}
	}
	if len(unique) == 0 {
		return nil, fmt.Errorf("cannot resolve any Telegram Cloudflare endpoint: %w", lastErr)
	}
	ips := make([]string, 0, len(unique))
	for ip := range unique {
		ips = append(ips, ip)
	}
	sort.Strings(ips)
	return ips, nil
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

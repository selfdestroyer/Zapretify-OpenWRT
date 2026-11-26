package main

import (
	"encoding/hex"
	"fmt"
	"net"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"

	"github.com/selfdestroyer/Zapretify-OpenWRT/core/dpi"
	"github.com/selfdestroyer/Zapretify-OpenWRT/core/logger"
	"github.com/selfdestroyer/Zapretify-OpenWRT/core/tgproxy"
	"github.com/selfdestroyer/Zapretify-OpenWRT/core/tui"
)

const version = "0.1.2"

func envOrDefault(key, fallback string) string {
	if value := strings.TrimSpace(os.Getenv(key)); value != "" {
		return value
	}
	return fallback
}

func envEnabled(key string) bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv(key))) {
	case "1", "true", "yes", "on":
		return true
	default:
		return false
	}
}

func normalizedSecret(value string) (string, error) {
	secret := strings.TrimSpace(value)
	lower := strings.ToLower(secret)
	if len(secret) == 34 && (strings.HasPrefix(lower, "dd") || strings.HasPrefix(lower, "ee")) {
		secret = secret[2:]
	}
	if len(secret) != 32 {
		return "", fmt.Errorf("ZAPRETIFY_SECRET must contain 32 hex characters, optionally prefixed with dd or ee")
	}
	if _, err := hex.DecodeString(secret); err != nil {
		return "", fmt.Errorf("ZAPRETIFY_SECRET is not valid hexadecimal")
	}
	return secret, nil
}

func main() {
	if len(os.Args) > 1 && os.Args[1] != "ui" {
		if handled, code := runCommand(os.Args[1:]); handled {
			if code != 0 {
				os.Exit(code)
			}
			return
		}
	}
	if (len(os.Args) > 1 && os.Args[1] == "ui") || os.Args[0] == "zapretify" || strings.HasSuffix(os.Args[0], "/zapretify") {
		if err := tui.Run(version); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}

	host := envOrDefault("ZAPRETIFY_LISTEN_ADDR", "0.0.0.0")
	if net.ParseIP(host) == nil {
		fmt.Fprintln(os.Stderr, "ZAPRETIFY_LISTEN_ADDR must be an IP address")
		os.Exit(2)
	}

	port, err := strconv.Atoi(envOrDefault("ZAPRETIFY_PORT", "1443"))
	if err != nil || port < 1 || port > 65535 {
		fmt.Fprintln(os.Stderr, "ZAPRETIFY_PORT must be between 1 and 65535")
		os.Exit(2)
	}

	secret, err := normalizedSecret(os.Getenv("ZAPRETIFY_SECRET"))
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}

	if logPath := strings.TrimSpace(os.Getenv("ZAPRETIFY_LOG")); logPath != "" {
		logger.Init(logPath)
	}

	var dpiRunner *dpi.Runner
	if envEnabled("ZAPRETIFY_DPI") {
		queue, err := strconv.Atoi(envOrDefault("ZAPRETIFY_DPI_QUEUE", "200"))
		if err != nil {
			fmt.Fprintln(os.Stderr, "ZAPRETIFY_DPI_QUEUE must be a number")
			os.Exit(2)
		}
		dpiRunner = &dpi.Runner{}
		if err := dpiRunner.Start(dpi.Config{
			EnginePath:   envOrDefault("ZAPRETIFY_NFQWS", "/tmp/zapretify-nfqws"),
			HostlistPath: envOrDefault("ZAPRETIFY_DPI_HOSTLIST", "/tmp/zapretify-hosts.txt"),
			ListsDir:     envOrDefault("ZAPRETIFY_LISTS_DIR", "/tmp/zapretify-lists"),
			Queue:        queue,
			StrategyID:   envOrDefault("ZAPRETIFY_STRATEGY", dpi.DefaultStrategyID),
		}); err != nil {
			fmt.Fprintf(os.Stderr, "failed to start DPI bypass: %v\n", err)
			os.Exit(1)
		}
	}

	server := tgproxy.GetServer()
	if err := server.Start(host, port, secret, true, false, nil, nil, false); err != nil {
		if dpiRunner != nil {
			_ = dpiRunner.Stop()
		}
		fmt.Fprintf(os.Stderr, "failed to start Telegram proxy: %v\n", err)
		os.Exit(1)
	}
	fmt.Printf("zapretify-openwrt %s: Telegram proxy listening on %s, DPI=%t\n",
		version, net.JoinHostPort(host, strconv.Itoa(port)), dpiRunner != nil)

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)
	<-stop

	if err := server.Stop(); err != nil {
		fmt.Fprintf(os.Stderr, "failed to stop Telegram proxy: %v\n", err)
		os.Exit(1)
	}
	if dpiRunner != nil {
		if err := dpiRunner.Stop(); err != nil {
			fmt.Fprintf(os.Stderr, "failed to stop DPI bypass: %v\n", err)
			os.Exit(1)
		}
	}
	fmt.Println("Telegram proxy stopped")
}

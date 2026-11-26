package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/selfdestroyer/Zapretify-OpenWRT/core/dpi"
	"github.com/selfdestroyer/Zapretify-OpenWRT/core/tui"
)

func runCommand(args []string) (bool, int) {
	if len(args) == 0 {
		return false, 0
	}
	var err error
	switch args[0] {
	case "generate-secret":
		var secret string
		secret, err = tui.NewSecret()
		if err == nil {
			fmt.Println(secret)
		}
	case "telegram-link":
		var manager *tui.Manager
		manager, err = tui.NewManager()
		if err == nil {
			var values map[string]string
			values, err = manager.Values()
			if err == nil {
				var link string
				link, _, err = tui.TelegramLinks(values)
				if err == nil {
					fmt.Println(link)
				}
			}
		}
	case "apply-strategy":
		if len(args) != 2 {
			fmt.Fprintln(os.Stderr, "usage: zapretify-openwrt apply-strategy ID")
			return true, 2
		}
		var strategy dpi.Strategy
		strategy, err = dpi.FindStrategy(args[1])
		if err == nil {
			var manager *tui.Manager
			manager, err = tui.NewManager()
			if err == nil {
				err = manager.Save(map[string]string{"ZAPRETIFY_STRATEGY": strategy.ID})
				if err == nil && manager.DaemonPID() != 0 {
					err = manager.Restart()
				}
				if err == nil {
					fmt.Println(strategy.Name)
				}
			}
		}
	case "autoselect":
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		statePath := envOrDefault("ZAPRETIFY_AUTOSELECT_STATE", "/tmp/zapretify-autoselect.json")
		err = tui.RunAutoSelect(ctx, statePath)
	default:
		return false, 0
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return true, 1
	}
	return true, 0
}

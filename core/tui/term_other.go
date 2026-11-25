//go:build !linux

package tui

import (
	"fmt"
	"time"
)

func waitInput(time.Duration) (bool, error) {
	return false, fmt.Errorf("терминальный интерфейс поддерживается только на Linux/OpenWrt")
}

func makeRawTerminal() (func(), error) {
	return nil, fmt.Errorf("терминальный интерфейс поддерживается только на Linux/OpenWrt")
}

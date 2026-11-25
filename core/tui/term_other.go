//go:build !linux

package tui

import "fmt"

func makeRawTerminal() (func(), error) {
	return nil, fmt.Errorf("терминальный интерфейс поддерживается только на Linux/OpenWrt")
}

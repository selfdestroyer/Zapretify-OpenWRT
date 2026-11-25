//go:build linux

package tui

import (
	"fmt"
	"os"
	"syscall"
	"time"
	"unsafe"
)

func waitInput(timeout time.Duration) (bool, error) {
	fd := int(os.Stdin.Fd())
	if fd < 0 || fd >= 1024 {
		return false, fmt.Errorf("неподдерживаемый дескриптор терминала: %d", fd)
	}
	deadline := time.Now().Add(timeout)
	for {
		var readSet syscall.FdSet
		readSet.Bits[fd/64] |= 1 << uint(fd%64)
		remaining := time.Until(deadline)
		if remaining < 0 {
			remaining = 0
		}
		wait := syscall.NsecToTimeval(remaining.Nanoseconds())
		ready, err := syscall.Select(fd+1, &readSet, nil, nil, &wait)
		if err == syscall.EINTR {
			if time.Now().Before(deadline) {
				continue
			}
			return false, nil
		}
		if err != nil {
			return false, err
		}
		return ready > 0, nil
	}
}

func makeRawTerminal() (func(), error) {
	fd := int(os.Stdin.Fd())
	var original syscall.Termios
	if err := ioctlTermios(fd, syscall.TCGETS, &original); err != nil {
		return nil, fmt.Errorf("нужен интерактивный терминал: %w", err)
	}
	raw := original
	raw.Iflag &^= syscall.IGNBRK | syscall.BRKINT | syscall.PARMRK | syscall.ISTRIP | syscall.INLCR | syscall.IGNCR | syscall.ICRNL | syscall.IXON
	raw.Lflag &^= syscall.ECHO | syscall.ECHONL | syscall.ICANON | syscall.ISIG | syscall.IEXTEN
	raw.Cflag &^= syscall.CSIZE | syscall.PARENB
	raw.Cflag |= syscall.CS8
	raw.Cc[syscall.VMIN] = 1
	raw.Cc[syscall.VTIME] = 0
	if err := ioctlTermios(fd, syscall.TCSETS, &raw); err != nil {
		return nil, err
	}
	return func() { _ = ioctlTermios(fd, syscall.TCSETS, &original) }, nil
}

func ioctlTermios(fd int, request uintptr, termios *syscall.Termios) error {
	_, _, errno := syscall.Syscall(syscall.SYS_IOCTL, uintptr(fd), request, uintptr(unsafe.Pointer(termios)))
	if errno != 0 {
		return errno
	}
	return nil
}

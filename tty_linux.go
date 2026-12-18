//go:build linux

package main

import (
	"syscall"
	"unsafe"
)

// stdoutIsTerminal reports whether standard output is attached to a terminal.
// It lets play refuse --output - there instead of filling the screen with
// audio.
func stdoutIsTerminal() bool {
	var termios syscall.Termios
	_, _, errno := syscall.Syscall(syscall.SYS_IOCTL, uintptr(syscall.Stdout), uintptr(syscall.TCGETS), uintptr(unsafe.Pointer(&termios)))
	return errno == 0
}

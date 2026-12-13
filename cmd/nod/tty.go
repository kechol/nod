package main

import (
	"os"
	"syscall"
	"unsafe"
)

// isTerminal reports whether f is a terminal, by reading its terminal
// attributes. It tells a person at a terminal from an agent's Bash tool, which
// gives commands none; a program can open a pseudo-terminal, so it is no proof
// that a person is there. A variable, so that tests can stand in for a person.
var isTerminal = func(f any) bool {
	file, ok := f.(*os.File)
	if !ok {
		return false
	}
	var t syscall.Termios
	_, _, errno := syscall.Syscall(syscall.SYS_IOCTL, file.Fd(), ioctlGetTermios, uintptr(unsafe.Pointer(&t)))
	return errno == 0
}

// terminalWidth returns the columns of the terminal f is, or 0 when f is not
// a terminal or does not know its size. A variable, so that tests can set a
// width.
var terminalWidth = func(f any) int {
	file, ok := f.(*os.File)
	if !ok {
		return 0
	}
	var ws struct{ Row, Col, X, Y uint16 }
	_, _, errno := syscall.Syscall(syscall.SYS_IOCTL, file.Fd(), syscall.TIOCGWINSZ, uintptr(unsafe.Pointer(&ws)))
	if errno != 0 {
		return 0
	}
	return int(ws.Col)
}

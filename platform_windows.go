//go:build windows

package main

import (
	"os/exec"
	"syscall"
	"unsafe"
)

// openURL hands the URL to the shell's registered handler through rundll32,
// which is a GUI process and therefore does not flash a console window.
func openURL(url string) error {
	return exec.Command("rundll32", "url.dll,FileProtocolHandler", url).Start()
}

var (
	procMessageBoxW      = syscall.NewLazyDLL("user32.dll").NewProc("MessageBoxW")
	procGetConsoleWindow = syscall.NewLazyDLL("kernel32.dll").NewProc("GetConsoleWindow")
)

// messageBox is used for startup failures, since a GUI-subsystem build has no
// console to print to. Console builds already have the message on stderr, so
// they skip the dialog.
func messageBox(title, text string) {
	if h, _, _ := procGetConsoleWindow.Call(); h != 0 {
		return
	}
	t, err := syscall.UTF16PtrFromString(title)
	if err != nil {
		return
	}
	m, err := syscall.UTF16PtrFromString(text)
	if err != nil {
		return
	}
	const mbIconError = 0x00000010
	_, _, _ = procMessageBoxW.Call(0, uintptr(unsafe.Pointer(m)), uintptr(unsafe.Pointer(t)), mbIconError)
}

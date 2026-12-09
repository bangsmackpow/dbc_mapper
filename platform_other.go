//go:build !windows

package main

import (
	"os/exec"
	"runtime"
)

func openURL(url string) error {
	if runtime.GOOS == "darwin" {
		return exec.Command("open", url).Start()
	}
	return exec.Command("xdg-open", url).Start()
}

// Console builds already report fatal errors to the terminal and log file.
func messageBox(title, text string) {}

//go:build windows

package main

import (
	"os"

	"golang.org/x/sys/windows"
)

// enableColors turns on escape sequences in the Windows console of stdout. It
// reports false when the console cannot show them, and then inco prints
// without color.
func enableColors() bool {
	handle := windows.Handle(os.Stdout.Fd())
	var mode uint32
	if err := windows.GetConsoleMode(handle, &mode); err != nil {
		return false
	}
	if mode&windows.ENABLE_VIRTUAL_TERMINAL_PROCESSING != 0 {
		return true
	}
	return windows.SetConsoleMode(handle, mode|windows.ENABLE_VIRTUAL_TERMINAL_PROCESSING) == nil
}

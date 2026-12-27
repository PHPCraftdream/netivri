//go:build windows

package main

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

// hideOwnConsole closes the console window that was opened for this process
// alone, as a start from the Run key of the registry opens one. A console shared
// with a shell is left as it is.
func hideOwnConsole() {
	kernel32 := windows.NewLazySystemDLL("kernel32.dll")
	var pids [2]uint32
	n, _, _ := kernel32.NewProc("GetConsoleProcessList").Call(uintptr(unsafe.Pointer(&pids[0])), uintptr(len(pids))) //nolint:gosec // G103: the call fills the array
	if n == 1 {
		_, _, _ = kernel32.NewProc("FreeConsole").Call()
	}
}

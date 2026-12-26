//go:build windows

package mcpjackauth

import (
	"os"
	"runtime"

	"golang.org/x/sys/windows"
)

func lockFile(file *os.File) error {
	var overlapped windows.Overlapped
	err := windows.LockFileEx(windows.Handle(file.Fd()), windows.LOCKFILE_EXCLUSIVE_LOCK, 0, 1, 0, &overlapped)
	runtime.KeepAlive(&overlapped)
	return err
}

func unlockFile(file *os.File) {
	defer func() { _ = file.Close() }()
	var overlapped windows.Overlapped
	_ = windows.UnlockFileEx(windows.Handle(file.Fd()), 0, 1, 0, &overlapped)
	runtime.KeepAlive(&overlapped)
}

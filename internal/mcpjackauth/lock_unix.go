//go:build unix

package mcpjackauth

import (
	"errors"
	"os"

	"golang.org/x/sys/unix"
)

func lockFile(file *os.File) error {
	for {
		err := unix.Flock(int(file.Fd()), unix.LOCK_EX) //nolint:gosec // G115: a file descriptor always fits an int
		if !errors.Is(err, unix.EINTR) {
			return err
		}
	}
}

// Closing the file releases the lock.
func unlockFile(file *os.File) { _ = file.Close() }

//go:build e2e

package main

import (
	"runtime"
	"testing"
)

// The command line an autostart entry holds starts the angel: the real binary,
// with the flags of the entry and a free port.
func TestE2EAutostartCommandStartsTheAngel(t *testing.T) {
	home := t.TempDir()
	args := []string{"up", "--port", "0"}
	if runtime.GOOS == "windows" {
		args = append(args, "--hide-window")
	}
	t.Cleanup(func() { e2eData(t, home, "down") })
	if got := e2eData(t, home, args...); got["angel"] != "running" {
		t.Fatalf("up = %v", got)
	}
	// Reading the autostart of the runner changes nothing.
	if got := e2eData(t, home, "autostart", "status"); got["method"] == nil {
		t.Fatalf("autostart status = %v", got)
	}
}

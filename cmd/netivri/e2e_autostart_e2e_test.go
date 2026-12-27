//go:build e2e

package main

import (
	"runtime"
	"testing"
)

// The command line an autostart entry holds starts the angel: the real binary,
// with the flags of the entry and a free port.
func TestE2EAutostartCommandStartsTheAngel(t *testing.T) {
	h := newAngelHome(t)
	args := []string{"up", "--port", "0"}
	if runtime.GOOS == "windows" {
		args = append(args, "--hide-window")
	}
	up := e2eData(t, h.dir, args...)
	if up["angel"] != "running" {
		t.Fatalf("up = %v", up)
	}
	h.pid = angelPID(t, up)
	// Reading the autostart of the runner changes nothing.
	if got := e2eData(t, h.dir, "autostart", "status"); got["method"] == nil {
		t.Fatalf("autostart status = %v", got)
	}
}

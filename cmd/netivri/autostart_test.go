package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/PHPCraftdream/netivri/internal/angel"
	"github.com/PHPCraftdream/netivri/internal/autostart"
	"github.com/PHPCraftdream/netivri/internal/cli"
	"github.com/PHPCraftdream/netivri/internal/config"
)

// memoryAutostart stands for the autostart of the system.
type memoryAutostart struct {
	mu     sync.Mutex
	method string
	state  autostart.State
	fail   error
}

func (m *memoryAutostart) Method() string { return m.method }
func (*memoryAutostart) Location() string { return "memory" }

func (m *memoryAutostart) State() (autostart.State, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.state, nil
}

func (m *memoryAutostart) Enable(e autostart.Entry) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.fail != nil {
		return m.fail
	}
	m.state = autostart.State{Registered: true, Entry: e}
	return nil
}

func (m *memoryAutostart) Disable() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.fail != nil {
		return m.fail
	}
	m.state = autostart.State{}
	return nil
}

// No test of this package may touch the autostart of the machine it runs on.
func init() {
	m := &memoryAutostart{method: "registry"}
	autostartSystem = func() (autostart.Manager, error) { return m, nil }
}

// useAutostart gives one test an empty autostart of its own.
func useAutostart(t *testing.T) *memoryAutostart {
	t.Helper()
	m := &memoryAutostart{method: "registry"}
	old := autostartSystem
	autostartSystem = func() (autostart.Manager, error) { return m, nil }
	t.Cleanup(func() { autostartSystem = old })
	return m
}

func autostartData(t *testing.T, args ...string) map[string]any {
	t.Helper()
	var out bytes.Buffer
	if err := runAutostart(args, &out); err != nil {
		t.Fatalf("autostart %v: %v", args, err)
	}
	data, err := commandData(out.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	m, ok := data.(map[string]any)
	if !ok {
		t.Fatalf("autostart %v: data = %v", args, data)
	}
	return m
}

func autostartErrCode(t *testing.T, args ...string) string {
	t.Helper()
	var out bytes.Buffer
	err := runAutostart(args, &out)
	var ce *cli.Error
	if !errors.As(err, &ce) {
		t.Fatalf("autostart %v: want a *cli.Error, got %v (%s)", args, err, out.String())
	}
	return ce.Code
}

func TestAutostartEnableStatusDisable(t *testing.T) {
	m := useAutostart(t)
	home, other := t.TempDir(), t.TempDir()

	if got := autostartData(t, "status", "--home", home); got["autostart"] != "disabled" || got["command"] != nil {
		t.Fatalf("status before enable = %v", got)
	}
	if got := autostartData(t, "enable", "--home", home); got["autostart"] != "enabled" || got["replaced"] != nil {
		t.Fatalf("enable = %v", got)
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	want := []string{exe, "up", "--home", home, "--hide-window"}
	if got := m.state.Entry.Command(); !slices.Equal(got, want) {
		t.Fatalf("registered command = %q, want %q", got, want)
	}
	// What is registered is a command line `up` accepts.
	opts, err := parseUp(m.state.Entry.Args[1:], os.Getenv, os.UserConfigDir)
	if err != nil || opts.Home != home || !opts.HideWindow || opts.PortSet || opts.BindSet {
		t.Fatalf("parseUp(%q) = %+v, %v", m.state.Entry.Args[1:], opts, err)
	}
	status := autostartData(t, "status", "--home", home)
	if status["this_home"] != true || status["executable_exists"] != true || status["executable_current"] != true {
		t.Fatalf("status = %v", status)
	}
	if got := autostartData(t, "status", "--home", other); got["this_home"] != false {
		t.Fatalf("status of another directory = %v", got)
	}
	if got := autostartData(t, "enable", "--home", other); got["replaced"] == nil {
		t.Fatalf("enable over another entry = %v", got)
	}
	if got := autostartData(t, "disable", "--home", home); got["autostart"] != "disabled" || got["was_enabled"] != true {
		t.Fatalf("disable = %v", got)
	}
	if got := autostartData(t, "disable", "--home", home); got["was_enabled"] != false {
		t.Fatalf("second disable = %v", got)
	}
}

func TestAutostartOnSystemd(t *testing.T) {
	m := useAutostart(t)
	m.method = "systemd"
	got := autostartData(t, "enable", "--home", t.TempDir())
	if note, _ := got["note"].(string); !strings.Contains(note, "enable-linger") {
		t.Errorf("note = %q", note)
	}
	if slices.Contains(m.state.Entry.Args, "--hide-window") {
		t.Errorf("args = %q", m.state.Entry.Args)
	}
	m.state.Blocked = true
	if got := autostartData(t, "status", "--home", t.TempDir()); got["autostart"] != "blocked" {
		t.Errorf("status = %v", got)
	}
}

func TestAutostartErrors(t *testing.T) {
	m := useAutostart(t)
	home := t.TempDir()
	for _, args := range [][]string{nil, {"now"}, {"enable", "extra", "--home", home}, {"enable", "--port", "1", "--home", home}} {
		if got := autostartErrCode(t, args...); got != "USAGE" {
			t.Errorf("autostart %v: %s", args, got)
		}
	}
	// What `up` would refuse is not registered.
	cfg := config.Default()
	cfg.Listen.Bind = "0.0.0.0"
	if err := config.Save(config.ConfigPath(home), cfg); err != nil {
		t.Fatal(err)
	}
	if got := autostartErrCode(t, "enable", "--home", home); got != "AUTH_REQUIRED" || m.state.Registered {
		t.Fatalf("enable with an open bind: %s, registered=%v", got, m.state.Registered)
	}
	m.fail = errors.New("refused")
	for _, sub := range []string{"enable", "disable"} {
		if got := autostartErrCode(t, sub, "--home", t.TempDir()); got != "AUTOSTART_FAILED" {
			t.Errorf("%s: %s", sub, got)
		}
	}
	autostartSystem = func() (autostart.Manager, error) { return nil, autostart.ErrUnsupported }
	for _, sub := range []string{"enable", "disable", "status"} {
		if got := autostartErrCode(t, sub, "--home", home); got != "AUTOSTART_UNSUPPORTED" {
			t.Errorf("%s: %s", sub, got)
		}
	}
	if got := ServiceAutostartState(home); got != serviceAutostartNone {
		t.Errorf("shell state = %q", got)
	}
}

// At logon nobody reads the output, so the reason goes to the log.
func TestAutostartLaunchFailureIsLogged(t *testing.T) {
	home := t.TempDir()
	if err := os.WriteFile(config.ConfigPath(home), []byte("listen.port: not-a-number\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := runUp([]string{"--home", home, "--hide-window"}, &out); err == nil {
		t.Fatal("up succeeded with a broken configuration")
	}
	raw, err := os.ReadFile(filepath.Clean(angel.LogPath(home)))
	if err != nil || !strings.Contains(string(raw), "autostart: ") {
		t.Fatalf("log = %q, %v", raw, err)
	}
}

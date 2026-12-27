package main

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/PHPCraftdream/netivri/internal/angel"
	"github.com/PHPCraftdream/netivri/internal/autostart"
	"github.com/PHPCraftdream/netivri/internal/cli"
)

// The states of `autostart`: blocked is registered but switched off outside netivri.
const (
	autostartEnabled  = "enabled"
	autostartDisabled = "disabled"
	autostartBlocked  = "blocked"
)

// autostartSystem opens the autostart of this system; tests replace it, so that
// none of them touches the autostart of the machine they run on.
var autostartSystem = autostart.System

// runAutostart implements `autostart`: the angel starts when the user logs in.
func runAutostart(args []string, stdout io.Writer) error {
	if len(args) == 0 {
		e := cli.Usage("autostart: missing subcommand (enable, disable, status)")
		e.Hint = "run: netivri help autostart"
		return e
	}
	sub := args[0]
	home, rest, err := parseHomeArgs("autostart "+sub, args[1:])
	if err != nil {
		return err
	}
	var act func(string) (map[string]any, error)
	switch sub {
	case "enable":
		act = AutostartEnable
	case "disable":
		act = AutostartDisable
	case "status":
		act = AutostartStatus
	default:
		e := cli.Usage("autostart: unknown subcommand %q", sub)
		e.Hint = "run: netivri help autostart"
		return e
	}
	if len(rest) != 0 {
		return cli.Usage("autostart %s: unexpected argument %q", sub, rest[0])
	}
	data, err := act(home)
	if err != nil {
		return err
	}
	cli.Success(stdout, data)
	return nil
}

// AutostartStatus reports the entry of the current user; home is the state
// directory of the call.
func AutostartStatus(home string) (map[string]any, error) {
	m, state, err := openAutostart()
	if err != nil {
		return nil, err
	}
	data := map[string]any{"autostart": autostartWord(state), "method": m.Method(), "location": m.Location()}
	if !state.Registered {
		return data, nil
	}
	data["command"] = state.Entry.Command()
	if i := slices.Index(state.Entry.Args, "--home"); i >= 0 && i+1 < len(state.Entry.Args) {
		registered := state.Entry.Args[i+1]
		data["home"] = registered
		abs, err := filepath.Abs(home)
		data["this_home"] = err == nil && samePath(registered, abs)
	}
	_, statErr := os.Stat(state.Entry.Exe)
	data["executable_exists"] = statErr == nil
	exe, err := os.Executable()
	data["executable_current"] = err == nil && samePath(state.Entry.Exe, exe)
	return data, nil
}

// AutostartEnable registers `up` of the state directory home. What `up` would
// refuse now is refused here: at logon nobody would see it fail.
func AutostartEnable(home string) (map[string]any, error) {
	m, before, err := openAutostart()
	if err != nil {
		return nil, err
	}
	abs, err := filepath.Abs(home)
	if err != nil {
		return nil, autostartFailed("resolve the state directory", err)
	}
	if err := checkStartable(upOptions{Home: abs, Port: 7890, Bind: "127.0.0.1", Cmd: "autostart enable"}); err != nil {
		return nil, err
	}
	exe, err := os.Executable()
	if err != nil {
		return nil, autostartFailed("resolve executable", err)
	}
	entry := autostart.Entry{Exe: exe, Args: []string{"up", "--home", abs}}
	if m.Method() == "registry" {
		// Windows opens a console window for the Run key; up closes it.
		entry.Args = append(entry.Args, "--hide-window")
	}
	if err := m.Enable(entry); err != nil {
		return nil, autostartFailed("register", err)
	}
	data, err := AutostartStatus(abs)
	if err != nil {
		return nil, err
	}
	if before.Registered && !slices.Equal(before.Entry.Command(), entry.Command()) {
		data["replaced"] = before.Entry.Command()
	}
	note := "netivri starts at the next logon; netivri up starts it now"
	if m.Method() == "systemd" {
		note += "; to start it at boot without a logon run: loginctl enable-linger"
	}
	data["note"] = note
	return data, nil
}

// AutostartDisable removes the entry, whichever state directory it names. The
// running angel is left alone.
func AutostartDisable(string) (map[string]any, error) {
	m, before, err := openAutostart()
	if err != nil {
		return nil, err
	}
	if err := m.Disable(); err != nil {
		return nil, autostartFailed("remove", err)
	}
	return map[string]any{"autostart": autostartDisabled, "method": m.Method(), "location": m.Location(), "was_enabled": before.Registered}, nil
}

func openAutostart() (autostart.Manager, autostart.State, error) {
	m, err := autostartSystem()
	if errors.Is(err, autostart.ErrUnsupported) {
		e := &cli.Error{Code: "AUTOSTART_UNSUPPORTED", Message: err.Error(), Exit: cli.ExitInternal,
			Hint: "start netivri up from the service manager of the system"}
		if runtime.GOOS == "android" {
			e.Hint = "on Android run netivri up from a Termux:Boot script"
		}
		return nil, autostart.State{}, e
	}
	if err != nil {
		return nil, autostart.State{}, autostartFailed("open", err)
	}
	state, err := m.State()
	if err != nil {
		return nil, autostart.State{}, autostartFailed("read", err)
	}
	return m, state, nil
}

func autostartFailed(what string, err error) error {
	return &cli.Error{Code: "AUTOSTART_FAILED", Message: "autostart: " + what + ": " + err.Error(), Exit: cli.ExitInternal}
}

func autostartWord(state autostart.State) string {
	switch {
	case !state.Registered:
		return autostartDisabled
	case state.Blocked:
		return autostartBlocked
	}
	return autostartEnabled
}

func samePath(a, b string) bool {
	a, b = filepath.Clean(a), filepath.Clean(b)
	if runtime.GOOS == "windows" {
		return strings.EqualFold(a, b)
	}
	return a == b
}

// logAutostartFailure keeps the reason of a failed start at logon, where nobody
// reads the output, in the log of the state directory.
func logAutostartFailure(home string, failure error) {
	if err := os.MkdirAll(angel.RunDir(home), 0o700); err != nil {
		return
	}
	f, err := os.OpenFile(angel.LogPath(home), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return
	}
	defer func() { _ = f.Close() }()
	_, _ = io.WriteString(f, angel.FormatLogLine(time.Now(), angel.LevelError, "autostart: "+mcpJackErrorText(failure))+"\n")
}

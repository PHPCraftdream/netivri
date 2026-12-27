// Package autostart makes the system run a command when the current user logs
// in: a Run value of the registry on Windows, a systemd user unit on Linux, a
// LaunchAgent on macOS. No administrator rights are needed.
package autostart

import (
	"errors"
	"strings"
	"unicode"
)

// Name is the name of the entry in the system.
const Name = "netivri"

// ErrUnsupported is returned where there is no autostart to work with.
var ErrUnsupported = errors.New("autostart is not supported on this system")

// Entry is the command the system runs at logon.
type Entry struct {
	Exe  string
	Args []string
}

// Command is the executable followed by its arguments.
func (e Entry) Command() []string {
	return append([]string{e.Exe}, e.Args...)
}

// State is what the system holds.
type State struct {
	Registered bool
	// Blocked: registered, but switched off outside netivri (the Windows
	// "Startup apps" list, `systemctl --user disable`).
	Blocked bool
	Entry   Entry
}

// Manager is the autostart of the current user. There is one entry.
type Manager interface {
	// Method names the mechanism: registry, systemd or launchd.
	Method() string
	// Location is where the entry is kept.
	Location() string
	State() (State, error)
	// Enable writes the entry, replacing an earlier one.
	Enable(Entry) error
	// Disable removes the entry; none is not an error.
	Disable() error
}

// check refuses what no system could store in one line.
func check(e Entry) error {
	if e.Exe == "" {
		return errors.New("the executable is not known")
	}
	for _, s := range e.Command() {
		if strings.IndexFunc(s, unicode.IsControl) >= 0 {
			return errors.New("a path or argument contains a control character")
		}
	}
	return nil
}

// entryOf splits a command line into an entry.
func entryOf(command []string) Entry {
	if len(command) == 0 {
		return Entry{}
	}
	return Entry{Exe: command[0], Args: command[1:]}
}

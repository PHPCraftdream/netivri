package autostart

import (
	"fmt"
	"strings"
	"unicode/utf16"
)

// runKeyLimit is the longest command line a Run value may hold.
const runKeyLimit = 260

// runStore is the part of the Windows registry the Run entry lives in.
type runStore interface {
	command() (value string, ok bool, err error)
	setCommand(value string) error
	// blocked reports the switch of the "Startup apps" list.
	blocked() (bool, error)
	unblock() error
	remove() error
}

type runKey struct {
	store    runStore
	location string
}

func (runKey) Method() string     { return "registry" }
func (r runKey) Location() string { return r.location }

func (r runKey) State() (State, error) {
	value, ok, err := r.store.command()
	if err != nil || !ok {
		return State{}, err
	}
	blocked, err := r.store.blocked()
	if err != nil {
		return State{}, err
	}
	return State{Registered: true, Blocked: blocked, Entry: entryOf(splitWindows(value))}, nil
}

func (r runKey) Enable(e Entry) error {
	if err := check(e); err != nil {
		return err
	}
	value := joinWindows(e)
	if n := len(utf16.Encode([]rune(value))); n > runKeyLimit {
		return fmt.Errorf("the command takes %d characters and Windows runs at most %d: use a shorter state directory", n, runKeyLimit)
	}
	if err := r.store.unblock(); err != nil {
		return err
	}
	return r.store.setCommand(value)
}

func (r runKey) Disable() error { return r.store.remove() }

// joinWindows writes a command line as CommandLineToArgvW reads it. The
// executable is always quoted: a path cannot contain a quote.
func joinWindows(e Entry) string {
	parts := make([]string, 0, 1+len(e.Args))
	parts = append(parts, `"`+e.Exe+`"`)
	for _, a := range e.Args {
		parts = append(parts, quoteWindows(a))
	}
	return strings.Join(parts, " ")
}

func quoteWindows(s string) string {
	if s != "" && !strings.ContainsAny(s, " \t\"") {
		return s
	}
	var b strings.Builder
	b.WriteByte('"')
	slashes := 0
	for _, c := range s {
		switch c {
		case '\\':
			slashes++
		case '"':
			// Backslashes before a quote are doubled, the quote is escaped.
			b.WriteString(strings.Repeat(`\`, slashes+1))
			slashes = 0
		default:
			slashes = 0
		}
		b.WriteRune(c)
	}
	b.WriteString(strings.Repeat(`\`, slashes)) // before the closing quote
	b.WriteByte('"')
	return b.String()
}

// splitWindows is the reverse of joinWindows.
func splitWindows(line string) []string {
	var out []string
	var arg strings.Builder
	quoted, started := false, false
	slashes := 0
	flush := func() {
		arg.WriteString(strings.Repeat(`\`, slashes))
		slashes = 0
	}
	for _, c := range line {
		switch {
		case c == '\\':
			slashes++
			started = true
		case c == '"':
			arg.WriteString(strings.Repeat(`\`, slashes/2))
			if slashes%2 == 1 {
				arg.WriteByte('"')
			} else {
				quoted = !quoted
			}
			slashes, started = 0, true
		case (c == ' ' || c == '\t') && !quoted:
			flush()
			if started {
				out = append(out, arg.String())
				arg.Reset()
				started = false
			}
		default:
			flush()
			arg.WriteRune(c)
			started = true
		}
	}
	flush()
	if started {
		out = append(out, arg.String())
	}
	return out
}

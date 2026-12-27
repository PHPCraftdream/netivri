package autostart

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

const unitName = Name + ".service"

// systemd keeps a user unit. It is a oneshot that stays active: `netivri up`
// leaves the angel behind and `netivri restart` may replace it.
type systemd struct {
	dir string // the directory of the user units
	// systemctl runs `systemctl --user` with the arguments.
	systemctl func(args ...string) error
}

func (systemd) Method() string     { return "systemd" }
func (s systemd) Location() string { return filepath.Join(s.dir, unitName) }

// wanted is the link `systemctl enable` makes.
func (s systemd) wanted() string { return filepath.Join(s.dir, "default.target.wants", unitName) }

func (s systemd) State() (State, error) {
	raw, err := os.ReadFile(s.Location())
	if errors.Is(err, fs.ErrNotExist) {
		return State{}, nil
	}
	if err != nil {
		return State{}, err
	}
	state := State{Registered: true}
	for _, line := range strings.Split(string(raw), "\n") {
		if value, ok := strings.CutPrefix(line, "ExecStart="); ok {
			state.Entry = entryOf(splitSystemd(value))
		}
	}
	if _, err := os.Lstat(s.wanted()); errors.Is(err, fs.ErrNotExist) {
		state.Blocked = true
	} else if err != nil {
		return State{}, err
	}
	return state, nil
}

func (s systemd) Enable(e Entry) error {
	if err := check(e); err != nil {
		return err
	}
	_, statErr := os.Lstat(s.Location())
	if err := os.MkdirAll(s.dir, 0o755); err != nil { //nolint:gosec // G301: the usual mode of ~/.config/systemd/user
		return err
	}
	if err := os.WriteFile(s.Location(), []byte(unit(e)), 0o644); err != nil { //nolint:gosec // G306: a unit file holds no secret
		return err
	}
	err := s.systemctl("daemon-reload")
	if err == nil {
		err = s.systemctl("enable", unitName)
	}
	if err != nil && errors.Is(statErr, fs.ErrNotExist) {
		_ = os.Remove(s.Location()) // nothing half registered is left
	}
	return err
}

// Disable removes the files itself, so it works without a user bus too.
func (s systemd) Disable() error {
	for _, path := range []string{s.wanted(), s.Location()} {
		if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	_ = s.systemctl("daemon-reload") // only makes systemd forget the unit sooner
	return nil
}

// unit is the unit file; `down` reaches the angel of the same state directory.
func unit(e Entry) string {
	down := Entry{Exe: e.Exe, Args: append([]string{"down"}, homeArgs(e.Args)...)}
	return "# Written by `netivri autostart enable`.\n" +
		"[Unit]\nDescription=netivri proxy\n\n" +
		"[Service]\nType=oneshot\nRemainAfterExit=yes\n" +
		"ExecStart=" + joinSystemd(e) + "\n" +
		"ExecStop=" + joinSystemd(down) + "\n\n" +
		"[Install]\nWantedBy=default.target\n"
}

// homeArgs are the --home flag and its value among args.
func homeArgs(args []string) []string {
	for i, a := range args {
		if a == "--home" && i+1 < len(args) {
			return args[i : i+2]
		}
	}
	return nil
}

// joinSystemd quotes every word of a command line of a unit: % starts a
// specifier and $ a variable (not in the executable).
func joinSystemd(e Entry) string {
	words := e.Command()
	for i, w := range words {
		w = strings.NewReplacer(`\`, `\\`, `"`, `\"`, `%`, `%%`).Replace(w)
		if i > 0 {
			w = strings.ReplaceAll(w, "$", "$$")
		}
		words[i] = `"` + w + `"`
	}
	return strings.Join(words, " ")
}

// splitSystemd is the reverse of joinSystemd.
func splitSystemd(line string) []string {
	var out []string
	var word strings.Builder
	quoted := false
	runes := []rune(line)
	for i := 0; i < len(runes); i++ {
		c := runes[i]
		switch {
		case !quoted:
			quoted = c == '"'
		case c == '"':
			quoted = false
			out = append(out, word.String())
			word.Reset()
		case i+1 < len(runes) && (c == '\\' || (c == '%' && runes[i+1] == '%') || (c == '$' && runes[i+1] == '$' && len(out) > 0)):
			i++
			word.WriteRune(runes[i])
		default:
			word.WriteRune(c)
		}
	}
	return out
}

package autostart

import (
	"bytes"
	"encoding/xml"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// launchdLabel names the LaunchAgent.
const launchdLabel = "io.github.phpcraftdream." + Name

// launchd keeps a LaunchAgent, which launchd reads at the next logon.
type launchd struct {
	dir string // ~/Library/LaunchAgents
}

func (launchd) Method() string     { return "launchd" }
func (l launchd) Location() string { return filepath.Join(l.dir, launchdLabel+".plist") }

func (l launchd) State() (State, error) {
	raw, err := os.ReadFile(l.Location())
	if errors.Is(err, fs.ErrNotExist) {
		return State{}, nil
	}
	if err != nil {
		return State{}, err
	}
	command, err := programArguments(raw)
	if err != nil {
		return State{}, err
	}
	return State{Registered: true, Entry: entryOf(command)}, nil
}

func (l launchd) Enable(e Entry) error {
	if err := check(e); err != nil {
		return err
	}
	if err := os.MkdirAll(l.dir, 0o755); err != nil { //nolint:gosec // G301: the usual mode of ~/Library/LaunchAgents
		return err
	}
	return os.WriteFile(l.Location(), []byte(plist(e)), 0o644) //nolint:gosec // G306: a LaunchAgent holds no secret
}

func (l launchd) Disable() error {
	if err := os.Remove(l.Location()); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

// plist is the LaunchAgent. AbandonProcessGroup keeps launchd from ending the
// angel when `netivri up` exits.
func plist(e Entry) string {
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>Label</key>
	<string>` + launchdLabel + `</string>
	<key>ProgramArguments</key>
	<array>
`)
	for _, word := range e.Command() {
		var escaped bytes.Buffer
		_ = xml.EscapeText(&escaped, []byte(word)) // a buffer does not fail
		b.WriteString("\t\t<string>" + escaped.String() + "</string>\n")
	}
	b.WriteString(`	</array>
	<key>RunAtLoad</key>
	<true/>
	<key>AbandonProcessGroup</key>
	<true/>
</dict>
</plist>
`)
	return b.String()
}

// programArguments reads the strings of the ProgramArguments array.
func programArguments(raw []byte) ([]string, error) {
	d := xml.NewDecoder(bytes.NewReader(raw))
	var out []string
	var key string
	inArray := false
	for {
		token, err := d.Token()
		if errors.Is(err, io.EOF) {
			return out, nil
		}
		if err != nil {
			return nil, err
		}
		switch t := token.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "key":
				if err := d.DecodeElement(&key, &t); err != nil {
					return nil, err
				}
			case "array":
				inArray = key == "ProgramArguments"
			case "string":
				var s string
				if err := d.DecodeElement(&s, &t); err != nil {
					return nil, err
				}
				if inArray {
					out = append(out, s)
				}
			}
		case xml.EndElement:
			if t.Name.Local == "array" {
				inArray = false
			}
		}
	}
}

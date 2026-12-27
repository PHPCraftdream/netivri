package autostart

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// awkward are paths every mechanism must store unchanged.
var awkward = []Entry{
	{Exe: "/usr/local/bin/netivri", Args: []string{"up", "--home", "/home/u/.config/netivri"}},
	{Exe: `C:\Program Files\netivri\netivri.exe`, Args: []string{"up", "--home", `D:\`, "--hide-window"}},
	{Exe: "/opt/a b/$x/%h/netivri", Args: []string{"up", "--home", `/srv/q"uote & <tag>\ $HOME 100% $$ %% end\`}},
	{Exe: `C:\bin\netivri.exe`, Args: []string{"up", "--home", `C:\Users\Имя Фамилия\state\\`, ""}},
}

func TestWindowsCommandLineKeepsEveryWord(t *testing.T) {
	for _, e := range awkward {
		line := joinWindows(e)
		if got := splitWindows(line); !reflect.DeepEqual(got, e.Command()) {
			t.Errorf("%s\n got %q\nwant %q", line, got, e.Command())
		}
	}
	// The exact form matters to Windows: a trailing backslash must not escape
	// the closing quote.
	got := joinWindows(Entry{Exe: `C:\n v\netivri.exe`, Args: []string{"up", "--home", `D:\my dir\`}})
	if want := `"C:\n v\netivri.exe" up --home "D:\my dir\\"`; got != want {
		t.Errorf("command line = %s, want %s", got, want)
	}
}

func TestSystemdCommandLineKeepsEveryWord(t *testing.T) {
	for _, e := range awkward {
		if got := splitSystemd(joinSystemd(e)); !reflect.DeepEqual(got, e.Command()) {
			// An empty argument is the only word splitting may not lose either.
			t.Errorf("%s\n got %q\nwant %q", joinSystemd(e), got, e.Command())
		}
	}
	got := joinSystemd(Entry{Exe: "/b/net$ivri", Args: []string{"$HOME", "50%"}})
	if want := `"/b/net$ivri" "$$HOME" "50%%"`; got != want {
		t.Errorf("ExecStart = %s, want %s", got, want)
	}
}

func TestLaunchdPlistKeepsEveryWord(t *testing.T) {
	for _, e := range awkward {
		got, err := programArguments([]byte(plist(e)))
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(got, e.Command()) {
			t.Errorf("got %q\nwant %q", got, e.Command())
		}
	}
}

// lifecycle is what every mechanism does.
func lifecycle(t *testing.T, m Manager) {
	t.Helper()
	state := func(want State) {
		t.Helper()
		got, err := m.State()
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("state = %+v, want %+v", got, want)
		}
	}
	state(State{})
	if err := m.Disable(); err != nil {
		t.Fatalf("disable with nothing registered: %v", err)
	}
	first := Entry{Exe: `/a b/netivri`, Args: []string{"up", "--home", "/h 1"}}
	if err := m.Enable(first); err != nil {
		t.Fatal(err)
	}
	state(State{Registered: true, Entry: first})
	second := Entry{Exe: `/c/netivri`, Args: []string{"up", "--home", "/h2"}}
	if err := m.Enable(second); err != nil {
		t.Fatal(err)
	}
	state(State{Registered: true, Entry: second})
	for _, bad := range []Entry{{}, {Exe: "/n", Args: []string{"a\nExecStartPre=/bin/false"}}} {
		if err := m.Enable(bad); err == nil {
			t.Errorf("Enable(%q) succeeded", bad.Command())
		}
	}
	state(State{Registered: true, Entry: second})
	if err := m.Disable(); err != nil {
		t.Fatal(err)
	}
	state(State{})
	if m.Method() == "" || m.Location() == "" {
		t.Error("method and location must be set")
	}
}

// fakeSystemctl does what matters of systemctl: enable makes the link.
func fakeSystemctl(s *systemd, calls *[]string, fail *string) {
	s.systemctl = func(args ...string) error {
		*calls = append(*calls, strings.Join(args, " "))
		if args[0] == *fail {
			return errors.New("no user bus")
		}
		if args[0] != "enable" {
			return nil
		}
		if err := os.MkdirAll(filepath.Dir(s.wanted()), 0o700); err != nil {
			return err
		}
		return os.WriteFile(s.wanted(), nil, 0o600)
	}
}

func TestSystemdLifecycle(t *testing.T) {
	s := &systemd{dir: filepath.Join(t.TempDir(), "systemd", "user")}
	var calls []string
	var fail string
	fakeSystemctl(s, &calls, &fail)
	lifecycle(t, *s)

	calls = nil
	e := Entry{Exe: "/n", Args: []string{"up", "--home", "/h"}}
	if err := s.Enable(e); err != nil {
		t.Fatal(err)
	}
	if want := []string{"daemon-reload", "enable netivri.service"}; !reflect.DeepEqual(calls, want) {
		t.Errorf("systemctl calls = %q, want %q", calls, want)
	}
	raw, err := os.ReadFile(s.Location())
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range []string{"Type=oneshot", "RemainAfterExit=yes", `ExecStart="/n" "up" "--home" "/h"`, `ExecStop="/n" "down" "--home" "/h"`, "WantedBy=default.target"} {
		if !strings.Contains(string(raw), line+"\n") {
			t.Errorf("unit lacks %q:\n%s", line, raw)
		}
	}
	// Switched off with systemctl: registered, but blocked.
	if err := os.Remove(s.wanted()); err != nil {
		t.Fatal(err)
	}
	if st, err := s.State(); err != nil || !st.Registered || !st.Blocked {
		t.Errorf("state after systemctl disable = %+v, %v", st, err)
	}
}

// A systemctl that fails leaves no unit behind, and disable works without it.
func TestSystemdWithoutUserBus(t *testing.T) {
	s := &systemd{dir: t.TempDir()}
	var calls []string
	fail := "daemon-reload"
	fakeSystemctl(s, &calls, &fail)
	if err := s.Enable(Entry{Exe: "/n"}); err == nil {
		t.Fatal("enable succeeded without systemctl")
	}
	if st, err := s.State(); err != nil || st.Registered {
		t.Fatalf("state after a failed enable = %+v, %v", st, err)
	}
	if err := os.WriteFile(s.Location(), []byte("ExecStart=\"/n\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := s.Disable(); err != nil {
		t.Fatal(err)
	}
	if st, err := s.State(); err != nil || st.Registered {
		t.Fatalf("state after disable = %+v, %v", st, err)
	}
}

func TestLaunchdLifecycle(t *testing.T) {
	lifecycle(t, launchd{dir: filepath.Join(t.TempDir(), "LaunchAgents")})
}

// memoryStore is the registry of the Run entry.
type memoryStore struct {
	value   string
	set, no bool
}

func (m *memoryStore) command() (string, bool, error) { return m.value, m.set, nil }
func (m *memoryStore) setCommand(v string) error      { m.value, m.set = v, true; return nil }
func (m *memoryStore) blocked() (bool, error)         { return m.no, nil }
func (m *memoryStore) unblock() error                 { m.no = false; return nil }
func (m *memoryStore) remove() error                  { *m = memoryStore{}; return nil }

func TestRunKey(t *testing.T) {
	store := &memoryStore{}
	r := runKey{store: store, location: "here"}
	lifecycle(t, r)
	store.no = true
	long := Entry{Exe: `C:\netivri.exe`, Args: []string{"--home", strings.Repeat("a", runKeyLimit)}}
	if err := r.Enable(long); err == nil || store.set || !store.no {
		t.Fatalf("a command Windows would not run was stored: %v, %+v", err, store)
	}
	// Enabling again switches the entry back on.
	if err := r.Enable(Entry{Exe: `C:\netivri.exe`}); err != nil {
		t.Fatal(err)
	}
	if st, err := r.State(); err != nil || st.Blocked {
		t.Fatalf("state = %+v, %v", st, err)
	}
}

package main

import (
	"crypto/ed25519"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/PHPCraftdream/netivri/internal/config"
	"github.com/PHPCraftdream/netivri/internal/mcpjackauth"
	"github.com/PHPCraftdream/netivri/internal/mcpjackserver"
)

type fakeJackListener struct {
	addr   string
	closed bool
}

func (f *fakeJackListener) Addr() string { return f.addr }
func (f *fakeJackListener) Close() error { f.closed = true; return nil }

// jackListens records the servers the service started; no port is opened.
type jackListens struct {
	configs []mcpjackserver.Config
	servers []*fakeJackListener
	err     error
}

func stubMCPJackListen(t *testing.T) *jackListens {
	t.Helper()
	l := &jackListens{}
	old := mcpJackListen
	mcpJackListen = func(cfg mcpjackserver.Config) (mcpJackListener, error) {
		l.configs = append(l.configs, cfg)
		if l.err != nil {
			return nil, l.err
		}
		s := &fakeJackListener{addr: net.JoinHostPort(cfg.Bind, strconv.Itoa(cfg.Port))}
		l.servers = append(l.servers, s)
		return s, nil
	}
	t.Cleanup(func() { mcpJackListen = old })
	return l
}

func jackSettings(m config.MCPJack) *config.Config {
	cfg := config.Default()
	cfg.SetMCPJackSettings(m)
	return cfg
}

func newJackService(t *testing.T, home string) (*mcpJackService, *[]string) {
	t.Helper()
	warnings := &[]string{}
	return &mcpJackService{
		home: home,
		logf: func(string, ...any) {},
		warnf: func(format string, args ...any) {
			*warnings = append(*warnings, fmt.Sprintf(format, args...))
		},
	}, warnings
}

func TestMCPJackServiceFollowsTheSettings(t *testing.T) {
	listens := stubMCPJackListen(t)
	s, _ := newJackService(t, t.TempDir())

	s.apply(config.Default())
	if len(listens.configs) != 0 || s.info() != nil {
		t.Fatalf("off: started %d, info %+v", len(listens.configs), s.info())
	}

	s.apply(jackSettings(config.MCPJack{Port: 7895}))
	if len(listens.configs) != 1 {
		t.Fatalf("started %d", len(listens.configs))
	}
	got := listens.configs[0]
	if got.Bind != "127.0.0.1" || got.Port != 7895 || !got.Loopback || got.Audience != mcpjackauth.Audience ||
		len(got.Key) != ed25519.PrivateKeySize || got.Users == nil || got.Handler == nil {
		t.Fatalf("server config = %+v", got)
	}
	if info := s.info(); info == nil || info.Listen != "127.0.0.1:7895" || info.Access != config.MCPJackRead || info.Error != "" {
		t.Fatalf("info = %+v", info)
	}

	// The same settings keep the running server.
	s.apply(jackSettings(config.MCPJack{Port: 7895}))
	if len(listens.configs) != 1 || listens.servers[0].closed {
		t.Fatal("an unchanged setting restarted the server")
	}
	// The users are read for every request: a change of them restarts nothing.
	s.apply(jackSettings(config.MCPJack{Port: 7895, Users: []config.MCPJackUser{{Name: "a", PublicKey: "11qYAYKxCrfVS_7TyWQHOg7hcvPapiMlrwIaaPcHURo"}}}))
	if len(listens.configs) != 1 || listens.servers[0].closed {
		t.Fatal("a new user restarted the server")
	}

	s.apply(jackSettings(config.MCPJack{Port: 7895, Bind: "0.0.0.0", Access: config.MCPJackConfigure}))
	if len(listens.configs) != 2 || !listens.servers[0].closed || listens.configs[1].Loopback {
		t.Fatalf("a changed setting: %d starts, old closed %v", len(listens.configs), listens.servers[0].closed)
	}
	if info := s.info(); info.Access != config.MCPJackConfigure || info.Listen != "0.0.0.0:7895" {
		t.Fatalf("info = %+v", info)
	}

	s.apply(config.Default())
	if !listens.servers[1].closed || s.info() != nil {
		t.Fatalf("off again: closed %v, info %+v", listens.servers[1].closed, s.info())
	}

	s.close()
	s.apply(jackSettings(config.MCPJack{Port: 7895}))
	if len(listens.configs) != 2 {
		t.Fatal("a closed service started a server")
	}
}

func TestMCPJackServiceReportsAndRetriesAFailedStart(t *testing.T) {
	listens := stubMCPJackListen(t)
	listens.err = errors.New("the port is taken")
	s, warnings := newJackService(t, t.TempDir())
	cfg := jackSettings(config.MCPJack{Port: 7895})

	s.apply(cfg)
	info := s.info()
	if info == nil || info.Listen != "" || !strings.Contains(info.Error, "taken") || len(*warnings) != 1 {
		t.Fatalf("info = %+v, warnings = %v", info, *warnings)
	}
	s.apply(cfg)
	if len(listens.configs) != 2 {
		t.Fatalf("a failed start is not tried again: %d", len(listens.configs))
	}
	listens.err = nil
	s.apply(cfg)
	if info := s.info(); info.Listen == "" || info.Error != "" {
		t.Fatalf("after the port is free: %+v", info)
	}
	s.close()
	if !listens.servers[0].closed {
		t.Fatal("close left the server running")
	}
}

func TestMCPJackServiceWithoutAUsableKeyDirectory(t *testing.T) {
	listens := stubMCPJackListen(t)
	home := t.TempDir()
	if err := os.WriteFile(filepath.Join(home, "mcp-jack"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	s, warnings := newJackService(t, home)
	s.apply(jackSettings(config.MCPJack{Port: 7895}))
	if info := s.info(); info == nil || info.Error == "" || len(listens.configs) != 0 || len(*warnings) != 1 {
		t.Fatalf("info = %+v, starts = %d", info, len(listens.configs))
	}
}

// The reload tells the control settings on, and changing them leaves the core
// alone: open proxy connections must not drop for them.
func TestReloadTellsTheMCPJackSettingsWithoutRestartingTheCore(t *testing.T) {
	f := newReloadFixture(t, upOptions{})
	var seen []config.MCPJack
	f.l.onConfig = func(c *config.Config) { seen = append(seen, c.MCPJackSettings()) }
	f.l.reload(t.Context())
	if _, err := ConfigSet(f.home, "mcp-jack.port", "7895"); err != nil {
		t.Fatal(err)
	}
	f.l.reload(t.Context())
	if len(seen) != 2 || seen[0].Enabled() || seen[1].Port != 7895 {
		t.Fatalf("seen = %+v", seen)
	}
	if f.script.calls() != 1 || f.reloads() != 0 {
		t.Fatalf("the core restarted: starts=%d reloads=%d", f.script.calls(), f.reloads())
	}
	// A file that does not load is not told on.
	if err := os.WriteFile(config.ConfigPath(f.home), []byte("broken: {"), 0o600); err != nil {
		t.Fatal(err)
	}
	f.l.reload(t.Context())
	if len(seen) != 2 || f.reloadErr() == "" {
		t.Fatalf("seen = %+v, error = %q", seen, f.reloadErr())
	}
}

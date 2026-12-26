package main

import (
	"encoding/json"
	"errors"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/PHPCraftdream/netivri/internal/config"
	"github.com/PHPCraftdream/netivri/internal/core"
)

// fakeJackProxy is an angel with a fixed set of connections.
type fakeJackProxy struct {
	open                    []core.Connection
	closed                  []string
	probes, restarts, stops int
	err                     error
}

func (f *fakeJackProxy) Connections() ([]core.Connection, error) { return f.open, f.err }

func (f *fakeJackProxy) CloseConnections(match func(core.Connection) bool) (int, error) {
	if f.err != nil {
		return 0, f.err
	}
	n := 0
	for _, c := range f.open {
		if match(c) {
			f.closed = append(f.closed, c.ID)
			n++
		}
	}
	return n, nil
}

func (f *fakeJackProxy) Probe() error   { f.probes++; return f.err }
func (f *fakeJackProxy) Restart() error { f.restarts++; return f.err }
func (f *fakeJackProxy) Stop()          { f.stops++ }

func threeConnections() []core.Connection {
	start := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	return []core.Connection{
		{ID: "c", Account: "alice", Network: "tcp", Source: "127.0.0.1:3", Target: "example.org:443", Node: "main/a", Start: start, Upload: 1, Download: 2},
		{ID: "b", Account: "bob", Network: "udp", Source: "127.0.0.1:2", Target: "example.org:53", Node: "direct", Start: start},
		{ID: "a", Account: "alice", Network: "tcp", Source: "127.0.0.1:1", Target: "example.net:80", Node: "node", Start: start},
	}
}

// jackCallTool calls a tool through mcp-jack and returns its text.
func jackCallTool(t *testing.T, proxy mcpJackProxy, access, name string, args map[string]any) (string, bool) {
	t.Helper()
	c := jackStackProxy(t, t.TempDir(), access, func(string, ...any) {}, proxy)
	body := jackRequest(t, c, "tools/call", map[string]any{"name": mcpJackToolPrefix + name, "arguments": args})
	var answer struct {
		Result struct {
			Content []struct {
				Text string `json:"text"`
			} `json:"content"`
			IsError bool `json:"isError"`
		} `json:"result"`
	}
	if err := json.Unmarshal([]byte(body), &answer); err != nil || len(answer.Result.Content) == 0 {
		t.Fatalf("%s: unexpected answer %s (%v)", name, body, err)
	}
	return answer.Result.Content[0].Text, answer.Result.IsError
}

func TestMCPJackConnectionsTool(t *testing.T) {
	proxy := &fakeJackProxy{open: threeConnections()}
	text, failed := jackCallTool(t, proxy, config.MCPJackRead, "connections", map[string]any{})
	var all struct {
		Connections []mcpJackConnection `json:"connections"`
		Total       int                 `json:"total"`
	}
	if err := json.Unmarshal([]byte(text), &all); err != nil || failed {
		t.Fatalf("%s %v", text, err)
	}
	want := mcpJackConnection{ID: "c", Account: "alice", Network: "tcp", Source: "127.0.0.1:3", Target: "example.org:443", Node: "main/a", Since: "2026-01-02T03:04:05Z", Upload: 1, Download: 2}
	if all.Total != 3 || len(all.Connections) != 3 || all.Connections[0] != want {
		t.Fatalf("connections = %+v", all)
	}

	text, _ = jackCallTool(t, proxy, config.MCPJackRead, "connections", map[string]any{"account": "alice", "limit": 1})
	if err := json.Unmarshal([]byte(text), &all); err != nil || all.Total != 2 || len(all.Connections) != 1 || all.Connections[0].ID != "c" {
		t.Fatalf("filtered = %s (%v)", text, err)
	}

	for name, args := range map[string]map[string]any{
		"unknown argument": {"node": "x"},
		"account type":     {"account": 1},
		"limit type":       {"limit": "5"},
		"limit zero":       {"limit": 0},
		"limit too large":  {"limit": 501},
		"limit fraction":   {"limit": 1.5},
	} {
		if text, failed := jackCallTool(t, proxy, config.MCPJackRead, "connections", args); !failed || !strings.HasPrefix(text, "USAGE:") {
			t.Errorf("%s: %v %s", name, failed, text)
		}
	}
	proxy.err = errMCPJackNoProxy
	if text, failed := jackCallTool(t, proxy, config.MCPJackRead, "connections", map[string]any{}); !failed || !strings.HasPrefix(text, "NOT_RUNNING:") {
		t.Errorf("no proxy: %v %s", failed, text)
	}
}

func TestMCPJackConnectionCloseTool(t *testing.T) {
	for name, c := range map[string]struct {
		args   map[string]any
		closed []string
		want   string
		failed bool
	}{
		"one":              {map[string]any{"id": "b"}, []string{"b"}, `"closed":1`, false},
		"an account":       {map[string]any{"account": "alice"}, []string{"c", "a"}, `"closed":2`, false},
		"all":              {map[string]any{"all": true}, []string{"c", "b", "a"}, `"closed":3`, false},
		"nobody's account": {map[string]any{"account": "carol"}, nil, `"closed":0`, false},
		"unknown id":       {map[string]any{"id": "z"}, nil, "NOT_FOUND:", true},
		"nothing chosen":   {map[string]any{}, nil, "USAGE:", true},
		"all false":        {map[string]any{"all": false}, nil, "USAGE:", true},
		"two chosen":       {map[string]any{"id": "a", "all": true}, nil, "USAGE:", true},
		"id type":          {map[string]any{"id": 1}, nil, "USAGE:", true},
		"account type":     {map[string]any{"account": 1}, nil, "USAGE:", true},
		"all type":         {map[string]any{"all": "yes"}, nil, "USAGE:", true},
		"unknown argument": {map[string]any{"node": "x"}, nil, "USAGE:", true},
	} {
		proxy := &fakeJackProxy{open: threeConnections()}
		text, failed := jackCallTool(t, proxy, config.MCPJackOperate, "connection_close", c.args)
		if failed != c.failed || !strings.Contains(text, c.want) || !slices.Equal(proxy.closed, c.closed) {
			t.Errorf("%s: failed=%v %s, closed %v", name, failed, text, proxy.closed)
		}
	}
	proxy := &fakeJackProxy{err: errMCPJackNoProxy}
	if text, failed := jackCallTool(t, proxy, config.MCPJackOperate, "connection_close", map[string]any{"all": true}); !failed || !strings.HasPrefix(text, "NOT_RUNNING:") {
		t.Errorf("no proxy: %v %s", failed, text)
	}
}

func TestMCPJackProbeRestartAndDownTools(t *testing.T) {
	proxy := &fakeJackProxy{}
	for _, c := range []struct {
		access, tool string
		args         map[string]any
		want         string
		failed       bool
	}{
		{config.MCPJackOperate, "node_probe", map[string]any{}, `"probing":true`, false},
		{config.MCPJackOperate, "restart", map[string]any{}, `"restarting":true`, false},
		{config.MCPJackConfigure, "down", map[string]any{"confirm": false}, "USAGE:", true},
		{config.MCPJackConfigure, "down", map[string]any{}, "USAGE:", true},
		{config.MCPJackConfigure, "down", map[string]any{"confirm": "true"}, "USAGE:", true},
		{config.MCPJackConfigure, "down", map[string]any{"confirm": true}, `"stopping":true`, false},
	} {
		text, failed := jackCallTool(t, proxy, c.access, c.tool, c.args)
		if failed != c.failed || !strings.Contains(text, c.want) {
			t.Errorf("%s %v: failed=%v %s", c.tool, c.args, failed, text)
		}
	}
	if proxy.probes != 1 || proxy.restarts != 1 || proxy.stops != 1 {
		t.Errorf("probes %d, restarts %d, stops %d", proxy.probes, proxy.restarts, proxy.stops)
	}
	proxy.err = errors.New("BOOM: no")
	for _, tool := range []string{"node_probe", "restart"} {
		if text, failed := jackCallTool(t, proxy, config.MCPJackOperate, tool, map[string]any{}); !failed || text != "BOOM: no" {
			t.Errorf("%s: %v %s", tool, failed, text)
		}
	}
}

// What changes the proxy is not offered below its level, and says so in its
// annotations.
func TestMCPJackProxyToolLevels(t *testing.T) {
	levels := map[string]string{
		"netivri_connections":      config.MCPJackRead,
		"netivri_connection_close": config.MCPJackOperate,
		"netivri_node_probe":       config.MCPJackOperate,
		"netivri_restart":          config.MCPJackOperate,
		"netivri_down":             config.MCPJackConfigure,
	}
	destructive := map[string]bool{"netivri_connection_close": true, "netivri_restart": true, "netivri_down": true}
	for _, access := range mcpJackLevels {
		tools := jackTools(t, jackStack(t, t.TempDir(), access, func(string, ...any) {}))
		for name, level := range levels {
			got, offered := tools[name]
			if offered != mcpJackAllowed(access, level) {
				t.Errorf("%s at %s: offered=%v", name, access, offered)
				continue
			}
			if !offered {
				continue
			}
			ro, d := got.Annotations.ReadOnly, got.Annotations.Destructive
			if ro == nil || *ro != (level == config.MCPJackRead) || d == nil || *d != destructive[name] {
				t.Errorf("%s: annotations %v %v", name, ro, d)
			}
		}
	}
}

// keeperCore is a fake core with connections.
type keeperCore struct {
	fakeCore
	proxy fakeJackProxy
}

func (k *keeperCore) Connections() []core.Connection { return k.proxy.open }

func (k *keeperCore) CloseConnections(match func(core.Connection) bool) int {
	n, _ := k.proxy.CloseConnections(match)
	return n
}

func TestAngelProxyActsOnTheRunningCore(t *testing.T) {
	stopped := 0
	proxy := angelProxy{live: &liveAngel{}, stop: func() { stopped++ }}
	if _, err := proxy.Connections(); !errors.Is(err, errMCPJackNoProxy) {
		t.Errorf("without a core: %v", err)
	}
	if _, err := proxy.CloseConnections(func(core.Connection) bool { return true }); !errors.Is(err, errMCPJackNoProxy) {
		t.Errorf("close without a core: %v", err)
	}
	if err := proxy.Probe(); !errors.Is(err, errMCPJackNoProxy) {
		t.Errorf("probe without a core: %v", err)
	}

	running := &keeperCore{proxy: fakeJackProxy{open: threeConnections()}}
	proxy.live.inst = running
	open, err := proxy.Connections()
	if err != nil || len(open) != 3 {
		t.Fatalf("connections = %v %v", open, err)
	}
	n, err := proxy.CloseConnections(func(c core.Connection) bool { return c.Account == "bob" })
	if err != nil || n != 1 || !slices.Equal(running.proxy.closed, []string{"b"}) {
		t.Fatalf("closed %d %v %v", n, running.proxy.closed, err)
	}
	if err := proxy.Probe(); err != nil || running.probed != 1 {
		t.Fatalf("probe: %v, %d", err, running.probed)
	}
	proxy.Stop()
	if stopped != 1 {
		t.Errorf("stopped %d times", stopped)
	}
}

// stubDetached records the processes the proxy would start.
func stubDetached(t *testing.T, err error) *[][]string {
	t.Helper()
	started := &[][]string{}
	old := mcpJackStartDetached
	mcpJackStartDetached = func(_, _ string, args []string) error {
		*started = append(*started, args)
		return err
	}
	t.Cleanup(func() { mcpJackStartDetached = old })
	return started
}

func TestAngelProxyRestartKeepsTheFlags(t *testing.T) {
	home := t.TempDir()
	started := stubDetached(t, nil)
	restart := func(opts upOptions) error {
		opts.Home = home
		return angelProxy{opts: opts}.Restart()
	}
	if err := restart(upOptions{Handshake: "h"}); err != nil {
		t.Fatal(err)
	}
	if err := restart(upOptions{Handshake: "h", PortSet: true, Port: 7999, BindSet: true, Bind: "127.0.0.1"}); err != nil {
		t.Fatal(err)
	}
	want := [][]string{
		{"restart", "--home=" + home},
		{"restart", "--home=" + home, "--port=7999", "--bind=127.0.0.1"},
	}
	if !slices.EqualFunc(*started, want, slices.Equal[[]string]) {
		t.Fatalf("started %v", *started)
	}
}

func TestAngelProxyRestartRefusals(t *testing.T) {
	home := t.TempDir()
	started := stubDetached(t, nil)
	if err := (angelProxy{opts: upOptions{Home: home}}).Restart(); !errors.Is(err, errMCPJackForeground) {
		t.Errorf("foreground: %v", err)
	}
	// What `restart` would refuse leaves the proxy running.
	open := angelProxy{opts: upOptions{Home: home, Handshake: "h", BindSet: true, Bind: "0.0.0.0"}}
	if err := open.Restart(); err == nil || !strings.HasPrefix(err.Error(), "AUTH_REQUIRED:") {
		t.Errorf("an open bind: %v", err)
	}
	if err := os.WriteFile(config.ConfigPath(home), []byte("listen: {"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := (angelProxy{opts: upOptions{Home: home, Handshake: "h"}}).Restart(); err == nil || !strings.HasPrefix(err.Error(), "CONFIG_INVALID:") {
		t.Errorf("a broken file: %v", err)
	}
	if len(*started) != 0 {
		t.Fatalf("started %v", *started)
	}

	stubDetached(t, errors.New("no such file"))
	if err := (angelProxy{opts: upOptions{Home: t.TempDir(), Handshake: "h"}}).Restart(); err == nil || !strings.HasPrefix(err.Error(), "INTERNAL:") {
		t.Errorf("a failed start: %v", err)
	}
}

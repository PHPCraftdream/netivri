package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/PHPCraftdream/netivri/internal/angel"
	"github.com/PHPCraftdream/netivri/internal/auth"
	"github.com/PHPCraftdream/netivri/internal/cli"
	"github.com/PHPCraftdream/netivri/internal/config"
	"github.com/PHPCraftdream/netivri/internal/testutil"
)

func angelTestState() angel.State {
	return angel.State{
		PID:        111,
		Listen:     "127.0.0.1:7890",
		Control:    "127.0.0.1:54321",
		Token:      "tok",
		Foreground: false,
		Auth:       "none",
		Protocols:  []string{"socks5", "socks4", "http"},
		Route:      "direct",
	}
}

// stubAngels swaps the angel seams; restore is registered as cleanup.
func stubAngels(t *testing.T, probe func(context.Context, string) (angel.State, error), spawn func(context.Context, angel.SpawnOptions) (angel.State, error)) {
	t.Helper()
	oldProbe, oldLive, oldSpawn := angelProbe, angelProbeLive, angelSpawn
	angelProbe, angelProbeLive, angelSpawn = probe, func(ctx context.Context, home string) (angel.State, angel.Status, error) {
		x, err := probe(ctx, home)
		return x, angel.Status{Angel: "running", PID: x.PID, Listen: x.Listen, Auth: x.Auth, Foreground: x.Foreground, Protocols: x.Protocols, Route: x.Route, StartedAt: x.StartedAt, Version: x.Version}, err
	}, spawn
	t.Cleanup(func() { angelProbe, angelProbeLive, angelSpawn = oldProbe, oldLive, oldSpawn })
}

func probeRunning(st angel.State) func(context.Context, string) (angel.State, error) {
	return func(context.Context, string) (angel.State, error) { return st, nil }
}

func probeNotRunning(context.Context, string) (angel.State, error) {
	return angel.State{}, angel.ErrNotRunning
}

func decodeUpData(t *testing.T, out bytes.Buffer) (map[string]any, bool) {
	t.Helper()
	var env struct {
		OK   bool           `json:"ok"`
		Data map[string]any `json:"data"`
	}
	if err := json.Unmarshal(out.Bytes(), &env); err != nil {
		t.Fatalf("decode stdout %q: %v", out.String(), err)
	}
	return env.Data, env.OK
}

func TestRunUpAngelAlreadyRunningIdentical(t *testing.T) {
	st := angelTestState()
	var spawns []angel.SpawnOptions
	stubAngels(t, probeRunning(st), func(context.Context, angel.SpawnOptions) (angel.State, error) {
		spawns = append(spawns, angel.SpawnOptions{})
		return angel.State{}, errors.New("must not spawn")
	})
	testutil.TempHome(t)
	var out bytes.Buffer
	if err := runUp([]string{"--port", "7890"}, &out); err != nil {
		t.Fatalf("runUp: %v", err)
	}
	if len(spawns) != 0 {
		t.Error("a spawn happened although an angel was running")
	}
	data, ok := decodeUpData(t, out)
	if !ok {
		t.Fatalf("stdout not ok: %s", out.String())
	}
	if data["already_running"] != true || data["pid"] != float64(st.PID) || data["listen"] != st.Listen {
		t.Errorf("data = %v", data)
	}
}

func TestRunUpAngelAlreadyRunningDifferentPort(t *testing.T) {
	st := angelTestState()
	stubAngels(t, probeRunning(st), func(context.Context, angel.SpawnOptions) (angel.State, error) {
		return angel.State{}, errors.New("must not spawn")
	})
	testutil.TempHome(t)
	err := runUp([]string{"--port", "9999"}, &bytes.Buffer{})
	var ce *cli.Error
	if !errors.As(err, &ce) {
		t.Fatalf("want *cli.Error, got %T (%v)", err, err)
	}
	if ce.Code != "ALREADY_RUNNING" || ce.Exit != cli.ExitConflict {
		t.Errorf("code/exit = %q/%d, want ALREADY_RUNNING/%d", ce.Code, ce.Exit, cli.ExitConflict)
	}
}

func TestRunUpAngelAlreadyRunningPortZero(t *testing.T) {
	// Explicit --port 0 means "don't care": idempotent success.
	st := angelTestState()
	stubAngels(t, probeRunning(st), func(context.Context, angel.SpawnOptions) (angel.State, error) {
		return angel.State{}, errors.New("must not spawn")
	})
	testutil.TempHome(t)
	var out bytes.Buffer
	if err := runUp([]string{"--port", "0"}, &out); err != nil {
		t.Fatalf("runUp: %v", err)
	}
	if data, ok := decodeUpData(t, out); !ok || data["already_running"] != true {
		t.Errorf("data = %v", data)
	}
}

func TestRunUpAngelAlreadyRunningBindVariants(t *testing.T) {
	cases := []struct {
		name    string
		args    []string
		wantErr bool
	}{
		{"localhost equals loopback", []string{"--bind", "localhost"}, false},
		{"same numeric bind", []string{"--bind", "127.0.0.1"}, false},
		{"different bind", []string{"--bind", "127.0.0.2"}, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			st := angelTestState()
			stubAngels(t, probeRunning(st), func(context.Context, angel.SpawnOptions) (angel.State, error) {
				return angel.State{}, errors.New("must not spawn")
			})
			testutil.TempHome(t)
			err := runUp(tc.args, &bytes.Buffer{})
			if tc.wantErr && err == nil {
				t.Error("expected an error")
			}
			if !tc.wantErr && err != nil {
				t.Errorf("unexpected error: %v", err)
			}
		})
	}
}

func TestRunUpAngelNotRunningSpawns(t *testing.T) {
	home := t.TempDir()
	spawned := angel.State{}
	stubAngels(t, probeNotRunning, func(ctx context.Context, o angel.SpawnOptions) (angel.State, error) {
		st := angelTestState()
		spawned = st
		if len(o.Args) < 4 || o.Args[0] != "up" || o.Args[len(o.Args)-1] != home {
			t.Errorf("child args = %v", o.Args)
		}
		return st, nil
	})
	var out bytes.Buffer
	if err := runUpAngel(upOptions{Home: home}, []string{"--port", "1234", "--json"}, &out); err != nil {
		t.Fatalf("runUpAngel: %v", err)
	}
	if spawned.PID != 111 {
		t.Errorf("spawn did not report PID %d", spawned.PID)
	}
	data, ok := decodeUpData(t, out)
	if !ok {
		t.Fatalf("stdout not ok: %s", out.String())
	}
	if data["already_running"] != false || data["foreground"] != false {
		t.Errorf("data = %v", data)
	}
}

func TestFilterUpArgs(t *testing.T) {
	got := filterUpArgs([]string{"--port", "1234", "--json", "--quiet", "--no-color", "--home", "/old", "--bind", "::1"}, "/new")
	want := []string{"up", "--port", "1234", "--bind", "::1", "--home", "/new"}
	if len(got) != len(want) {
		t.Fatalf("filterUpArgs = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("filterUpArgs = %v, want %v", got, want)
		}
	}
	got = filterUpArgs([]string{"--home=/old", "-quiet"}, "/new")
	want = []string{"up", "--home", "/new"}
	if len(got) != len(want) || got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("filterUpArgs = %v, want %v", got, want)
	}
}

func TestConflictsWithRunning(t *testing.T) {
	cases := []struct {
		name   string
		opts   upOptions
		listen string
		want   bool
	}{
		{"no explicit flags", upOptions{}, "127.0.0.1:7890", false},
		{"same port", upOptions{Port: 7890, PortSet: true}, "127.0.0.1:7890", false},
		{"other port", upOptions{Port: 1, PortSet: true}, "127.0.0.1:7890", true},
		{"port zero does not care", upOptions{Port: 0, PortSet: true}, "127.0.0.1:7890", false},
		{"same bind", upOptions{Bind: "127.0.0.1", BindSet: true}, "127.0.0.1:7890", false},
		{"localhost bind", upOptions{Bind: "localhost", BindSet: true}, "127.0.0.1:7890", false},
		{"other bind", upOptions{Bind: "127.0.0.2", BindSet: true}, "127.0.0.1:7890", true},
		{"bad listen", upOptions{Port: 1, PortSet: true}, "garbage", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := conflictsWithRunning(tc.opts, tc.listen); got != tc.want {
				t.Errorf("conflictsWithRunning(%+v, %q) = %v, want %v", tc.opts, tc.listen, got, tc.want)
			}
		})
	}
}

func TestRunDownNotRunning(t *testing.T) {
	stubAngels(t, probeNotRunning, nil)
	testutil.TempHome(t)
	var out bytes.Buffer
	if err := runDown(nil, &out); err != nil {
		t.Fatalf("runDown: %v", err)
	}
	data, ok := decodeUpData(t, out)
	if !ok {
		t.Fatalf("stdout not ok: %s", out.String())
	}
	if data["angel"] != "stopped" || data["was_running"] != false {
		t.Errorf("data = %v", data)
	}
}

func TestRunDownStopsAngel(t *testing.T) {
	st := angelTestState()
	stopped := make(chan struct{}, 1)
	stubAngels(t, probeRunning(st), nil)
	oldStop := angelControlStop
	probeCalls := 0
	angelControlStop = func(ctx context.Context, addr, token string) error {
		if addr != st.Control || token != st.Token {
			t.Errorf("stop(addr=%s, token len %d)", addr, len(token))
		}
		stopped <- struct{}{}
		return nil
	}
	// First probe sees the angel, later probes see it gone.
	angelProbe = func(context.Context, string) (angel.State, error) {
		probeCalls++
		if probeCalls == 1 {
			return st, nil
		}
		return angel.State{}, angel.ErrNotRunning
	}
	t.Cleanup(func() { angelControlStop = oldStop })
	testutil.TempHome(t)
	var out bytes.Buffer
	if err := runDown(nil, &out); err != nil {
		t.Fatalf("runDown: %v", err)
	}
	select {
	case <-stopped:
	case <-time.After(time.Second):
		t.Fatal("stop callback not called")
	}
	data, ok := decodeUpData(t, out)
	if !ok || data["was_running"] != true || data["pid"] != float64(st.PID) {
		t.Errorf("data = %v (ok=%v)", data, ok)
	}
}

func TestRunDownStopRequestFails(t *testing.T) {
	st := angelTestState()
	stubAngels(t, probeRunning(st), nil)
	oldStop := angelControlStop
	angelControlStop = func(context.Context, string, string) error { return errors.New("boom") }
	t.Cleanup(func() { angelControlStop = oldStop })
	testutil.TempHome(t)
	err := runDown(nil, &bytes.Buffer{})
	var ce *cli.Error
	if !errors.As(err, &ce) || ce.Code != "INTERNAL" {
		t.Fatalf("err = %v, want INTERNAL", err)
	}
}

func TestRunDownTimeout(t *testing.T) {
	st := angelTestState()
	oldWait := downStopWait
	downStopWait = 50 * time.Millisecond
	t.Cleanup(func() { downStopWait = oldWait })
	stubAngels(t, probeRunning(st), nil)
	oldStop := angelControlStop
	angelControlStop = func(context.Context, string, string) error { return nil }
	t.Cleanup(func() { angelControlStop = oldStop })
	testutil.TempHome(t)
	err := runDown(nil, &bytes.Buffer{})
	var ce *cli.Error
	if !errors.As(err, &ce) {
		t.Fatalf("want *cli.Error, got %T (%v)", err, err)
	}
	if ce.Code != "ANGEL_STOP_TIMEOUT" || ce.Exit != cli.ExitInternal {
		t.Errorf("code/exit = %q/%d, want ANGEL_STOP_TIMEOUT/%d", ce.Code, ce.Exit, cli.ExitInternal)
	}
}

func TestRunDownUnexpectedArg(t *testing.T) {
	stubAngels(t, probeNotRunning, nil)
	testutil.TempHome(t)
	err := runDown([]string{"extra"}, &bytes.Buffer{})
	var ce *cli.Error
	if !errors.As(err, &ce) || ce.Code != "USAGE" {
		t.Fatalf("err = %v, want USAGE", err)
	}
}

func TestRunStatusNotRunning(t *testing.T) {
	stubAngels(t, probeNotRunning, nil)
	testutil.TempHome(t)
	err := runStatus(nil, &bytes.Buffer{})
	var ce *cli.Error
	if !errors.As(err, &ce) {
		t.Fatalf("want *cli.Error, got %T (%v)", err, err)
	}
	if ce.Code != "ANGEL_NOT_RUNNING" || ce.Exit != cli.ExitNoAngel {
		t.Errorf("code/exit = %q/%d, want ANGEL_NOT_RUNNING/%d", ce.Code, ce.Exit, cli.ExitNoAngel)
	}
	if ce.Hint == "" {
		t.Error("empty hint")
	}
	var out bytes.Buffer
	_ = runStatus(nil, &out)
	if out.Len() != 0 {
		t.Errorf("stdout must stay empty on failure, got %q", out.String())
	}
}

func TestRunStatusRunning(t *testing.T) {
	st := angelTestState()
	st.StartedAt = time.Now().UTC().Add(-90 * time.Second).Format(time.RFC3339)
	st.Version = "1.2.3"
	stubAngels(t, probeRunning(st), nil)
	testutil.TempHome(t)
	var out bytes.Buffer
	if err := runStatus(nil, &out); err != nil {
		t.Fatalf("runStatus: %v", err)
	}
	data, ok := decodeUpData(t, out)
	if !ok {
		t.Fatalf("stdout not ok: %s", out.String())
	}
	want := map[string]any{
		"angel":      "running",
		"foreground": false,
		"pid":        float64(st.PID),
		"listen":     st.Listen,
		"auth":       "none",
		"route":      "direct",
		"version":    "1.2.3",
	}
	for k, v := range want {
		if data[k] != v {
			t.Errorf("%s = %v, want %v", k, data[k], v)
		}
	}
	up, ok := data["uptime_seconds"].(float64)
	if !ok || up < 80 {
		t.Errorf("uptime_seconds = %v, want >= 80", data["uptime_seconds"])
	}
	if !reflect.DeepEqual(data["protocols"], []any{"socks5", "socks4", "http"}) {
		t.Errorf("protocols=%v", data["protocols"])
	}
	if _, present := data["token"]; present {
		t.Error("status output leaks the control token")
	}
}

func TestRunStatusUnexpectedArg(t *testing.T) {
	stubAngels(t, probeNotRunning, nil)
	testutil.TempHome(t)
	err := runStatus([]string{"--wat"}, &bytes.Buffer{})
	var ce *cli.Error
	if !errors.As(err, &ce) || ce.Code != "USAGE" {
		t.Fatalf("err = %v, want USAGE", err)
	}
}

func TestUptimeSeconds(t *testing.T) {
	now := time.Now().UTC()
	if got := uptimeSeconds(now.Add(-90 * time.Second).Format(time.RFC3339)); got != 90 {
		t.Errorf("uptime = %d, want 90", got)
	}
	if got := uptimeSeconds("not-a-time"); got != 0 {
		t.Errorf("uptime(bad input) = %d, want 0", got)
	}
	if got := uptimeSeconds(now.Add(time.Hour).Format(time.RFC3339)); got != 0 {
		t.Errorf("uptime(future) = %d, want 0", got)
	}
}

func TestForegroundFailureWritesHandshake(t *testing.T) {
	path := filepath.Join(t.TempDir(), "failure.json")
	calls := 0
	old := runForegroundInner
	runForegroundInner = func(upOptions, io.Writer, string, int, *config.Config) error {
		calls++
		return errors.New("startup failure")
	}
	t.Cleanup(func() { runForegroundInner = old })
	err := runUpForeground(upOptions{Handshake: path}, &bytes.Buffer{}, "127.0.0.1", 0, config.Default())
	if err == nil || calls != 1 {
		t.Fatalf("err=%v calls=%d", err, calls)
	}
	var h struct {
		OK    bool            `json:"ok"`
		Error json.RawMessage `json:"error"`
	}
	data, readErr := os.ReadFile(filepath.Clean(path))
	if readErr != nil {
		t.Fatal(readErr)
	}
	if err := json.Unmarshal(data, &h); err != nil {
		t.Fatal(err)
	}
	var herr struct {
		Code    string `json:"code"`
		Message string `json:"message"`
		Exit    int    `json:"exit"`
	}
	if err := json.Unmarshal(h.Error, &herr); err != nil {
		t.Fatalf("decode handshake error: %v", err)
	}
	if h.OK || herr.Code != "INTERNAL" || herr.Message != "startup failure" || herr.Exit != cli.ExitInternal {
		t.Errorf("handshake error = %+v, ok=%v", herr, h.OK)
	}
}

func TestAlreadyRunningDataShape(t *testing.T) {
	st := angelTestState()
	data := alreadyRunningData(angel.Status{Angel: "running", PID: st.PID, Listen: st.Listen, Protocols: st.Protocols, Auth: st.Auth, Foreground: st.Foreground}, true)
	for _, k := range []string{"angel", "pid", "listen", "protocols", "auth", "foreground", "already_running"} {
		if _, ok := data[k]; !ok {
			t.Errorf("missing key %q", k)
		}
	}
	if _, ok := data["token"]; ok {
		t.Error("token leaked in up output")
	}
}

func TestRunUpAngelUsesLiveStatus(t *testing.T) {
	home := testutil.TempHome(t)
	disk := angelTestState()
	disk.Listen = "127.0.0.1:7890"
	live := angel.Status{Angel: "running", PID: 222, Listen: "127.0.0.1:7891", Auth: "enabled", Protocols: []string{"http"}, Foreground: true, Route: "proxy", StartedAt: time.Now().UTC().Format(time.RFC3339), Version: "live-version"}
	oldProbe, oldLive, oldSpawn := angelProbe, angelProbeLive, angelSpawn
	angelProbe = func(context.Context, string) (angel.State, error) { return disk, nil }
	angelProbeLive = func(context.Context, string) (angel.State, angel.Status, error) { return disk, live, nil }
	angelSpawn = func(context.Context, angel.SpawnOptions) (angel.State, error) {
		t.Fatal("unexpected spawn")
		return angel.State{}, nil
	}
	t.Cleanup(func() { angelProbe, angelProbeLive, angelSpawn = oldProbe, oldLive, oldSpawn })
	var out bytes.Buffer
	if err := runUpAngel(upOptions{Home: home}, nil, &out); err != nil {
		t.Fatal(err)
	}
	data, ok := decodeUpData(t, out)
	if !ok || data["pid"] != float64(live.PID) || data["listen"] != live.Listen || data["auth"] != live.Auth {
		t.Errorf("up data=%v, ok=%v", data, ok)
	}

	var status bytes.Buffer
	if err := runStatus([]string{"--home", home}, &status); err != nil {
		t.Fatalf("status: %v", err)
	}
	statusData, ok := decodeUpData(t, status)
	if !ok || statusData["pid"] != float64(live.PID) || statusData["listen"] != live.Listen || statusData["auth"] != live.Auth || statusData["version"] != live.Version {
		t.Errorf("status data=%v, ok=%v", statusData, ok)
	}
}

func TestRunUpAngelLiveStatusConflictUsesLiveListen(t *testing.T) {
	home := testutil.TempHome(t)
	disk := angelTestState()
	disk.Listen = "127.0.0.1:7890"
	live := angel.Status{Angel: "running", PID: 222, Listen: "127.0.0.1:7891", Auth: "enabled"}
	oldProbe, oldLive, oldSpawn := angelProbe, angelProbeLive, angelSpawn
	angelProbe = func(context.Context, string) (angel.State, error) { return disk, nil }
	angelProbeLive = func(context.Context, string) (angel.State, angel.Status, error) { return disk, live, nil }
	angelSpawn = func(context.Context, angel.SpawnOptions) (angel.State, error) {
		t.Fatal("unexpected spawn")
		return angel.State{}, nil
	}
	t.Cleanup(func() { angelProbe, angelProbeLive, angelSpawn = oldProbe, oldLive, oldSpawn })
	err := runUp([]string{"--home", home, "--port", "7890"}, &bytes.Buffer{})
	var ce *cli.Error
	if !errors.As(err, &ce) || ce.Code != "ALREADY_RUNNING" || ce.Exit != cli.ExitConflict {
		t.Fatalf("error = %v, want live-listen conflict", err)
	}
}

func TestLiveAuthPersistence(t *testing.T) {
	temp := t.TempDir()
	cfg := config.Default()
	cfg.Auth = config.Auth{Login: config.InitPlaceholder, Password: config.InitPlaceholder}
	persist := newPersist(config.ConfigPath(temp), cfg)
	if got := liveAuth(cfg); got != "init-pending" {
		t.Fatalf("initial liveAuth = %q", got)
	}
	hash, err := auth.Hash("claim-secret")
	if err != nil {
		t.Fatal(err)
	}
	if err := persist("alice", hash); err != nil {
		t.Fatal(err)
	}
	if got := liveAuth(cfg); got != "enabled" {
		t.Errorf("liveAuth after persist = %q", got)
	}
	reloaded, err := config.Load(config.ConfigPath(temp))
	if err != nil {
		t.Fatal(err)
	}
	if got := liveAuth(reloaded); got != "enabled" {
		t.Errorf("liveAuth from disk = %q, want enabled", got)
	}
}

func TestHandshakeFlagOnlyWithForeground(t *testing.T) {
	testutil.TempHome(t)
	if _, err := parseUp([]string{"--foreground", "--handshake", filepath.Join(t.TempDir(), "hs.json")}, func(string) string { return "" }, func() (string, error) { return t.TempDir(), nil }); err != nil {
		t.Errorf("handshake with foreground rejected: %v", err)
	}
}

func probeControlTimeout(context.Context, string) (angel.State, error) {
	return angelTestState(), errors.Join(angel.ErrControlTimeout, errors.New("deadline"))
}

// A control request that only timed out means a busy but live angel: status,
// down and up must not call it "not running", stop it blindly or spawn a
// second one (a state file deleted on a timeout once did exactly that).
func TestRunStatusControlTimeoutIsNotNotRunning(t *testing.T) {
	stubAngels(t, probeControlTimeout, nil)
	testutil.TempHome(t)
	err := runStatus(nil, &bytes.Buffer{})
	var ce *cli.Error
	if !errors.As(err, &ce) {
		t.Fatalf("want *cli.Error, got %T (%v)", err, err)
	}
	if ce.Code != "ANGEL_NOT_RESPONDING" || ce.Exit == cli.ExitNoAngel || ce.Hint == "" {
		t.Errorf("code/exit/hint = %q/%d/%q, want ANGEL_NOT_RESPONDING, not exit %d, with a hint", ce.Code, ce.Exit, ce.Hint, cli.ExitNoAngel)
	}
}

func TestRunDownControlTimeoutDoesNotClaimStopped(t *testing.T) {
	stubAngels(t, probeControlTimeout, nil)
	testutil.TempHome(t)
	oldStop := angelControlStop
	angelControlStop = func(context.Context, string, string) error {
		t.Error("down sent a stop request to an angel that did not answer")
		return nil
	}
	t.Cleanup(func() { angelControlStop = oldStop })
	var out bytes.Buffer
	err := runDown(nil, &out)
	var ce *cli.Error
	if !errors.As(err, &ce) || ce.Code != "ANGEL_NOT_RESPONDING" {
		t.Fatalf("runDown err = %v, want ANGEL_NOT_RESPONDING", err)
	}
	if out.Len() != 0 {
		t.Errorf("stdout must stay empty on failure, got %q", out.String())
	}
}

func TestRunUpAngelControlTimeoutDoesNotSpawn(t *testing.T) {
	stubAngels(t, probeControlTimeout, func(context.Context, angel.SpawnOptions) (angel.State, error) {
		t.Error("up spawned a second angel while the first only answered slowly")
		return angel.State{}, errors.New("must not spawn")
	})
	var out bytes.Buffer
	err := runUpAngel(upOptions{Home: t.TempDir()}, []string{"--json"}, &out)
	var ce *cli.Error
	if !errors.As(err, &ce) || ce.Code != "ANGEL_NOT_RESPONDING" {
		t.Fatalf("runUpAngel err = %v, want ANGEL_NOT_RESPONDING", err)
	}
	if out.Len() != 0 {
		t.Errorf("stdout must stay empty on failure, got %q", out.String())
	}
}

// A foreground run writes the log file whether or not stderr is asked for, and
// a file that cannot be opened does not stop it.
func TestForegroundLog(t *testing.T) {
	for _, stderr := range []string{"", "1"} {
		t.Setenv(logStderrEnv, stderr)
		home := t.TempDir()
		w, closeLog := foregroundLog(home)
		angelLogTo(w, angel.LevelInfo)("start %d", 7)
		closeLog()
		raw, err := os.ReadFile(filepath.Clean(angel.LogPath(home)))
		if err != nil || !strings.HasSuffix(string(raw), "INFO start 7\n") {
			t.Errorf("%s=%q: log = %q, %v", logStderrEnv, stderr, raw, err)
		}
	}
	t.Setenv(logStderrEnv, "")
	home := t.TempDir()
	if err := os.WriteFile(angel.RunDir(home), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	w, closeLog := foregroundLog(home)
	defer closeLog()
	angelLogTo(w, angel.LevelInfo)("kept nowhere")
}

// What stops a foreground run before the proxy starts is in the log too.
func TestForegroundStartFailureIsLogged(t *testing.T) {
	home := t.TempDir()
	if err := os.WriteFile(config.ConfigPath(home), []byte("listen.port: not-a-number\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := runUp([]string{"--foreground", "--home", home}, io.Discard); err == nil {
		t.Fatal("up succeeded with a broken configuration")
	}
	raw, err := os.ReadFile(filepath.Clean(angel.LogPath(home)))
	if err != nil || !strings.Contains(string(raw), "ERROR start failed: ") {
		t.Fatalf("log = %q, %v", raw, err)
	}
}

func TestForegroundLogRequested(t *testing.T) {
	for value, want := range map[string]bool{"": false, "0": false, "1": true, "debug": true} {
		t.Setenv(logStderrEnv, value)
		if got := foregroundLogRequested(); got != want {
			t.Errorf("%s=%q: got %v, want %v", logStderrEnv, value, got, want)
		}
	}
}

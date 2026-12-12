package main

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/PHPCraftdream/netivri/internal/angel"
	"github.com/PHPCraftdream/netivri/internal/cli"
	"github.com/PHPCraftdream/netivri/internal/testutil"
)

// probeThenGone sees the angel on the first probe and nothing after it, like an
// angel that stops when asked.
func probeThenGone(first angel.State) func(context.Context, string) (angel.State, error) {
	calls := 0
	return func(context.Context, string) (angel.State, error) {
		calls++
		if calls == 1 {
			return first, nil
		}
		return angel.State{}, angel.ErrNotRunning
	}
}

// restartRig records what a restart did, in order, through the angel seams.
type restartRig struct {
	events []string
	spawn  []angel.SpawnOptions
}

func newRestartRig(t *testing.T, probe func(context.Context, string) (angel.State, error), spawned angel.State, spawnErr error) *restartRig {
	t.Helper()
	rig := &restartRig{}
	stubAngels(t, probe, func(_ context.Context, opts angel.SpawnOptions) (angel.State, error) {
		rig.events = append(rig.events, "spawn")
		rig.spawn = append(rig.spawn, opts)
		return spawned, spawnErr
	})
	oldStop := angelControlStop
	angelControlStop = func(context.Context, string, string) error {
		rig.events = append(rig.events, "stop")
		return nil
	}
	t.Cleanup(func() { angelControlStop = oldStop })
	return rig
}

func restartedState() angel.State {
	st := angelTestState()
	st.PID = 222
	return st
}

func TestRunRestartStopsThenStartsAndReportsBoth(t *testing.T) {
	rig := newRestartRig(t, probeThenGone(angelTestState()), restartedState(), nil)
	testutil.TempHome(t)
	var out bytes.Buffer
	if err := runRestart([]string{"--port", "7891"}, &out); err != nil {
		t.Fatalf("runRestart: %v", err)
	}
	if got := strings.Join(rig.events, ","); got != "stop,spawn" {
		t.Fatalf("events = %s, want stop,spawn", got)
	}
	if args := strings.Join(rig.spawn[0].Args, " "); !strings.HasPrefix(args, "up --port 7891 --home ") {
		t.Errorf("the new angel got %q, want the flags of this call and the resolved home", args)
	}
	data, ok := decodeUpData(t, out)
	if !ok {
		t.Fatalf("stdout not ok: %s", out.String())
	}
	if data["angel"] != "running" || data["pid"] != float64(222) || data["was_running"] != true || data["previous_pid"] != float64(111) {
		t.Errorf("data = %v", data)
	}
	for _, key := range []string{"listen", "protocols", "auth", "foreground"} {
		if _, has := data[key]; !has {
			t.Errorf("missing key %q", key)
		}
	}
	if _, has := data["already_running"]; has {
		t.Error("already_running has no meaning for restart")
	}
	if _, has := data["token"]; has {
		t.Error("token leaked in restart output")
	}
}

func TestRunRestartWithNothingRunningOnlyStarts(t *testing.T) {
	rig := newRestartRig(t, probeNotRunning, restartedState(), nil)
	testutil.TempHome(t)
	var out bytes.Buffer
	if err := runRestart(nil, &out); err != nil {
		t.Fatalf("runRestart: %v", err)
	}
	if got := strings.Join(rig.events, ","); got != "spawn" {
		t.Fatalf("events = %s, want only spawn", got)
	}
	data, _ := decodeUpData(t, out)
	if data["was_running"] != false {
		t.Errorf("data = %v, want was_running false", data)
	}
	if _, has := data["previous_pid"]; has {
		t.Errorf("previous_pid is present although nothing was running: %v", data)
	}
}

// Everything `up` would refuse is refused before the running angel is touched.
func TestRunRestartRefusesBeforeStoppingTheAngel(t *testing.T) {
	tests := []struct {
		name string
		args []string
		want string
	}{
		{"foreground", []string{"--foreground"}, "restart: --foreground"},
		{"bad bind", []string{"--bind", "not-an-address"}, "restart: --bind must be"},
		{"bad port", []string{"--port", "70000"}, "restart: --port must be"},
		{"unknown flag", []string{"--nope"}, "restart: "},
		{"extra argument", []string{"extra"}, "restart: unexpected argument"},
		{"open bind without auth", []string{"--bind", "0.0.0.0"}, ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			rig := newRestartRig(t, probeRunning(angelTestState()), restartedState(), nil)
			testutil.TempHome(t)
			err := runRestart(tc.args, &bytes.Buffer{})
			var ce *cli.Error
			if !errors.As(err, &ce) {
				t.Fatalf("err = %v, want a *cli.Error", err)
			}
			if tc.want != "" && !strings.HasPrefix(ce.Message, tc.want) {
				t.Errorf("message = %q, want it to start with %q", ce.Message, tc.want)
			}
			if tc.name == "open bind without auth" && ce.Code != "AUTH_REQUIRED" {
				t.Errorf("code = %q, want AUTH_REQUIRED", ce.Code)
			}
			if len(rig.events) != 0 {
				t.Fatalf("events = %v, want none: the running angel must not be touched", rig.events)
			}
		})
	}
}

func TestRunRestartStopTimeoutStartsNothing(t *testing.T) {
	oldWait := downStopWait
	downStopWait = 50 * time.Millisecond
	t.Cleanup(func() { downStopWait = oldWait })
	rig := newRestartRig(t, probeRunning(angelTestState()), restartedState(), nil)
	testutil.TempHome(t)
	err := runRestart(nil, &bytes.Buffer{})
	var ce *cli.Error
	if !errors.As(err, &ce) || ce.Code != "ANGEL_STOP_TIMEOUT" {
		t.Fatalf("err = %v, want ANGEL_STOP_TIMEOUT", err)
	}
	if got := strings.Join(rig.events, ","); got != "stop" {
		t.Fatalf("events = %s, want only stop: nothing may start while the old angel is still there", got)
	}
}

func TestRunRestartOfABusyAngelTouchesNothing(t *testing.T) {
	rig := newRestartRig(t, probeControlTimeout, restartedState(), nil)
	testutil.TempHome(t)
	var out bytes.Buffer
	err := runRestart(nil, &out)
	var ce *cli.Error
	if !errors.As(err, &ce) || ce.Code != "ANGEL_NOT_RESPONDING" {
		t.Fatalf("err = %v, want ANGEL_NOT_RESPONDING", err)
	}
	if len(rig.events) != 0 || out.Len() != 0 {
		t.Fatalf("events = %v, stdout = %q, want nothing", rig.events, out.String())
	}
}

// A start that fails after the old angel was stopped says that nothing runs
// now, and what to do.
func TestRunRestartFailedStartSaysTheOldAngelIsGone(t *testing.T) {
	startErr := &cli.Error{Code: "ANGEL_START_FAILED", Message: "the angel failed to start", Exit: cli.ExitInternal}
	newRestartRig(t, probeThenGone(angelTestState()), angel.State{}, startErr)
	testutil.TempHome(t)
	err := runRestart(nil, &bytes.Buffer{})
	var ce *cli.Error
	if !errors.As(err, &ce) || ce.Code != "ANGEL_START_FAILED" {
		t.Fatalf("err = %v, want ANGEL_START_FAILED", err)
	}
	if !strings.Contains(ce.Message, "previous angel was stopped") || ce.Hint == "" {
		t.Errorf("message = %q, hint = %q, want the stopped angel named and a hint", ce.Message, ce.Hint)
	}
}

func TestRunRestartFailedStartWithNothingRunningKeepsTheMessage(t *testing.T) {
	startErr := &cli.Error{Code: "ANGEL_START_FAILED", Message: "the angel failed to start", Hint: "see run/netivri.log", Exit: cli.ExitInternal}
	newRestartRig(t, probeNotRunning, angel.State{}, startErr)
	testutil.TempHome(t)
	err := runRestart(nil, &bytes.Buffer{})
	var ce *cli.Error
	if !errors.As(err, &ce) || ce.Message != "the angel failed to start" || ce.Hint != "see run/netivri.log" {
		t.Fatalf("err = %v, want the start error unchanged", err)
	}
}

func TestRunRestartFailedStartOfAnotherKindBecomesInternal(t *testing.T) {
	newRestartRig(t, probeNotRunning, angel.State{}, errors.New("spawn broke"))
	testutil.TempHome(t)
	err := runRestart(nil, &bytes.Buffer{})
	var ce *cli.Error
	if !errors.As(err, &ce) || ce.Code != "INTERNAL" || ce.Hint == "" {
		t.Fatalf("err = %v, want INTERNAL with a hint", err)
	}
}

func TestParseUpFlagsNamesTheCommandInItsMessages(t *testing.T) {
	env := func(string) string { return "" }
	dir := func() (string, error) { return t.TempDir(), nil }
	for _, cmd := range []string{"up", "restart"} {
		_, err := parseUpFlags(cmd, []string{"--nope"}, env, dir)
		var ce *cli.Error
		if !errors.As(err, &ce) || !strings.HasPrefix(ce.Message, cmd+": ") {
			t.Errorf("%s: err = %v, want a message that starts with %q", cmd, err, cmd+": ")
		}
	}
	opts, err := parseUpFlags("up", nil, env, dir)
	if err != nil || opts.Cmd != "" {
		t.Errorf("up options carry a command name: %+v (%v)", opts, err)
	}
}

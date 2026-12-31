package main

import (
	"bytes"
	"context"
	"strings"
	"testing"
	"time"

	"github.com/PHPCraftdream/netivri/internal/angel"
	"github.com/PHPCraftdream/netivri/internal/core"
)

// wakeCore is a fakeCore with connections and node states.
type wakeCore struct {
	*fakeCore
	conns   []core.Connection
	nodes   []core.NodeHealth
	changed int
}

func (w *wakeCore) Connections() []core.Connection { return append([]core.Connection(nil), w.conns...) }
func (w *wakeCore) CloseConnections(match func(core.Connection) bool) int {
	kept := []core.Connection{}
	for _, c := range w.conns {
		if !match(c) {
			kept = append(kept, c)
		}
	}
	closed := len(w.conns) - len(kept)
	w.conns = kept
	return closed
}
func (w *wakeCore) WarmStats() (core.WarmStats, bool) { return core.WarmStats{Nodes: w.nodes}, true }
func (w *wakeCore) NetworkChanged()                   { w.changed++ }

func (w *wakeCore) ids() string {
	ids := make([]string, 0, len(w.conns))
	for _, c := range w.conns {
		ids = append(ids, c.ID)
	}
	return strings.Join(ids, " ")
}

func tcp(id string) core.Connection { return core.Connection{ID: id, Network: "tcp"} }

func TestWakeClosesOnlyConnectionsThatStoppedAnswering(t *testing.T) {
	inst := &wakeCore{fakeCore: &fakeCore{}, conns: []core.Connection{
		tcp("dead"), tcp("idle"), tcp("answers"), tcp("uploads"), {ID: "udp", Network: "udp"},
	}}
	now := time.Unix(1000, 0)
	r := newWakeRound(now, inst)
	inst.conns = append(inst.conns, tcp("new"))
	send := func() {
		for i := range inst.conns {
			c := &inst.conns[i]
			switch c.ID {
			case "answers":
				c.Upload += 10
				c.Download += 10
			case "uploads":
				c.Upload += silentMaxUp
			case "idle":
			default:
				c.Upload += 10
			}
		}
	}
	for s := 1; s <= 5; s++ {
		send()
		if closed, more := r.step(now.Add(time.Duration(s)*time.Second), inst); closed != 0 || !more {
			t.Fatalf("second %d: closed %d, more %v", s, closed, more)
		}
	}
	send()
	if closed, _ := r.step(now.Add(6*time.Second), inst); closed != 1 {
		t.Fatalf("closed %d, want 1", closed)
	}
	if got := inst.ids(); got != "idle answers uploads udp new" {
		t.Errorf("left %q", got)
	}
}

func TestWakeRoundEnds(t *testing.T) {
	inst := &wakeCore{fakeCore: &fakeCore{}, conns: []core.Connection{tcp("late")}}
	now := time.Unix(1000, 0)
	r := newWakeRound(now, inst)
	if _, more := r.step(now.Add(wakeSilentFor), inst); more {
		t.Error("the round goes on with nothing to wait for")
	}
	r.prolong(now.Add(wakeSilentFor), inst)
	if _, more := r.step(now.Add(wakeSilentFor+time.Second), inst); !more {
		t.Error("another wake-up did not prolong the round")
	}
	if _, more := r.step(now.Add(3*wakeSilentFor), nil); more {
		t.Error("the round goes on without a core")
	}
}

// The network comes back after the first probes failed: without more probes the
// nodes stay down until their lengthened interval is up.
func TestWakeProbesAgainWhileEveryNodeIsDown(t *testing.T) {
	inst := &wakeCore{fakeCore: &fakeCore{}, nodes: []core.NodeHealth{{Name: "a", Down: true}, {Name: "b", Down: true}}}
	now := time.Unix(1000, 0)
	r := newWakeRound(now, inst)
	for s := 1; s <= 12; s++ {
		r.step(now.Add(time.Duration(s)*time.Second), inst)
	}
	if inst.probed != 2 {
		t.Fatalf("%d probes in 12 seconds, want 2", inst.probed)
	}
	if _, more := r.step(now.Add(wakeSilentFor), inst); !more {
		t.Error("the round ended with every node down")
	}
	inst.nodes[1].Down = false
	probed := inst.probed
	if _, more := r.step(now.Add(wakeSilentFor+10*time.Second), inst); more || inst.probed != probed {
		t.Error("the round goes on though a node is up")
	}
	inst.nodes[1].Down = true
	if _, more := r.step(now.Add(wakeGrace), inst); more {
		t.Error("the round never ends")
	}
}

func TestWakeOnAnotherNetworkClosesEveryConnection(t *testing.T) {
	inst := &wakeCore{fakeCore: &fakeCore{}, conns: []core.Connection{tcp("a"), {ID: "b", Network: "udp"}}}
	l := newLiveAngel(upOptions{}, func(string, ...any) {}, func() {})
	if closed := l.wake(true); closed != 0 {
		t.Fatalf("closed %d without a core", closed)
	}
	l.inst = inst
	if closed := l.wake(false); closed != 0 || inst.changed != 0 || inst.probed != 1 {
		t.Fatalf("closed %d, changed %d, probed %d", closed, inst.changed, inst.probed)
	}
	if closed := l.wake(true); closed != 2 || inst.changed != 1 || inst.probed != 2 || len(inst.conns) != 0 {
		t.Fatalf("closed %d, changed %d, probed %d", closed, inst.changed, inst.probed)
	}
	if len(l.wakes) != 1 {
		t.Error("no round was asked for")
	}
}

func TestRunWake(t *testing.T) {
	oldProbe, oldWake := angelProbe, angelControlWake
	t.Cleanup(func() { angelProbe, angelControlWake = oldProbe, oldWake })
	home := t.TempDir()

	angelProbe = func(context.Context, string) (angel.State, error) { return angel.State{}, angel.ErrNotRunning }
	angelControlWake = func(context.Context, string, string, bool) (int, error) {
		t.Error("asked an angel that does not run")
		return 0, nil
	}
	var out bytes.Buffer
	if err := runWake([]string{"--home", home}, &out); err != nil || !strings.Contains(out.String(), "stopped") {
		t.Fatalf("err %v, output %s", err, out.String())
	}

	angelProbe = func(context.Context, string) (angel.State, error) { return angel.State{PID: 1}, nil }
	var asked []bool
	angelControlWake = func(_ context.Context, _, _ string, newNetwork bool) (int, error) {
		asked = append(asked, newNetwork)
		return 3, nil
	}
	for _, args := range [][]string{{"--home", home}, {"--new-network", "--home", home}} {
		out.Reset()
		if err := runWake(args, &out); err != nil || !strings.Contains(out.String(), "3") {
			t.Fatalf("%v: err %v, output %s", args, err, out.String())
		}
	}
	if len(asked) != 2 || asked[0] || !asked[1] {
		t.Errorf("asked %v", asked)
	}
	if err := runWake([]string{"now"}, &out); err == nil {
		t.Error("an unknown argument was accepted")
	}
}

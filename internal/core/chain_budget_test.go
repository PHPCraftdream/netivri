package core

import (
	"context"
	"errors"
	"testing"
	"time"

	C "github.com/metacubex/mihomo/constant"
)

func TestChainedMembers(t *testing.T) {
	proxyOnly, err := ProxyMapping("socks5://hop.invalid:1080")
	if err != nil {
		t.Fatalf("ProxyMapping: %v", err)
	}
	o := Options{
		RouteNodes: map[string][]map[string]any{
			"pooled": {{"type": "vless"}},
			"proxy":  {proxyOnly},
			"plain":  {{"type": "socks5"}},
		},
		RoutePrePool: map[string][]string{"pooled": {"socks5://hop.example:1080"}},
	}
	plans := []routePlan{
		{key: "pooled", names: []string{"netivri-r0-0-post"}},
		{key: "proxy", names: []string{"netivri-r1-0"}},
		{key: "plain", names: []string{"netivri-r2-0"}},
	}
	chain := chainedMembers(plans, o)
	// Pre pool: base and post names both chained.
	if !chain["netivri-r0-0"] || !chain["netivri-r0-0-post"] {
		t.Error("member behind a pre hop pool is not a chained member")
	}
	if !chain["netivri-r1-0"] {
		t.Error("proxy-only node is not a chained member")
	}
	if chain["netivri-r2-0"] {
		t.Error("plain socks node is a chained member")
	}
}

// A single pre hop chains a member too, even without a pool.
func TestChainedMembersSinglePre(t *testing.T) {
	o := Options{
		RouteNodes: map[string][]map[string]any{"r": {{"type": "vless"}}},
		RoutePre:   map[string]string{"r": "socks5://hop.example:1080"},
	}
	chain := chainedMembers([]routePlan{{key: "r", names: []string{"netivri-r-0"}}}, o)
	if !chain["netivri-r-0"] {
		t.Error("member with a single pre hop is not a chained member")
	}
}

var errChainTestFail = errors.New("boom")

// A chained member is probed every chainProbeFactor intervals after a
// successful probe and every base interval after a failed one.
func TestChainProbeSchedule(t *testing.T) {
	start := time.Unix(1, 0)
	w := &warmer{options: WarmOptions{ProbeInterval: 45 * time.Second, ProbeTimeout: time.Second, ProbeURL: "http://probe.invalid/"}}
	w.proxies = []C.Proxy{testWarmProxy{name: "netivri-chained"}}
	w.options.Chain = func(string) bool { return true }
	probes := 0
	w.probe = func(context.Context, C.Proxy, string) (uint16, error) {
		probes++
		if probes == 2 {
			return 0, errChainTestFail
		}
		return 9, nil
	}
	// Cumulative probe counts after each round: 3x cadence after the
	// successes, base cadence again after the failed probe.
	want := []int{1, 1, 1, 2, 3}
	for i, count := range want {
		w.clock = testWarmClock{now: start.Add(time.Duration(i) * 45 * time.Second)}
		w.probeAll(context.Background())
		if probes != count {
			t.Fatalf("round %d: probe count = %d, want %d", i, probes, count)
		}
	}
}

// A member without the Chain hook keeps the base interval.
func TestChainProbeScheduleUnset(t *testing.T) {
	now := time.Unix(1, 0)
	w := &warmer{options: WarmOptions{ProbeInterval: 45 * time.Second, ProbeTimeout: time.Second, ProbeURL: "http://probe.invalid/"}, clock: testWarmClock{now: now}}
	w.proxies = []C.Proxy{testWarmProxy{name: "netivri-plain"}}
	w.probe = func(context.Context, C.Proxy, string) (uint16, error) { return 9, nil }
	w.probeAll(context.Background())
	if got := w.backoff[0].nextDue; !got.IsZero() {
		t.Fatalf("member without Chain probed at %v, want the base interval", got)
	}
}

// A chained member is probed with at least chainedProbeMinTimeout for the
// probe and its confirm; a plain member keeps the configured timeouts.
func TestChainProbeDeadlines(t *testing.T) {
	short := time.Second
	var probeAt, confirmAt time.Time
	probe := func(ctx context.Context, _ C.Proxy, _ string) (uint16, error) {
		deadline, _ := ctx.Deadline()
		if probeAt.IsZero() {
			probeAt = deadline
		} else {
			confirmAt = deadline
		}
		return 0, errChainTestFail
	}
	run := func(chain bool) time.Time {
		w := &warmer{options: WarmOptions{ProbeTimeout: short, ConfirmProbe: true, ConfirmTimeout: short, ProbeURL: "http://probe.invalid/"}, clock: testWarmClock{}}
		if chain {
			w.options.Chain = func(string) bool { return true }
		}
		w.probe = probe
		probeAt, confirmAt = time.Time{}, time.Time{}
		start := time.Now()
		if _, _, err := w.measure(context.Background(), testWarmProxy{name: "netivri-chained"}); !errors.Is(err, errChainTestFail) {
			t.Errorf("measure error = %v, want %v", err, errChainTestFail)
		}
		return start
	}
	start := run(true)
	if got := probeAt.Sub(start); got < chainedProbeMinTimeout-time.Second {
		t.Errorf("chained probe timeout %v, want at least %v", got, chainedProbeMinTimeout)
	}
	if got := confirmAt.Sub(start); got < chainedProbeMinTimeout-time.Second {
		t.Errorf("chained confirm timeout %v, want at least %v", got, chainedProbeMinTimeout)
	}
	start = run(false)
	if got := probeAt.Sub(start); got > 3*short {
		t.Errorf("plain probe timeout %v, want about %v", got, short)
	}
	if got := confirmAt.Sub(start); got > 3*short {
		t.Errorf("plain confirm timeout %v, want about %v", got, short)
	}
}

func TestHopBudgetAt(t *testing.T) {
	now := time.Unix(1, 0)
	cases := []struct {
		name     string
		role     hopPoolRole
		deadline time.Time
		override time.Duration
		want     time.Duration
	}{
		{name: "pre hop without deadline", role: preHopPool, want: preHopBudget},
		{name: "post hop without deadline", role: postHopPool, want: hopNegotiationBudget},
		{name: "pre hop clamped by deadline", role: preHopPool, deadline: now.Add(10 * time.Second), want: 10 * time.Second},
		{name: "post hop clamped by deadline", role: postHopPool, deadline: now.Add(time.Second), want: time.Second},
		{name: "expired deadline", role: preHopPool, deadline: now.Add(-time.Second), want: -time.Second},
		{name: "override caps post hop", role: postHopPool, override: 500 * time.Millisecond, want: 500 * time.Millisecond},
		{name: "override caps pre hop", role: preHopPool, override: 100 * time.Millisecond, want: 100 * time.Millisecond},
		{name: "override above budget is ignored", role: postHopPool, override: 5 * time.Second, want: hopNegotiationBudget},
	}
	for _, tc := range cases {
		old := hopBudgetOverride
		hopBudgetOverride = tc.override
		got := hopBudgetAt(tc.role, now, tc.deadline)
		hopBudgetOverride = old
		if got != tc.want {
			t.Errorf("%s: hopBudgetAt = %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestRouteIsPre(t *testing.T) {
	proxyOnly, err := ProxyMapping("socks5://hop.invalid:1080")
	if err != nil {
		t.Fatalf("ProxyMapping: %v", err)
	}
	o := Options{
		RouteNodes: map[string][]map[string]any{
			"pooled": {{"type": "vless"}, {"type": "vless"}},
			"proxy":  {proxyOnly},
			"plain":  {{"type": "socks5"}},
		},
		RoutePrePool: map[string][]string{"pooled": {"socks5://hop.example:1080"}},
	}
	for key, want := range map[string]bool{"pooled": true, "proxy": true, "plain": false} {
		if got := routeIsPre(o, key, o.RouteNodes[key]); got != want {
			t.Errorf("routeIsPre(%q) = %v, want %v", key, got, want)
		}
	}
}

// A failing dial on a pre-route sticky group rebinds and retries once on the
// next member. With the next scheduled warm probe far away, no probe runs.
func TestStickyPreRouteRetryOnceNoProbe(t *testing.T) {
	now := time.Unix(1, 0)
	w := &warmer{options: WarmOptions{ProbeInterval: 45 * time.Second, ProbeTimeout: time.Second, ProbeURL: "http://probe.invalid/"}, clock: testWarmClock{now: now}}
	w.proxies = []C.Proxy{testWarmProxy{name: "b"}}
	probes := 0
	w.probe = func(context.Context, C.Proxy, string) (uint16, error) {
		probes++
		return 9, nil
	}
	a := &fakeMember{name: "a"}
	b := &fakeMember{name: "b"}
	obs := &recordedObserver{}
	g, table, health := newTestGroup(t, []*fakeMember{a, b}, obs)
	g.preRoute = true

	health.recordProbe("a", true, 100*time.Millisecond)
	w.options.Chain = func(string) bool { return true }
	w.options.OnProbe = func(name string, alive bool, delay time.Duration) {
		health.recordProbe(name, alive, delay)
	}
	// The initial warm probe marks b alive; the next scheduled probe is far
	// away, so the warm loop is not due again.
	w.probeAll(context.Background())
	if probes != 1 {
		t.Fatalf("initial probes = %d, want 1", probes)
	}
	if index, _ := g.choose("alice", "example.com"); index != 1 {
		t.Fatalf("site bound to member %d, want b (1)", index)
	}

	// Two prior dial failures: this failing dial is the third consecutive
	// one, which makes b down and triggers the single retry on a.
	health.recordDial("b", false, 0)
	health.recordDial("b", false, 0)
	b.err = errors.New("refused")

	if _, err := g.DialContext(context.Background(), dialMetadata("alice", "example.com")); err != nil {
		t.Fatalf("retry dial failed: %v", err)
	}
	if a.dials.Load() != 1 {
		t.Fatalf("a dials = %d, want 1 (one retry)", a.dials.Load())
	}
	if b.dials.Load() != 1 {
		t.Fatalf("b dials = %d, want 1", b.dials.Load())
	}
	if table.rebindCount() != 1 {
		t.Fatalf("rebinds = %d, want 1", table.rebindCount())
	}
	w.probeAll(context.Background())
	if probes != 1 {
		t.Fatalf("probes = %d, want 1: the retry must not probe", probes)
	}
	dials := obs.dialSamples()
	if len(dials) != 2 || dials[0].label != "b" || dials[0].ok || dials[1].label != "a" || !dials[1].ok {
		t.Fatalf("observer dials = %+v, want failed b then ok a", dials)
	}
	if got := g.NetivriTCPTimeout(); got != 25*time.Second {
		t.Fatalf("NetivriTCPTimeout = %v, want 25s on a pre route", got)
	}

	plain := &fakeMember{name: "c"}
	pg, _, _ := newTestGroup(t, []*fakeMember{plain}, nil)
	if got := pg.NetivriTCPTimeout(); got != 0 {
		t.Fatalf("plain NetivriTCPTimeout = %v, want 0", got)
	}
}

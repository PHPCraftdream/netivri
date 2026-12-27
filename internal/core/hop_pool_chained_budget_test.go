package core

import (
	"context"
	"testing"
	"time"
)

func TestPrepareUsesMarksPreBackedPostUses(t *testing.T) {
	proxyNode, err := ProxyMapping("socks5://p.invalid:1080")
	if err != nil {
		t.Fatalf("ProxyMapping failed: %v", err)
	}
	o := Options{
		RouteNodes: map[string][]map[string]any{"r": {{}, proxyNode, {}}},
		NodePrePool: map[string][][]string{
			"r": {{"socks5://pre.invalid:1080"}, nil, nil},
		},
		NodePostPool: map[string][][]string{
			"r": {
				{"socks5://a.invalid:1080", "socks5://b.invalid:1080"},
				{"socks5://a.invalid:1080", "socks5://b.invalid:1080"},
				{"socks5://a.invalid:1080", "socks5://b.invalid:1080"},
			},
		},
	}
	m := newHopPoolLifecycle(nil)
	uses := m.prepareUses(o, []routePlan{{key: "r"}}, nil, nil)
	got := map[int]bool{}
	for _, use := range uses {
		if use.role != postHopPool {
			if !use.preBacked {
				t.Fatalf("pre use node %d was not marked pre-backed", use.node)
			}
			continue
		}
		got[use.node] = use.preBacked
	}
	if !got[0] || !got[1] || got[2] {
		t.Fatalf("post pre-backed flags per node = %v, want 0:true 1:true 2:false", got)
	}
}

func TestRevivalBudgetChainedGetsFullLease(t *testing.T) {
	for _, tc := range []struct {
		configured time.Duration
		chained    bool
		want       time.Duration
	}{
		{defaultProbeTimeout, true, 20 * time.Second},
		{defaultProbeTimeout, false, defaultProbeTimeout},
		{0, false, 20 * time.Second},
		{25 * time.Second, true, 20 * time.Second},
	} {
		if got := revivalBudget(tc.configured, tc.chained); got != tc.want {
			t.Fatalf("revivalBudget(%v, %v) = %v, want %v", tc.configured, tc.chained, got, tc.want)
		}
	}
}

func TestNativeProbeHopCarriesPreBackedFlag(t *testing.T) {
	chained := hopProbeTarget{role: postHopPool, key: "k", preBacked: true, uri: "socks5://127.0.0.1:1080"}
	hop, ok := nativeProbeHop(chained, time.Now)
	if !ok {
		t.Fatal("nativeProbeHop rejected a usable URI")
	}
	if !hop.preBacked {
		t.Fatal("pre-backed post target lost its flag")
	}
	plain := chained
	plain.preBacked = false
	hop, ok = nativeProbeHop(plain, time.Now)
	if !ok {
		t.Fatal("nativeProbeHop rejected a usable URI")
	}
	if hop.preBacked {
		t.Fatal("post-only target was marked pre-backed")
	}
}

func TestChainedEvidenceWindowCoversIdleCadencePlusSlack(t *testing.T) {
	custom := 7 * time.Second
	if got := chainedEvidenceWindow(&WarmOptions{ProbeInterval: custom}); got != idleProbeFactor*custom+trafficAliveFor {
		t.Fatalf("chainedEvidenceWindow(custom) = %v, want %v", got, idleProbeFactor*custom+trafficAliveFor)
	}
	if got := chainedEvidenceWindow(nil); got != idleProbeFactor*defaultProbeInterval+trafficAliveFor {
		t.Fatalf("chainedEvidenceWindow(nil) = %v, want the default-cadence window", got)
	}
	if got := chainedEvidenceWindow(&WarmOptions{ProbeInterval: -1}); got != idleProbeFactor*defaultProbeInterval+trafficAliveFor {
		t.Fatalf("chainedEvidenceWindow(invalid) = %v, want the default-cadence window", got)
	}
}

// TestPrepareUsesPropagatesEvidenceWindow checks the per-target duration:
// a pre-backed post use carries the chained window, a post-only one zero.
func TestPrepareUsesPropagatesEvidenceWindow(t *testing.T) {
	proxyNode, err := ProxyMapping("socks5://p.invalid:1080")
	if err != nil {
		t.Fatalf("ProxyMapping failed: %v", err)
	}
	o := Options{
		RouteNodes: map[string][]map[string]any{"r": {proxyNode, {}}},
		NodePrePool: map[string][][]string{
			"r": {{"socks5://pre.invalid:1080"}, nil},
		},
		NodePostPool: map[string][][]string{
			"r": {
				{"socks5://a.invalid:1080", "socks5://b.invalid:1080"},
				{"socks5://a.invalid:1080", "socks5://b.invalid:1080"},
			},
		},
		Warm: &WarmOptions{ProbeInterval: time.Minute},
	}
	m := newHopPoolLifecycle(nil)
	uses := m.prepareUses(o, []routePlan{{key: "r"}}, nil, nil)
	want := idleProbeFactor*time.Minute + trafficAliveFor
	seen := map[bool]bool{}
	for _, use := range uses {
		if use == nil {
			t.Fatal("prepareUses produced a nil use")
		}
		if use.role != postHopPool {
			continue
		}
		if use.preBacked && use.evidenceFor != want {
			t.Fatalf("pre-backed post use node %d evidence window = %v, want %v", use.node, use.evidenceFor, want)
		}
		if !use.preBacked && use.evidenceFor != 0 {
			t.Fatalf("post-only use node %d evidence window = %v, want zero", use.node, use.evidenceFor)
		}
		seen[use.preBacked] = true
	}
	if _, ok := seen[true]; !ok {
		t.Fatal("no pre-backed post use was prepared")
	}
	if _, ok := seen[false]; !ok {
		t.Fatal("no post-only post use was prepared")
	}
	target := hopProbeTarget{role: postHopPool, key: "k", uri: "socks5://127.0.0.1:1080", evidenceFor: want}
	hop, ok := nativeProbeHop(target, time.Now)
	if !ok || hop.evidenceFor != want {
		t.Fatalf("nativeProbeHop lost the evidence window: ok=%v window=%v", ok, hop.evidenceFor)
	}
}

// TestRecentNodeEvidenceForBoundedByWindow uses a fixed clock: a pre-backed
// window covers the whole idle cadence, stays bounded past it, and a plain
// 60s window and a down carrier are unchanged.
func TestRecentNodeEvidenceForBoundedByWindow(t *testing.T) {
	last := time.Unix(1000, 0)
	window := idleProbeFactor*defaultProbeInterval + trafficAliveFor
	health := &nodeHealth{lastOK: last}
	at := func(d time.Duration) time.Time { return last.Add(d) }

	if !recentNodeEvidenceFor(health, at(4*defaultProbeInterval+30*time.Second), window) {
		t.Fatal("pre-backed evidence expired inside the 4x interval window")
	}
	if recentNodeEvidenceFor(health, at(window+time.Second), window) {
		t.Fatal("pre-backed evidence survived past its window")
	}
	if recentNodeEvidenceFor(health, at(30*time.Second), trafficAliveFor) != recentNodeEvidenceFor(health, at(30*time.Second), 0) || !recentNodeEvidenceFor(health, at(30*time.Second), 0) {
		t.Fatal("plain 60s window changed semantics")
	}
	if recentNodeEvidenceFor(health, at(61*time.Second), trafficAliveFor) {
		t.Fatal("plain window was extended past trafficAliveFor")
	}
	down := &nodeHealth{lastOK: last}
	down.downFlag.Store(true)
	if recentNodeEvidenceFor(down, at(time.Second), window) {
		t.Fatal("a down carrier counted as evidence with an extended window")
	}
}

// TestAvailableProbeTargetPreBackedSurvivesIdleGap uses a fixed clock: at
// 100s after the last carrier evidence a plain post target is stale, while a
// pre-backed one within its extended window is still available.
func TestAvailableProbeTargetPreBackedSurvivesIdleGap(t *testing.T) {
	last := time.Unix(1000, 0)
	now := last.Add(100 * time.Second)
	window := idleProbeFactor*defaultProbeInterval + trafficAliveFor
	base := hopProbeTarget{
		role: postHopPool, uri: "socks5://post.invalid:1080",
		nodeAddress: "127.0.0.1:2", carrierMember: &fakeMember{name: "node"},
		carrier: &nodeHealth{lastOK: last},
	}
	plain := base
	preBacked := base
	preBacked.preBacked, preBacked.evidenceFor = true, window

	if _, ok := availableProbeTarget([]hopProbeTarget{plain}, now); ok {
		t.Fatal("plain post target stayed available past the 60s evidence window")
	}
	got, ok := availableProbeTarget([]hopProbeTarget{preBacked}, now)
	if !ok || got.key != preBacked.key {
		t.Fatalf("pre-backed post target was not available inside its extended window: key=%q available=%v", got.key, ok)
	}
}

// TestPostNegotiationEndRenewsOnlyPreBacked checks the deterministic budget
// renewal after a carrier: post-only keeps its deadline, pre-backed post gets
// a fresh one measured from after the carrier returned.
func TestPostNegotiationEndRenewsOnlyPreBacked(t *testing.T) {
	hopBudgetOverride = 500 * time.Millisecond
	defer func() { hopBudgetOverride = 0 }()
	original := time.Now().Add(time.Hour)

	postOnly := &mihomoPoolHop{key: "k", role: postHopPool, now: time.Now}
	if got := postOnly.postNegotiationEnd(context.Background(), original); !got.Equal(original) {
		t.Fatalf("post-only deadline changed: %v, want %v", got, original)
	}

	preBacked := &mihomoPoolHop{key: "k", role: postHopPool, preBacked: true, now: time.Now}
	before := time.Now()
	got := preBacked.postNegotiationEnd(context.Background(), original)
	after := time.Now()
	if min, max := before.Add(500*time.Millisecond), after.Add(500*time.Millisecond); got.Before(min) || got.After(max) {
		t.Fatalf("pre-backed deadline %v outside renewed budget bounds [%v, %v]", got, min, max)
	}
}

package core

import (
	"strconv"
	"testing"
	"time"
)

// A node that takes every connection and carries nothing (a whitelist exit
// that is cut off): its dials succeed and cost next to nothing, its probes
// fail. It must never win a binding over nodes a probe has confirmed, before
// or after the second failed probe takes it down.
func silentNodeGroup(t *testing.T) (*stickyGroup, *healthTable) {
	t.Helper()
	g, _, health := newTestGroup(t, []*fakeMember{{name: "silent"}, {name: "good1"}, {name: "good2"}}, nil)
	health.recordProbe("good1", true, 115*time.Millisecond)
	health.recordProbe("good2", true, 140*time.Millisecond)
	for range 50 {
		health.recordDial("silent", true, time.Millisecond)
	}
	return g, health
}

func chooseSites(t *testing.T, g *stickyGroup, count int) map[int]int {
	t.Helper()
	got := map[int]int{}
	for i := range count {
		member, _ := g.choose("alice", "site"+strconv.Itoa(i)+".example")
		got[member]++
	}
	return got
}

func TestSilentNodeWithOnlyDialsNeverWinsASite(t *testing.T) {
	g, health := silentNodeGroup(t)
	health.recordProbe("silent", false, 0) // one failed probe: not down yet
	if health.down("silent") {
		t.Fatal("setup: one failed probe took the node down")
	}
	if got := chooseSites(t, g, 60); got[0] != 0 {
		t.Fatalf("the silent node got %d of 60 sites before it was down: %v", got[0], got)
	}
	health.recordDial("silent", true, time.Millisecond) // the dials go on
	health.recordProbe("silent", false, 0)
	if !health.down("silent") {
		t.Fatal("two failed probes with dials between them did not take the silent node down")
	}
	if got := chooseSites(t, g, 60); got[0] != 0 {
		t.Fatalf("the silent node got %d of 60 sites once it was down: %v", got[0], got)
	}
}

// Right after a start nothing has been probed yet: the node that happens to be
// dialed first must not become the only known member and take every site.
func TestFirstDialedNodeDoesNotTakeEverySiteBeforeAnyProbe(t *testing.T) {
	g, _, health := newTestGroup(t, []*fakeMember{{name: "a"}, {name: "b"}, {name: "c"}}, nil)
	for range 50 {
		health.recordDial("a", true, time.Millisecond)
	}
	got := chooseSites(t, g, 60)
	if got[0] == 60 {
		t.Fatalf("every site went to the node that was dialed first: %v", got)
	}
}

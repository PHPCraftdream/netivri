package core

import (
	"context"
	"testing"
	"time"

	C "github.com/metacubex/mihomo/constant"
)

// A node that takes every connection and carries nothing (a whitelist exit that
// is cut off): its dials succeed and keep its failed probes from counting. The
// connections that sent data and got nothing back are the evidence that it is
// down.

func TestSilentConnectionsOfTwoSitesBringANodeDownWhateverItsDialsDo(t *testing.T) {
	var h nodeHealth
	for range 3 {
		h.recordDial(true, time.Millisecond)
		h.noteSilentEnd("a.example")
	}
	if h.Down() {
		t.Fatal("three silent connections of one site brought the node down")
	}
	h.recordDial(true, time.Millisecond)
	h.noteSilentEnd("b.example")
	if !h.Down() {
		t.Fatal("silent connections of two sites, with dials between them, did not bring the node down")
	}
}

func TestSilentRunIsClearedByAProbeAnswerOrByData(t *testing.T) {
	tests := map[string]func(table *healthTable, clock *fakeClockNow){
		"probe": func(table *healthTable, _ *fakeClockNow) { table.recordProbe("a", true, time.Millisecond) },
		"data": func(table *healthTable, clock *fakeClockNow) {
			table.noteTraffic("a")
			clock.advance(trafficAliveFor + time.Second) // the data no longer vouches
		},
	}
	for name, reset := range tests {
		t.Run(name, func(t *testing.T) {
			table, clock, _ := trafficHealth(t)
			h := table.health("a")
			h.noteSilentEnd("x.example")
			h.noteSilentEnd("y.example")
			reset(table, clock)
			h.noteSilentEnd("z.example")
			if table.down("a") {
				t.Fatal("the run of silent connections was not cleared: one more brought the node down")
			}
		})
	}
}

func TestSilentConnectionsDoNotCountWhileDataFlows(t *testing.T) {
	table, clock, _ := trafficHealth(t)
	h := table.health("a")
	h.noteTraffic()
	for _, site := range []string{"a", "b", "c", "d", "e"} {
		clock.advance(time.Second)
		h.noteSilentEnd(site + ".example")
	}
	if table.down("a") {
		t.Fatal("a node that moves data went down on silent connections")
	}
	clock.advance(trafficAliveFor)
	for _, site := range []string{"f", "g", "h"} {
		h.noteSilentEnd(site + ".example")
	}
	if !table.down("a") {
		t.Fatal("silent connections after the data stopped did not bring the node down")
	}
}

func TestNodeEventOfSilentConnectionsNamesTheLastRealAnswer(t *testing.T) {
	table, clock, events := eventTable("p/a")
	table.recordProbe("p/a", true, 20*time.Millisecond)
	clock.advance(3 * time.Minute)
	h := table.health("p/a")
	for _, site := range []string{"x.example", "y.example", "z.example"} {
		table.recordDial("p/a", true, time.Millisecond) // dials are not an answer
		clock.advance(time.Second)
		h.noteSilentEnd(site)
	}
	got := events()
	want := NodeEvent{Label: "p/a", Down: true, Reason: "3 connections without an answer", SinceOK: 3*time.Minute + 3*time.Second}
	if len(got) != 1 || got[0] != want {
		t.Fatalf("events = %+v, want %+v", got, want)
	}
}

func TestNodeEventOfSilentConnectionsOfANodeThatNeverAnswered(t *testing.T) {
	table, _, events := eventTable("p/a")
	h := table.health("p/a")
	for _, site := range []string{"x.example", "y.example", "z.example"} {
		table.recordDial("p/a", true, time.Millisecond)
		h.noteSilentEnd(site)
	}
	got := events()
	if len(got) != 1 || !got[0].NeverOK || got[0].SinceOK != 0 || got[0].Reason != "3 connections without an answer" {
		t.Fatalf("events = %+v, want one down that never answered a probe or with data", got)
	}
}

// silentNodeGroup is a group of two tiers whose first node takes connections
// and never answers them: its connections time out on the first read.
func silentNodeGroup(t *testing.T) (*stickyGroup, *healthTable, *fakeClockNow, *eventSink) {
	t.Helper()
	g, health, clock, sink := blockGroup(t, []int{0, 1})
	fakeMemberAt(t, g, 0).conn = func() C.Conn { return &scriptConn{readErr: timeoutErr{}} }
	return g, health, clock, sink
}

// openSent opens connections of alice to the hosts and sends data on each.
func openSent(t *testing.T, g *stickyGroup, hosts ...string) []C.Conn {
	t.Helper()
	conns := make([]C.Conn, 0, len(hosts))
	for _, host := range hosts {
		conn, err := g.DialContext(context.Background(), dialMetadata("alice", host))
		if err != nil {
			t.Fatal(err)
		}
		_, _ = conn.Write([]byte("hello"))
		conns = append(conns, conn)
	}
	return conns
}

// endSilent reads each connection (it times out) and closes it.
func endSilent(conns ...C.Conn) {
	for _, conn := range conns {
		_, _ = conn.Read(make([]byte, 8))
		_ = conn.Close()
	}
}

// The incident: after a start every connection went through a node that took
// them all and answered none, its dials succeeded and each one cleared its
// failed probes, so it was never down and every site stayed on it.
func TestNodeThatTakesConnectionsAndCarriesNothingGoesDown(t *testing.T) {
	g, health, clock, sink := silentNodeGroup(t)
	conns := openSent(t, g, "s1.example", "s2.example", "s3.example")
	clock.advance(10 * time.Second)
	health.recordDial("n0", true, time.Millisecond) // another connection dials: it connects
	health.recordProbe("n0", false, 0)              // a probe fails; the next dial would clear it
	health.recordDial("n0", true, time.Millisecond)
	if health.down("n0") {
		t.Fatal("setup: the node is down before any connection ended")
	}
	for i, conn := range conns {
		endSilent(conn)
		if want := i == len(conns)-1; health.down("n0") != want {
			t.Fatalf("down = %v after %d silent connections ended, want %v", health.down("n0"), i+1, want)
		}
	}
	for _, host := range []string{"s1.example", "s2.example", "fresh.example"} {
		if got := chosen(t, g, host); got != 1 {
			t.Fatalf("%s chose %d once the silent node was down, want the next tier 1", host, got)
		}
	}
	ended := ofKind(sink, ConnStreamEnded)
	if len(ended) != len(conns) {
		t.Fatalf("%d stream-ended events, want %d", len(ended), len(conns))
	}
	for _, ev := range ended {
		if ev.Why != "timeout" || ev.Up != 5 || ev.Down != 0 || ev.Label != "n0" {
			t.Fatalf("stream-ended event = %+v, want a timeout with 5 bytes up, none down, via n0", ev)
		}
	}
}

// One answered connection is proof that the node carries data: the silent ones
// before it are forgotten, and the node is not down after one more.
func TestAnAnsweredConnectionEndsTheRunOfSilentOnes(t *testing.T) {
	g, health, clock, _ := silentNodeGroup(t)
	answer := false
	member := fakeMemberAt(t, g, 0)
	member.conn = func() C.Conn {
		if answer {
			return &scriptConn{}
		}
		return &scriptConn{readErr: timeoutErr{}}
	}
	first := openSent(t, g, "s1.example", "s2.example")
	clock.advance(10 * time.Second)
	health.recordDial("n0", true, time.Millisecond)
	endSilent(first...)
	if health.down("n0") {
		t.Fatal("setup: two silent connections brought the node down")
	}

	answer = true
	endSilent(openSent(t, g, "ok.example")...)
	clock.advance(trafficAliveFor + 10*time.Second) // the data no longer vouches

	answer = false
	late := openSent(t, g, "s3.example")
	clock.advance(10 * time.Second)
	health.recordDial("n0", true, time.Millisecond)
	endSilent(late...)
	if health.down("n0") {
		t.Fatal("the silent connections before an answered one were still counted")
	}
}

// A client that leaves after a second or two did not wait for an answer.
func TestConnectionsOfClientsThatLeftEarlyDoNotBringANodeDown(t *testing.T) {
	g, health, clock, _ := silentNodeGroup(t)
	conns := openSent(t, g, "s1.example", "s2.example", "s3.example", "s4.example")
	clock.advance(silentRatioMinLife - time.Millisecond)
	health.recordDial("n0", true, time.Millisecond)
	endSilent(conns...)
	if health.down("n0") {
		t.Fatal("connections that lived under the shortest wait brought the node down")
	}
}

// The boundary of the rule: only a connection that sent data and got nothing
// back counts. One whose first write failed (no byte went up) does not.
func TestConnectionsWithNoBytesUpDoNotBringANodeDown(t *testing.T) {
	g, health, clock, _ := blockGroup(t, []int{0, 1})
	fakeMemberAt(t, g, 0).conn = func() C.Conn {
		return &scriptConn{readErr: timeoutErr{}, writeErr: timeoutErr{}}
	}
	conns := openSent(t, g, "s1.example", "s2.example", "s3.example", "s4.example")
	clock.advance(10 * time.Second)
	health.recordDial("n0", true, time.Millisecond)
	endSilent(conns...)
	if health.down("n0") {
		t.Fatal("connections with no bytes up brought the node down")
	}
}

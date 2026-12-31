package main

import (
	"context"
	"time"

	"github.com/PHPCraftdream/netivri/internal/core"
)

const (
	// wakeCheckEvery is how often the connections are looked at after a wake-up.
	wakeCheckEvery = time.Second
	// wakeSilentFor is how long after a wake-up silent connections are looked for.
	wakeSilentFor = 30 * time.Second
	// silentAfter is how long a connection may wait for an answer after a
	// wake-up before it counts as dead: the TCP keepalive needs minutes.
	silentAfter = 5 * time.Second
	// silentMaxUp spares a long upload, which hears nothing back for a while.
	silentMaxUp = 16 << 10
	// wakeProbeEvery is how often the nodes are probed again while all of them
	// are down, for wakeGrace after a wake-up: the network comes back later
	// than the computer wakes.
	wakeProbeEvery = 5 * time.Second
)

type connMark struct {
	up, down int64
	asked    time.Time // when it was first seen sending since the wake-up
}

// silentConns finds the connections that a sleep killed: they send and hear
// nothing. One that has answered is not looked at again.
type silentConns struct {
	marks map[string]connMark
	seen  map[string]bool
}

func newSilentConns() *silentConns {
	return &silentConns{marks: map[string]connMark{}, seen: map[string]bool{}}
}

// add starts looking at the connections open now.
func (s *silentConns) add(conns []core.Connection) {
	for _, c := range conns {
		if c.Network != "tcp" || s.seen[c.ID] {
			continue
		}
		s.seen[c.ID] = true
		s.marks[c.ID] = connMark{up: c.Upload, down: c.Download}
	}
}

// dead returns the ids of the connections that waited too long.
func (s *silentConns) dead(now time.Time, conns []core.Connection) map[string]bool {
	out := map[string]bool{}
	for _, c := range conns {
		m, ok := s.marks[c.ID]
		switch {
		case !ok || c.Upload == m.up && c.Download == m.down:
		case c.Download != m.down || c.Upload-m.up > silentMaxUp:
			delete(s.marks, c.ID)
		case m.asked.IsZero():
			m.asked = now
			s.marks[c.ID] = m
		case now.Sub(m.asked) >= silentAfter:
			delete(s.marks, c.ID)
			out[c.ID] = true
		}
	}
	return out
}

// wake is told that the device woke up or, with newNetwork, that it is on
// another network: the nodes are probed at once. On another network no open
// connection can go on, so all are closed, and the clients connect again
// instead of waiting; otherwise only those that stop answering are (see
// wakeLoop). It returns how many it closed at once.
func (l *liveAngel) wake(newNetwork bool) int {
	l.mu.Lock()
	inst := l.inst
	l.mu.Unlock()
	if inst == nil {
		return 0
	}
	closed := 0
	if newNetwork {
		if n, ok := inst.(interface{ NetworkChanged() }); ok {
			n.NetworkChanged()
		}
		if k, ok := inst.(connectionKeeper); ok {
			closed = k.CloseConnections(func(core.Connection) bool { return true })
		}
		l.logf("the network changed: probing the nodes again at once, closed %d connections", closed)
	}
	inst.ProbeNow()
	l.noteWake()
	return closed
}

// noteWake starts a round of wakeLoop, or prolongs the one that runs.
func (l *liveAngel) noteWake() {
	select {
	case l.wakes <- struct{}{}:
	default:
	}
}

// wakeLoop watches the connections and the nodes for a while after each
// wake-up, until ctx ends.
func (l *liveAngel) wakeLoop(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-l.wakes:
			l.watchWake(ctx)
		}
	}
}

func (l *liveAngel) watchWake(ctx context.Context) {
	t := time.NewTicker(wakeCheckEvery)
	defer t.Stop()
	r := newWakeRound(time.Now(), l.currentInstance())
	for {
		select {
		case <-ctx.Done():
			return
		case <-l.wakes:
			r.prolong(time.Now(), l.currentInstance())
		case <-t.C:
			closed, more := r.step(time.Now(), l.currentInstance())
			if closed > 0 {
				l.logf("closed %d connections that stopped answering while the computer slept", closed)
			}
			if !more {
				return
			}
		}
	}
}

func (l *liveAngel) currentInstance() coreInstance {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.inst
}

// wakeRound is what wakeLoop does after one wake-up; the time is given to it.
type wakeRound struct {
	conns       *silentConns
	silentUntil time.Time
	probeUntil  time.Time
	nextProbe   time.Time
}

func newWakeRound(now time.Time, inst coreInstance) *wakeRound {
	r := &wakeRound{conns: newSilentConns()}
	r.prolong(now, inst)
	return r
}

func (r *wakeRound) prolong(now time.Time, inst coreInstance) {
	r.silentUntil, r.probeUntil = now.Add(wakeSilentFor), now.Add(wakeGrace)
	r.nextProbe = now.Add(wakeProbeEvery)
	if k, ok := inst.(connectionKeeper); ok {
		r.conns.add(k.Connections())
	}
}

// step does what is due and reports how many connections it closed and
// whether there is anything left to wait for.
func (r *wakeRound) step(now time.Time, inst coreInstance) (closed int, more bool) {
	if inst == nil {
		return 0, now.Before(r.silentUntil)
	}
	if k, ok := inst.(connectionKeeper); ok && now.Before(r.silentUntil) {
		if dead := r.conns.dead(now, k.Connections()); len(dead) > 0 {
			closed = k.CloseConnections(func(c core.Connection) bool { return dead[c.ID] })
		}
	}
	allDown := everyNodeDown(inst)
	if allDown && now.Before(r.probeUntil) && !now.Before(r.nextProbe) {
		r.nextProbe = now.Add(wakeProbeEvery)
		inst.ProbeNow()
	}
	return closed, now.Before(r.silentUntil) || allDown && now.Before(r.probeUntil)
}

func everyNodeDown(inst coreInstance) bool {
	ws, ok := inst.WarmStats()
	if !ok || len(ws.Nodes) == 0 {
		return false
	}
	for _, n := range ws.Nodes {
		if !n.Down {
			return false
		}
	}
	return true
}

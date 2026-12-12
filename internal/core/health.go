package core

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	// EWMA smoothing factors and the down rule from docs/design/node-stats.md.
	probeEWMAAlpha = 0.3
	dialEWMAAlpha  = 0.2
	healthRingSize = 32

	downProbeFailures = 2
	downDialFailures  = 3
	// downDialSites is how many different sites the failed dials of a node
	// must span: one unreachable destination (three connections of a browser
	// to a dead site) is not the node's fault. A run that never reaches a
	// second site still brings the node down after downDialFailuresOneSite
	// failed dials: a dead node used for one site only must fail over too.
	downDialSites           = 2
	downDialFailuresOneSite = 10

	// downSilentEnds is how many connections of at least downDialSites
	// different sites must end after sending data and getting nothing back,
	// with no data back through the node and no probe answer in between, to
	// bring the node down. A dial only shows that the server takes
	// connections: a node can take every one and carry nothing, and then its
	// dials go on succeeding and keep its failed probes from counting.
	downSilentEnds = 3

	// trafficAliveFor is how long data coming back through a node counts as
	// proof that it is alive: a failed probe within that time is not counted
	// toward the down rule (a busy node can answer a probe slowly).
	trafficAliveFor = 60 * time.Second

	// minThroughputWindow is the window size from which the throughput EWMA
	// is fed (windows of at least 64 KiB).
	minThroughputWindow = 64 << 10
	throughputEWMAAlpha = 0.2
)

// healthScore implements the score formula of the design: lower is better.
// delay in ms, failRate in [0,1], throughput in MiB/s clamped to 20.
func healthScore(delayMS, failRate, throughputMiBps float64) float64 {
	if throughputMiBps < 0 {
		throughputMiBps = 0
	}
	if throughputMiBps > 20 {
		throughputMiBps = 20
	}
	return delayMS * (1 + 4*failRate) / (1 + throughputMiBps/20)
}

func ewma(old, value, alpha float64) float64 {
	return alpha*value + (1-alpha)*old
}

// nodeHealth is the per-node health record of the sticky group. Each record
// has its own mutex: the dial hot path only takes the locks of the nodes it
// touches, never a table-wide lock. downFlag is recomputed after every
// counter update, so "is this node down" is one lock-free atomic load.
type nodeHealth struct {
	mu       sync.Mutex
	downFlag atomic.Bool

	// hedgeUnits is the hedge budget in 1/10-token units; see hedge.go.
	hedgeUnits atomic.Int64

	probeEWMS     float64 // ms
	dialEWMS      float64 // ms
	throughput    float64 // MiB/s, EWMA over windows of >= 64 KiB
	hasProbe      bool
	hasDial       bool
	hasThroughput bool

	ring    [healthRingSize]bool // last outcomes, probes and dials
	ringLen int
	ringPos int

	consProbeFail int
	consDialFail  int
	// dialSites is how many different sites the current run of failed dials
	// spans (0, 1 or downDialSites for two or more, or an unknown site);
	// dialSite is the first of them; dialFail the kind of the latest error.
	dialSites int
	dialSite  string
	dialFail  string
	// consSilent is the run of connections that sent data and got nothing back;
	// silentSites and silentSite are dialSites and dialSite for that run.
	consSilent  int
	silentSites int
	silentSite  string

	// lastOK is the last successful probe or dial, lastProbeOK the last
	// successful probe, downSince the moment the node went down (zero while up)
	// and probeFail the kind of the latest probe error: they feed the
	// NodeEvent. A down caused by silent connections names the last probe or
	// data that answered, not lastOK: the dials of such a node go on
	// succeeding.
	lastOK      time.Time
	lastProbeOK time.Time
	downSince   time.Time
	// lastTraffic is when data last came back through the node on an open
	// connection, unix nanoseconds; see trafficAliveFor.
	lastTraffic atomic.Int64
	// upSince is when the node was registered or last came back, unix
	// nanoseconds; with the down flag it tells how long the node has been up.
	upSince   atomic.Int64
	probeFail string

	// label and notify report a change of the down state; notify may be nil.
	// now is the clock (nil means time.Now).
	label  string
	notify func(NodeEvent)
	now    func() time.Time
}

// NodeEvent is one change of a route node's down state, for Options.OnNodeHealth.
type NodeEvent struct {
	Label string
	// Down is true when the node just went down, false when it is back.
	Down bool
	// Reason (Down only) names what tripped it, such as "2 probe failures
	// (timeout)" or "3 dial failures". It never holds an address.
	Reason string
	// SinceOK (Down only) is how long ago the node last answered; 0 if never.
	SinceOK time.Duration
	// NeverOK (Down only) is true when no probe or dial of the node has ever
	// succeeded: it did not go down, it never came up.
	NeverOK bool
	// Downtime (back only) is how long the node was down; 0 if unknown.
	Downtime time.Duration
}

func (h *nodeHealth) clock() time.Time {
	if h.now != nil {
		return h.now()
	}
	return time.Now()
}

// recomputeDown refreshes the atomic flag and reports whether it changed; the
// caller holds h.mu.
func (h *nodeHealth) recomputeDown() bool {
	down := h.consProbeFail >= downProbeFailures || h.consDialFail >= downDialFailuresOneSite || (h.consDialFail >= downDialFailures && h.dialSites >= downDialSites) || h.silentDown()
	changed := h.downFlag.Swap(down) != down
	if changed && down {
		h.downSince = h.clock()
	}
	if changed && !down {
		h.upSince.Store(h.clock().UnixNano())
	}
	return changed
}

// silentDown reports whether the run of silent connections is long enough and
// spans enough sites to bring the node down; the caller holds h.mu.
func (h *nodeHealth) silentDown() bool {
	return h.consSilent >= downSilentEnds && h.silentSites >= downDialSites
}

// clearSilent forgets the run of silent connections; the caller holds h.mu.
func (h *nodeHealth) clearSilent() {
	h.consSilent, h.silentSites, h.silentSite = 0, 0, ""
}

// lastAnswerLocked is when the node last answered with something that carries
// data: a probe, or data coming back on a connection; zero if never. The
// caller holds h.mu.
func (h *nodeHealth) lastAnswerLocked() time.Time {
	last := h.lastProbeOK
	if ns := h.lastTraffic.Load(); ns != 0 {
		if at := time.Unix(0, ns); at.After(last) {
			last = at
		}
	}
	return last
}

// eventLocked describes the change recomputeDown just reported; the caller
// holds h.mu. A node that is back forgets when it went down.
func (h *nodeHealth) eventLocked() NodeEvent {
	now := h.clock()
	ev := NodeEvent{Label: h.label, Down: h.downFlag.Load()}
	if ev.Down {
		switch {
		case h.consProbeFail >= downProbeFailures && h.probeFail != "":
			ev.Reason = fmt.Sprintf("%d probe failures (%s)", h.consProbeFail, h.probeFail)
		case h.consProbeFail >= downProbeFailures:
			ev.Reason = fmt.Sprintf("%d probe failures", h.consProbeFail)
		case h.silentDown():
			ev.Reason = fmt.Sprintf("%d connections without an answer", h.consSilent)
		case h.dialFail != "":
			ev.Reason = fmt.Sprintf("%d dial failures (%s)", h.consDialFail, h.dialFail)
		default:
			ev.Reason = fmt.Sprintf("%d dial failures", h.consDialFail)
		}
		lastOK := h.lastOK
		if h.consProbeFail < downProbeFailures && h.silentDown() {
			lastOK = h.lastAnswerLocked()
		}
		if lastOK.IsZero() {
			ev.NeverOK = true
		} else {
			ev.SinceOK = now.Sub(lastOK)
		}
		return ev
	}
	if !h.downSince.IsZero() {
		ev.Downtime = now.Sub(h.downSince)
	}
	h.downSince = time.Time{}
	return ev
}

// announce tells the owner of the table that the node went down or came back.
// It runs after h.mu is released, so a slow listener never holds the lock.
func (h *nodeHealth) announce(changed bool, ev NodeEvent) {
	if changed && h.notify != nil {
		h.notify(ev)
	}
}

// stableFor reports whether the node is not down and has been up for at least
// d at nowNs (unix nanoseconds). Lock-free: two atomic loads.
func (h *nodeHealth) stableFor(nowNs int64, d time.Duration) bool {
	return h != nil && !h.downFlag.Load() && nowNs-h.upSince.Load() >= int64(d)
}

// noteProbeError remembers the kind of the latest probe error, so the next
// down event can name it.
func (h *nodeHealth) noteProbeError(kind string) {
	h.mu.Lock()
	h.probeFail = kind
	h.mu.Unlock()
}

// probeFailKind names a probe or dial error in a few words, without any address. A
// cause it does not know is "error: " and a scrubbed excerpt of the message.
func probeFailKind(err error) string {
	msg := strings.ToLower(err.Error())
	kind := probeFailKindOfDial(err, msg)
	if kind == "" {
		kind = probeFailKindOfLink(err, msg)
	}
	if kind != "" {
		return kind
	}
	if text := scrubError(msg); text != "" {
		return "error: " + text
	}
	return "error"
}

// probeFailKindOfDial names the timeout, auth and refusal causes; "" when none
// matches. The cases are checked in order, as one switch.
func probeFailKindOfDial(err error, msg string) string {
	var netErr net.Error
	switch {
	case errors.Is(err, context.DeadlineExceeded) || (errors.As(err, &netErr) && netErr.Timeout()) || strings.Contains(msg, "timeout") ||
		strings.Contains(msg, "deadline exceeded") || strings.Contains(msg, "did not properly respond") || strings.Contains(msg, "failed to respond"):
		return "timeout"
	case strings.Contains(msg, "need auth") || strings.Contains(msg, "rejected username") || strings.Contains(msg, "auth failed") ||
		strings.Contains(msg, "proxy authentication"):
		// A proxy (an HTTP or SOCKS5 hop, or the node) did not take the credentials.
		return "proxy auth failed"
	case strings.Contains(msg, "not allowed by proxy") || strings.Contains(msg, "forbidden") || strings.Contains(msg, "bad gateway") ||
		strings.Contains(msg, "err code"):
		// A proxy answered but would not connect to the destination.
		return "proxy refused"
	case strings.Contains(msg, "refused"):
		return "connection refused"
	}
	return ""
}

// probeFailKindOfLink names the broken-link causes; "" when none matches.
func probeFailKindOfLink(err error, msg string) string {
	switch {
	case strings.Contains(msg, "reset") || strings.Contains(msg, "forcibly closed") || strings.Contains(msg, "broken pipe"):
		return "connection reset"
	case strings.Contains(msg, "no such host") || strings.Contains(msg, "lookup"):
		return "dns failure"
	case strings.Contains(msg, "unreachable") || strings.Contains(msg, "no route to host") || strings.Contains(msg, "network is down"):
		return "network unreachable"
	case errors.Is(err, io.EOF) || strings.Contains(msg, "eof"):
		return "connection closed"
	case strings.Contains(msg, "tls") || strings.Contains(msg, "handshake") || strings.Contains(msg, "certificate"):
		return "handshake failed"
	}
	return ""
}

const (
	scrubMaxWords = 12
	scrubMaxBytes = 80
	scrubAddr     = "<addr>"
)

// scrubError keeps the plain words of an error message and drops anything
// that could name a host, an address, a port, a path or a credential: a word
// made of anything but lowercase ASCII letters, a short number, "-" and "_" is
// replaced by "<addr>". It is best effort, for a log line, never for matching.
func scrubError(msg string) string {
	var words []string
	for _, tok := range strings.Fields(msg) {
		tok = strings.Trim(tok, ".,;:()\"'")
		if tok == "" {
			continue
		}
		if !plainWord(tok) {
			tok = scrubAddr
		}
		if tok == scrubAddr && len(words) > 0 && words[len(words)-1] == scrubAddr {
			continue
		}
		words = append(words, tok)
		if len(words) == scrubMaxWords {
			break
		}
	}
	out := strings.Join(words, " ")
	if len(out) > scrubMaxBytes {
		out = strings.TrimSpace(out[:scrubMaxBytes])
	}
	return out
}

// plainWord reports whether w is lowercase letters, "-" and "_", or a number of
// at most three digits.
func plainWord(w string) bool {
	digits := 0
	for _, r := range w {
		switch {
		case r >= 'a' && r <= 'z', r == '-', r == '_':
		case r >= '0' && r <= '9':
			digits++
		default:
			return false
		}
	}
	return digits == 0 || (digits == len(w) && digits <= 3)
}

// Down reports whether the node is down: 2 consecutive probe failures or 3
// consecutive dial failures to at least 2 different sites, or 10 to one site,
// or 3 connections of at least 2 sites that sent data and got nothing back.
// A success of EITHER kind clears both the probe and the dial counters, but a
// dial does not clear the silent connections: only a probe answer or data
// coming back does (a node can take every connection and carry nothing).
// Data coming back through the node (noteTraffic) clears the probe counter and
// keeps further probe failures and silent connections from counting for
// trafficAliveFor.
func (h *nodeHealth) Down() bool { return h.downFlag.Load() }

// noteSilentEnd records a connection of site that sent data and got nothing
// back. It does not count while data came back through the node lately: such
// a node carries traffic, and the connection met a destination that does not
// answer.
func (h *nodeHealth) noteSilentEnd(site string) {
	h.mu.Lock()
	changed := false
	if !h.trafficAlive() {
		h.consSilent++
		switch {
		case site == "":
			h.silentSites = downDialSites
		case h.silentSites == 0:
			h.silentSite, h.silentSites = site, 1
		case h.silentSites == 1 && h.silentSite != site:
			h.silentSites = downDialSites
		}
		changed = h.recomputeDown()
	}
	var ev NodeEvent
	if changed {
		ev = h.eventLocked()
	}
	h.mu.Unlock()
	h.announce(changed, ev)
}

// noteTraffic records that data came back through the node on an open
// connection: the node answers, whatever its probes say. It forgets the failed
// probes (so a node that the probes alone declared down is back) and the
// silent connections, but not the failed dials: new connections that cannot be
// made are a separate signal.
func (h *nodeHealth) noteTraffic() {
	h.mu.Lock()
	h.lastTraffic.Store(h.clock().UnixNano())
	h.consProbeFail = 0
	h.probeFail = ""
	h.clearSilent()
	changed := h.recomputeDown()
	var ev NodeEvent
	if changed {
		ev = h.eventLocked()
	}
	h.mu.Unlock()
	h.announce(changed, ev)
}

// trafficAlive reports whether data came back through the node within
// trafficAliveFor; the caller holds h.mu or accepts a racy read.
func (h *nodeHealth) trafficAlive() bool {
	last := h.lastTraffic.Load()
	return last != 0 && h.clock().UnixNano()-last < int64(trafficAliveFor)
}

// lastOKAt is when the node last answered a probe or a dial; zero if never.
func (h *nodeHealth) lastOKAt() time.Time {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.lastOK
}

// idleFor reports whether no data has come back through the node for d.
func (h *nodeHealth) idleFor(d time.Duration) bool {
	last := h.lastTraffic.Load()
	return last == 0 || h.clock().UnixNano()-last >= int64(d)
}

func (h *nodeHealth) recordProbe(alive bool, delay time.Duration) {
	h.mu.Lock()
	changed := h.applyProbe(alive, delay)
	var ev NodeEvent
	if changed {
		ev = h.eventLocked()
	}
	h.mu.Unlock()
	h.announce(changed, ev)
}

// applyProbe is recordProbe under h.mu; it reports a change of the down state.
func (h *nodeHealth) applyProbe(alive bool, delay time.Duration) bool {
	if alive {
		h.consProbeFail = 0
		h.clearDialFailures()
		h.clearSilent()
		h.probeFail = ""
		h.lastOK = h.clock()
		h.lastProbeOK = h.lastOK
		// The first sample initialises the EWMA instead of averaging into 0.
		if !h.hasProbe {
			h.hasProbe = true
			h.probeEWMS = delaySeconds(delay) * 1000
		} else {
			h.probeEWMS = ewma(h.probeEWMS, delaySeconds(delay)*1000, probeEWMAAlpha)
		}
	} else if !h.trafficAlive() {
		h.consProbeFail++
	}
	h.recordOutcome(alive)
	return h.recomputeDown()
}

// clearDialFailures forgets the run of failed dials.
func (h *nodeHealth) clearDialFailures() {
	h.consDialFail, h.dialSites, h.dialSite, h.dialFail = 0, 0, "", ""
}

// noteDialSite adds the site of a failed dial to the run; an unknown site
// ("") counts as a different one.
func (h *nodeHealth) noteDialSite(site string) {
	switch {
	case site == "":
		h.dialSites = downDialSites
	case h.dialSites == 0:
		h.dialSite, h.dialSites = site, 1
	case h.dialSites == 1 && h.dialSite != site:
		h.dialSites = downDialSites
	}
}

func (h *nodeHealth) recordDial(ok bool, took time.Duration) {
	h.recordDialAt(ok, took, "", "")
}

// recordDialAt is recordDial with the site that was dialled and the kind of
// the error of a failed dial (both may be empty).
func (h *nodeHealth) recordDialAt(ok bool, took time.Duration, site, kind string) {
	h.mu.Lock()
	changed := h.applyDial(ok, took, site, kind)
	var ev NodeEvent
	if changed {
		ev = h.eventLocked()
	}
	h.mu.Unlock()
	h.announce(changed, ev)
}

// applyDial is recordDial under h.mu; it reports a change of the down state.
func (h *nodeHealth) applyDial(ok bool, took time.Duration, site, kind string) bool {
	if ok {
		h.clearDialFailures()
		h.consProbeFail = 0
		h.lastOK = h.clock()
		if !h.hasDial {
			h.hasDial = true
			h.dialEWMS = delaySeconds(took) * 1000
		} else {
			h.dialEWMS = ewma(h.dialEWMS, delaySeconds(took)*1000, dialEWMAAlpha)
		}
	} else {
		h.consDialFail++
		h.noteDialSite(site)
		if kind != "" {
			h.dialFail = kind
		}
	}
	h.recordOutcome(ok)
	return h.recomputeDown()
}

func (h *nodeHealth) recordOutcome(ok bool) {
	h.ring[h.ringPos] = ok
	h.ringPos = (h.ringPos + 1) % healthRingSize
	if h.ringLen < healthRingSize {
		h.ringLen++
	}
}

// recordThroughput feeds the throughput EWMA; windows below 64 KiB are
// ignored (the observer still sees the smaller windows through the poller).
func (h *nodeHealth) recordThroughput(bytes int64, window time.Duration) {
	if bytes < minThroughputWindow || window <= 0 {
		return
	}
	mibps := float64(bytes) / (1024 * 1024) / window.Seconds()
	h.mu.Lock()
	defer h.mu.Unlock()
	if !h.hasThroughput {
		h.hasThroughput = true
		h.throughput = mibps
	} else {
		h.throughput = ewma(h.throughput, mibps, throughputEWMAAlpha)
	}
}

// delayMS is the mean of the known EWMAs (probe, dial); ok is false when the
// node has no samples at all. The caller holds h.mu.
func (h *nodeHealth) delayMS() (float64, bool) {
	switch {
	case h.hasProbe && h.hasDial:
		return (h.probeEWMS + h.dialEWMS) / 2, true
	case h.hasProbe:
		return h.probeEWMS, true
	case h.hasDial:
		return h.dialEWMS, true
	default:
		return 0, false
	}
}

func (h *nodeHealth) failRate() float64 {
	if h.ringLen == 0 {
		return 0
	}
	fails := 0
	for i := range h.ringLen {
		if !h.ring[i] {
			fails++
		}
	}
	return float64(fails) / float64(h.ringLen)
}

// score is the selection score of the node; lower is better. The caller
// holds h.mu.
func (h *nodeHealth) score() float64 {
	delay, _ := h.delayMS()
	return healthScore(delay, h.failRate(), h.throughput)
}

func delaySeconds(d time.Duration) float64 {
	return float64(d) / float64(time.Second)
}

// memberHealthView is the selection-relevant state of one member.
type memberHealthView struct {
	Label   string
	DelayMS float64
	Known   bool
	Down    bool
	Score   float64
	// Tier is the priority tier of the member in its route (lower first).
	Tier int
}

// view snapshots one record under its lock.
func (h *nodeHealth) view(label string) memberHealthView {
	h.mu.Lock()
	defer h.mu.Unlock()
	delay, known := h.delayMS()
	return memberHealthView{
		Label:   label,
		DelayMS: delay,
		Known:   known,
		Down:    h.downFlag.Load(),
		Score:   h.score(),
	}
}

type healthMember struct {
	key   string
	label string
	hops  hopSet
}

// healthMemberKey identifies the node by its reporting label and the effective
// pre/post chain. The hop values are hashed before they become a map key.
func healthMemberKey(label, pre, post string) string {
	hopKey := func(raw string) string {
		if raw == "" || isNoChain(raw) {
			return ""
		}
		mapping, err := chainProxy(raw, "health-hop")
		if err != nil {
			mapping = map[string]any{"raw": raw}
		}
		delete(mapping, "name")
		if server, ok := mapping["server"].(string); ok {
			mapping["server"] = strings.ToLower(server)
		}
		return jsonSHA256Hex(mapping)
	}
	return jsonSHA256Hex([3]string{label, hopKey(pre), hopKey(post)})
}

func healthMembersForPlans(plans []routePlan) []healthMember {
	var members []healthMember
	for _, plan := range plans {
		for i, label := range plan.labels {
			key := label
			if i < len(plan.healthKeys) && plan.healthKeys[i] != "" {
				key = plan.healthKeys[i]
			}
			var hops hopSet
			if i < len(plan.hops) {
				hops = plan.hops[i]
			}
			members = append(members, healthMember{key: key, label: label, hops: hops})
			if i < len(plan.carrierHealthKeys) && plan.carrierHealthKeys[i] != "" && plan.carrierHealthKeys[i] != key {
				carrierHops := hops
				carrierHops.post = hopInfo{}
				members = append(members, healthMember{key: plan.carrierHealthKeys[i], label: label, hops: carrierHops})
			}
		}
	}
	return members
}

func healthMembersForGroup(labels, keys []string) []healthMember {
	members := make([]healthMember, len(labels))
	for i, label := range labels {
		key := label
		if i < len(keys) && keys[i] != "" {
			key = keys[i]
		}
		members[i] = healthMember{key: key, label: label}
	}
	return members
}

func healthMembersForNames(labels, keys map[string]string, hops map[string]hopSet) []healthMember {
	members := make([]healthMember, 0, len(labels))
	for name, label := range labels {
		key := keys[name]
		if key == "" {
			key = label
		}
		members = append(members, healthMember{key: key, label: label, hops: hops[key]})
	}
	return members
}

// healthTable keeps a nodeHealth per node identity and effective hop chain.
// Entries are created up front by registerMembers, so the map is read-only
// afterwards and lookups need no lock; unknown keys are ignored.
type healthTable struct {
	entries map[string]*nodeHealth
	// hops is the chain of every record, by health key; set when the groups
	// are built, before the table is used.
	hops map[string]hopSet
	// notify, set before the first register, hears every change of a node's
	// down state with the node label. It may be nil.
	notify func(NodeEvent)
	// now is the clock of the records; nil means time.Now.
	now func() time.Time
}

func newHealthTable() *healthTable {
	return &healthTable{entries: make(map[string]*nodeHealth), hops: make(map[string]hopSet)}
}

// register creates records for legacy label-only callers and tests.
func (t *healthTable) register(labels []string) {
	members := make([]healthMember, len(labels))
	for i, label := range labels {
		members[i] = healthMember{key: label, label: label}
	}
	t.registerMembers(members)
}

func (t *healthTable) registerMembers(members []healthMember) {
	if t.entries == nil {
		t.entries = make(map[string]*nodeHealth)
	}
	if t.hops == nil {
		t.hops = make(map[string]hopSet)
	}
	for _, member := range members {
		if t.entries[member.key] == nil {
			h := &nodeHealth{label: member.label, notify: t.notify, now: t.now}
			h.upSince.Store(h.clock().UnixNano())
			h.initHedgeBudget()
			t.entries[member.key] = h
		}
		// Known keys are not rewritten: the poller registers them again
		// while probes already read the map.
		if _, ok := t.hops[member.key]; !ok {
			t.hops[member.key] = member.hops
		}
	}
}

// carryHealth builds the table of a new routing generation for label-only
// callers and tests. Production routes use carryHealthMembers with hop keys.
func carryHealth(old *healthTable, labels []string, notify func(NodeEvent)) *healthTable {
	members := make([]healthMember, len(labels))
	for i, label := range labels {
		members[i] = healthMember{key: label, label: label}
	}
	return carryHealthMembers(old, members, notify)
}

func carryHealthMembers(old *healthTable, members []healthMember, notify func(NodeEvent)) *healthTable {
	t := newHealthTable()
	t.notify = notify
	if old != nil {
		t.now = old.now
	}
	for _, member := range members {
		if _, done := t.entries[member.key]; done || old == nil {
			continue
		}
		if h := old.entries[member.key]; h != nil {
			c := h.cloneFor(notify)
			c.label = member.label
			t.entries[member.key] = c
			t.hops[member.key] = member.hops
		}
	}
	t.registerMembers(members)
	return t
}

// cloneFor copies the record under its lock for a new table with listener
// notify.
func (h *nodeHealth) cloneFor(notify func(NodeEvent)) *nodeHealth {
	h.mu.Lock()
	defer h.mu.Unlock()
	c := &nodeHealth{
		probeEWMS:     h.probeEWMS,
		dialEWMS:      h.dialEWMS,
		throughput:    h.throughput,
		hasProbe:      h.hasProbe,
		hasDial:       h.hasDial,
		hasThroughput: h.hasThroughput,
		ring:          h.ring,
		ringLen:       h.ringLen,
		ringPos:       h.ringPos,
		consProbeFail: h.consProbeFail,
		consDialFail:  h.consDialFail,
		dialSites:     h.dialSites,
		dialSite:      h.dialSite,
		dialFail:      h.dialFail,
		consSilent:    h.consSilent,
		silentSites:   h.silentSites,
		silentSite:    h.silentSite,
		lastOK:        h.lastOK,
		lastProbeOK:   h.lastProbeOK,
		downSince:     h.downSince,
		probeFail:     h.probeFail,
		label:         h.label,
		notify:        notify,
		now:           h.now,
	}
	c.downFlag.Store(h.downFlag.Load())
	c.upSince.Store(h.upSince.Load())
	c.lastTraffic.Store(h.lastTraffic.Load())
	c.hedgeUnits.Store(h.hedgeUnits.Load())
	return c
}

// health returns the record for a registered health key.
func (t *healthTable) health(key string) *nodeHealth { return t.entries[key] }

func (t *healthTable) hopOfKey(key string, err error) string {
	if t == nil || err == nil {
		return ""
	}
	hs, ok := t.hops[key]
	if !ok {
		return ""
	}
	return hs.attribute(err)
}

func (t *healthTable) recordProbe(label string, alive bool, delay time.Duration) {
	t.recordProbeKey(label, alive, delay)
}

func (t *healthTable) recordProbeKey(key string, alive bool, delay time.Duration) {
	if h := t.entries[key]; h != nil {
		h.recordProbe(alive, delay)
	}
}

// noteProbeError records the kind of a failed probe before its result is
// recorded.
func (t *healthTable) noteProbeError(label string, err error) {
	t.noteProbeErrorKey(label, err)
}

func (t *healthTable) noteProbeErrorKey(key string, err error) {
	if h := t.entries[key]; h != nil {
		h.noteProbeError(withHop(probeFailKind(err), t.hopOfKey(key, err)))
	}
}

func (t *healthTable) recordDial(label string, ok bool, took time.Duration) {
	if h := t.entries[label]; h != nil {
		h.recordDial(ok, took)
	}
}

// recordDialAt records a dial of site with its error (nil on success).
func (t *healthTable) recordDialAt(label, site string, err error, took time.Duration) {
	t.recordDialAtKey(label, site, err, took)
}

func (t *healthTable) recordDialAtKey(key, site string, err error, took time.Duration) {
	h := t.entries[key]
	if h == nil {
		return
	}
	kind := ""
	if err != nil {
		kind = withHop(dialErrKind(err), t.hopOfKey(key, err))
	}
	h.recordDialAt(err == nil, took, site, kind)
}

// noteTraffic records data coming back through a node, see nodeHealth.noteTraffic.
func (t *healthTable) noteTraffic(label string) {
	t.noteTrafficKey(label)
}

func (t *healthTable) noteTrafficKey(key string) {
	if h := t.entries[key]; h != nil {
		h.noteTraffic()
	}
}

func (t *healthTable) recordThroughputKey(key string, bytes int64, window time.Duration) {
	if h := t.entries[key]; h != nil {
		h.recordThroughput(bytes, window)
	}
}

func (t *healthTable) down(label string) bool { return t.downKey(label) }

func (t *healthTable) downKey(key string) bool {
	h := t.entries[key]
	return h != nil && h.Down()
}

func (t *healthTable) views(labels []string) []memberHealthView {
	members := make([]healthMember, len(labels))
	for i, label := range labels {
		members[i] = healthMember{key: label, label: label}
	}
	return t.viewsMembers(members)
}

func (t *healthTable) viewsMembers(members []healthMember) []memberHealthView {
	views := make([]memberHealthView, len(members))
	for i, member := range members {
		views[i] = memberHealthView{Label: member.label}
		if h := t.entries[member.key]; h != nil {
			views[i] = h.view(member.label)
		}
	}
	return views
}

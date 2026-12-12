package core

import (
	"math"
	"testing"
	"time"
)

func TestHealthScoreFormula(t *testing.T) {
	tests := []struct {
		name       string
		delayMS    float64
		failRate   float64
		throughput float64
		want       float64
	}{
		{name: "plain", delayMS: 100, want: 100},
		{name: "failures", delayMS: 100, failRate: 0.25, want: 200},
		{name: "throughput", delayMS: 100, throughput: 10, want: 100 / 1.5},
		{name: "throughput clamped", delayMS: 100, throughput: 40, want: 50},
		{name: "negative throughput clamped", delayMS: 100, throughput: -5, want: 100},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got := healthScore(test.delayMS, test.failRate, test.throughput)
			if math.Abs(got-test.want) > 1e-9 {
				t.Fatalf("healthScore = %v, want %v", got, test.want)
			}
		})
	}
}

func TestNodeHealthEWMAs(t *testing.T) {
	var h nodeHealth
	h.recordProbe(true, 100*time.Millisecond)
	h.recordProbe(true, 200*time.Millisecond)
	// 0.3*200 + 0.7*100 = 130.
	if math.Abs(h.probeEWMS-130) > 1e-9 {
		t.Fatalf("probe EWMA = %v, want 130", h.probeEWMS)
	}
	h.recordDial(true, 100*time.Millisecond)
	h.recordDial(true, 200*time.Millisecond)
	// 0.2*200 + 0.8*100 = 120.
	if math.Abs(h.dialEWMS-120) > 1e-9 {
		t.Fatalf("dial EWMA = %v, want 120", h.dialEWMS)
	}
	delay, known := h.delayMS()
	if !known || math.Abs(delay-125) > 1e-9 {
		t.Fatalf("delay = %v, known = %v, want 125/true", delay, known)
	}
}

func TestNodeHealthDelayUnknownWithoutSamples(t *testing.T) {
	var h nodeHealth
	if _, known := h.delayMS(); known {
		t.Fatal("delay known without samples")
	}
	h.recordProbe(true, time.Second)
	delay, known := h.delayMS()
	if !known || delay != 1000 {
		t.Fatalf("delay = %v, known = %v, want 1000/true", delay, known)
	}
}

func TestNodeHealthFailRateRing(t *testing.T) {
	var h nodeHealth
	for i := range healthRingSize {
		h.recordOutcome(i%4 != 0) // 24 successes, 8 failures in 32 outcomes
	}
	if math.Abs(h.failRate()-0.25) > 1e-9 {
		t.Fatalf("fail rate = %v, want 0.25", h.failRate())
	}
	// The ring only keeps the last 32 outcomes: 32 successes clear the rate.
	for range healthRingSize {
		h.recordOutcome(true)
	}
	if h.failRate() != 0 {
		t.Fatalf("fail rate = %v, want 0", h.failRate())
	}
}

func TestNodeHealthDownRule(t *testing.T) {
	t.Run("two probe failures", func(t *testing.T) {
		var h nodeHealth
		h.recordProbe(false, 0)
		if h.Down() {
			t.Fatal("one probe failure must not be down")
		}
		h.recordProbe(false, 0)
		if !h.Down() {
			t.Fatal("two probe failures must be down")
		}
		h.recordProbe(true, 50*time.Millisecond)
		if h.Down() {
			t.Fatal("success must clear down")
		}
	})
	t.Run("three dial failures", func(t *testing.T) {
		var h nodeHealth
		h.recordDial(false, 0)
		h.recordDial(false, 0)
		if h.Down() {
			t.Fatal("two dial failures must not be down")
		}
		h.recordDial(false, 0)
		if !h.Down() {
			t.Fatal("three dial failures must be down")
		}
		h.recordDial(true, 0)
		if h.Down() {
			t.Fatal("success must clear down")
		}
	})
}

// A successful probe clears both consecutive-failure counters; a successful
// dial clears only the dial failures. A dial that connected does not show that
// data passes, so it must not undo a probe-induced down state.
func TestNodeHealthSuccessClearsWhatItProves(t *testing.T) {
	var h nodeHealth
	h.recordProbe(false, 0)
	h.recordProbe(false, 0)
	if !h.Down() {
		t.Fatal("two probe failures must be down")
	}
	h.recordDial(true, 0)
	if !h.Down() {
		t.Fatal("a successful dial must not clear a probe-induced down state")
	}
	h.recordProbe(true, time.Millisecond)
	if h.Down() {
		t.Fatal("a successful probe must clear a probe-induced down state")
	}
	h.recordDial(false, 0)
	h.recordDial(false, 0)
	h.recordDial(false, 0)
	if !h.Down() {
		t.Fatal("three dial failures must be down")
	}
	h.recordProbe(true, time.Millisecond)
	if h.Down() {
		t.Fatal("a successful probe must clear a dial-induced down state")
	}
	h.recordDial(false, 0)
	h.recordDial(false, 0)
	h.recordDial(false, 0)
	h.recordDial(true, 0)
	if h.Down() {
		t.Fatal("a successful dial must clear a dial-induced down state")
	}
}

// A node that takes every connection and carries nothing: its dials succeed
// all the time while its probes fail. The dials must not reset the probe
// streak, or the node is never down (the failing probes were hidden by the
// next dial for as long as the node was used).
func TestSuccessfulDialsDoNotHideFailedProbes(t *testing.T) {
	var h nodeHealth
	for range 5 {
		h.recordDial(true, time.Millisecond)
	}
	h.recordProbe(false, 0)
	if h.Down() {
		t.Fatal("one failed probe must not be down")
	}
	for range 5 {
		h.recordDial(true, time.Millisecond)
	}
	h.recordProbe(false, 0)
	if !h.Down() {
		t.Fatal("two failed probes with dials between them did not bring the node down")
	}
}

// Known needs a probe answer: dials alone give a delay (a bare connect), but a
// node that takes connections and carries nothing would then look faster than
// every probed node.
func TestViewIsKnownOnlyAfterAProbeAnswer(t *testing.T) {
	table := newHealthTable()
	table.register([]string{"dialed", "probed", "both"})
	table.recordDial("dialed", true, time.Millisecond)
	table.recordProbe("probed", true, 100*time.Millisecond)
	table.recordDial("both", true, time.Millisecond)
	table.recordProbe("both", true, 100*time.Millisecond)

	views := table.views([]string{"dialed", "probed", "both"})
	if views[0].Known {
		t.Errorf("a node only dialed is known: %+v", views[0])
	}
	if !views[1].Known || !views[2].Known {
		t.Errorf("a probed node is not known: %+v %+v", views[1], views[2])
	}
	if math.Abs(views[0].DelayMS-1) > 1e-6 {
		t.Errorf("the dial delay of an unknown node is not kept: %+v", views[0])
	}
}

func TestNodeHealthThroughputEWMA(t *testing.T) {
	var h nodeHealth
	// Below the 64 KiB window: ignored.
	h.recordThroughput(16<<10, time.Second)
	if h.throughput != 0 {
		t.Fatalf("small window fed the EWMA: %v", h.throughput)
	}
	// 64 KiB/s = 0.0625 MiB/s.
	h.recordThroughput(64<<10, time.Second)
	if math.Abs(h.throughput-0.0625) > 1e-9 {
		t.Fatalf("throughput = %v, want 0.0625", h.throughput)
	}
	// 128 KiB in one second: 0.2*0.125 + 0.8*0.0625 = 0.075.
	h.recordThroughput(128<<10, time.Second)
	if math.Abs(h.throughput-0.075) > 1e-9 {
		t.Fatalf("throughput = %v, want 0.075", h.throughput)
	}
}

func TestHealthTable(t *testing.T) {
	table := newHealthTable()
	table.register([]string{"a", "b"})
	table.recordProbe("a", true, 100*time.Millisecond)
	table.recordProbe("zz", true, 50*time.Millisecond) // unknown label: ignored
	table.recordDial("b", false, 0)
	table.recordDial("b", false, 0)
	table.recordDial("b", false, 0)

	if !table.down("b") {
		t.Fatal("b should be down after three dial failures")
	}
	if table.down("a") || table.down("unknown") {
		t.Fatal("a and unknown labels must not be down")
	}
	if len(table.entries) != 2 {
		t.Fatalf("records = %d, want 2 (unknown labels are ignored)", len(table.entries))
	}
	views := table.views([]string{"a", "b"})
	if len(views) != 2 {
		t.Fatalf("views = %v, want two", views)
	}
	if !views[0].Known || views[0].Down {
		t.Fatalf("view a = %+v", views[0])
	}
	if !views[1].Down {
		t.Fatalf("view b = %+v, want down", views[1])
	}
	if math.Abs(views[0].Score-100) > 1e-9 {
		t.Fatalf("score a = %v, want 100", views[0].Score)
	}
	if math.Abs(views[0].DelayMS-100) > 1e-9 {
		t.Fatalf("delay a = %v, want 100", views[0].DelayMS)
	}
}

//go:build integration

package core

import (
	"net"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/PHPCraftdream/netivri/internal/testutil"
)

// preRouteOuterTimeout extends the outer deadline past the 10s delayed hop:
// the SOCKS5 success reply arrives before the outbound dial, so the echo
// itself is what waits out the chain.
const preRouteOuterTimeout = 25 * time.Second

// startDelayedChainRecorder is a chainRecorder whose SOCKS5 handshake reply is
// held back for delay before the hop is served. The listener is real, so the
// delay exercises the pre hop budget end to end.
func startDelayedChainRecorder(t *testing.T, delay time.Duration) (*chainRecorder, string) {
	t.Helper()
	r := &chainRecorder{}
	ln, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("delayed chain recorder listen: %v", err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				time.Sleep(delay)
				r.serve(c)
			}(c)
		}
	}()
	return r, ln.Addr().String()
}

// deadListenerAddr binds a listener, records its address and closes it, so the
// address refuses connections immediately.
func deadListenerAddr(t *testing.T) string {
	t.Helper()
	ln, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("dead listener: %v", err)
	}
	addr := ln.Addr().String()
	if err := ln.Close(); err != nil {
		t.Fatalf("close dead listener: %v", err)
	}
	return addr
}

// A healthy pre hop that answers only after ten seconds still connects: the
// pre hop budget carries the delay and the outer pre-route wait is extended
// past it. The dead fallback must stay unused.
func TestDelayedLocalPreHopConnectsInsideTheBudget(t *testing.T) {
	pre, preAddr := startDelayedChainRecorder(t, 10*time.Second)
	dead := deadListenerAddr(t)
	node, nodeAddr := startChainRecorder(t)
	backend := echoServer(t)
	inst, err := Start(t.Context(), Options{
		HomeDir: testutil.TempHome(t), Authenticator: aliceAuthenticator(),
		RouteNodes: map[string][]map[string]any{"de": {nodeMap(nodeAddr)}}, AccountRoute: map[string]string{"alice": "de"},
		RoutePrePool: map[string][]string{"de": {"socks5://" + preAddr, "socks5://" + dead}},
	})
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	t.Cleanup(func() { _ = inst.Close() })
	started := time.Now()
	held, err := openAccountSOCKS5(t, inst.Addr(), "127.0.0.1", backend, "alice", alicePassword)
	if err != nil {
		t.Fatalf("dial through the delayed pre hop: %v", err)
	}
	defer func() { _ = held.Close() }()
	// The success reply precedes the outbound dial; extend the outer
	// deadline so the echo can wait out the delayed hop.
	if err := held.SetDeadline(started.Add(preRouteOuterTimeout)); err != nil {
		t.Fatalf("SetDeadline: %v", err)
	}
	if err := accountEcho(held); err != nil {
		t.Fatalf("echo through the delayed pre hop: %v", err)
	}
	elapsed := time.Since(started)
	if elapsed < 10*time.Second {
		t.Fatalf("dial returned after %s, the pre hop delay was not honored", elapsed)
	}
	if elapsed >= preRouteOuterTimeout {
		t.Fatalf("dial took %s, past the %s outer pre-route deadline", elapsed, preRouteOuterTimeout)
	}
	if got := pre.snapshot(); len(got) != 1 || got[0] != nodeAddr {
		t.Errorf("delayed pre CONNECTs=%v, want one to node %s", got, nodeAddr)
	}
	if got := node.snapshot(); len(got) != 1 || got[0] != backend {
		t.Errorf("node CONNECTs=%v, want the destination %s", got, backend)
	}
}

// A pre pool fails over on the connect itself: both hops are live recorders
// sharing one atomic first refusal armed after a healthy probe round, so the
// weighted random draw cannot dodge the failure and the hour probe interval
// proves no probe round was waited for.
func TestPreHopPoolFailsOverDespiteReducedProbeCadence(t *testing.T) {
	var armed atomic.Bool
	var refusedIndex atomic.Int32
	refusedIndex.Store(-1)
	// Refuse exactly one connection, recording which recorder did it.
	refuse := func(index int32) func() bool {
		return func() bool {
			if armed.CompareAndSwap(true, false) {
				refusedIndex.Store(index)
				return true
			}
			return false
		}
	}
	pre1, pre1Addr := startChainRecorderWithRefusal(t, refuse(0))
	pre2, pre2Addr := startChainRecorderWithRefusal(t, refuse(1))
	node, nodeAddr := startChainRecorder(t)
	backend := echoServer(t)
	probe := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) }))
	t.Cleanup(probe.Close)
	inst, err := Start(t.Context(), Options{
		HomeDir: testutil.TempHome(t), Authenticator: aliceAuthenticator(),
		RouteNodes: map[string][]map[string]any{"de": {nodeMap(nodeAddr)}}, AccountRoute: map[string]string{"alice": "de"},
		RoutePrePool: map[string][]string{"de": {"socks5://" + pre1Addr, "socks5://" + pre2Addr}},
		Warm:         &WarmOptions{ProbeInterval: time.Hour, ProbeTimeout: 2 * time.Second, ProbeURL: probe.URL},
	})
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	t.Cleanup(func() { _ = inst.Close() })
	// Wait for the initial probe round and require a node recorded alive.
	healthy := func(ws WarmStats) bool {
		if ws.Probes < 1 || ws.ProbeFailures != 0 {
			return false
		}
		for _, n := range ws.Nodes {
			if n.Alive && !n.CheckedAt.IsZero() {
				return true
			}
		}
		return false
	}
	deadline := time.Now().Add(testTimeout)
	for {
		if ws, ok := inst.WarmStats(); ok && healthy(ws) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("no healthy initial probe round within %s", testTimeout)
		}
		time.Sleep(20 * time.Millisecond)
	}
	// Baselines skip the probe traffic the warmup already recorded.
	pre1Before, pre2Before, nodeBefore := len(pre1.snapshot()), len(pre2.snapshot()), node.snapshot()
	armed.Store(true)
	started := time.Now()
	held, err := openAccountSOCKS5(t, inst.Addr(), "127.0.0.1", backend, "alice", alicePassword)
	if err != nil {
		t.Fatalf("dial through the pre pool: %v", err)
	}
	defer func() { _ = held.Close() }()
	// Same extended outer deadline for the pre route before the echo.
	if err := held.SetDeadline(started.Add(preRouteOuterTimeout)); err != nil {
		t.Fatalf("SetDeadline: %v", err)
	}
	if err := accountEcho(held); err != nil {
		t.Fatalf("echo through the failed-over pre hop: %v", err)
	}
	// The failover happened on the connect itself; no probe round was waited for.
	if elapsed := time.Since(started); elapsed > testTimeout {
		t.Fatalf("failover dial took %s, want an immediate connection well inside %s", elapsed, testTimeout)
	}
	if got := refusedIndex.Load(); got != 0 && got != 1 {
		t.Fatalf("refused recorder index=%d, want the first drawn hop (0 or 1)", got)
	}
	// The refused hop carried nothing; the other one carried the CONNECT.
	added := []int{len(pre1.snapshot()) - pre1Before, len(pre2.snapshot()) - pre2Before}
	refused := int(refusedIndex.Load())
	if added[refused] != 0 {
		t.Errorf("refused pre hop %d carried %d CONNECTs, want none", refused, added[refused])
	}
	if other := added[1-refused]; other != 1 {
		t.Errorf("alternate pre hop %d CONNECTs=%d, want one to node %s", 1-refused, other, nodeAddr)
	}
	nodeAfter := node.snapshot()
	delta := nodeAfter[len(nodeBefore):]
	if len(delta) != 1 || delta[0] != backend {
		t.Errorf("node CONNECTs=%v, want the destination %s", delta, backend)
	}
}

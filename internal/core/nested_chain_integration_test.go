//go:build integration

package core

import (
	"context"
	"net"
	"strconv"
	"testing"

	"github.com/PHPCraftdream/netivri/internal/testutil"
	mihomoAuth "github.com/metacubex/mihomo/component/auth"
)

const carolPassword = "carol-test-password"

// nestedOptions is three accounts, each reaching its node through the one
// before it on the same listener:
// carol -> bob -> alice -> first -> nodeA -> office -> nodeB -> nodeC.
func nestedOptions(t *testing.T, first, nodeA, nodeB, nodeC string, office []string) Options {
	t.Helper()
	self := testutil.FreeLoopbackAddr(t)
	_, portText, err := net.SplitHostPort(self)
	if err != nil {
		t.Fatalf("split %s: %v", self, err)
	}
	port, err := strconv.Atoi(portText)
	if err != nil {
		t.Fatalf("port %s: %v", portText, err)
	}
	return Options{
		HomeDir: testutil.TempHome(t), Port: port,
		Authenticator: mihomoAuth.NewAuthenticator([]mihomoAuth.AuthUser{
			{User: "alice", Pass: alicePassword},
			{User: "bob", Pass: bobPassword},
			{User: "carol", Pass: carolPassword},
		}),
		RouteNodes: map[string][]map[string]any{
			"a": {nodeMap(nodeA)}, "b": {nodeMap(nodeB)}, "c": {nodeMap(nodeC)},
		},
		AccountRoute: map[string]string{"alice": "a", "bob": "b", "carol": "c"},
		RoutePre: map[string]string{
			"a": "socks5://" + first,
			"b": "socks5://alice:" + alicePassword + "@" + self,
			"c": "socks5://bob:" + bobPassword + "@" + self,
		},
		RoutePostPool: map[string][]string{"a": office},
	}
}

// A chain longer than one account: an account whose pre is another account of
// the same listener, down to a first hop such as a local Tor.
func TestNestedAccountChain(t *testing.T) {
	first, firstAddr := startChainRecorder(t)
	nodeA, nodeAAddr := startChainRecorder(t)
	office1, office1Addr := startChainRecorder(t)
	office2, office2Addr := startChainRecorder(t)
	nodeB, nodeBAddr := startChainRecorder(t)
	nodeC, nodeCAddr := startChainRecorder(t)
	backend := echoServer(t)

	instance, err := Start(context.Background(), nestedOptions(t, firstAddr, nodeAAddr, nodeBAddr, nodeCAddr,
		[]string{"socks5://" + office1Addr, "socks5://" + office2Addr}))
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	t.Cleanup(func() { _ = instance.Close() })
	if err := tryDialAccountSOCKS5(t, instance.Addr(), "127.0.0.1", backend, "carol", carolPassword); err != nil {
		t.Fatal(err)
	}

	if got := first.snapshot(); len(got) != 1 || got[0] != nodeAAddr {
		t.Errorf("first hop CONNECTs=%v, want node A %s", got, nodeAAddr)
	}
	offices := append(office1.snapshot(), office2.snapshot()...)
	if len(offices) != 1 || offices[0] != nodeBAddr {
		t.Errorf("post pool CONNECTs=%v, want one to node B %s", offices, nodeBAddr)
	}
	nodes := nodeA.snapshot()
	if len(nodes) != 1 || (nodes[0] != office1Addr && nodes[0] != office2Addr) {
		t.Errorf("node A CONNECTs=%v, want one post pool member", nodes)
	}
	if got := nodeB.snapshot(); len(got) != 1 || got[0] != nodeCAddr {
		t.Errorf("node B CONNECTs=%v, want node C %s", got, nodeCAddr)
	}
	if got := nodeC.snapshot(); len(got) != 1 || got[0] != backend {
		t.Errorf("node C CONNECTs=%v, want destination %s", got, backend)
	}
}

// A dead first hop takes the whole chain down: no later hop is reached.
func TestNestedAccountChainFailsClosed(t *testing.T) {
	dead := testutil.FreeLoopbackAddr(t)
	nodeA, nodeAAddr := startChainRecorder(t)
	office, officeAddr := startChainRecorder(t)
	nodeB, nodeBAddr := startChainRecorder(t)
	nodeC, nodeCAddr := startChainRecorder(t)
	backend := echoServer(t)

	instance, err := Start(context.Background(), nestedOptions(t, dead, nodeAAddr, nodeBAddr, nodeCAddr,
		[]string{"socks5://" + officeAddr}))
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	t.Cleanup(func() { _ = instance.Close() })
	if tryDialAccountSOCKS5(t, instance.Addr(), "127.0.0.1", backend, "carol", carolPassword) == nil {
		t.Fatal("chain with a dead first hop reached the destination")
	}

	for name, hop := range map[string]*chainRecorder{"node A": nodeA, "post": office, "node B": nodeB, "node C": nodeC} {
		if got := hop.snapshot(); len(got) != 0 {
			t.Errorf("%s was reached: %v", name, got)
		}
	}
}

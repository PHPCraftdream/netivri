package main

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/PHPCraftdream/netivri/internal/config"
	"github.com/PHPCraftdream/netivri/internal/subscription"
)

// storeSnap writes a snapshot into the home store so checkRoute and doctor
// read it the way they read a stored subscription.
func storeSnap(t *testing.T, home, name string, nodes ...subscription.Node) {
	t.Helper()
	if err := subscription.NewStore(filepath.Join(home, "subscriptions")).Save(name, subscription.Snapshot{Nodes: nodes}); err != nil {
		t.Fatalf("save snapshot %s: %v", name, err)
	}
}

func TestCheckRouteGlobalChainDropsUDPNodes(t *testing.T) {
	home := t.TempDir()
	storeSnap(t, home, "p", udpNode("1", "hysteria2", nil), udpNode("2", "tuic", nil))
	cfg := &config.Config{
		Subscriptions: []config.Subscription{{Name: "p"}},
		Chain:         config.Chain{PreSOCKS5: config.HopList{"socks5://hop.example:1080"}},
	}
	err := checkRoute(home, cfg, config.Account{Login: "alice", Provider: "p", ExitCountry: "DE"})
	if err == nil {
		t.Fatal("checkRoute passed a route whose every node is UDP behind the global pre chain")
	}
	if !strings.Contains(err.Error(), "UDP") {
		t.Errorf("error = %v, want the UDP pre-chain reason", err)
	}
}

func TestCheckRouteWithoutChainKeepsUDPNodes(t *testing.T) {
	home := t.TempDir()
	storeSnap(t, home, "p", udpNode("1", "hysteria2", nil))
	cfg := &config.Config{Subscriptions: []config.Subscription{{Name: "p"}}}
	if err := checkRoute(home, cfg, config.Account{Login: "alice", Provider: "p", ExitCountry: "DE"}); err != nil {
		t.Fatalf("checkRoute without a chain = %v, want nil", err)
	}
}

func TestCheckRouteAccountNoneOverridesProviderPre(t *testing.T) {
	home := t.TempDir()
	storeSnap(t, home, "p", udpNode("1", "hysteria2", nil))
	cfg := &config.Config{
		Subscriptions: []config.Subscription{{Name: "p", PreSOCKS5: config.HopList{"socks5://hop.example:1080"}}},
		Chain:         config.Chain{PreSOCKS5: config.HopList{"http://global.example:8080"}},
	}
	a := config.Account{Login: "alice", Provider: "p", ExitCountry: "DE", PreSOCKS5: config.HopList{"none"}}
	if err := checkRoute(home, cfg, a); err != nil {
		t.Fatalf("checkRoute with account none = %v, want nil", err)
	}
}

func TestCheckRouteGlobalChainKeepsTCPNodes(t *testing.T) {
	home := t.TempDir()
	storeSnap(t, home, "p", udpNode("1", "hysteria2", nil), udpNode("2", "trojan", nil))
	cfg := &config.Config{
		Subscriptions: []config.Subscription{{Name: "p"}},
		Chain:         config.Chain{PreSOCKS5: config.HopList{"socks5://hop.example:1080"}},
	}
	if err := checkRoute(home, cfg, config.Account{Login: "alice", Provider: "p", ExitCountry: "DE"}); err != nil {
		t.Fatalf("checkRoute = %v, want the TCP node to keep the route alive", err)
	}
}

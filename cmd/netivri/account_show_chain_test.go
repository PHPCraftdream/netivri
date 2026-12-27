package main

import (
	"testing"

	"github.com/PHPCraftdream/netivri/internal/config"
	"github.com/PHPCraftdream/netivri/internal/subscription"
)

// showChainDemand builds the route demand the show tiers filter with, the
// same way accountShowTiers does.
func showChainDemand(a config.Account, globalPre config.HopList) *routeDemand {
	hops := hopsOf([]config.Subscription{{Name: "p", PreSOCKS5: config.HopList{"socks5://provider.example:1080"}}})
	d, ok := accountRouteDemand(a, []string{"p"}, globalPre, nil, hops)
	if !ok {
		panic("accountRouteDemand returned ok=false for a route account")
	}
	return &d
}

func TestShowTiersDropUDPBehindAccountPre(t *testing.T) {
	known := map[string]bool{"p": true}
	snapshots := map[string]*subscription.Snapshot{
		"p": snap(udpNode("1", "hysteria2", nil), udpNode("2", "trojan", nil)),
	}
	demand := showChainDemand(config.Account{Login: "alice", Provider: "p", ExitCountry: "DE", PreSOCKS5: config.HopList{"socks5://acc.example:1080"}}, nil)
	tiers := buildShowTiersChain(known, snapshots, [][]string{{"p"}}, []string{"DE"}, demand, hopsOf(nil))
	if len(tiers) != 1 || tiers[0].Skipped || len(tiers[0].Nodes) != 1 || tiers[0].Nodes[0].Label != "p/2" {
		t.Fatalf("tiers = %+v, want one tier with only the TCP node", tiers)
	}
}

func TestShowTiersSkipPairWhenEveryNodeIsUDPBehindPre(t *testing.T) {
	known := map[string]bool{"p": true}
	snapshots := map[string]*subscription.Snapshot{"p": snap(udpNode("1", "hysteria2", nil), udpNode("2", "tuic", nil))}
	demand := showChainDemand(config.Account{Login: "alice", Provider: "p", ExitCountry: "DE", PreSOCKS5: config.HopList{"socks5://acc.example:1080"}}, nil)
	tiers := buildShowTiersChain(known, snapshots, [][]string{{"p"}}, []string{"DE"}, demand, hopsOf(nil))
	if len(tiers) != 1 || !tiers[0].Skipped || len(tiers[0].Nodes) != 0 {
		t.Fatalf("tiers = %+v, want the pair skipped", tiers)
	}
	if want := "every node dials UDP, which cannot pass the TCP-only pre proxy chain"; tiers[0].Reason != want {
		t.Errorf("reason = %q, want %q", tiers[0].Reason, want)
	}
}

func TestShowTiersKeepUDPNodesWithoutPreOrWithNone(t *testing.T) {
	known := map[string]bool{"p": true}
	snapshots := map[string]*subscription.Snapshot{"p": snap(udpNode("1", "hysteria2", nil))}
	for _, tc := range []struct {
		name      string
		pre       config.HopList
		globalPre config.HopList
	}{
		{name: "no chain anywhere", pre: nil, globalPre: nil},
		{name: "account none", pre: config.HopList{"none"}, globalPre: config.HopList{"http://global.example:8080"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			demand := showChainDemand(config.Account{Login: "alice", Provider: "p", ExitCountry: "DE", PreSOCKS5: tc.pre}, tc.globalPre)
			tiers := buildShowTiersChain(known, snapshots, [][]string{{"p"}}, []string{"DE"}, demand, hopsOf(nil))
			if len(tiers) != 1 || tiers[0].Skipped || len(tiers[0].Nodes) != 1 {
				t.Fatalf("tiers = %+v, want the UDP node kept", tiers)
			}
		})
	}
}

func TestShowTiersDropUDPBehindGlobalPre(t *testing.T) {
	known := map[string]bool{"p": true}
	snapshots := map[string]*subscription.Snapshot{"p": snap(udpNode("1", "tuic", nil))}
	demand := showChainDemand(config.Account{Login: "alice", Provider: "p", ExitCountry: "DE"}, config.HopList{"http://global.example:8080"})
	tiers := buildShowTiersChain(known, snapshots, [][]string{{"p"}}, []string{"DE"}, demand, hopsOf(nil))
	if len(tiers) != 1 || !tiers[0].Skipped || len(tiers[0].Nodes) != 0 {
		t.Fatalf("tiers = %+v, want the global pre chain to skip the pair", tiers)
	}
}

func TestShowTiersDropUDPBehindProviderPreOnlyForThatProvider(t *testing.T) {
	known := map[string]bool{"chained": true, "plain": true}
	snapshots := map[string]*subscription.Snapshot{
		"chained": snap(udpNode("1", "hysteria2", nil)),
		"plain":   snap(udpNode("2", "hysteria2", nil)),
	}
	hops := hopsOf([]config.Subscription{{Name: "chained", PreSOCKS5: config.HopList{"socks5://provider.example:1080"}}, {Name: "plain"}})
	d, ok := accountRouteDemand(config.Account{Login: "alice", Provider: "chained,plain", ExitCountry: "DE"}, []string{"chained", "plain"}, nil, nil, hops)
	if !ok {
		t.Fatal("accountRouteDemand = false")
	}
	tiers := buildShowTiersChain(known, snapshots, [][]string{{"chained"}, {"plain"}}, []string{"DE"}, &d, hops)
	if len(tiers) != 2 {
		t.Fatalf("tiers = %+v, want one tier per provider", tiers)
	}
	if !tiers[0].Skipped || len(tiers[0].Nodes) != 0 || tiers[0].Reason != "every node dials UDP, which cannot pass the TCP-only pre proxy chain" {
		t.Errorf("chained tier = %+v, want skipped with the UDP reason", tiers[0])
	}
	if tiers[1].Skipped || len(tiers[1].Nodes) != 1 || tiers[1].Nodes[0].Label != "plain/2" {
		t.Errorf("plain tier = %+v, want its node kept", tiers[1])
	}
	if tiers[1].Tier != 0 {
		t.Errorf("plain tier index = %d, want 0 (the skipped pair does not consume an index)", tiers[1].Tier)
	}
}

func TestAccountShowTiersApplyGlobalChain(t *testing.T) {
	home := t.TempDir()
	storeSnap(t, home, "p", udpNode("1", "hysteria2", nil))
	cfg := &config.Config{
		Subscriptions: []config.Subscription{{Name: "p"}},
		Chain:         config.Chain{PreSOCKS5: config.HopList{"socks5://hop.example:1080"}},
	}
	tiers, err := accountShowTiers(home, cfg, config.Account{Login: "alice", Provider: "p", ExitCountry: "DE"})
	if err != nil {
		t.Fatalf("accountShowTiers: %v", err)
	}
	if len(tiers) != 1 || !tiers[0].Skipped || len(tiers[0].Nodes) != 0 {
		t.Fatalf("tiers = %+v, want the UDP-only pair skipped", tiers)
	}
	if want := "every node dials UDP, which cannot pass the TCP-only pre proxy chain"; tiers[0].Reason != want {
		t.Errorf("reason = %q, want %q", tiers[0].Reason, want)
	}
}

func TestAccountShowTiersProxyRouteUnfiltered(t *testing.T) {
	home := t.TempDir()
	cfg := &config.Config{Subscriptions: []config.Subscription{{Name: "p"}}}
	a := config.Account{Login: "alice", PreSOCKS5: config.HopList{"socks5://acc.example:1080"}}
	tiers, err := accountShowTiers(home, cfg, a)
	if err != nil {
		t.Fatalf("accountShowTiers: %v", err)
	}
	if len(tiers) != 0 {
		t.Fatalf("tiers = %+v, want no tiers for a proxy-only route", tiers)
	}
}

package main

import (
	"strings"
	"testing"

	"github.com/PHPCraftdream/netivri/internal/config"
)

func TestDoctorAccountRouteFilteredByGlobalChain(t *testing.T) {
	home := t.TempDir()
	storeSnap(t, home, "p", udpNode("1", "hysteria2", nil), udpNode("2", "tuic", nil))
	account := config.Account{Login: "alice", Provider: "p", ExitCountry: "DE"}
	d := &doctorContext{
		home: home,
		cfg: &config.Config{
			Listen:        config.Listen{Bind: "127.0.0.1"},
			Subscriptions: []config.Subscription{{Name: "p"}},
			Chain:         config.Chain{PreSOCKS5: config.HopList{"socks5://hop.example:1080"}},
			Accounts:      []config.Account{account},
		},
	}
	check := d.checkAccount(&account)
	if check.Status != doctorFail {
		t.Fatalf("check = %+v, want a fail", check)
	}
	if !strings.Contains(check.Detail, "UDP") {
		t.Errorf("detail = %q, want the UDP pre-chain reason", check.Detail)
	}
}

func TestDoctorAccountRouteWithoutChainCountsUDPNodes(t *testing.T) {
	home := t.TempDir()
	storeSnap(t, home, "p", udpNode("1", "hysteria2", nil))
	account := config.Account{Login: "alice", Provider: "p", ExitCountry: "DE"}
	d := &doctorContext{
		home: home,
		cfg: &config.Config{
			Listen:        config.Listen{Bind: "127.0.0.1"},
			Subscriptions: []config.Subscription{{Name: "p"}},
			Accounts:      []config.Account{account},
		},
	}
	check := d.checkAccount(&account)
	if check.Status != doctorWarn || !strings.Contains(check.Detail, "1 stored node(s)") {
		t.Fatalf("check = %+v, want the stored-node count", check)
	}
}

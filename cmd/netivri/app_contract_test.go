package main

import (
	"testing"

	"github.com/PHPCraftdream/netivri/internal/auth"
	"github.com/PHPCraftdream/netivri/internal/config"
)

// The account commands the Android app runs, as it writes them. Changing one of
// these forms breaks the app.
func TestAndroidAppAccountCommands(t *testing.T) {
	home := t.TempDir()
	dualCLI(t, home, "account", "add", "xorbot-guard", "--clients", "192.0.2.1")
	dualCLI(t, home, "account", "add", "xorbot-chain", "--password", "chain-password", "--clients", "loopback",
		"--pre-socks5", "socks5://u:p@127.0.0.1:9050", "--post-socks5", "socks5://proxy.example:1080")
	dualCLI(t, home, "account", "clone", "xorbot-guard", "xorbot-route", "--password", "route-password", "--clients", "loopback")

	cfg, err := loadConfig(home)
	if err != nil {
		t.Fatal(err)
	}
	for login, password := range map[string]string{"xorbot-chain": "chain-password", "xorbot-route": "route-password"} {
		account, _ := cfg.Account(login)
		if account == nil {
			t.Fatalf("%s was not created", login)
		}
		if ok, err := auth.VerifyHash(account.Password, password); err != nil || !ok {
			t.Errorf("%s does not accept its password (err %v)", login, err)
		}
	}
	chain, _ := cfg.Account("xorbot-chain")
	if len(chain.PreSOCKS5) != 1 || len(chain.PostSOCKS5) != 1 {
		t.Fatalf("chain proxies: pre %d, post %d", len(chain.PreSOCKS5), len(chain.PostSOCKS5))
	}

	dualCLI(t, home, "account", "set-socks5", "xorbot-chain", "--pre", "socks5://127.0.0.1:9051", "--post", "none")
	dualCLI(t, home, "account", "list")
	dualCLI(t, home, "account", "rm", "xorbot-chain")

	cfg, err = config.Load(config.ConfigPath(home))
	if err != nil {
		t.Fatal(err)
	}
	if account, _ := cfg.Account("xorbot-chain"); account != nil {
		t.Error("the chain account was not removed")
	}
}

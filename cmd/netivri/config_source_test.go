package main

import (
	"os"
	"strings"
	"testing"

	"github.com/PHPCraftdream/netivri/internal/config"
)

func TestConfigSetPreservesSource(t *testing.T) {
	home := t.TempDir()
	const src = "## local\r\nlisten.port: 7890\r\n## notes\r\nfuture: keep"
	if err := os.WriteFile(config.ConfigPath(home), []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, changed := range []bool{true, false} {
		data := configData(t, "config", "set", "listen.port", "9090", "--home", home)
		if data["changed"] != changed {
			t.Fatalf("changed = %v, want %v", data["changed"], changed)
		}
		if string(readTestConfigBytes(t, home)) != strings.Replace(src, "7890", "9090", 1) {
			t.Fatal("config set changed unrelated bytes")
		}
	}
}

func TestAccountClaimPreservesSourceAndRecentEdits(t *testing.T) {
	home := t.TempDir()
	path := config.ConfigPath(home)
	const src = `accounts: [
    {
        login: alice
        ## first login
        password: init
    }
    {login: bob, password: init}
]
`
	if err := os.WriteFile(path, []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	persist := newPersistAccount(path, cfg)
	const recent = src + "## changed after startup\nlisten.port: 9000\n"
	if err := os.WriteFile(path, []byte(recent), 0o600); err != nil {
		t.Fatal(err)
	}
	const hash = "$argon2id$v=19$m=65536,t=3,p=4$c2FsdHNhbHQ$hashhashhash"
	if err := persist("alice", hash); err != nil {
		t.Fatal(err)
	}
	if string(readTestConfigBytes(t, home)) != strings.Replace(recent, "password: init", "password: "+hash, 1) {
		t.Fatal("claim changed more than the matching password")
	}
}

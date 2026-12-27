package main

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/PHPCraftdream/netivri/internal/angel"
	"github.com/PHPCraftdream/netivri/internal/config"
	"github.com/PHPCraftdream/netivri/internal/fetch"
)

// stubMCPJackNetwork replaces everything a tool could reach the network with.
func stubMCPJackNetwork(t *testing.T) (fetchFails *bool) {
	t.Helper()
	fails := false
	oldFetch, oldListen, oldTCP, oldUDP := subFetch, doctorListen, doctorServerListenTCP, doctorServerListenUDP
	subFetch = func(context.Context, string, fetch.Options) (*fetch.Result, error) {
		if fails {
			return nil, errors.New("unreachable")
		}
		return &fetch.Result{Body: []byte(testBody)}, nil
	}
	free := func(string) error { return nil }
	doctorListen, doctorServerListenTCP, doctorServerListenUDP = free, free, free
	t.Cleanup(func() {
		subFetch, doctorListen, doctorServerListenTCP, doctorServerListenUDP = oldFetch, oldListen, oldTCP, oldUDP
	})
	useDiagDial(t, fakeDiagDial)
	stubAngelStatus(t, angel.Status{Angel: "running", PID: 1, Listen: "127.0.0.1:7890"}, nil)
	return &fails
}

type mcpJackStep struct {
	tool string
	args map[string]any
	// want is a part of the answer; failed marks an answer that is an error.
	want   string
	failed bool
}

// Every tool runs its command on a real state directory, in an order where each
// one has what it needs: a wrong flag or argument order fails here.
func TestMCPJackEveryToolRunsItsCommand(t *testing.T) {
	fetchFails := stubMCPJackNetwork(t)
	useAutostart(t)
	home := t.TempDir()
	used := map[string]bool{}
	run := func(steps ...mcpJackStep) {
		t.Helper()
		for _, s := range steps {
			used[s.tool] = true
			text, failed := mcpJackCall(t, home, s.tool, s.args)
			if failed != s.failed || !strings.Contains(text, s.want) {
				t.Fatalf("%s %v: failed=%v %s, want failed=%v with %q", s.tool, s.args, failed, text, s.failed, s.want)
			}
		}
	}
	list := func(items ...string) []any {
		out := make([]any, len(items))
		for i, s := range items {
			out[i] = s
		}
		return out
	}
	saved := func() *config.Config {
		t.Helper()
		cfg, err := config.Load(config.ConfigPath(home))
		if err != nil {
			t.Fatal(err)
		}
		return cfg
	}

	run(
		mcpJackStep{tool: "autostart_status", args: nil, want: `"disabled"`},
		mcpJackStep{tool: "autostart_enable", args: nil, want: `"enabled"`},
		mcpJackStep{tool: "autostart_status", args: nil, want: `"this_home":true`},
		mcpJackStep{tool: "autostart_disable", args: nil, want: `"was_enabled":true`},
		mcpJackStep{tool: "config_set", args: map[string]any{"key": "fetch.mode", "value": "direct"}, want: "fetch.mode"},
		mcpJackStep{tool: "config_get", args: map[string]any{"key": "fetch.mode"}, want: "direct"},
		mcpJackStep{tool: "config_get", args: map[string]any{}, want: "mcp-jack"},
		mcpJackStep{tool: "provider_preview", args: map[string]any{"url": "https://provider.invalid/sub/token", "via": "http://192.0.2.9:3128"}, want: "countries"},
		mcpJackStep{tool: "provider_add", args: map[string]any{"url": "https://provider.invalid/sub/token", "name": "main"}, want: "main"},
		mcpJackStep{tool: "provider_list", args: nil, want: `"main"`},
		mcpJackStep{tool: "provider_countries", args: nil, want: "DE"},
		mcpJackStep{tool: "provider_countries", args: map[string]any{"provider": "main"}, want: "DE"},
		mcpJackStep{tool: "node_list", args: map[string]any{"provider": "main", "country": "DE"}, want: "Frankfurt"},
		mcpJackStep{tool: "provider_set", args: map[string]any{"provider": "main", "url": "https://provider.invalid/sub/other", "via": "http://192.0.2.9:3128"}, want: ""},
		mcpJackStep{tool: "provider_set", args: map[string]any{"provider": "main", "via": "none"}, want: ""},
		mcpJackStep{tool: "provider_set_hops", args: map[string]any{"provider": "main", "pre": list("socks5://192.0.2.1:1080")}, want: ""},
		mcpJackStep{tool: "provider_set_hops", args: map[string]any{"provider": "main", "add_post": list("socks5://192.0.2.2:1080"), "remove_pre": []any{1.0}}, want: ""},
		mcpJackStep{tool: "provider_rename", args: map[string]any{"old": "main", "new": "primary"}, want: "primary"},
		mcpJackStep{tool: "provider_refresh", args: map[string]any{"provider": "primary"}, want: "primary"},
		mcpJackStep{tool: "provider_refresh", args: nil, want: "primary"},
	)
	if cfg := saved(); cfg.Subscriptions[0].Name != "primary" || cfg.Subscriptions[0].URL != "https://provider.invalid/sub/other" ||
		len(cfg.Subscriptions[0].PreSOCKS5) != 0 || len(cfg.Subscriptions[0].PostSOCKS5) != 1 {
		t.Fatalf("subscription = %+v", cfg.Subscriptions[0])
	}
	// A failed update answers with what happened and why.
	*fetchFails = true
	run(mcpJackStep{tool: "provider_refresh", args: nil, want: "SUB_UPDATE_FAILED"})
	*fetchFails = false

	run(
		mcpJackStep{tool: "account_add", args: map[string]any{"account": "alice", "provider": "primary", "country": "DE", "clients": "*", "exit": "route"}, want: "alice"},
		mcpJackStep{tool: "account_clone", args: map[string]any{"source": "alice", "account": "bob", "password": "init", "provider": "primary", "country": "DE", "clients": "loopback", "exit": "route"}, want: "init"},
		mcpJackStep{tool: "account_set_provider", args: map[string]any{"accounts": list("alice", "bob"), "providers": list("primary")}, want: "primary"},
		mcpJackStep{tool: "account_set_provider", args: map[string]any{"all": true, "providers": list("primary")}, want: "primary"},
		mcpJackStep{tool: "account_set_country", args: map[string]any{"accounts": list("alice"), "countries": list("DE")}, want: "DE"},
		mcpJackStep{tool: "account_set_clients", args: map[string]any{"accounts": list("alice"), "rules": "loopback"}, want: "loopback"},
		mcpJackStep{tool: "account_set_clients", args: map[string]any{"accounts": list("alice"), "none": true}, want: "alice"},
		mcpJackStep{tool: "account_set_hops", args: map[string]any{"accounts": list("alice"), "pre": list("socks5://192.0.2.3:1080")}, want: "alice"},
		mcpJackStep{tool: "account_set_hops", args: map[string]any{"accounts": list("alice"), "add_post": list("socks5://192.0.2.4:1080"), "remove_pre": []any{1.0}}, want: "alice"},
		mcpJackStep{tool: "account_set_hops", args: map[string]any{"accounts": list("alice"), "add_pre": list("socks5://192.0.2.5:1080"), "remove_post": []any{1.0}}, want: "alice"},
		mcpJackStep{tool: "account_set_hops", args: map[string]any{"accounts": list("alice"), "post": list("inherit")}, want: "alice"},
		mcpJackStep{tool: "account_list", args: nil, want: "alice"},
		mcpJackStep{tool: "account_show", args: map[string]any{"account": "alice"}, want: "tiers"},
		mcpJackStep{tool: "diag_dial", args: map[string]any{"account": "alice", "samples": 1.0, "max_nodes": 1.0, "idle": "off"}, want: "url_host"},
		mcpJackStep{tool: "account_set_country", args: map[string]any{"all": true, "none": true}, want: "bob"},
		mcpJackStep{tool: "account_set_provider", args: map[string]any{"all": true, "none": true}, want: "bob"},
		mcpJackStep{tool: "account_set_exit", args: map[string]any{"accounts": list("bob"), "exit": "direct"}, want: "direct"},
		mcpJackStep{tool: "account_set_exit", args: map[string]any{"all": true, "exit": "route"}, want: "bob"},
	)

	run(
		mcpJackStep{tool: "server_protocols", args: nil, want: "shadowsocks"},
		mcpJackStep{tool: "server_add", args: map[string]any{"protocol": "shadowsocks", "account": "alice", "port": 18388.0, "name": "ss1", "bind": "127.0.0.1", "public_host": "host.example", "default": false, "params": map[string]any{"cipher": "aes-128-gcm"}}, want: "ss1"},
		mcpJackStep{tool: "server_list", args: nil, want: "ss1"},
		mcpJackStep{tool: "server_show", args: map[string]any{"name": "ss1"}, want: "host.example"},
		mcpJackStep{tool: "server_update", args: map[string]any{"name": "ss1", "port": 18389.0, "public_host": "other.example", "bind": "127.0.0.1", "account": "alice", "params": map[string]any{"cipher": "aes-128-gcm"}}, want: "other.example"},
		mcpJackStep{tool: "server_rotate", args: map[string]any{"name": "ss1"}, want: "ss1"},
		// The account reaches the command: it refuses one the server does not serve.
		mcpJackStep{tool: "server_rotate", args: map[string]any{"name": "ss1", "account": "nobody"}, want: "not served", failed: true},
	)
	if s, _ := saved().GetServer("ss1"); s == nil || s.Port != 18389 || s.PublicHost != "other.example" {
		t.Fatalf("server = %+v", s)
	}

	nodes, failed := mcpJackCall(t, home, "node_list", map[string]any{"provider": "primary", "country": "DE"})
	var listed struct {
		Nodes []struct {
			ID string `json:"id"`
		} `json:"nodes"`
	}
	if err := json.Unmarshal([]byte(nodes), &listed); err != nil || failed || len(listed.Nodes) == 0 {
		t.Fatalf("nodes: %s %v", nodes, err)
	}
	node := "primary/" + listed.Nodes[0].ID
	run(
		mcpJackStep{tool: "diag_dial", args: map[string]any{"node": node, "samples": 1.0, "idle": "off"}, want: "url_host"},
		mcpJackStep{tool: "stats", args: map[string]any{"since": "1h", "by": "account", "provider": "primary", "country": "DE", "node": node, "account": "alice"}, want: "STATS_UNAVAILABLE", failed: true},
		mcpJackStep{tool: "status", args: nil, want: "running"},
		mcpJackStep{tool: "status", args: map[string]any{"full": true}, want: "running"},
		mcpJackStep{tool: "doctor", args: nil, want: "checks"},
		mcpJackStep{tool: "server_remove", args: map[string]any{"name": "ss1"}, want: "ss1"},
		mcpJackStep{tool: "account_remove", args: map[string]any{"account": "bob"}, want: "bob"},
		mcpJackStep{tool: "account_remove", args: map[string]any{"account": "alice"}, want: "alice"},
		mcpJackStep{tool: "provider_remove", args: map[string]any{"provider": "primary"}, want: "primary"},
	)
	if cfg := saved(); len(cfg.Accounts) != 0 || len(cfg.Servers) != 0 || len(cfg.Subscriptions) != 0 {
		t.Fatalf("left: %d accounts, %d servers, %d subscriptions", len(cfg.Accounts), len(cfg.Servers), len(cfg.Subscriptions))
	}

	var missed []string
	for _, tool := range mcpJackTools {
		if !used[tool.name] {
			missed = append(missed, tool.name)
		}
	}
	slices.Sort(missed)
	if len(missed) > 0 {
		t.Fatalf("tools without a step: %v", missed)
	}
}

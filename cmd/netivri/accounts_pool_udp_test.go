package main

import (
	"errors"
	"testing"

	"github.com/PHPCraftdream/netivri/internal/cli"
	"github.com/PHPCraftdream/netivri/internal/config"
	"github.com/PHPCraftdream/netivri/internal/subscription"
)

// udpRaw builds a subscription node mapping of the given type.
func udpRaw(typ string, extra map[string]any) subscription.Node {
	raw := map[string]any{"type": typ, "name": typ}
	for k, v := range extra {
		raw[k] = v
	}
	return subscription.Node{ID: typ, Country: "DE", Raw: raw}
}

func udpNode(id, typ string, extra map[string]any) subscription.Node {
	n := udpRaw(typ, extra)
	n.ID = id
	return n
}

func nodeIDs(pool routePool) []string {
	var out []string
	for _, n := range pool.nodes {
		for _, raw := range n {
			id, _ := raw["type"].(string)
			out = append(out, id)
		}
	}
	return out
}

func TestNodeUDPDialTable(t *testing.T) {
	yes := []map[string]any{
		{"type": "hysteria"}, {"type": "hysteria2"}, {"type": "tuic"},
		{"type": "shadowquic"}, {"type": "wireguard"},
		{"type": "hysteria2", "quic": map[string]any{"public-key": "k"}},           // unrelated fields ignored
		{"type": "vmess", "network": "kcp", "plugin": map[string]any{"mode": "x"}}, // unrelated fields ignored
		{"type": "masque"}, // default network is QUIC (UDP)
		{"type": "masque", "network": "h3-l4proxy"},
		{"type": "trusttunnel", "quic": true}, // QUIC transport dials UDP
		{"type": "trusttunnel", "QUIC": true}, // case-insensitive key
		{"type": "HYSTERIA2"},                 // case-insensitive
		{"type": "mieru", "transport": "UDP"},
		{"type": "openvpn"}, // absent proto defaults to udp
		{"type": "openvpn", "proto": "udp4"},
		{"type": "openvpn", "proto": "udp"},
		{"type": "ss", "plugin": "kcptun", "plugin-opts": map[string]any{}},
		{"type": "vmess", "network": "kcp"}, // exact vendor literal
		{"type": "vmess", "network": "mkcp"},
		{"TYPE": "vmess", "NETWORK": "kcp"}, // upper keys, exact lowercase value
		{"type": "vless", "tls": true, "NETWORK": "xhttp", "alpn": []any{"h3"}},
		{"type": "vless", "tls": true, "network": "xhttp", "alpn": []string{"h3"}},
		{"type": "vless", "tls": true, "network": "xhttp", "alpn": []any{"h3"},
			"reality-opts": map[string]any{"public-key": ""}}, // present empty public-key parses to nil: h3 stays
		{"type": "vless", "tls": true, "network": "xhttp", "alpn": []any{"h3"},
			"xhttp-opts": map[string]any{"download-settings": map[string]any{"server": "d.example"}}}, // download inherits top alpn
		// Real download-only h3: upload over h2/TLS, download over h3/TLS.
		{"type": "vless", "tls": true, "network": "xhttp", "alpn": []any{"h2"},
			"xhttp-opts": map[string]any{"download-settings": map[string]any{"alpn": []any{"h3"}, "tls": true}}},
		// Download-only h3 with inherited TLS, uppercase nested keys.
		{"type": "vless", "tls": true, "network": "xhttp", "alpn": []any{"h2"},
			"XHTTP-OPTS": map[string]any{"DOWNLOAD-SETTINGS": map[string]any{"ALPN": []any{"h3"}}}},
		// Download-only h3 with explicit download TLS true, top TLS false.
		{"type": "vless", "tls": false, "network": "xhttp", "alpn": []any{"h2"},
			"xhttp-opts": map[string]any{"download-settings": map[string]any{"alpn": []any{"h3"}, "tls": true}}},
		// Download security override: top REALITY key, ds REALITY-OPTS empty key, ds alpn h3.
		{"type": "vless", "tls": true, "network": "xhttp", "alpn": []any{"h2"}, "reality-opts": map[string]any{"public-key": "CQAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"},
			"xhttp-opts": map[string]any{"download-settings": map[string]any{"tls": true, "alpn": []any{"h3"}, "REALITY-OPTS": map[string]any{"public-key": ""}}}},
		{"type": "vless", "tls": true, "network": "xhttp", "alpn": []any{"h3"},
			"XHTTP_OPTS": map[string]any{"DOWNLOAD-SETTINGS": map[string]any{}}}, // '_' key and nested key case
		{"type": "masque", "network": "H2"},  // not the vendor literal: QUIC
		{"type": "masque", "network": "h2 "}, // not the vendor literal: QUIC
	}
	for _, raw := range yes {
		if !nodeUDPDial(raw) {
			t.Errorf("nodeUDPDial(%v) = false, want true", raw)
		}
	}
	no := []map[string]any{
		{"type": "trojan"}, {"type": "vless"}, {"type": "vmess"},
		{"type": "anytls"}, {"type": "ssh"}, {"type": "snell"},
		{"type": "ssr"}, {"type": "trusttunnel"},
		{"type": "trusttunnel", "quic": false},
		{"type": "masque", "network": "h2"}, // exact vendor match: TCP
		{"type": "sudoku"},
		{"type": "gost-relay"}, // stream dial is TCP; only UDP relay is UDP
		{"type": "mieru"}, {"type": "mieru", "transport": "TCP"},
		{"type": "openvpn", "proto": "tcp4"},
		{"type": "openvpn", "proto": " tcp "}, // trimmed, still TCP
		{"type": "ss"}, {"type": "ss", "plugin": "obfs"},
		{"type": "ss", "plugin": "KCPTUN"},  // exact vendor value only
		{"type": "masque", "Network": "h2"}, // upper key, exact vendor value: TCP
		{"type": "openvpn", "Proto": "tcp"}, // upper key, TCP
		{"type": "ss", "plugin": "v2ray-plugin"}, {"type": "ss", "plugin": "shadow-tls"},
		{"type": "vmess"}, {"type": "vmess", "network": "KCP"}, // exact vendor literal only
		{"type": "vmess", "network": "ws", "NETWORK": "kcp"}, // exact key wins the precedence
		{"type": "vless"}, {"type": "vless", "network": "xhttp"},
		{"type": "vless", "network": "xhttp", "alpn": []any{"h3"}},                          // h3 needs tls
		{"type": "vless", "tls": true, "network": "xhttp", "alpn": []any{"H3"}},             // exact literal only
		{"type": "vless", "tls": true, "network": "xhttp", "alpn": []any{"h3", "http/1.1"}}, // h3-only only
		{"type": "vless", "tls": true, "network": "xhttp", "alpn": []any{"h3"},
			"reality-opts": map[string]any{"public-key": "CQAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"}}, // security modes forbid h3
		{"type": "vless", "network": "xhttp", "alpn": []any{"h3"},
			"xhttp-opts": map[string]any{"download-settings": map[string]any{"tls": true, "mode": "x"}, "mode": "stream-one"}}, // stream-one rejects download-settings
		{"type": "vless", "tls": false, "network": "xhttp", "alpn": []any{"h3"},
			"xhttp-opts": map[string]any{"download-settings": map[string]any{}}}, // download inherits tls=false
		{"type": "vless", "tls": false, "network": "xhttp", "alpn": []any{"h2"},
			"xhttp-opts": map[string]any{"download-settings": map[string]any{"alpn": []any{"h3"}, "tls": false}}}, // explicit TLS false
	}
	for _, raw := range no {
		if nodeUDPDial(raw) {
			t.Errorf("nodeUDPDial(%v) = true, want false", raw)
		}
	}
}

func TestUDPMixedTypesBehindPre(t *testing.T) {
	pre := config.HopList{"socks5://hop.example:1080"}
	accounts := []config.Account{{Login: "alice", Provider: "p", ExitCountry: "DE", PreSOCKS5: pre}}
	snapshots := map[string]*subscription.Snapshot{"p": snap(
		udpNode("1", "openvpn", nil),                              // default proto is UDP: dropped
		udpNode("2", "openvpn", map[string]any{"proto": "udp4"}),  // dropped
		udpNode("3", "trusttunnel", map[string]any{"quic": true}), // dropped
		udpNode("4", "masque", map[string]any{"network": "h2"}),   // TCP: kept
		udpNode("5", "trojan", nil),                               // TCP: kept
	)}
	pool, err := buildAccountRoutePool(accounts, snapshots, nil, nil)
	if err != nil {
		t.Fatalf("buildAccountRoutePool: %v", err)
	}
	if ids := nodeIDs(pool); len(ids) != 2 || ids[0] != "masque" || ids[1] != "trojan" {
		t.Fatalf("mixed pool nodes = %v, want masque+trojan", ids)
	}
}

func TestUDPOutBehindAccountPre(t *testing.T) {
	pre := config.HopList{"socks5://hop.example:1080"}
	accounts := []config.Account{{Login: "alice", Provider: "p", ExitCountry: "DE", PreSOCKS5: pre}}
	snapshots := map[string]*subscription.Snapshot{"p": snap(
		udpNode("1", "trojan", nil), udpNode("2", "hysteria2", nil),
	)}
	pool, err := buildAccountRoutePool(accounts, snapshots, nil, nil)
	if err != nil {
		t.Fatalf("buildAccountRoutePool: %v", err)
	}
	if ids := nodeIDs(pool); len(ids) != 1 || ids[0] != "trojan" {
		t.Fatalf("pool nodes = %v, want only the TCP node", ids)
	}
}

func TestUDPOutKeptWithoutPre(t *testing.T) {
	for _, pre := range []config.HopList{nil, {"none"}} {
		accounts := []config.Account{{Login: "alice", Provider: "p", ExitCountry: "DE", PreSOCKS5: pre}}
		snapshots := map[string]*subscription.Snapshot{"p": snap(
			udpNode("1", "tuic", nil), udpNode("2", "wireguard", nil),
		)}
		pool, err := buildAccountRoutePool(accounts, snapshots, nil, nil)
		if err != nil {
			t.Fatalf("buildAccountRoutePool: %v", err)
		}
		if len(nodeIDs(pool)) != 2 {
			t.Fatalf("no-pre route lost its UDP nodes: %v", nodeIDs(pool))
		}
	}
}

func TestUDPOutGlobalPreExcludes(t *testing.T) {
	pre := config.HopList{"http://hop.example:8080"}
	accounts := []config.Account{{Login: "alice", Provider: "p", ExitCountry: "DE"}}
	snapshots := map[string]*subscription.Snapshot{"p": snap(
		udpNode("1", "tuic", nil), udpNode("2", "trojan", nil),
	)}
	pool, err := buildAccountRoutePool(accounts, snapshots, pre, nil)
	if err != nil {
		t.Fatalf("buildAccountRoutePool: %v", err)
	}
	if ids := nodeIDs(pool); len(ids) != 1 || ids[0] != "trojan" {
		t.Fatalf("global pre pool nodes = %v, want only the TCP node", ids)
	}
}

func TestUDPOutProviderPreExcludesPerNodeWhileOtherProviderKeeps(t *testing.T) {
	pre := config.HopList{"socks5://hop.example:1080"}
	subs := []config.Subscription{
		{Name: "chained", PreSOCKS5: pre},
		{Name: "plain"},
	}
	accounts := []config.Account{{Login: "alice", Provider: "chained,plain", ExitCountry: "DE"}}
	snapshots := map[string]*subscription.Snapshot{
		"chained": snap(udpNode("1", "hysteria2", nil)),
		"plain":   snap(udpNode("2", "hysteria2", nil)),
	}
	pool, err := buildAccountRoutePoolHops(accounts, snapshots, nil, nil, hopsOf(subs))
	if err != nil {
		t.Fatalf("buildAccountRoutePoolHops: %v", err)
	}
	// Mixed pool: the chained provider's UDP node is gone, the plain
	// provider's stays; labels, tiers and the per-node pre stay aligned.
	if ids := nodeIDs(pool); len(ids) != 1 {
		t.Fatalf("mixed pool nodes = %v, want only the unchained provider's node", ids)
	}
	key := pool.accountRoutes["alice"]
	if len(pool.labels[key]) != 1 || len(pool.tiers[key]) != 1 || len(pool.nodePre[key]) != 1 {
		t.Fatal("pool sides out of alignment")
	}
}

func TestUDPOutAccountNoneOverridesProviderPre(t *testing.T) {
	pre := config.HopList{"socks5://hop.example:1080"}
	subs := []config.Subscription{{Name: "p", PreSOCKS5: pre}}
	accounts := []config.Account{{Login: "alice", Provider: "p", ExitCountry: "DE", PreSOCKS5: config.HopList{"none"}}}
	snapshots := map[string]*subscription.Snapshot{"p": snap(udpNode("1", "hysteria2", nil))}
	pool, err := buildAccountRoutePoolHops(accounts, snapshots, nil, nil, hopsOf(subs))
	if err != nil {
		t.Fatalf("buildAccountRoutePoolHops: %v", err)
	}
	if len(nodeIDs(pool)) != 1 {
		t.Fatalf("account none did not override the provider pre: %v", nodeIDs(pool))
	}
}

func TestUDPOutAllNodesBehindPreFailsClosed(t *testing.T) {
	pre := config.HopList{"socks5://hop.example:1080"}
	accounts := []config.Account{{Login: "alice", Provider: "p", ExitCountry: "DE", PreSOCKS5: pre}}
	snapshots := map[string]*subscription.Snapshot{"p": snap(
		udpNode("1", "hysteria2", nil), udpNode("2", "tuic", nil),
	)}
	_, err := buildAccountRoutePool(accounts, snapshots, nil, nil)
	var ce *cli.Error
	if !errors.As(err, &ce) || ce.Code != "NO_NODES_FOR_COUNTRY" || ce.Exit != cli.ExitNotFound {
		t.Fatalf("error = %v, want NO_NODES_FOR_COUNTRY (exit 5)", err)
	}
	if ce.Message != "no nodes available for country DE of provider \"p\"; every node dials UDP, which cannot pass the TCP-only pre proxy chain" {
		t.Fatalf("message = %q", ce.Message)
	}
}

// TestUDPXHTTPAndMKCPBehindPre: vmess kcp/mkcp and vless xhttp h3 dial UDP,
// so they drop behind a pre chain like the always-UDP types.
func TestUDPXHTTPAndMKCPBehindPre(t *testing.T) {
	pre := config.HopList{"socks5://hop.example:1080"}
	accounts := []config.Account{{Login: "alice", Provider: "p", ExitCountry: "DE", PreSOCKS5: pre}}
	for _, pre := range []config.HopList{pre, nil} {
		accounts[0].PreSOCKS5 = pre
		snapshots := map[string]*subscription.Snapshot{"p": snap(
			udpNode("1", "vmess", map[string]any{"network": "mkcp"}),
			udpNode("2", "vless", map[string]any{"tls": true, "network": "xhttp", "alpn": []string{"h3"}}),
			udpNode("3", "vless", map[string]any{"network": "xhttp"}), // TCP: kept
			udpNode("4", "trojan", nil),
		)}
		pool, err := buildAccountRoutePool(accounts, snapshots, nil, nil)
		if err != nil {
			t.Fatalf("buildAccountRoutePool: %v", err)
		}
		ids := nodeIDs(pool)
		if pre != nil {
			if len(ids) != 2 || ids[0] != "vless" || ids[1] != "trojan" {
				t.Fatalf("behind pre pool nodes = %v, want the two TCP nodes", ids)
			}
		} else if len(ids) != 4 {
			t.Fatalf("no-pre pool nodes = %v, want all four", ids)
		}
	}
}

func TestUDPOutProxyOnlyRouteUntouched(t *testing.T) {
	pre := config.HopList{"socks5://hop.example:1080"}
	accounts := []config.Account{{Login: "alice", PreSOCKS5: pre}}
	pool, err := buildAccountRoutePool(accounts, nil, nil, nil)
	if err != nil {
		t.Fatalf("buildAccountRoutePool: %v", err)
	}
	key := pool.accountRoutes["alice"]
	if len(pool.nodes[key]) != 1 {
		t.Fatalf("proxy-only route nodes = %d, want the @proxy node", len(pool.nodes[key]))
	}
	if pool.routePre[key][0] != "none" {
		t.Fatal("proxy-only route pre not none")
	}
}

package main

import (
	"strings"
	"testing"

	"github.com/PHPCraftdream/netivri/internal/config"
)

func TestProxyRoute(t *testing.T) {
	accounts := []config.Account{
		{Login: "chain", PreSOCKS5: config.HopList{"socks5://u:secret-one@pre.example:1080", "http://pre2.example:8080"}, PostSOCKS5: config.HopList{"socks5://post.example:1080"}},
		{Login: "global"},
		{Login: "off", PreSOCKS5: config.HopList{"none"}},
		{Login: "direct", Exit: "direct", PreSOCKS5: config.HopList{"socks5://pre.example:1080"}},
	}
	pool, err := buildAccountRoutePool(accounts, nil, config.HopList{"socks5://global.example:1080"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, login := range []string{"global", "off"} {
		if _, ok := pool.accountRoutes[login]; ok {
			t.Errorf("%s got a route from a pre list it has none of", login)
		}
	}
	if key, ok := pool.accountRoutes["direct"]; ok && len(pool.nodes[key]) != 0 {
		t.Errorf("a direct account got nodes: %d", len(pool.nodes[key]))
	}

	key, ok := pool.accountRoutes["chain"]
	if !ok {
		t.Fatal("no route for an account with pre proxies only")
	}
	nodes := pool.nodes[key]
	if len(nodes) != 2 || nodes[0]["server"] != "pre.example" || nodes[0]["type"] != "socks5" || nodes[1]["server"] != "pre2.example" || nodes[1]["type"] != "http" {
		t.Fatalf("nodes = %v", nodes)
	}
	if len(pool.tiers[key]) != 2 || len(pool.labels[key]) != 2 || pool.labels[key][0] == pool.labels[key][1] {
		t.Errorf("tiers %v, labels %v", pool.tiers[key], pool.labels[key])
	}
	if post := pool.routePost[key]; len(post) != 1 || post[0] != "socks5://post.example:1080" {
		t.Errorf("post hops = %d", len(post))
	}
	if pre := pool.routePre[key]; !isNoneHops(pre) {
		t.Errorf("the proxies are nodes and must not be a pre hop too: %d hops", len(pre))
	}
	for _, info := range pool.infos {
		if strings.Contains(info.Label+info.Name, "secret-one") {
			t.Error("a password reached the node info")
		}
	}
	if strings.Contains(key, "secret-one") {
		t.Error("a password reached the route key")
	}
}

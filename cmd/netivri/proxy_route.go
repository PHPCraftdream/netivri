package main

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net"
	"strconv"

	"github.com/PHPCraftdream/netivri/internal/config"
	"github.com/PHPCraftdream/netivri/internal/core"
	"github.com/PHPCraftdream/netivri/internal/stats"
)

// proxyProvider names the nodes made of pre proxies; no subscription can have
// this name.
const proxyProvider = "@proxy"

// proxyRoute reports an account without a VPN node whose own pre proxies stand
// for one. The global pre never does.
func proxyRoute(a config.Account) bool {
	return a.Exit != "direct" && a.Provider == "" && a.ExitCountry == "" &&
		len(a.PreSOCKS5) > 0 && !isNoneHops(a.PreSOCKS5)
}

// proxyDemand is the route of such an account: its pre proxies as nodes, then
// the post hop.
func proxyDemand(a config.Account, post config.HopList) routeDemand {
	multiPool := len(a.PreSOCKS5) > 1 || len(post) > 1
	return routeDemand{
		key: routeIdentityKey(a.Login, "", "", a.PreSOCKS5, post, multiPool),
		pre: config.HopList{"none"}, post: post, proxies: a.PreSOCKS5,
	}
}

// fillProxyNodes adds the proxies of route d to pool as the nodes of one tier.
// Labels and names hold no password.
func fillProxyNodes(pool *routePool, infoSeen map[string]bool, d routeDemand) error {
	used := make(map[string]bool, len(d.proxies))
	for i, uri := range d.proxies {
		node, err := core.ProxyMapping(uri)
		if err != nil {
			return err
		}
		delete(node, "name")
		host, _ := node["server"].(string)
		port, _ := node["port"].(string)
		user, _ := node["username"].(string)
		address := net.JoinHostPort(host, port)
		sum := sha256.Sum256(fmt.Appendf(nil, "%v\x00%v\x00%s\x00%s", node["type"], node["tls"], user, address))
		label := nodeLabel(proxyProvider, hex.EncodeToString(sum[:8]))
		if used[label] {
			label += "-" + strconv.Itoa(i)
		}
		used[label] = true
		pool.nodes[d.key] = append(pool.nodes[d.key], node)
		pool.labels[d.key] = append(pool.labels[d.key], label)
		pool.tiers[d.key] = append(pool.tiers[d.key], 0)
		if !infoSeen[label] {
			infoSeen[label] = true
			pool.infos = append(pool.infos, stats.NodeInfo{Label: label, Provider: proxyProvider, Name: stats.SanitizeName(address)})
		}
	}
	return nil
}

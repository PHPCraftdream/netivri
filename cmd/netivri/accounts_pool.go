package main

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/PHPCraftdream/netivri/internal/angel"
	"github.com/PHPCraftdream/netivri/internal/cli"
	"github.com/PHPCraftdream/netivri/internal/config"
	"github.com/PHPCraftdream/netivri/internal/core"
	"github.com/PHPCraftdream/netivri/internal/stats"
	"github.com/PHPCraftdream/netivri/internal/subscription"
	"github.com/metacubex/mihomo/adapter/outbound"
	"github.com/metacubex/mihomo/common/structure"
)

// routeLists returns the canonical provider and country lists of an account:
// blanks dropped, codes upper-cased, a repeated item kept once (the first).
func routeLists(a config.Account) (providers, countries []string) {
	providers, _ = config.ParseProviderList(a.Provider)
	countries, _ = config.ParseCountryList(a.ExitCountry)
	return providers, countries
}

// routeKey builds the opaque route key of a (providers, countries) pair, each
// a canonical comma-separated list that may be empty.
func routeKey(providers, countries string) string {
	return providers + "~" + countries
}

// credentialRouteKey keeps credentials out of core route keys and Mihomo rule names.
func credentialRouteKey(providers, countries, pre, post string, extra ...string) string {
	payload := strings.Join(append([]string{providers, countries, pre, post}, extra...), "\x00")
	sum := sha256.Sum256([]byte(payload))
	return routeKey(providers, countries) + "~" + hex.EncodeToString(sum[:])
}

func credentialRouteKeyHops(providers, countries string, pre, post config.HopList, extra ...string) string {
	if len(pre) <= 1 && len(post) <= 1 {
		var scalarPre, scalarPost string
		if len(pre) == 1 {
			scalarPre = pre[0]
		}
		if len(post) == 1 {
			scalarPost = post[0]
		}
		return credentialRouteKey(providers, countries, scalarPre, scalarPost, extra...)
	}
	payload := appendRouteIdentity(nil, providers)
	payload = appendRouteIdentity(payload, countries)
	payload = appendRouteHopIdentity(payload, pre)
	payload = appendRouteHopIdentity(payload, post)
	for _, value := range extra {
		payload = appendRouteIdentity(payload, value)
	}
	sum := sha256.Sum256(payload)
	return routeKey(providers, countries) + "~" + hex.EncodeToString(sum[:])
}

func routeIdentityKey(login, providers, countries string, pre, post config.HopList, multiPool bool, extra ...string) string {
	if !multiPool {
		return credentialRouteKeyHops(providers, countries, pre, post, extra...)
	}
	// Pools can be edited or reordered without changing the logical route
	// that core uses to find predecessor pool health and bindings. The route
	// identity depends on login/providers/countries, not mutable pool levels.
	payload := providers + "\x00" + countries + "\x00pool\x00" + login
	sum := sha256.Sum256([]byte(payload))
	return routeKey(providers, countries) + "~" + hex.EncodeToString(sum[:])
}

func appendRouteIdentity(dst []byte, value string) []byte {
	var size [8]byte
	binary.BigEndian.PutUint64(size[:], uint64(len(value)))
	dst = append(dst, size[:]...)
	return append(dst, value...)
}

func appendRouteHopIdentity(dst []byte, hops config.HopList) []byte {
	var size [8]byte
	binary.BigEndian.PutUint64(size[:], uint64(len(hops)))
	dst = append(dst, size[:]...)
	for _, hop := range hops {
		dst = appendRouteIdentity(dst, hop)
	}
	return dst
}

func tagArgs(tag string) []string {
	if tag == "" {
		return nil
	}
	return []string{tag}
}

// snapshotDemand tells which stored snapshots the account routes read: all of them
// when a non-direct route has countries but no provider, else only named ones.
func snapshotDemand(accounts []config.Account) (all bool, named map[string]bool) {
	named = make(map[string]bool)
	for _, a := range accounts {
		if a.Exit == "direct" {
			continue
		}
		providers, countries := routeLists(a)
		if len(providers) == 0 && len(countries) == 0 {
			continue
		}
		if len(providers) > 0 {
			for _, p := range providers {
				named[p] = true
			}
		} else if len(countries) > 0 {
			all = true
		}
	}
	return all, named
}

// accountRoutePool loads the stored snapshots the accounts' routes need and
// builds the per-account route pool for `up`. Snapshots no route reads are
// not touched, so a broken one cannot block unrelated accounts.
func accountRoutePool(home string, cfg *config.Config) (routePool, error) {
	return accountRoutePoolWith(home, cfg, nil)
}

// accountRoutePoolWith is accountRoutePool with some snapshots taken from
// override instead of the store: the way to ask whether a fetched snapshot
// would still leave every route with nodes before it is stored.
func accountRoutePoolWith(home string, cfg *config.Config, override map[string]*subscription.Snapshot) (routePool, error) {
	store := subscription.NewStore(filepath.Join(home, "subscriptions"))
	all, named := snapshotDemand(cfg.Accounts)
	snapshots := make(map[string]*subscription.Snapshot, len(cfg.Subscriptions))
	for _, sub := range cfg.Subscriptions {
		if !all && !named[sub.Name] {
			continue
		}
		if snap, ok := override[sub.Name]; ok {
			snapshots[sub.Name] = snap
			continue
		}
		snap, err := store.Load(sub.Name)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return routePool{}, snapshotError(sub.Name)
		}
		snapshots[sub.Name] = snap
	}
	return buildAccountRoutePoolHops(cfg.Accounts, snapshots, cfg.Chain.PreSOCKS5, cfg.Chain.PostSOCKS5, hopsOf(cfg.Subscriptions))
}

// routePool is the outcome of buildAccountRoutePool: the nodes of every
// route, a stable label per node and a priority tier per node (same order), and
// each account's route key. infos describes every distinct node for the
// statistics store.
type routePool struct {
	nodes         map[string][]map[string]any
	labels        map[string][]string
	tiers         map[string][]int
	infos         []stats.NodeInfo
	accountRoutes map[string]string
	routePre      map[string]config.HopList
	routePost     map[string]config.HopList
	// nodePre and nodePost hold, for the routes whose nodes take provider
	// hops, one effective hop list per node (same order as nodes).
	nodePre  map[string][]config.HopList
	nodePost map[string][]config.HopList
}

// providerHops are the provider-level hops by provider name: the middle level
// of the cascade global -> provider -> account.
type providerHopValidation struct {
	preField, postField string
	pre, post           config.HopList
}

type providerHops struct {
	pre, post  map[string]config.HopList
	validation []providerHopValidation
}

func hopsOf(subs []config.Subscription) providerHops {
	h := providerHops{pre: map[string]config.HopList{}, post: map[string]config.HopList{}}
	for i, s := range subs {
		if len(s.PreSOCKS5) > 0 {
			h.pre[s.Name] = s.PreSOCKS5
		}
		if len(s.PostSOCKS5) > 0 {
			h.post[s.Name] = s.PostSOCKS5
		}
		h.validation = append(h.validation, providerHopValidation{
			preField:  fmt.Sprintf("subscriptions[%d].pre_socks5", i),
			postField: fmt.Sprintf("subscriptions[%d].post_socks5", i),
			pre:       s.PreSOCKS5,
			post:      s.PostSOCKS5,
		})
	}
	return h
}

// tag fingerprints provider hop lists that reach nodes of a route whose
// account leaves a side to inherit; "" when none do.
func (h providerHops) tag(providers []string, rawPre, rawPost config.HopList) string {
	type providerHopIdentity struct {
		Name string
		Pre  config.HopList
		Post config.HopList
	}
	var parts []providerHopIdentity
	var singletonParts []string
	allSingleton := true
	for _, name := range providers {
		pre, post := config.HopList(nil), config.HopList(nil)
		if len(rawPre) == 0 {
			pre = h.pre[name]
		}
		if len(rawPost) == 0 {
			post = h.post[name]
		}
		if len(pre) > 0 || len(post) > 0 {
			parts = append(parts, providerHopIdentity{Name: name, Pre: pre, Post: post})
			if len(pre) > 1 || len(post) > 1 {
				allSingleton = false
			}
		}
		if len(pre) <= 1 && len(post) <= 1 && (len(pre) > 0 || len(post) > 0) {
			singletonParts = append(singletonParts, name+"\x01"+singleHopValue(pre)+"\x01"+singleHopValue(post))
		}
	}
	if len(parts) == 0 {
		return ""
	}
	if allSingleton {
		return strings.Join(singletonParts, "\x02")
	}
	return string(jsonText(parts))
}

func (h providerHops) hasMulti(providers []string, rawPre, rawPost config.HopList) bool {
	for _, name := range providers {
		if len(rawPre) == 0 && len(h.pre[name]) > 1 || len(rawPost) == 0 && len(h.post[name]) > 1 {
			return true
		}
	}
	return false
}
func singleHopValue(hops config.HopList) string {
	if len(hops) == 0 {
		return ""
	}
	return hops[0]
}

// nodeLabel is the stable identity of a node in statistics and bindings.
func nodeLabel(provider, id string) string {
	return provider + "/" + id
}

// buildAccountRoutePool is a pure function over the stored snapshots: for
// every account with providers and/or exit countries it collects the route's
// nodes per docs/design/accounts.md. A route is a list of tiers, tried in
// order: the countries in the order listed, and within a country the
// providers in the order listed; a tier holds the nodes of one (country,
// provider) pair by ascending node id. Without a provider list every
// provider shares one tier per country (ascending node id, ties by provider
// name); without a country list the tiers are the providers alone. An account
// with neither has no route. A route without any node is a hard error: `up`
// fails closed.
func inheritChain(account, global config.HopList) config.HopList {
	return config.InheritHops(account, global)
}

func isNoneHops(hops config.HopList) bool {
	return len(hops) == 1 && strings.EqualFold(hops[0], "none")
}

// firstTierLabels returns the labels of the nodes of the first tier of any
// route: the nodes an account uses while it is healthy, so the ones whose
// trouble is worth a warning.
func (p routePool) firstTierLabels() map[string]bool {
	first := map[string]bool{}
	for key, tiers := range p.tiers {
		if len(tiers) == 0 {
			continue
		}
		lowest := tiers[0]
		for _, t := range tiers {
			lowest = min(lowest, t)
		}
		for i, t := range tiers {
			if t == lowest && i < len(p.labels[key]) {
				first[p.labels[key][i]] = true
			}
		}
	}
	return first
}

func buildAccountRoutePool(accounts []config.Account, snapshots map[string]*subscription.Snapshot, globalPre, globalPost config.HopList) (routePool, error) {
	return buildAccountRoutePoolHops(accounts, snapshots, globalPre, globalPost, providerHops{})
}

func buildAccountRoutePoolHops(accounts []config.Account, snapshots map[string]*subscription.Snapshot, globalPre, globalPost config.HopList, hops providerHops) (routePool, error) {
	return buildAccountRoutePoolHopsWithValidation(accounts, snapshots, globalPre, globalPost, hops, config.ValidateHopList)
}

func buildAccountRoutePoolHopsWithValidation(accounts []config.Account, snapshots map[string]*subscription.Snapshot, globalPre, globalPost config.HopList, hops providerHops, validate func(field string, hops config.HopList) error) (routePool, error) {
	if err := validateRouteHops(validate, accounts, globalPre, globalPost, hops); err != nil {
		return routePool{}, err
	}
	pool := routePool{
		nodePre:       map[string][]config.HopList{},
		nodePost:      map[string][]config.HopList{},
		nodes:         map[string][]map[string]any{},
		labels:        map[string][]string{},
		tiers:         map[string][]int{},
		accountRoutes: map[string]string{},
		routePre:      map[string]config.HopList{},
		routePost:     map[string]config.HopList{},
	}
	infoSeen := make(map[string]bool)
	wanted := collectRouteDemands(accounts, sortedSnapshotNames(snapshots), globalPre, globalPost, hops, &pool)
	if len(wanted) == 0 {
		return pool, nil
	}
	// Deterministic provider order: sorted provider names.
	allProviders := sortedSnapshotNames(snapshots)
	for _, d := range wanted {
		pool.routePre[d.key], pool.routePost[d.key] = d.pre, d.post
		if d.direct {
			pool.routePre[d.key] = config.HopList{"none"}
			pool.routePost[d.key] = d.post
			continue
		}
		if len(d.proxies) > 0 {
			if err := fillProxyNodes(&pool, infoSeen, d); err != nil {
				return routePool{}, err
			}
			continue
		}
		skipped := fillDemandNodes(&pool, infoSeen, d, snapshots, hops, allProviders)
		if len(pool.nodes[d.key]) == 0 {
			err := noNodesError(d.providers, d.countries)
			if skipped {
				// Every node dialed UDP and was dropped for the pre chain.
				var ce *cli.Error
				if errors.As(err, &ce) {
					ce.Message += "; " + udpPreChainReason
				}
			}
			return routePool{}, err
		}
	}
	return pool, nil
}

// hopField is one hop list with the config field it is reported under.
type hopField struct {
	field string
	hops  config.HopList
}

func validateHopFields(validate func(field string, hops config.HopList) error, fields ...hopField) error {
	for _, f := range fields {
		if err := validate(f.field, f.hops); err != nil {
			return err
		}
	}
	return nil
}

// validateRouteHops checks the global, provider and account hop lists in that order.
func validateRouteHops(validate func(field string, hops config.HopList) error, accounts []config.Account, globalPre, globalPost config.HopList, hops providerHops) error {
	if err := validateHopFields(validate, hopField{"chain.pre_socks5", globalPre}, hopField{"chain.post_socks5", globalPost}); err != nil {
		return err
	}
	for _, provider := range hops.validation {
		if err := validateHopFields(validate, hopField{provider.preField, provider.pre}, hopField{provider.postField, provider.post}); err != nil {
			return err
		}
	}
	for i, account := range accounts {
		if err := validateHopFields(validate,
			hopField{fmt.Sprintf("accounts[%d].pre_socks5", i), account.PreSOCKS5},
			hopField{fmt.Sprintf("accounts[%d].post_socks5", i), account.PostSOCKS5},
		); err != nil {
			return err
		}
	}
	return nil
}

// sortedSnapshotNames returns the provider names of snapshots in ascending order.
func sortedSnapshotNames(snapshots map[string]*subscription.Snapshot) []string {
	names := make([]string, 0, len(snapshots))
	for name := range snapshots {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// routeDemand is one distinct route of the accounts and what to build for it.
type routeDemand struct {
	providers []string
	countries []string
	key       string
	pre       config.HopList
	post      config.HopList
	rawPre    config.HopList
	rawPost   config.HopList
	perNode   bool
	direct    bool
	// proxies are the nodes of a route made of the account's pre proxies.
	proxies config.HopList
}

// collectRouteDemands returns the distinct routes in account order, so the
// first failure is stable, and records each account's route key in pool.
func collectRouteDemands(accounts []config.Account, sortedProviders []string, globalPre, globalPost config.HopList, hops providerHops, pool *routePool) []routeDemand {
	seen := make(map[string]bool)
	var wanted []routeDemand
	for _, a := range accounts {
		d, ok := accountRouteDemand(a, sortedProviders, globalPre, globalPost, hops)
		if !ok {
			continue
		}
		pool.accountRoutes[a.Login] = d.key
		if !seen[d.key] {
			seen[d.key] = true
			wanted = append(wanted, d)
		}
	}
	return wanted
}

// accountRouteDemand returns the route of one account; ok is false when the
// account has no route.
func accountRouteDemand(a config.Account, sortedProviders []string, globalPre, globalPost config.HopList, hops providerHops) (routeDemand, bool) {
	providers, countries := routeLists(a)
	pre, post := inheritChain(a.PreSOCKS5, globalPre), inheritChain(a.PostSOCKS5, globalPost)
	if proxyRoute(a) {
		return proxyDemand(a, post), true
	}
	direct := a.Exit == "direct" || (len(providers) == 0 && len(countries) == 0)
	if a.Exit == "direct" {
		pre = config.HopList{"none"}
	}
	relevant := providers
	if len(relevant) == 0 {
		relevant = sortedProviders
	}
	tag := ""
	if !direct {
		tag = hops.tag(relevant, a.PreSOCKS5, a.PostSOCKS5)
	}
	multiPool := len(pre) > 1 || len(post) > 1 || hops.hasMulti(relevant, a.PreSOCKS5, a.PostSOCKS5)
	key := routeIdentityKey(a.Login, config.JoinList(providers), config.JoinList(countries), pre, post, multiPool, tagArgs(tag)...)
	if direct {
		// Keep implicit default-direct behavior unchanged. Explicit direct
		// accounts get distinct keys based on their effective post hop.
		if a.Exit != "direct" && (len(post) == 0 || (isNoneHops(post) && (!isNoneHops(a.PostSOCKS5) || len(globalPost) == 0 || isNoneHops(globalPost)))) {
			return routeDemand{}, false
		}
		pre = config.HopList{"none"}
		if a.Exit == "direct" && len(post) == 0 {
			post = config.HopList{"none"}
		}
		key = routeIdentityKey(a.Login, "", "", pre, post, len(pre) > 1 || len(post) > 1)
	}
	return routeDemand{providers: providers, countries: countries, key: key, pre: pre, post: post, rawPre: a.PreSOCKS5, rawPost: a.PostSOCKS5, perNode: tag != "", direct: direct}, true
}

// demandGroups splits the providers of a route into tiers of one country: one
// group per listed provider, or all providers together when none is listed.
func demandGroups(d routeDemand, allProviders []string) [][]string {
	if len(d.providers) == 0 {
		return [][]string{allProviders}
	}
	groups := make([][]string, 0, len(d.providers))
	for _, name := range d.providers {
		groups = append(groups, []string{name})
	}
	return groups
}

// routePoolNode is a candidate node of a route before it joins the pool.
type routePoolNode struct {
	provider string
	id       string
	country  string
	name     string
	raw      map[string]any
}

// collectPoolNodes returns the nodes of the providers in names that belong to
// country; for config.AnyCountry, the nodes of every country not in named.
func collectPoolNodes(snapshots map[string]*subscription.Snapshot, names []string, country string, named map[string]bool) []routePoolNode {
	var nodes []routePoolNode
	for _, name := range names {
		snap := snapshots[name]
		if snap == nil {
			continue
		}
		for _, n := range snap.Nodes {
			if country == config.AnyCountry {
				if named[n.Country] {
					continue
				}
			} else if n.Country != country {
				continue
			}
			nodes = append(nodes, routePoolNode{provider: name, id: n.ID, country: n.Country, name: stats.SanitizeName(n.Name), raw: n.Raw})
		}
	}
	return nodes
}

func sortPoolNodes(nodes []routePoolNode) {
	sort.Slice(nodes, func(i, j int) bool {
		if nodes[i].id != nodes[j].id {
			return nodes[i].id < nodes[j].id
		}
		return nodes[i].provider < nodes[j].provider
	})
}

// fillDemandNodes adds the nodes of route d to pool: country by country, then
// tier by tier, where a tier is the non-empty provider group of one country.
func fillDemandNodes(pool *routePool, infoSeen map[string]bool, d routeDemand, snapshots map[string]*subscription.Snapshot, hops providerHops, allProviders []string) (skipped bool) {
	groups := demandGroups(d, allProviders)
	countries := d.countries
	if len(countries) == 0 {
		countries = []string{config.AnyCountry}
	}
	// "*" takes the nodes of every country the list does not name.
	named := make(map[string]bool, len(countries))
	for _, c := range countries {
		named[c] = true
	}
	tier := 0
	for _, country := range countries {
		for _, names := range groups {
			nodes := collectPoolNodes(snapshots, names, country, named)
			if len(nodes) == 0 {
				continue
			}
			sortPoolNodes(nodes)
			added := 0
			for _, n := range nodes {
				// A UDP-dialing node cannot sit behind a chain hop, which is
				// always TCP (socks5/http/https); skip it.
				if udpNodeBehindPre(d, hops, n) {
					skipped = true
					continue
				}
				addRouteNode(pool, infoSeen, d, hops, tier, n)
				added++
			}
			// Skip a tier when every node of the group was dropped, so the
			// remaining tiers match what show prints.
			if added > 0 {
				tier++
			}
		}
	}
	return skipped
}

// udpNodeTypes always dial the node server over UDP (QUIC or WireGuard),
// verified in third_party/mihomo adapter/outbound.
var udpNodeTypes = map[string]bool{
	"hysteria": true, "hysteria2": true, "tuic": true,
	"shadowquic": true, "wireguard": true,
}

// optString reads one raw option key: the exact key wins, else one
// case-insensitive pass (all keys are single words).
func optString(raw map[string]any, key string) string {
	if v, ok := raw[key]; ok {
		s, _ := v.(string)
		return s
	}
	for k, v := range raw {
		if strings.EqualFold(k, key) {
			s, _ := v.(string)
			return s
		}
	}
	return ""
}

// proxyDecoder decodes raw vendor options into proxy-tagged structs.
func proxyDecoder() *structure.Decoder {
	return structure.NewDecoder(structure.Option{TagName: "proxy", WeaklyTypedInput: true, KeyReplacer: structure.DefaultKeyReplacer})
}

// h3OnlyALPN reports the vendor's h3 pick: exactly one ALPN entry, literal h3.
func h3OnlyALPN(alpn []string) bool {
	return len(alpn) == 1 && alpn[0] == "h3"
}

// vlessDialOptions mirrors only the vless fields the h3 decision reads; the
// decoder ignores every other key.
type vlessDialOptions struct {
	Network       string                     `proxy:"network,omitempty"`
	TLS           bool                       `proxy:"tls,omitempty"`
	ALPN          []string                   `proxy:"alpn,omitempty"`
	XHTTPOpts     outbound.XHTTPOptions      `proxy:"xhttp-opts,omitempty"`
	ShadowTLSOpts *outbound.ShadowTLSOptions `proxy:"shadow-tls-opts,omitempty"`
	RestlsOpts    *outbound.RestlsOptions    `proxy:"restls-opts,omitempty"`
	JLSOpts       *outbound.JLSOptions       `proxy:"jls-opts,omitempty"`
	RealityOpts   *outbound.RealityOptions   `proxy:"reality-opts,omitempty"`
}

// securityConfigured checks the vendor Parse empty predicates purely: any
// configured mode forbids xhttp HTTP/3; ds fields override, absent inherit.
func securityConfigured(o vlessDialOptions, ds *outbound.XHTTPDownloadSettings) bool {
	shadowTLS, restls, jls, reality := o.ShadowTLSOpts, o.RestlsOpts, o.JLSOpts, o.RealityOpts
	if ds != nil {
		if ds.ShadowTLSOpts != nil {
			shadowTLS = ds.ShadowTLSOpts
		}
		if ds.RestlsOpts != nil {
			restls = ds.RestlsOpts
		}
		if ds.JLSOpts != nil {
			jls = ds.JLSOpts
		}
		if ds.RealityOpts != nil {
			reality = ds.RealityOpts
		}
	}
	if shadowTLS != nil && (shadowTLS.Password != "" || shadowTLS.Version != 0) {
		return true
	}
	if restls != nil && (restls.Password != "" || restls.VersionHint != "" || restls.RestlsScript != "") {
		return true
	}
	if jls != nil && (jls.Username != "" || jls.Password != "") {
		return true
	}
	return reality != nil && reality.PublicKey != ""
}

// vlessUDPDial reports whether a vless node dials over xhttp HTTP/3.
func vlessUDPDial(raw map[string]any) bool {
	var o vlessDialOptions
	if proxyDecoder().Decode(raw, &o) != nil {
		return false
	}
	if o.Network != "xhttp" {
		return false
	}
	if h3OnlyALPN(o.ALPN) && o.TLS && !securityConfigured(o, nil) {
		return true
	}
	ds := o.XHTTPOpts.DownloadSettings
	if ds == nil {
		return false
	}
	// The vendor rejects download-settings together with mode "stream-one".
	if o.XHTTPOpts.Mode == "stream-one" {
		return false
	}
	tls := o.TLS
	if ds.TLS != nil {
		tls = *ds.TLS
	}
	alpn := o.ALPN
	if ds.ALPN != nil {
		alpn = *ds.ALPN
	}
	return h3OnlyALPN(alpn) && tls && !securityConfigured(o, ds)
}

// nodeUDPDial reports whether a node dials the node server over UDP, reading
// only the fields its type needs (vless via vlessUDPDial).
func nodeUDPDial(raw map[string]any) bool {
	typ := strings.ToLower(optString(raw, "type"))
	if udpNodeTypes[typ] {
		return true
	}
	switch typ {
	case "mieru":
		return strings.EqualFold(optString(raw, "transport"), "udp")
	case "openvpn":
		// normalizeProto: ""/udp/udp4 are UDP; tcp/tcp4 are TCP.
		switch strings.ToLower(strings.TrimSpace(optString(raw, "proto"))) {
		case "", "udp", "udp4":
			return true
		}
		return false
	case "trusttunnel":
		// quic=true dials QUIC (UDP); the default transport is TCP.
		var o struct {
			QUIC bool `proxy:"quic,omitempty"`
		}
		if proxyDecoder().Decode(raw, &o) != nil {
			return false
		}
		return o.QUIC
	case "masque":
		// Exact vendor literal h2 tunnels over TCP; anything else is QUIC.
		return optString(raw, "network") != "h2"
	case "ss":
		// Exact vendor value (kcptun.Mode), case-sensitive.
		return optString(raw, "plugin") == "kcptun"
	case "vmess":
		// Exact vendor literals: kcp/mkcp dial "udp" then mkcp.Dial.
		switch optString(raw, "network") {
		case "kcp", "mkcp":
			return true
		}
		return false
	case "vless":
		return vlessUDPDial(raw)
	}
	return false
}

// udpNodeBehindPre reports whether node n of route d dials UDP behind an
// effective pre chain: chain hops are TCP-only, so the node is unreachable.
// The hops are checked first, so a no-pre route never decodes a node.
func udpNodeBehindPre(d routeDemand, hops providerHops, n routePoolNode) bool {
	pre, _ := nodeHops(d, hops, n.provider)
	if len(pre) == 0 || isNoneHops(pre) {
		return false
	}
	return nodeUDPDial(n.raw)
}

// addRouteNode appends node n to route d at tier, with its hops when the route
// takes provider hops, and records the node's info the first time it is seen.
func addRouteNode(pool *routePool, infoSeen map[string]bool, d routeDemand, hops providerHops, tier int, n routePoolNode) {
	label := nodeLabel(n.provider, n.id)
	pool.nodes[d.key] = append(pool.nodes[d.key], n.raw)
	pool.labels[d.key] = append(pool.labels[d.key], label)
	pool.tiers[d.key] = append(pool.tiers[d.key], tier)
	if d.perNode {
		pre, post := nodeHops(d, hops, n.provider)
		pool.nodePre[d.key] = append(pool.nodePre[d.key], pre)
		pool.nodePost[d.key] = append(pool.nodePost[d.key], post)
	}
	if !infoSeen[label] {
		infoSeen[label] = true
		pool.infos = append(pool.infos, stats.NodeInfo{Label: label, Provider: n.provider, Country: n.country, Name: n.name})
	}
}

// nodeHops returns the hops of a node of a per-node route: a side the account
// leaves to inherit takes the provider's hops when the provider has any.
func nodeHops(d routeDemand, hops providerHops, provider string) (pre, post config.HopList) {
	pre, post = d.pre, d.post
	if len(d.rawPre) == 0 && len(hops.pre[provider]) > 0 {
		pre = hops.pre[provider]
	}
	if len(d.rawPost) == 0 && len(hops.post[provider]) > 0 {
		post = hops.post[provider]
	}
	return pre, post
}

// noNodesError reports a route without nodes. The message names the
// country codes and/or the provider names, never a URL.
func noNodesError(providers, countries []string) error {
	var msg string
	switch {
	case len(providers) > 0 && len(countries) > 0:
		msg = "no nodes available for " + countryPhrase(countries) + " of " + providerPhrase(providers)
	case len(providers) > 0:
		msg = "no nodes available for " + providerPhrase(providers)
	default:
		msg = "no nodes available for " + countryPhrase(countries)
	}
	return &cli.Error{
		Code:    "NO_NODES_FOR_COUNTRY",
		Message: msg,
		Hint:    "run netivri sub update before netivri up",
		Exit:    cli.ExitNotFound,
	}
}

// countryPhrase reads "country DE" or "countries DE,NL".
func countryPhrase(codes []string) string {
	if len(codes) == 0 {
		return "countries"
	}
	if len(codes) > 1 {
		return "countries " + strings.Join(codes, ",")
	}
	return "country " + codes[0]
}

// providerPhrase reads `provider "main"` or `providers "main,backup"`.
func providerPhrase(names []string) string {
	if len(names) > 1 {
		return fmt.Sprintf("providers %q", strings.Join(names, ","))
	}
	return fmt.Sprintf("provider %q", names[0])
}

// warmOptions turns background probing on, with the default interval and no
// pool, whenever there are route nodes to keep warm.
func warmOptions(routes map[string][]map[string]any) *core.WarmOptions {
	if len(routes) == 0 {
		return nil
	}
	return &core.WarmOptions{ConfirmProbe: true}
}

// warmInfo converts the warm-up counters of the instance for the status
// answer; nil when the instance runs without warm-up.
func warmInfo(inst coreInstance, infos []stats.NodeInfo) *angel.WarmInfo {
	ws, ok := inst.WarmStats()
	if !ok {
		return nil
	}
	return warmInfoOf(ws, inst.MemberLabels(), infos)
}

func warmInfoOf(ws core.WarmStats, labels map[string]string, infos []stats.NodeInfo) *angel.WarmInfo {
	info := &angel.WarmInfo{
		Probes:        ws.Probes,
		ProbeFailures: ws.ProbeFailures,
		PoolHits:      ws.PoolHits,
		PoolMisses:    ws.PoolMisses,
		PoolDiscards:  ws.PoolDiscards,
		Nodes:         make([]angel.NodeHealth, 0, len(ws.Nodes)),
	}
	byLabel := make(map[string]stats.NodeInfo, len(infos))
	for _, n := range infos {
		byLabel[n.Label] = n
	}
	for _, n := range ws.Nodes {
		node := angel.NodeHealth{
			Name:    n.Name,
			Alive:   n.Alive,
			DelayMS: n.Delay.Milliseconds(),
			Label:   labels[n.Name],
		}
		if node.Label != "" {
			down := n.Down
			node.Down = &down
		}
		if ni, ok := byLabel[node.Label]; ok {
			node.Provider = ni.Provider
			node.Country = ni.Country
			node.NodeName = ni.Name
		}
		if n.Alive {
			info.Alive++
		}
		info.Nodes = append(info.Nodes, node)
	}
	info.Total = len(ws.Nodes)
	return info
}

type resolvedChain struct {
	value  config.HopList
	source string
	auth   bool
}

func resolveChain(account, global config.HopList) resolvedChain {
	source, effective := "account", account
	if len(effective) == 0 {
		source, effective = "global", global
	}
	if len(effective) == 0 || isNoneHops(effective) {
		return resolvedChain{value: config.HopList{"none"}, source: "none"}
	}
	value := make(config.HopList, 0, len(effective))
	auth := false
	for _, hop := range effective {
		u, err := url.Parse(hop)
		if err != nil {
			value = append(value, "configured")
			continue
		}
		auth = auth || u.User != nil
		u.User = nil
		u.Path, u.RawQuery, u.Fragment = "", "", ""
		value = append(value, u.String())
	}
	return resolvedChain{value: value, source: source, auth: auth}
}

// resolveAccountChain is the cascade global -> provider -> account for one side
// of an account. Provider routes with different effective lists report a
// singleton "varies" marker.
func resolveAccountChain(cfg *config.Config, a *config.Account, post bool) resolvedChain {
	own, global := a.PreSOCKS5, cfg.Chain.PreSOCKS5
	if post {
		own, global = a.PostSOCKS5, cfg.Chain.PostSOCKS5
	}
	if len(own) > 0 {
		return resolveChain(own, global)
	}
	names, _ := config.ParseProviderList(a.Provider)
	if len(names) == 0 {
		for _, s := range cfg.Subscriptions {
			names = append(names, s.Name)
		}
	}
	h := hopsOf(cfg.Subscriptions)
	set := h.pre
	if post {
		set = h.post
	}
	var firstRaw config.HopList
	hasFirst := false
	source := "none"
	for _, name := range names {
		effective := set[name]
		provider := len(effective) > 0
		if !provider {
			effective = global
		}
		if !hasFirst {
			firstRaw = append(config.HopList(nil), effective...)
			hasFirst = true
		}
		if !slices.Equal(firstRaw, effective) {
			return resolvedChain{value: config.HopList{"varies"}, source: "provider"}
		}
		if provider {
			source = "provider"
		} else if source == "none" && len(global) > 0 && !isNoneHops(global) {
			source = "global"
		}
	}
	if len(names) == 0 {
		return resolveChain(nil, global)
	}
	if len(firstRaw) == 1 && strings.EqualFold(firstRaw[0], "none") || len(firstRaw) == 0 {
		return resolvedChain{value: config.HopList{"none"}, source: "none"}
	}
	resolved := resolveChain(firstRaw, nil)
	resolved.source = source
	return resolved
}

func statusAccountChain(accountPre, accountPost, globalPre, globalPost config.HopList) *angel.AccountChain {
	pre, post := resolveChain(accountPre, globalPre), resolveChain(accountPost, globalPost)
	return &angel.AccountChain{PreSOCKS5: pre.value, PreSOCKS5Source: pre.source, PreSOCKS5Auth: pre.auth,
		PostSOCKS5: post.value, PostSOCKS5Source: post.source, PostSOCKS5Auth: post.auth}
}

func chainOfResolved(pre, post resolvedChain) *angel.AccountChain {
	return &angel.AccountChain{PreSOCKS5: pre.value, PreSOCKS5Source: pre.source, PreSOCKS5Auth: pre.auth,
		PostSOCKS5: post.value, PostSOCKS5Source: post.source, PostSOCKS5Auth: post.auth}
}

func accountStatus(cfg *config.Config, routes map[string]string) []angel.AccountInfo {
	out := make([]angel.AccountInfo, 0, len(cfg.Accounts))
	for _, a := range cfg.Accounts {
		country := ""
		if key, routed := routes[a.Login]; routed {
			fields := strings.SplitN(key, "~", 3)
			if len(fields) > 1 {
				country = fields[1]
			}
		}
		// No normalization: an account without its own rule reports "" here, like
		// in `account list`.
		var chain *angel.AccountChain
		if a.Exit == "direct" {
			chain = statusAccountChain(config.HopList{"none"}, a.PostSOCKS5, cfg.Chain.PreSOCKS5, cfg.Chain.PostSOCKS5)
		} else {
			chain = chainOfResolved(resolveAccountChain(cfg, &a, false), resolveAccountChain(cfg, &a, true))
		}
		out = append(out, angel.AccountInfo{Login: a.Login, Provider: a.Provider, ExitCountry: country, Exit: effectiveExit(&a), AllowedClients: a.AllowedClients, Chain: chain})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Login < out[j].Login })
	return out
}

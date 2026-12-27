package core

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/metacubex/mihomo/adapter"
	"github.com/metacubex/mihomo/adapter/outboundgroup"
	C "github.com/metacubex/mihomo/constant"
	"github.com/metacubex/mihomo/tunnel"
	"github.com/metacubex/mihomo/tunnel/statistic"

	"github.com/PHPCraftdream/netivri/internal/cli"
)

// Observer receives node measurements for the statistics store. Methods must
// not block and must be safe for concurrent use.
type Observer interface {
	ObserveProbe(label string, alive bool, delay time.Duration)
	ObserveDial(label string, ok bool, took time.Duration)
	ObserveThroughput(label string, bytes int64, window time.Duration)
}

// AccountObserver is the optional per-account extension of Observer. An
// Observer may implement it; the core checks with a type assertion so
// existing implementations keep compiling.
type AccountObserver interface {
	ObserveAccountDial(login, label string, ok bool, took time.Duration)
	ObserveAccountThroughput(login, label string, up, down int64, window time.Duration)
}

// AffinityStats is a snapshot of the binding table.
type AffinityStats struct {
	Bindings  int
	Rebinds   uint64
	Returns   uint64 // bindings moved back to a better tier
	Hedges    uint64
	HedgeWins uint64
}

// member is the part of C.Proxy the sticky group uses; a small interface so
// tests can use fake members.
type member interface {
	Name() string
	DialContext(ctx context.Context, metadata *C.Metadata) (C.Conn, error)
	ListenPacketContext(ctx context.Context, metadata *C.Metadata) (C.PacketConn, error)
	SupportUDP() bool
	IsL3Protocol(metadata *C.Metadata) bool
}

var _ member = C.Proxy(nil)

// stickyGroup is a per-account-route Mihomo group adapter: every connection
// of one account to one site leaves through the same member while it is
// healthy. It reports type Selector so the warm-up keeps ignoring it; the
// select groups stay in the raw config for rule validation and are replaced
// in the proxy map after ApplyConfig.
type stickyGroup struct {
	*outboundgroup.GroupBase

	members    []member  // dial and listen paths
	proxies    []C.Proxy // the same members as C.Proxy, for Unwrap; may be nil in tests
	labels     []string  // statistics label per member, same order
	healthKeys []string
	table      *affinityTable
	health     *healthTable
	healths    []*nodeHealth // per member, same order; Down() is one atomic load
	tiers      []int         // priority tier per member (lower first), nil = one tier
	isDownFn   func(member int) bool
	betterFn   func(member int, now time.Time) bool
	observer   Observer
	events     func(ConnEvent) // optional, see Options.OnConnEvent
	hedgeAll   bool            // test seam: fake members are hedgeable when set
	blocks     *siteBlocks     // nodes blocked for sites that never answer
	preRoute   bool            // extends the enclosing TCP dial timeout, see NetivriTCPTimeout
}

// NetivriTCPTimeout extends the enclosing TCP dial timeout of the tunnel on
// pre routes only; other routes return 0 and keep Mihomo's default.
func (g *stickyGroup) NetivriTCPTimeout() time.Duration {
	if g.preRoute {
		return preRouteTCPBudget
	}
	return 0
}

// newStickyGroup builds the group over real Mihomo member proxies.
func newStickyGroup(name string, proxies []C.Proxy, labels []string, table *affinityTable, health *healthTable, observer Observer) *stickyGroup {
	members := make([]member, len(proxies))
	for i, proxy := range proxies {
		members[i] = proxy
	}
	g := newStickyGroupMembers(name, members, labels, table, health, observer)
	g.proxies = append([]C.Proxy(nil), proxies...)
	return g
}

// newStickyGroupMembers is the testable core: it accepts the member
// interface, so unit tests can use fake members (without Unwrap support).
func newStickyGroupMembers(name string, members []member, labels []string, table *affinityTable, health *healthTable, observer Observer) *stickyGroup {
	return newStickyGroupMembersWithHealthKeys(name, members, labels, labels, nil, table, health, observer)
}

func newStickyGroupMembersWithHealthKeys(name string, members []member, labels, healthKeys []string, hops []hopSet, table *affinityTable, health *healthTable, observer Observer) *stickyGroup {
	healthMembers := make([]healthMember, len(labels))
	for i, label := range labels {
		key := label
		if i < len(healthKeys) && healthKeys[i] != "" {
			key = healthKeys[i]
		}
		var hop hopSet
		if i < len(hops) {
			hop = hops[i]
		}
		healthMembers[i] = healthMember{key: key, label: label, hops: hop}
	}
	health.registerMembers(healthMembers)
	keys := make([]string, len(labels))
	for i := range labels {
		keys[i] = healthMembers[i].key
	}
	g := &stickyGroup{
		GroupBase: outboundgroup.NewGroupBase(outboundgroup.GroupBaseOption{
			Name: name,
			Type: C.Selector,
		}),
		members:    members,
		labels:     labels,
		healthKeys: keys,
		table:      table,
		health:     health,
		healths:    make([]*nodeHealth, len(labels)),
		observer:   observer,
	}
	for i, key := range g.healthKeys {
		g.healths[i] = health.health(key)
	}
	g.blocks = newSiteBlocks(table.now)
	g.isDownFn = g.memberDown
	g.betterFn = g.betterTierStable
	return g
}

// choose returns the member index for the connection key (login, site),
// creating or keeping the binding as needed. On a healthy binding hit it
// neither allocates nor builds health views.
func (g *stickyGroup) choose(login, site string) (int, bool) {
	isDown, better := g.isDownFn, g.betterFn
	if g.blocks.any() {
		now := g.table.now()
		isDown = func(m int) bool { return g.isDownFn(m) || g.blocks.blocked(login, site, m, now) }
		better = func(m int, at time.Time) bool { return g.betterTierStableFor(login, site, m, at) }
	}
	member, rebound, returned, from := g.table.acquireWith(affinityKey{login: login, site: site}, isDown, better, g.pickFor(login, site))
	if g.events != nil && from >= 0 && from < len(g.labels) && member < len(g.labels) {
		why := MoveNodeDown
		if returned {
			why = MoveBetterTier
		} else if g.blocks.blocked(login, site, from, g.table.now()) {
			why = MoveNoAnswer
		}
		g.emit(ConnEvent{Kind: ConnSiteMoved, Login: login, From: g.labels[from], Label: g.labels[member], Why: why})
	}
	return member, rebound
}

// betterTierStable reports whether a node of a better tier than the member's
// is up and has been for the table's return time, so that a binding made in a
// fallback tier goes back to the tier the account asked for first. Members are
// in non-decreasing tier order, so the better ones are a prefix; a member of
// the first tier costs one comparison and nothing allocates.
func (g *stickyGroup) betterTierStable(member int, now time.Time) bool {
	return g.betterStable(member, now, "", "", false)
}

// betterTierStableFor is betterTierStable for a site: a node of a better tier
// that is blocked for the site does not attract it back.
func (g *stickyGroup) betterTierStableFor(login, site string, member int, now time.Time) bool {
	return g.betterStable(member, now, login, site, true)
}

func (g *stickyGroup) betterStable(member int, now time.Time, login, site string, skipBlocked bool) bool {
	after := g.table.returnAfter
	if after < 0 || len(g.tiers) != len(g.healths) || member < 0 || member >= len(g.tiers) {
		return false
	}
	tier := g.tiers[member]
	nowNs := now.UnixNano()
	for i := 0; i < len(g.tiers) && g.tiers[i] < tier; i++ {
		if g.healths[i].stableFor(nowNs, after) && (!skipBlocked || !g.blocks.blocked(login, site, i, now)) {
			return true
		}
	}
	return false
}

func (g *stickyGroup) memberDown(member int) bool {
	return member >= 0 && member < len(g.healths) && g.healths[member].Down()
}

// pickFor builds the pick closure acquire calls on a miss; the views are
// built only then. It may read the health table but must not take shard
// locks.
func (g *stickyGroup) pickFor(login, site string) func() (int, bool) {
	return func() (int, bool) {
		views := g.health.viewsMembers(healthMembersForGroup(g.labels, g.healthKeys))
		if len(g.tiers) == len(views) {
			for i := range views {
				views[i].Tier = g.tiers[i]
			}
		}
		if g.blocks.any() {
			now := g.table.now()
			for i := range views {
				if g.blocks.blocked(login, site, i, now) {
					views[i].Down = true
				}
			}
		}
		index := selectMember(views, login, site)
		if index < 0 {
			index = 0
		}
		return index, provisionalBinding(views)
	}
}

// peekMember returns the member of the live binding for the key without
// creating or refreshing one, or the first member when there is none.
// Display and non-dial paths (Unwrap, IsL3Protocol) must never create,
// refresh or count bindings; only DialContext and ListenPacketContext may.
func (g *stickyGroup) peekMember(login, site string) int {
	if member, ok := g.table.peek(affinityKey{login: login, site: site}); ok {
		return member
	}
	return 0
}

func (g *stickyGroup) observeDial(label string, ok bool, took time.Duration) {
	if g.observer != nil {
		g.observer.ObserveDial(label, ok, took)
	}
}

func (g *stickyGroup) observeAccountDial(login, label string, ok bool, took time.Duration) {
	if g.observer == nil || login == "" {
		return
	}
	if ao, isAccount := g.observer.(AccountObserver); isAccount {
		ao.ObserveAccountDial(login, label, ok, took)
	}
}

// DialContext implements C.ProxyAdapter. It times the logical dial (hedged
// when the member is hedgeable, see hedge.go), feeds the health table and
// the observer once per logical dial, and retries once on the re-selected
// member when the failure makes the node down.
func (g *stickyGroup) DialContext(ctx context.Context, metadata *C.Metadata) (C.Conn, error) {
	login, site := metadata.InUser, siteKey(metadata.Host, metadata.DstIP)
	index, _ := g.choose(login, site)
	label := g.labels[index]
	started := g.clock()

	conn, took, recorded, err := g.dialMember(ctx, index, metadata)
	if recorded && !isHopPoolDialError(err) {
		g.health.recordDialAtKey(g.healthKeys[index], site, err, took)
		if err != nil {
			g.emit(ConnEvent{Kind: ConnDialFailed, Login: login, Label: label, Why: dialErrKind(err), Hop: g.health.hopOfKey(g.healthKeys[index], err)})
		}
		g.observeDial(label, err == nil, took)
		g.observeAccountDial(login, label, err == nil, took)
		h := g.healths[index]
		if err != nil && dialErrKind(err) == "timeout" {
			g.recordDialTimeout(login, site, index, label, metadata, started, took)
		}
		if h != nil {
			h.hedgeRefillDial()
		}
	} else if recorded && err != nil {
		g.emit(ConnEvent{Kind: ConnDialFailed, Login: login, Label: label, Why: "error"})
	}
	if err == nil {
		conn.AppendToChains(g)
		return g.watch(conn, login, label, index, metadata), nil
	}
	if !g.health.downKey(g.healthKeys[index]) {
		return nil, err
	}

	// The node just went down: rebind and retry once.
	retry, _ := g.choose(login, site)
	if retry == index {
		return nil, err
	}
	retryLabel := g.labels[retry]
	retryStarted := g.clock()
	retryConn, retryTook, retryRecorded, retryErr := g.dialMember(ctx, retry, metadata)
	if retryRecorded && !isHopPoolDialError(retryErr) {
		g.health.recordDialAtKey(g.healthKeys[retry], site, retryErr, retryTook)
		if retryErr != nil {
			g.emit(ConnEvent{Kind: ConnDialFailed, Login: login, Label: retryLabel, Why: dialErrKind(retryErr), Hop: g.health.hopOfKey(g.healthKeys[retry], retryErr)})
		}
		g.observeDial(retryLabel, retryErr == nil, retryTook)
		g.observeAccountDial(login, retryLabel, retryErr == nil, retryTook)
		if retryErr != nil && dialErrKind(retryErr) == "timeout" {
			g.recordDialTimeout(login, site, retry, retryLabel, metadata, retryStarted, retryTook)
		}
	} else if retryRecorded && retryErr != nil {
		g.emit(ConnEvent{Kind: ConnDialFailed, Login: login, Label: retryLabel, Why: "error"})
	}
	if retryErr != nil {
		return nil, retryErr
	}
	retryConn.AppendToChains(g)
	return g.watch(retryConn, login, retryLabel, retry, metadata), nil
}

// ListenPacketContext implements C.ProxyAdapter. UDP associations use the
// same choice as TCP.
func (g *stickyGroup) ListenPacketContext(ctx context.Context, metadata *C.Metadata) (C.PacketConn, error) {
	index, _ := g.choose(metadata.InUser, siteKey(metadata.Host, metadata.DstIP))
	pc, err := g.members[index].ListenPacketContext(ctx, metadata)
	if err == nil {
		pc.AppendToChains(g)
	}
	return pc, err
}

// SupportUDP implements C.ProxyAdapter.
func (g *stickyGroup) SupportUDP() bool {
	if len(g.members) == 0 {
		return false
	}
	return g.members[0].SupportUDP()
}

// IsL3Protocol implements C.ProxyAdapter, without creating a binding.
func (g *stickyGroup) IsL3Protocol(metadata *C.Metadata) bool {
	if len(g.members) == 0 {
		return false
	}
	if metadata == nil {
		return g.members[0].IsL3Protocol(metadata)
	}
	return g.members[g.peekMember(metadata.InUser, siteKey(metadata.Host, metadata.DstIP))].IsL3Protocol(metadata)
}

// Unwrap implements C.ProxyAdapter: the currently bound member for the
// metadata, without creating a binding. Without real proxies (unit tests)
// it returns nil.
func (g *stickyGroup) Unwrap(metadata *C.Metadata, touch bool) C.Proxy {
	if len(g.proxies) == 0 {
		return nil
	}
	if metadata == nil {
		return g.proxies[0]
	}
	return g.proxies[g.peekMember(metadata.InUser, siteKey(metadata.Host, metadata.DstIP))]
}

// MarshalJSON implements C.ProxyAdapter.
func (g *stickyGroup) MarshalJSON() ([]byte, error) {
	all := make([]string, 0, len(g.members))
	for _, m := range g.members {
		all = append(all, m.Name())
	}
	now := ""
	if len(g.members) > 0 {
		now = g.members[0].Name()
	}
	return json.Marshal(map[string]any{
		"type": g.Type().String(),
		"now":  now,
		"all":  all,
	})
}

var _ C.ProxyAdapter = (*stickyGroup)(nil)

// routePlan is one account route prepared for sticky-group installation.
type routePlan struct {
	index             int
	gen               int
	key               string   // route key the plan was built from
	group             string   // internal proxy name of the route's group
	names             []string // internal proxy names, member order
	labels            []string // statistics labels, member order
	healthKeys        []string
	carrierHealthKeys []string
	tiers             []int    // priority tier per member, lower first; nil = one tier
	hops              []hopSet // the chain of every member, to say where a failure came from
	prePools          []*hopPoolSpec
	postPools         []*hopPoolSpec
	preRoute          bool // any node chains a pre hop pool or a proxy stands for the node
}

// checkedTiers validates the tiers of a route of n nodes: none, or one
// non-negative tier per node that never decreases along the route.
func checkedTiers(tiers []int, n int) ([]int, error) {
	if len(tiers) == 0 {
		return nil, nil
	}
	if len(tiers) != n {
		return nil, nodeInvalid("node tier count does not match the route")
	}
	prev := 0
	for _, tier := range tiers {
		if tier < prev {
			return nil, nodeInvalid("node tiers must not decrease along the route")
		}
		prev = tier
	}
	return append([]int(nil), tiers...), nil
}

// buildRoutePlans mirrors the route indexing of prepareRoutes (route keys are
// the sorted distinct values of AccountRoute) and resolves the statistics
// label of every member. Errors use nodeInvalid and never contain labels or
// keys.
func buildRoutePlans(o Options) ([]routePlan, error) { return buildRoutePlansGen(o, 0) }

// buildRoutePlansGen is buildRoutePlans with the proxy names of routing
// generation gen (see memberProxyName).
func buildRoutePlansGen(o Options, gen int) ([]routePlan, error) {
	if err := validateOptionHopPools(o); err != nil {
		return nil, err
	}
	// Validate every NodeLabels entry of a known route, referenced or not and
	// whether or not any account has a route.
	for key, labels := range o.NodeLabels {
		nodes, ok := o.RouteNodes[key]
		if !ok {
			continue
		}
		if err := checkNodeLabels(labels, len(nodes)); err != nil {
			return nil, err
		}
	}
	if len(o.AccountRoute) == 0 {
		return nil, nil
	}
	keys := distinctRouteKeys(o.AccountRoute)
	plans := make([]routePlan, 0, len(keys))
	for index, key := range keys {
		plan, ok, err := buildRoutePlan(o, gen, index, key)
		if err != nil {
			return nil, err
		}
		if ok {
			plans = append(plans, plan)
		}
	}
	return plans, nil
}

// checkNodeLabels checks the statistics labels of a route of n nodes: one per
// node, each a valid label.
func checkNodeLabels(labels []string, n int) error {
	if len(labels) != n {
		return nodeInvalid("node label count does not match the route")
	}
	for _, label := range labels {
		if !validNodeLabel(label) {
			return nodeInvalid("invalid node label")
		}
	}
	return nil
}

// distinctRouteKeys lists the distinct route keys of routes, sorted.
func distinctRouteKeys(routes map[string]string) []string {
	set := make(map[string]struct{}, len(routes))
	for _, key := range routes {
		set[key] = struct{}{}
	}
	keys := make([]string, 0, len(set))
	for key := range set {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

// buildRoutePlan plans route key, the index-th route of generation gen. ok is
// false for a direct route, which has no sticky group.
func buildRoutePlan(o Options, gen, index int, key string) (routePlan, bool, error) {
	nodes := o.RouteNodes[key]
	directPost, directRoute := o.routeKinds(key, len(nodes))
	if len(nodes) == 0 && !directPost && !directRoute {
		return routePlan{}, false, &cli.Error{
			Code:    "NO_NODES_FOR_COUNTRY",
			Message: "no nodes are available for an account route",
			Exit:    cli.ExitNotFound,
		}
	}
	if directPost || directRoute {
		return routePlan{}, false, nil
	}
	plan := routePlan{index: index, gen: gen, key: key, group: groupProxyName(gen, index)}
	if err := checkedNodeHops(o, key, len(nodes)); err != nil {
		return routePlan{}, false, err
	}
	if err := checkedPoolNodeHops(o, key, len(nodes)); err != nil {
		return routePlan{}, false, err
	}
	plan.hops = planHops(o, key, nodes)
	plan.addMembers(o, key, nodes)
	plan.preRoute = routeIsPre(o, key, nodes)
	if err := plan.applyNodeLabels(o, key, len(nodes)); err != nil {
		return routePlan{}, false, err
	}
	plan.setHealthKeys(o, key)
	plan.setCarrierHealthKeys(o, key)
	tiers, err := checkedTiers(o.NodeTiers[key], len(nodes))
	if err != nil {
		return routePlan{}, false, err
	}
	plan.tiers = tiers
	return plan, true, nil
}

// preRouteTCPBudget extends the enclosing TCP dial timeout on pre routes,
// where a chained hop can answer slower than Mihomo's 5 s default.
const preRouteTCPBudget = 25 * time.Second

// routeIsPre reports whether any node of route key chains a pre hop pool or
// is a proxy standing for the node (the proxy-only chain), the same members
// chainedMembers marks.
func routeIsPre(o Options, key string, nodes []map[string]any) bool {
	for i := range nodes {
		if len(o.nodePrePool(key, i)) > 0 || proxyAsNode(nodes[i]) {
			return true
		}
	}
	return false
}

// planHops records the chain of every node of route key: the node and its
// single pre and post hops.
func planHops(o Options, key string, nodes []map[string]any) []hopSet {
	hops := make([]hopSet, len(nodes))
	for node, mapping := range nodes {
		hops[node].node = nodeHop(mapping)
		pre, post := o.nodePrePool(key, node), o.nodePostPool(key, node)
		if len(pre) == 1 {
			hops[node].pre = chainHop(pre[0])
		}
		if len(post) == 1 {
			hops[node].post = chainHop(post[0])
		}
	}
	return hops
}

// addMembers adds the hop pools, the member names and the default labels of
// the nodes of route key.
func (plan *routePlan) addMembers(o Options, key string, nodes []map[string]any) {
	for node := range nodes {
		preValues, postValues := o.nodePrePool(key, node), o.nodePostPool(key, node)
		prePool := newHopPoolSpec(preHopPool, preValues, plan.gen)
		postPool := newHopPoolSpec(postHopPool, postValues, plan.gen)
		plan.prePools = append(plan.prePools, prePool)
		plan.postPools = append(plan.postPools, postPool)
		name := memberProxyName(plan.gen, plan.index, node)
		if len(postValues) > 0 {
			name = helperProxyNameFromMember(name, "post")
		}
		plan.names = append(plan.names, name)
		plan.labels = append(plan.labels, fmt.Sprintf("r%d-%d", plan.index, node))
	}
}

// applyNodeLabels replaces the default labels of route key of n nodes with the
// configured ones, when it has any.
func (plan *routePlan) applyNodeLabels(o Options, key string, n int) error {
	labels, ok := o.NodeLabels[key]
	if !ok {
		return nil
	}
	if err := checkNodeLabels(labels, n); err != nil {
		return err
	}
	plan.labels = append([]string(nil), labels...)
	return nil
}

// setHealthKeys sets the health key of every member of route key: its label
// with the hop URLs, or with the hop pools when a hop has more than one.
func (plan *routePlan) setHealthKeys(o Options, key string) {
	plan.healthKeys = make([]string, len(plan.labels))
	for i, label := range plan.labels {
		pre, post := o.nodePrePool(key, i), o.nodePostPool(key, i)
		if len(pre) <= 1 && len(post) <= 1 {
			preURL, postURL := "", ""
			if len(pre) == 1 {
				preURL = pre[0]
			}
			if len(post) == 1 {
				postURL = post[0]
			}
			plan.healthKeys[i] = healthMemberKey(label, preURL, postURL)
		} else {
			plan.healthKeys[i] = healthPoolMemberKey(label, pre, post)
		}
	}
}

// setCarrierHealthKeys sets the health keys of the carrier probes of route key.
func (plan *routePlan) setCarrierHealthKeys(o Options, key string) {
	plan.carrierHealthKeys = append([]string(nil), plan.healthKeys...)
	for i := range plan.labels {
		pre, post := o.nodePrePool(key, i), o.nodePostPool(key, i)
		prePooled := i < len(plan.prePools) && plan.prePools[i] != nil && len(plan.prePools[i].keys) >= 2
		postPooled := i < len(plan.postPools) && plan.postPools[i] != nil && len(plan.postPools[i].keys) >= 2
		if len(post) > 0 && (prePooled || postPooled) {
			// Carrier probes maintain independent evidence and must not clear full-route failure streaks.
			plan.carrierHealthKeys[i] = healthPoolMemberKey(plan.labels[i], pre, nil)
		}
	}
}

// installStickyGroups replaces every route select group in Mihomo's proxy
// map with a sticky adapter of the same name, the way the pool replaces the
// default node. Must run after executor.ApplyConfig.
func installStickyGroups(plans []routePlan, table *affinityTable, health *healthTable, observer Observer, events func(ConnEvent)) error {
	proxies := tunnel.Proxies()
	groups, err := buildStickyGroups(plans, proxies, table, health, observer, events)
	if err != nil {
		return err
	}
	updated := make(map[string]C.Proxy, len(proxies)+len(groups))
	for name, existing := range proxies {
		updated[name] = existing
	}
	for name, group := range groups {
		updated[name] = group
	}
	tunnel.UpdateProxies(updated, tunnel.Providers())
	return nil
}

// buildStickyGroups builds the sticky adapter of every plan over the member
// proxies found in proxies, keyed by group name. It changes nothing global.
func buildStickyGroups(plans []routePlan, proxies map[string]C.Proxy, table *affinityTable, health *healthTable, observer Observer, events func(ConnEvent)) (map[string]C.Proxy, error) {
	groups := make(map[string]C.Proxy, len(plans))
	for _, plan := range plans {
		members := make([]C.Proxy, 0, len(plan.names))
		for _, memberName := range plan.names {
			proxy, ok := proxies[memberName]
			if !ok && memberName == "DIRECT" {
				proxy, ok = tunnel.Proxies()["DIRECT"]
			}
			if !ok || proxy == nil {
				return nil, errors.New("core: missing route member proxy " + memberName)
			}
			members = append(members, proxy)
		}
		memberAdapters := make([]member, len(members))
		for i, proxy := range members {
			memberAdapters[i] = proxy
		}
		group := newStickyGroupMembersWithHealthKeys(plan.group, memberAdapters, plan.labels, plan.healthKeys, plan.hops, table, health, observer)
		group.proxies = append([]C.Proxy(nil), members...)
		group.tiers = plan.tiers
		group.preRoute = plan.preRoute
		group.events = events
		groups[plan.group] = adapter.NewProxy(group)
	}
	return groups, nil
}

// planProxyNames lists the group and member proxy names of the plans.
func planProxyNames(plans []routePlan) []string {
	var names []string
	for _, plan := range plans {
		names = append(names, plan.group)
		for _, name := range plan.names {
			if name != "DIRECT" {
				names = append(names, name)
			}
		}
	}
	return names
}

// probeHook maps internal proxy names to node labels and feeds the health
// table and the observer; the caller's own OnProbe, if any, still runs.
func probeHook(nameToLabel map[string]string, health *healthTable, observer Observer, next func(string, bool, time.Duration)) func(string, bool, time.Duration) {
	return probeHookKeys(nameToLabel, nameToLabel, health, observer, next)
}

func probeHookKeys(nameToLabel, nameToHealthKey map[string]string, health *healthTable, observer Observer, next func(string, bool, time.Duration)) func(string, bool, time.Duration) {
	return func(name string, alive bool, delay time.Duration) {
		if label, ok := nameToLabel[name]; ok {
			key := nameToHealthKey[name]
			if key == "" {
				key = label
			}
			if health != nil {
				health.recordProbeKey(key, alive, delay)
			}
			if observer != nil {
				observer.ObserveProbe(label, alive, delay)
			}
		}
		if next != nil {
			next(name, alive, delay)
		}
	}
}

// probeErrorHook hands the error of a failed probe to the health table, just
// before its result is recorded; the caller's own OnProbeError still runs.
func probeErrorHook(nameToLabel map[string]string, health *healthTable, next func(string, error)) func(string, error) {
	return probeErrorHookKeys(nameToLabel, nameToLabel, health, next)
}

func probeErrorHookKeys(nameToLabel, nameToHealthKey map[string]string, health *healthTable, next func(string, error)) func(string, error) {
	return func(name string, err error) {
		if label, ok := nameToLabel[name]; ok {
			key := nameToHealthKey[name]
			if key == "" {
				key = label
			}
			if health != nil {
				health.noteProbeErrorKey(key, err)
			}
		}
		if next != nil {
			next(name, err)
		}
	}
}

func probeGroupHealthHook(nameToHealthKey map[string]string, health *healthTable) func([]string, bool, time.Duration, error) {
	return func(names []string, alive bool, delay time.Duration, err error) {
		if !alive && isHopPoolDialError(err) {
			return
		}
		seen := make(map[*nodeHealth]struct{}, len(names))
		for _, name := range names {
			key := nameToHealthKey[name]
			if key == "" {
				continue
			}
			h := health.health(key)
			if h == nil {
				continue
			}
			if _, ok := seen[h]; ok {
				continue
			}
			seen[h] = struct{}{}
			if err != nil {
				health.noteProbeErrorKey(key, err)
			}
			health.recordProbeKey(key, alive, delay)
		}
	}
}

func memberNameHealthKeys(plans []routePlan) map[string]string {
	keys := make(map[string]string)
	for _, plan := range plans {
		for i, name := range plan.names {
			if i >= len(plan.labels) {
				continue
			}
			label := plan.labels[i]
			key := label
			if i < len(plan.healthKeys) && plan.healthKeys[i] != "" {
				key = plan.healthKeys[i]
			}
			carrierKey := key
			if i < len(plan.carrierHealthKeys) && plan.carrierHealthKeys[i] != "" {
				carrierKey = plan.carrierHealthKeys[i]
			}
			if name == "DIRECT" {
				if _, ok := keys[name]; !ok {
					keys[name] = key
				}
				continue
			}
			base := name
			if isRoutePostName(name) {
				base = strings.TrimSuffix(name, "-post")
			}
			if _, ok := keys[name]; !ok {
				keys[name] = key
			}
			if _, ok := keys[base]; !ok {
				keys[base] = carrierKey
			}
			pre := helperProxyNameFromMember(base, "pre")
			if _, ok := keys[pre]; !ok {
				keys[pre] = carrierKey
			}
			post := helperProxyNameFromMember(base, "post")
			if _, ok := keys[post]; !ok {
				keys[post] = key
			}
		}
	}
	return keys
}

// memberNameLabels maps every member proxy name of every route to its
// statistics label.
func memberNameLabels(plans []routePlan) map[string]string {
	labels := make(map[string]string)
	for _, plan := range plans {
		for i, name := range plan.names {
			if name == "DIRECT" {
				labels[name] = plan.labels[i]
				continue
			}
			label := plan.labels[i]
			base := name
			if isRoutePostName(name) {
				base = strings.TrimSuffix(name, "-post")
			}
			labels[base] = label
			labels[helperProxyNameFromMember(base, "pre")] = label
			labels[helperProxyNameFromMember(base, "post")] = label
		}
	}
	return labels
}

const (
	throughputPollInterval = 5 * time.Second
	// throughputSampleMin is the smallest window that is recorded as a
	// throughput sample (16 KiB).
	throughputSampleMin = 16 << 10
)

// stickyClock is injectable for tests (poller only).
type stickyClock interface {
	Now() time.Time
	NewTicker(time.Duration) stickyTicker
}

type stickyTicker interface {
	Chan() <-chan time.Time
	Stop()
}

type realStickyClock struct{}

func (realStickyClock) Now() time.Time { return time.Now() }
func (realStickyClock) NewTicker(d time.Duration) stickyTicker {
	return realStickyTicker{time.NewTicker(d)}
}

type realStickyTicker struct{ ticker *time.Ticker }

func (t realStickyTicker) Chan() <-chan time.Time { return t.ticker.C }
func (t realStickyTicker) Stop()                  { t.ticker.Stop() }

// throughputTracker is the part of statistic.Tracker the poller reads.
type throughputTracker interface {
	ID() string
	Info() *statistic.TrackerInfo
}

// trackerSource enumerates the active connection trackers.
type trackerSource interface {
	Range(f func(tracker throughputTracker) bool)
}

// managerSource adapts statistic.DefaultManager.
type managerSource struct{ manager *statistic.Manager }

func (s managerSource) Range(f func(throughputTracker) bool) {
	s.manager.Range(func(t statistic.Tracker) bool { return f(t) })
}

type trackerTotals struct {
	label     string
	healthKey string
	login     string
	up        int64
	down      int64
}

// accountTraffic accumulates the up/down deltas of one (login, label) pair
// during a window.
type accountTraffic struct {
	login string
	label string
	up    int64
	down  int64
}

// throughputPoller walks Mihomo's active connection trackers every window,
// attributes each tracker to the member in its chain and reports the bytes
// moved since the previous read per node.
type throughputPoller struct {
	source   trackerSource
	observer Observer
	window   time.Duration
	clock    stickyClock

	// targetsMu guards health and labels, which Reconfigure replaces.
	targetsMu  sync.Mutex
	health     *healthTable
	labels     map[string]string // member proxy name -> node label
	healthKeys map[string]string

	// started and lastTick come from the injected clock; last holds the
	// per-tracker totals of the previous read. All three are touched only by
	// the poller goroutine (and by tests between ticks), so they need no lock.
	started  time.Time
	lastTick time.Time
	last     map[string]trackerTotals

	ctx    context.Context
	cancel context.CancelFunc
	done   chan struct{}
}

func newThroughputPoller(source trackerSource, health *healthTable, observer Observer, memberLabels map[string]string, clock stickyClock) *throughputPoller {
	return newThroughputPollerWithHealthKeys(source, health, observer, memberLabels, memberLabels, clock)
}

func newThroughputPollerWithHealthKeys(source trackerSource, health *healthTable, observer Observer, memberLabels, memberHealthKeys map[string]string, clock stickyClock) *throughputPoller {
	if clock == nil {
		clock = realStickyClock{}
	}
	health.registerMembers(healthMembersForNames(memberLabels, memberHealthKeys, health.hops))
	ctx, cancel := context.WithCancel(context.Background())
	return &throughputPoller{
		source:     source,
		health:     health,
		observer:   observer,
		labels:     memberLabels,
		healthKeys: memberHealthKeys,
		window:     throughputPollInterval,
		last:       make(map[string]trackerTotals),
		clock:      clock,
		ctx:        ctx,
		cancel:     cancel,
		done:       make(chan struct{}),
	}
}

func (p *throughputPoller) start() {
	p.started = p.clock.Now()
	p.lastTick = p.started
	go p.run()
}

// run walks the trackers once per window until the poller is stopped. The
// window is the real elapsed time measured with the injected clock.
func (p *throughputPoller) run() {
	defer close(p.done)
	ticker := p.clock.NewTicker(p.window)
	defer ticker.Stop()
	for {
		select {
		case <-p.ctx.Done():
			return
		case <-ticker.Chan():
			now := p.clock.Now()
			prev := p.lastTick
			p.lastTick = now
			p.collectAt(prev, now.Sub(prev))
		}
	}
}

// collectAt accounts the bytes moved during the window ending at now into
// per-node samples. A tracker already present is counted by its delta; a
// tracker first seen now whose connection started after prevTick counts its
// whole current totals (its first window was otherwise missed); a tracker
// that already existed before the previous tick is only baselined. Trackers
// that disappeared are pruned.
func (p *throughputPoller) collectAt(prevTick time.Time, window time.Duration) {
	p.targetsMu.Lock()
	health, labels, healthKeys := p.health, p.labels, p.healthKeys
	p.targetsMu.Unlock()
	type accountKey struct{ login, label string }
	healthMoved := make(map[string]*accountTraffic)
	nodeMoved := make(map[string]*accountTraffic)
	acctMoved := make(map[accountKey]*accountTraffic)
	seen := make(map[string]struct{}, len(p.last))
	p.source.Range(func(t throughputTracker) bool {
		info := t.Info()
		if info == nil {
			return true
		}
		label := chainLabel(info.Chain, labels)
		if label == "" {
			return true
		}
		healthKey := chainHealthKey(info.Chain, healthKeys)
		if healthKey == "" {
			healthKey = label
		}
		login := ""
		if info.Metadata != nil {
			login = info.Metadata.InUser
		}
		id := t.ID()
		seen[id] = struct{}{}
		up := info.UploadTotal.Load()
		down := info.DownloadTotal.Load()
		key := accountKey{login: login, label: label}
		node := nodeMoved[label]
		if node == nil {
			node = &accountTraffic{label: label}
			nodeMoved[label] = node
		}
		healthNode := healthMoved[healthKey]
		if healthNode == nil {
			healthNode = &accountTraffic{label: label}
			healthMoved[healthKey] = healthNode
		}
		entry := acctMoved[key]
		if entry == nil {
			entry = &accountTraffic{login: login, label: label}
			acctMoved[key] = entry
		}
		if prev, ok := p.last[id]; ok && prev.label == label && prev.healthKey == healthKey && prev.login == login {
			if delta := (up - prev.up) + (down - prev.down); delta > 0 {
				node.up += up - prev.up
				node.down += down - prev.down
				healthNode.up += up - prev.up
				healthNode.down += down - prev.down
				entry.up += up - prev.up
				entry.down += down - prev.down
			}
		} else if _, ok := p.last[id]; !ok && info.Start.After(prevTick) {
			if total := up + down; total > 0 {
				node.up += up
				node.down += down
				healthNode.up += up
				healthNode.down += down
				entry.up += up
				entry.down += down
			}
		}
		p.last[id] = trackerTotals{label: label, healthKey: healthKey, login: login, up: up, down: down}
		return true
	})
	for id := range p.last {
		if _, ok := seen[id]; !ok {
			delete(p.last, id)
		}
	}
	if window <= 0 {
		window = p.window
	}
	// Two independent gates apply: the node gate is throughputSampleMin on
	// the combined per-node total of all logins, while the account gate is
	// the same threshold applied to each individual per-(login, label) entry.
	for key, node := range healthMoved {
		if node.down > 0 {
			health.noteTrafficKey(key)
		}
		bytes := node.up + node.down
		if bytes >= throughputSampleMin {
			health.recordThroughputKey(key, bytes, window)
		}
	}
	for label, node := range nodeMoved {
		bytes := node.up + node.down
		if bytes < throughputSampleMin {
			continue
		}
		if p.observer != nil {
			p.observer.ObserveThroughput(label, bytes, window)
		}
	}
	for key, acc := range acctMoved {
		if acc.up+acc.down < throughputSampleMin {
			continue
		}
		if key.login == "" || p.observer == nil {
			continue
		}
		if ao, ok := p.observer.(AccountObserver); ok {
			ao.ObserveAccountThroughput(key.login, key.label, acc.up, acc.down, window)
		}
	}
}

// stop cancels the poller goroutine and waits briefly for it. Nil-safe.
func (p *throughputPoller) stop() {
	if p == nil {
		return
	}
	p.cancel()
	select {
	case <-p.done:
	case <-time.After(2 * time.Second):
	}
}

// setTargets points the poller at a new health table and member names; the
// next window uses them. Nil-safe.
func (p *throughputPoller) setTargets(health *healthTable, memberLabels map[string]string) {
	if p == nil {
		return
	}
	p.setTargetsWithHealthKeys(health, memberLabels, memberLabels)
}

func (p *throughputPoller) setTargetsWithHealthKeys(health *healthTable, memberLabels, memberHealthKeys map[string]string) {
	if p == nil {
		return
	}
	health.registerMembers(healthMembersForNames(memberLabels, memberHealthKeys, health.hops))
	p.targetsMu.Lock()
	p.health, p.labels, p.healthKeys = health, memberLabels, memberHealthKeys
	p.targetsMu.Unlock()
}

// chainLabel maps a connection chain to the node label of the member it
// used, or "" when the chain contains no member in labels.
func chainLabel(chain C.Chain, labels map[string]string) string {
	for _, name := range chain {
		if label, ok := labels[name]; ok {
			return label
		}
	}
	return ""
}

func chainHealthKey(chain C.Chain, keys map[string]string) string {
	for _, name := range chain {
		if key, ok := keys[name]; ok {
			return key
		}
	}
	return ""
}

package config

import (
	"reflect"
	"strings"
)

const managedHeader = "## Managed by netivri.\n"

// Marshal renders the whole configuration with the bindings Dumps
// (struct fields only, so key order is deterministic) and a header
// comment. Before returning, the produced text is parsed back with the
// guarded strict loader onto Default() and must be deeply equal to the
// input: netivri never writes a document that does not round-trip.
func Marshal(cfg *Config) (string, error) {
	if cfg == nil {
		return "", invalid("configuration must not be nil")
	}
	// Render a shallow copy with the default listen.allowed_clients
	// omitted, like other defaults: an absent key decodes back to "*".
	render := *cfg
	if render.Listen.AllowedClients == AllowedClientsAny {
		render.Listen.AllowedClients = ""
	}
	var body string
	var err error
	if len(render.Servers) == 0 {
		if chainEmpty(render.Chain) {
			// No chain proxies: render exactly as before the chain existed, so a
			// rewrite adds no empty chain table to an existing file.
			body, err = ktavDumps(&configWithoutChain{
				Listen: render.Listen, Auth: render.Auth, Fetch: render.Fetch, MCPJack: render.MCPJack,
				Subscriptions: render.Subscriptions, Accounts: render.Accounts, Selection: render.Selection,
			})
		} else {
			body, err = ktavDumps(&render)
		}
	} else {
		wire := renderServers(&render)
		if chainEmpty(render.Chain) {
			body, err = ktavDumps(&configServersWithoutChain{
				Listen: render.Listen, Auth: render.Auth, Fetch: render.Fetch, MCPJack: render.MCPJack,
				Subscriptions: render.Subscriptions, Accounts: render.Accounts, Servers: wire, Selection: render.Selection,
			})
		} else {
			body, err = ktavDumps(&configServersWithChain{
				Listen: render.Listen, Auth: render.Auth, Fetch: render.Fetch, Chain: render.Chain, MCPJack: render.MCPJack,
				Subscriptions: render.Subscriptions, Accounts: render.Accounts, Servers: wire, Selection: render.Selection,
			})
		}
	}
	// Binding rendering errors get the same structured-fields-only
	// hygiene as parse errors.
	if err != nil {
		return "", configFromBindingError(err)
	}
	doc := managedHeader + body
	if err := ktavLoadsStrict(doc); err != nil {
		return "", configFromBindingError(err)
	}
	check, err := ktavLoadsIntoConfig(doc)
	if err != nil {
		return "", err
	}
	if !configEqual(check, cfg) {
		return "", invalid("the rendered configuration does not round-trip")
	}
	return doc, nil
}

// configWithoutChain is Config without the chain table, in the same key order.
type configWithoutChain struct {
	Listen        Listen         `json:"listen"`
	Auth          Auth           `json:"auth"`
	Fetch         Fetch          `json:"fetch"`
	MCPJack       *MCPJack       `json:"mcp-jack,omitempty"`
	Subscriptions []Subscription `json:"subscriptions,omitempty"`
	Accounts      []Account      `json:"accounts,omitempty"`
	Selection     Selection      `json:"selection"`
}
type configServersWithoutChain struct {
	Listen        Listen           `json:"listen"`
	Auth          Auth             `json:"auth"`
	Fetch         Fetch            `json:"fetch"`
	MCPJack       *MCPJack         `json:"mcp-jack,omitempty"`
	Subscriptions []Subscription   `json:"subscriptions,omitempty"`
	Accounts      []Account        `json:"accounts,omitempty"`
	Servers       []map[string]any `json:"servers,omitempty"`
	Selection     Selection        `json:"selection"`
}
type configServersWithChain struct {
	Listen        Listen           `json:"listen"`
	Auth          Auth             `json:"auth"`
	Fetch         Fetch            `json:"fetch"`
	Chain         Chain            `json:"chain"`
	MCPJack       *MCPJack         `json:"mcp-jack,omitempty"`
	Subscriptions []Subscription   `json:"subscriptions,omitempty"`
	Accounts      []Account        `json:"accounts,omitempty"`
	Servers       []map[string]any `json:"servers,omitempty"`
	Selection     Selection        `json:"selection"`
}

func chainEmpty(c Chain) bool {
	return len(c.PreSOCKS5) == 0 && len(c.PostSOCKS5) == 0
}

func renderServers(cfg *Config) []map[string]any {
	out := make([]map[string]any, 0, len(cfg.Servers))
	for _, s := range cfg.Servers {
		m := map[string]any{"name": s.Name, "protocol": s.Protocol, "port": s.Port, "accounts": s.Accounts}
		if s.Default {
			m["default"] = true
		}
		if s.Bind != "" && s.Bind != "0.0.0.0" {
			m["bind"] = s.Bind
		}
		if s.PublicHost != "" {
			m["public_host"] = s.PublicHost
		}
		for k, v := range s.Params {
			if _, reserved := m[k]; reserved {
				continue
			}
			m[k] = v
		}
		out = append(out, m)
	}
	return out
}

func cloneStringParams(params map[string]string) map[string]string {
	if params == nil {
		return nil
	}
	cloned := make(map[string]string, len(params))
	for k, v := range params {
		cloned[k] = v
	}
	return cloned
}

func normalizeHopList(hops HopList) HopList {
	if len(hops) == 0 {
		return nil
	}
	return hops
}

// configEqual compares two configurations, treating nil and empty
// subscriptions, accounts, servers, and server parameter maps as equivalent
// when omitempty renders them identically.
func configEqual(a, b *Config) bool {
	if a == nil || b == nil {
		return a == b
	}
	x, y := *a, *b
	// An empty mcp-jack section and none are one state.
	ma, mb := x.MCPJackSettings(), y.MCPJackSettings()
	x.SetMCPJackSettings(ma)
	y.SetMCPJackSettings(mb)
	x.Accounts = append([]Account(nil), a.Accounts...)
	y.Accounts = append([]Account(nil), b.Accounts...)
	x.Subscriptions = append([]Subscription(nil), a.Subscriptions...)
	y.Subscriptions = append([]Subscription(nil), b.Subscriptions...)
	x.Servers = append([]Server(nil), a.Servers...)
	y.Servers = append([]Server(nil), b.Servers...)
	for i := range x.Servers {
		x.Servers[i].Params = cloneStringParams(x.Servers[i].Params)
	}
	for i := range y.Servers {
		y.Servers[i].Params = cloneStringParams(y.Servers[i].Params)
	}
	if len(x.Accounts) == 0 {
		x.Accounts = nil
	}
	if len(y.Accounts) == 0 {
		y.Accounts = nil
	}
	if len(x.Subscriptions) == 0 {
		x.Subscriptions = nil
	}
	if len(y.Subscriptions) == 0 {
		y.Subscriptions = nil
	}
	for i := range x.Accounts {
		x.Accounts[i].PreSOCKS5 = normalizeHopList(x.Accounts[i].PreSOCKS5)
		x.Accounts[i].PostSOCKS5 = normalizeHopList(x.Accounts[i].PostSOCKS5)
	}
	for i := range y.Accounts {
		y.Accounts[i].PreSOCKS5 = normalizeHopList(y.Accounts[i].PreSOCKS5)
		y.Accounts[i].PostSOCKS5 = normalizeHopList(y.Accounts[i].PostSOCKS5)
	}
	for i := range x.Subscriptions {
		x.Subscriptions[i].PreSOCKS5 = normalizeHopList(x.Subscriptions[i].PreSOCKS5)
		x.Subscriptions[i].PostSOCKS5 = normalizeHopList(x.Subscriptions[i].PostSOCKS5)
	}
	for i := range y.Subscriptions {
		y.Subscriptions[i].PreSOCKS5 = normalizeHopList(y.Subscriptions[i].PreSOCKS5)
		y.Subscriptions[i].PostSOCKS5 = normalizeHopList(y.Subscriptions[i].PostSOCKS5)
	}
	x.Chain.PreSOCKS5 = normalizeHopList(x.Chain.PreSOCKS5)
	y.Chain.PreSOCKS5 = normalizeHopList(y.Chain.PreSOCKS5)
	x.Chain.PostSOCKS5 = normalizeHopList(x.Chain.PostSOCKS5)
	y.Chain.PostSOCKS5 = normalizeHopList(y.Chain.PostSOCKS5)
	if len(x.Servers) == 0 {
		x.Servers = nil
	}
	if len(y.Servers) == 0 {
		y.Servers = nil
	}
	if len(x.Servers) != len(y.Servers) {
		return false
	}
	for i := range x.Servers {
		if x.Servers[i].Default != y.Servers[i].Default {
			return false
		}
		if x.Servers[i].Bind == "" {
			x.Servers[i].Bind = "0.0.0.0"
		}
		if y.Servers[i].Bind == "" {
			y.Servers[i].Bind = "0.0.0.0"
		}
		if len(x.Servers[i].Params) == 0 {
			x.Servers[i].Params = nil
		}
		if len(y.Servers[i].Params) == 0 {
			y.Servers[i].Params = nil
		}
		if !reflect.DeepEqual(x.Servers[i], y.Servers[i]) {
			return false
		}
	}
	// An empty listen.allowed_clients means the default "*": normalize
	// both sides so a programmatically built "" and an omitted key are
	// one state.
	if strings.TrimSpace(x.Listen.AllowedClients) == "" {
		x.Listen.AllowedClients = AllowedClientsAny
	}
	if strings.TrimSpace(y.Listen.AllowedClients) == "" {
		y.Listen.AllowedClients = AllowedClientsAny
	}
	return reflect.DeepEqual(x, y)
}

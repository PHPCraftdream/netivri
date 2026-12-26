package config

import (
	"net"
	"strconv"
)

// Access levels of the mcp-jack server, lowest first.
const (
	MCPJackRead      = "read"
	MCPJackOperate   = "operate"
	MCPJackConfigure = "configure"
)

// DefaultMCPJackBind is where the mcp-jack server listens when mcp-jack.bind is empty.
const DefaultMCPJackBind = "127.0.0.1"

// MCPJack is the mcp-jack server of the angel. A plain MCP client cannot connect to it
// (docs/design/mcp-jack.md).
type MCPJack struct {
	Bind string `json:"bind,omitempty"`
	// Port 0 keeps the server off.
	Port int `json:"port,omitempty"`
	// Access is MCPJackRead, MCPJackOperate or MCPJackConfigure; empty means MCPJackRead.
	Access string `json:"access,omitempty"`
}

// MCPJackSettings returns the mcp-jack server settings; the zero value when there
// are none.
func (c *Config) MCPJackSettings() MCPJack {
	if c.MCPJack == nil {
		return MCPJack{}
	}
	return *c.MCPJack
}

// SetMCPJackSettings stores the mcp-jack server settings; all defaults drop the
// section.
func (c *Config) SetMCPJackSettings(m MCPJack) {
	if m == (MCPJack{}) {
		c.MCPJack = nil
		return
	}
	c.MCPJack = &m
}

// Enabled reports whether the mcp-jack server is on.
func (m MCPJack) Enabled() bool { return m.Port != 0 }

// EffectiveBind is the address the mcp-jack server listens on.
func (m MCPJack) EffectiveBind() string {
	if m.Bind == "" {
		return DefaultMCPJackBind
	}
	return m.Bind
}

// EffectiveAccess is the access level of every user of the mcp-jack server.
func (m MCPJack) EffectiveAccess() string {
	switch m.Access {
	case MCPJackOperate, MCPJackConfigure:
		return m.Access
	}
	return MCPJackRead
}

// Loopback reports whether only this machine can reach the mcp-jack server.
func (m MCPJack) Loopback() bool {
	bind := m.EffectiveBind()
	if bind == "localhost" {
		return true
	}
	ip := net.ParseIP(bind)
	return ip != nil && ip.IsLoopback()
}

// Endpoint is the address a client on this machine connects to. It is always an
// IP address: mcp-jack clients take plain http without encryption to a literal
// loopback address only.
func (m MCPJack) Endpoint() string {
	host := m.EffectiveBind()
	if host == "localhost" {
		host = "127.0.0.1"
	}
	if ip := net.ParseIP(host); ip != nil && ip.IsUnspecified() {
		if ip.To4() != nil {
			host = "127.0.0.1"
		} else {
			host = "::1"
		}
	}
	return "http://" + net.JoinHostPort(host, strconv.Itoa(m.Port)) + "/mcp-jack"
}

func (c *Config) validateMCPJack() error {
	m := c.MCPJackSettings()
	if err := checkScalar("mcp-jack.bind", m.Bind); err != nil {
		return err
	}
	if m.Bind != "" {
		if err := validateBind(m.Bind); err != nil {
			return invalid("mcp-jack.bind must be an IP address or localhost")
		}
	}
	if m.Port < 0 || m.Port > 65535 {
		return invalid("mcp-jack.port must be between 1 and 65535, or 0 to turn the server off")
	}
	switch m.Access {
	case "", MCPJackRead, MCPJackOperate, MCPJackConfigure:
	default:
		return invalid(`mcp-jack.access must be "read", "operate" or "configure"`)
	}
	if !m.Enabled() {
		return nil
	}
	if m.Port == c.Listen.Port && bindsOverlap(m.EffectiveBind(), c.Listen.Bind) {
		return invalid("mcp-jack.port must differ from listen.port")
	}
	for i := range c.Servers {
		if c.Servers[i].Port == m.Port {
			return invalid("mcp-jack.port is already used by servers[%d]", i)
		}
	}
	return nil
}

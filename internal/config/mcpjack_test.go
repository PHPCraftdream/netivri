package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMCPJackDefaultsAreOff(t *testing.T) {
	m := Default().MCPJackSettings()
	if m.Enabled() || m.EffectiveBind() != "127.0.0.1" || m.EffectiveAccess() != MCPJackRead || !m.Loopback() {
		t.Fatalf("defaults = %+v", m)
	}
	text, err := Marshal(Default())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(text, "mcp-jack") {
		t.Fatalf("a configuration without the server renders a section:\n%s", text)
	}
}

func TestMCPJackSaveRoundTripKeepsComments(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.ktav")
	source := "## my note\nlisten: {\n    bind: 127.0.0.1\n    port: 7890\n}\n"
	if err := os.WriteFile(path, []byte(source), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	cfg.SetMCPJackSettings(MCPJack{Port: 7895, Access: MCPJackConfigure})
	if err := Save(path, cfg); err != nil {
		t.Fatalf("add the section: %v", err)
	}
	got, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if got.MCPJackSettings() != (MCPJack{Port: 7895, Access: MCPJackConfigure}) {
		t.Fatalf("loaded = %+v", got.MCPJackSettings())
	}

	got.SetMCPJackSettings(MCPJack{Port: 7896})
	if err := Save(path, got); err != nil {
		t.Fatalf("change the section: %v", err)
	}
	got, err = Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if got.MCPJackSettings() != (MCPJack{Port: 7896}) {
		t.Fatalf("loaded = %+v", got.MCPJackSettings())
	}

	got.SetMCPJackSettings(MCPJack{})
	if err := Save(path, got); err != nil {
		t.Fatalf("clear the section: %v", err)
	}
	got, err = Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if got.MCPJack != nil {
		t.Fatalf("section left after clearing: %+v", got.MCPJack)
	}
	text, err := os.ReadFile(filepath.Clean(path))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(text), "## my note") {
		t.Fatalf("the comment is lost:\n%s", text)
	}
}

func TestMCPJackWithServersAndChainRenders(t *testing.T) {
	cfg := Default()
	cfg.SetMCPJackSettings(MCPJack{Port: 7895})
	cfg.Chain.PreSOCKS5 = HopList{"socks5://127.0.0.1:1080"}
	if _, err := Marshal(cfg); err != nil {
		t.Fatalf("with a chain: %v", err)
	}
	cfg.Accounts = []Account{{Login: "a", Password: InitPlaceholder}}
	cfg.Servers = []Server{{Name: "s", Protocol: "shadowsocks", Port: 8388, Accounts: "a"}}
	text, err := Marshal(cfg)
	if err != nil {
		t.Fatalf("with a server: %v", err)
	}
	if !strings.Contains(text, "mcp-jack") {
		t.Fatalf("section lost:\n%s", text)
	}
}

func TestValidateMCPJack(t *testing.T) {
	for name, m := range map[string]MCPJack{
		"bad bind":    {Bind: "example.org"},
		"two lines":   {Bind: "127.0.0.1\nport: 1"},
		"bad port":    {Port: 70000},
		"bad access":  {Access: "admin"},
		"proxy port":  {Port: 7890},
		"server port": {Port: 8388},
	} {
		cfg := Default()
		cfg.Accounts = []Account{{Login: "a", Password: InitPlaceholder}}
		cfg.Servers = []Server{{Name: "s", Protocol: "shadowsocks", Port: 8388, Accounts: "a"}}
		cfg.SetMCPJackSettings(m)
		if err := cfg.validateMCPJack(); err == nil {
			t.Errorf("%s: %+v accepted", name, m)
		}
	}
	// The same number on another address is free.
	cfg := Default()
	cfg.Listen.Bind = "192.0.2.1"
	cfg.SetMCPJackSettings(MCPJack{Port: 7890})
	if err := cfg.validateMCPJack(); err != nil {
		t.Errorf("port of the proxy on another address: %v", err)
	}
}

func TestMCPJackEndpointAndLoopback(t *testing.T) {
	for _, c := range []struct {
		bind, endpoint string
		loopback       bool
	}{
		{"", "http://127.0.0.1:7895/mcp-jack", true},
		{"localhost", "http://127.0.0.1:7895/mcp-jack", true},
		{"::1", "http://[::1]:7895/mcp-jack", true},
		{"0.0.0.0", "http://127.0.0.1:7895/mcp-jack", false},
		{"::", "http://[::1]:7895/mcp-jack", false},
		{"192.0.2.10", "http://192.0.2.10:7895/mcp-jack", false},
	} {
		m := MCPJack{Bind: c.bind, Port: 7895}
		if m.Endpoint() != c.endpoint || m.Loopback() != c.loopback {
			t.Errorf("bind %q: endpoint %q loopback %v", c.bind, m.Endpoint(), m.Loopback())
		}
	}
}

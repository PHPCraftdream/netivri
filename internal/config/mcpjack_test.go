package config

import (
	"os"
	"path/filepath"
	"reflect"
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
	if !reflect.DeepEqual(got.MCPJackSettings(), MCPJack{Port: 7895, Access: MCPJackConfigure}) {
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
	if !reflect.DeepEqual(got.MCPJackSettings(), MCPJack{Port: 7896}) {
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

const (
	testUserKey  = "11qYAYKxCrfVS_7TyWQHOg7hcvPapiMlrwIaaPcHURo"
	testUserKey2 = "PUAXw-hDiVqStwqnTRt-vJyYLM8uxJaMwM1V8Sr0Zgw"
)

func userNames(t *testing.T, path string) []string {
	t.Helper()
	cfg, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	users := cfg.MCPJackSettings().Users
	names := make([]string, 0, len(users))
	for _, u := range users {
		names = append(names, u.Name)
	}
	return names
}

// Users are added to and removed from a file in any of its shapes, without
// losing what else it holds. Names that look like other Ktav values stay names.
func TestMCPJackUsersInAnExistingFile(t *testing.T) {
	for shape, source := range map[string]string{
		"no section":  "## my note\nlisten: {\n    port: 7890\n}\n",
		"a block":     "## my note\nmcp-jack: {\n    port: 7895\n}\n",
		"dotted keys": "## my note\nmcp-jack.port: 7895\n",
	} {
		path := filepath.Join(t.TempDir(), "config.ktav")
		if err := os.WriteFile(path, []byte(source), 0o600); err != nil {
			t.Fatal(err)
		}
		set := func(users ...MCPJackUser) {
			t.Helper()
			cfg, err := Load(path)
			if err != nil {
				t.Fatalf("%s: %v", shape, err)
			}
			m := cfg.MCPJackSettings()
			m.Users = users
			cfg.SetMCPJackSettings(m)
			if err := Save(path, cfg); err != nil {
				t.Fatalf("%s: save %v: %v", shape, users, err)
			}
		}
		first := MCPJackUser{Name: "123", PublicKey: testUserKey}
		second := MCPJackUser{Name: "true", PublicKey: testUserKey2}
		set(first)
		set(first, second)
		if got := userNames(t, path); !reflect.DeepEqual(got, []string{"123", "true"}) {
			t.Fatalf("%s: users = %v", shape, got)
		}
		set(second)
		if got := userNames(t, path); !reflect.DeepEqual(got, []string{"true"}) {
			t.Fatalf("%s: after a removal = %v", shape, got)
		}
		set()
		if got := userNames(t, path); len(got) != 0 {
			t.Fatalf("%s: after the last = %v", shape, got)
		}
		text, err := os.ReadFile(filepath.Clean(path))
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(text), "## my note") || strings.Contains(string(text), testUserKey2) {
			t.Fatalf("%s:\n%s", shape, text)
		}
	}
}

func TestValidateMCPJackUsers(t *testing.T) {
	good := MCPJackUser{Name: "laptop", PublicKey: testUserKey}
	other := MCPJackUser{Name: "phone", PublicKey: testUserKey2}
	if _, err := good.Key(); err != nil {
		t.Fatalf("key: %v", err)
	}
	cfg := Default()
	cfg.SetMCPJackSettings(MCPJack{Users: []MCPJackUser{good, other}})
	if err := cfg.validateMCPJack(); err != nil {
		t.Fatalf("two users with the server off: %v", err)
	}
	for name, users := range map[string][]MCPJackUser{
		"empty name":  {{PublicKey: testUserKey}},
		"spaced name": {{Name: "a b", PublicKey: testUserKey}},
		"no key":      {{Name: "a"}},
		"short key":   {{Name: "a", PublicKey: "c2hvcnQ"}},
		"not base64":  {{Name: "a", PublicKey: "!!!"}},
		"same name":   {good, {Name: "laptop", PublicKey: testUserKey2}},
		"same key":    {good, {Name: "phone", PublicKey: testUserKey}},
	} {
		cfg.SetMCPJackSettings(MCPJack{Users: users})
		if err := cfg.validateMCPJack(); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
}

func TestMCPJackSettingsAreACopy(t *testing.T) {
	cfg := Default()
	users := []MCPJackUser{{Name: "a", PublicKey: testUserKey}}
	cfg.SetMCPJackSettings(MCPJack{Users: users})
	users[0].Name = "changed"
	got := cfg.MCPJackSettings()
	got.Users[0].Name = "changed too"
	if name := cfg.MCPJackSettings().Users[0].Name; name != "a" {
		t.Fatalf("name = %q", name)
	}
	cfg.SetMCPJackSettings(MCPJack{Users: []MCPJackUser{}})
	if cfg.MCPJack != nil {
		t.Fatalf("an empty list kept the section: %+v", cfg.MCPJack)
	}
}

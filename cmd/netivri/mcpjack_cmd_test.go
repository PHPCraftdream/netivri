package main

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/PHPCraftdream/mcp-jack/userkey"

	"github.com/PHPCraftdream/netivri/internal/angel"
	"github.com/PHPCraftdream/netivri/internal/cli"
	"github.com/PHPCraftdream/netivri/internal/mcpjackauth"
)

// stubAngelStatus answers every question about the angel with st and err.
func stubAngelStatus(t *testing.T, st angel.Status, err error) {
	t.Helper()
	old := angelProbeLive
	angelProbeLive = func(context.Context, string) (angel.State, angel.Status, error) { return angel.State{}, st, err }
	t.Cleanup(func() { angelProbeLive = old })
}

// publicKeyFile writes the public file of a new client key.
func publicKeyFile(t *testing.T) string {
	t.Helper()
	key, err := userkey.GenerateClientKey()
	if err != nil {
		t.Fatal(err)
	}
	public, err := userkey.ExportPublicEnvelope(key)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "client.public.json")
	if err := os.WriteFile(path, public, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func member(t *testing.T, data map[string]any, keys ...string) any {
	t.Helper()
	var value any = data
	for _, k := range keys {
		m, ok := value.(map[string]any)
		if !ok {
			t.Fatalf("%v is not an object in %v", k, data)
		}
		value = m[k]
	}
	return value
}

func TestMCPJackCommands(t *testing.T) {
	stubAngelStatus(t, angel.Status{}, angel.ErrNotRunning)
	home := t.TempDir()

	status := configData(t, "mcp-jack", "status", "--home", home)
	if status["enabled"] != false || status["users"] != 0.0 || status["angel"] != false || status["url"] != nil || status["audience"] != "netivri" {
		t.Fatalf("status of an empty home = %v", status)
	}

	configData(t, "config", "set", "mcp-jack.port", "7895", "--home", home)
	credential := filepath.Join(home, "agent.credential")
	out, err := configDispatch(t, "mcp-jack", "add", "agent", "--out", credential, "--home", home)
	if err != nil {
		t.Fatal(err)
	}
	content, err := os.ReadFile(filepath.Clean(credential))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, "client_key") || strings.Contains(out, string(content)) {
		t.Fatalf("the output holds the private key: %s", out)
	}
	var added struct {
		Data map[string]any `json:"data"`
	}
	if err := json.Unmarshal([]byte(out), &added); err != nil {
		t.Fatal(err)
	}
	if member(t, added.Data, "user", "name") != "agent" || added.Data["url"] != "http://127.0.0.1:7895/mcp-jack" ||
		added.Data["encryption"] != "required" || added.Data["credential"] != credential || added.Data["server_public_key"] == "" {
		t.Fatalf("add = %v", added.Data)
	}

	imported := configData(t, "mcp-jack", "import", "laptop", "--public", publicKeyFile(t), "--url", "http://192.0.2.10:7895/mcp-jack", "--home", home)
	if imported["encryption"] != "required" || imported["credential"] != nil || imported["server_kid"] != added.Data["server_kid"] {
		t.Fatalf("import = %v", imported)
	}

	list := configData(t, "mcp-jack", "list", "--home", home)
	users, ok := list["users"].([]any)
	if !ok || len(users) != 2 {
		t.Fatalf("list = %v", list)
	}

	status = configData(t, "mcp-jack", "status", "--home", home)
	if status["users"] != 2.0 || status["enabled"] != true || status["server_kid"] != added.Data["server_kid"] ||
		status["url"] != "http://127.0.0.1:7895/mcp-jack" || status["encryption"] != "required" || status["access"] != "read" {
		t.Fatalf("status = %v", status)
	}

	removed := configData(t, "mcp-jack", "rm", "agent", "--home", home)
	if member(t, removed, "removed", "name") != "agent" {
		t.Fatalf("rm = %v", removed)
	}
	if left, ok := configData(t, "mcp-jack", "list", "--home", home)["users"].([]any); !ok || len(left) != 1 {
		t.Fatalf("users left = %v", left)
	}
}

func TestMCPJackStatusAsksTheRunningAngel(t *testing.T) {
	home := t.TempDir()
	configData(t, "config", "set", "mcp-jack.port", "7895", "--home", home)
	stubAngelStatus(t, angel.Status{MCPJack: &angel.MCPJackInfo{Listen: "127.0.0.1:7895", Access: "read"}}, nil)
	status := configData(t, "mcp-jack", "status", "--home", home)
	if status["angel"] != true || status["listen"] != "127.0.0.1:7895" || status["error"] != nil {
		t.Fatalf("serving = %v", status)
	}
	stubAngelStatus(t, angel.Status{MCPJack: &angel.MCPJackInfo{Access: "read", Error: "the port is taken"}}, nil)
	status = configData(t, "mcp-jack", "status", "--home", home)
	if status["listen"] != nil || status["error"] != "the port is taken" {
		t.Fatalf("failed = %v", status)
	}
}

func TestMCPJackImportTurnsTheServerOn(t *testing.T) {
	stubAngelStatus(t, angel.Status{}, angel.ErrNotRunning)
	for name, c := range map[string]struct {
		url, answered, bind string
		port                float64
	}{
		"no address": {"", "http://127.0.0.1:7895/mcp-jack", "127.0.0.1", 7895},
		"network":    {"http://192.0.2.10:9000/mcp-jack", "http://192.0.2.10:9000/mcp-jack", "0.0.0.0", 9000},
		"a name":     {"http://example.org/mcp-jack", "http://example.org/mcp-jack", "0.0.0.0", 80},
		"IPv6":       {"http://[2001:db8::1]:9000/mcp-jack", "http://[2001:db8::1]:9000/mcp-jack", "::", 9000},
		"loopback":   {"http://127.0.0.1:9000/mcp-jack", "http://127.0.0.1:9000/mcp-jack", "127.0.0.1", 9000},
		"behind TLS": {"https://example.org/mcp-jack", "https://example.org/mcp-jack", "127.0.0.1", 7895},
	} {
		t.Run(name, func(t *testing.T) {
			home := t.TempDir()
			args := []string{"mcp-jack", "import", "phone", "--public", publicKeyFile(t), "--enable", "--home", home}
			if c.url != "" {
				args = append(args, "--url", c.url)
			}
			if got := configData(t, args...); got["url"] != c.answered || got["encryption"] != "required" {
				t.Fatalf("import = %v", got)
			}
			status := configData(t, "mcp-jack", "status", "--home", home)
			if status["enabled"] != true || status["bind"] != c.bind || status["port"] != c.port ||
				status["access"] != "configure" || status["users"] != 1.0 {
				t.Fatalf("status = %v", status)
			}
		})
	}
}

func TestMCPJackImportKeepsAServerThatIsOn(t *testing.T) {
	stubAngelStatus(t, angel.Status{}, angel.ErrNotRunning)
	home := t.TempDir()
	configData(t, "config", "set", "mcp-jack.port", "7000", "--home", home)
	configData(t, "mcp-jack", "import", "phone", "--public", publicKeyFile(t), "--enable", "--url", "http://192.0.2.10:9000/mcp-jack", "--home", home)
	status := configData(t, "mcp-jack", "status", "--home", home)
	if status["bind"] != "127.0.0.1" || status["port"] != 7000.0 || status["access"] != "read" {
		t.Fatalf("status = %v", status)
	}
	if _, err := configDispatch(t, "mcp-jack", "import", "phone", "--public", publicKeyFile(t), "--home", t.TempDir()); err == nil {
		t.Fatal("without --enable a server that is off needs an address")
	}
}

func TestMCPJackCommandErrors(t *testing.T) {
	stubAngelStatus(t, angel.Status{}, angel.ErrNotRunning)
	home := t.TempDir()
	dir := t.TempDir()
	existing := filepath.Join(dir, "taken.credential")
	configData(t, "config", "set", "mcp-jack.port", "7895", "--home", home)
	configData(t, "mcp-jack", "add", "taken", "--out", existing, "--home", home)
	junk := filepath.Join(dir, "junk.json")
	if err := os.WriteFile(junk, []byte(`{"a":1}`), 0o600); err != nil {
		t.Fatal(err)
	}
	fresh := filepath.Join(dir, "fresh.credential")

	for name, c := range map[string]struct {
		args []string
		code string
		exit int
	}{
		"no subcommand":      {nil, "USAGE", cli.ExitUsage},
		"unknown subcommand": {[]string{"bogus"}, "USAGE", cli.ExitUsage},
		"unknown flag":       {[]string{"list", "--nope"}, "USAGE", cli.ExitUsage},
		"extra argument":     {[]string{"status", "extra"}, "USAGE", cli.ExitUsage},
		"no name":            {[]string{"add", "--out", fresh}, "USAGE", cli.ExitUsage},
		"two names":          {[]string{"rm", "a", "b"}, "USAGE", cli.ExitUsage},
		"no out":             {[]string{"add", "x"}, "USAGE", cli.ExitUsage},
		"no public":          {[]string{"import", "x"}, "USAGE", cli.ExitUsage},
		"bad name":           {[]string{"add", "bad\nname", "--out", fresh}, "MCP_JACK_USER_INVALID", cli.ExitUsage},
		"existing file":      {[]string{"add", "other", "--out", existing}, "FILE_EXISTS", cli.ExitConflict},
		"taken name":         {[]string{"add", "taken", "--out", fresh}, "MCP_JACK_USER_EXISTS", cli.ExitConflict},
		"not http":           {[]string{"add", "x", "--out", fresh, "--url", "ftp://127.0.0.1/mcp-jack"}, "USAGE", cli.ExitUsage},
		"plain MCP path":     {[]string{"add", "x", "--out", fresh, "--url", "http://127.0.0.1:7895/mcp"}, "USAGE", cli.ExitUsage},
		"user in the url":    {[]string{"add", "x", "--out", fresh, "--url", "http://u:p@127.0.0.1/mcp-jack"}, "USAGE", cli.ExitUsage},
		"missing public":     {[]string{"import", "x", "--public", filepath.Join(dir, "none")}, "MCP_JACK_KEY_INVALID", cli.ExitUsage},
		"not a public key":   {[]string{"import", "x", "--public", junk}, "MCP_JACK_KEY_INVALID", cli.ExitUsage},
		"unknown user":       {[]string{"rm", "nobody"}, "MCP_JACK_USER_NOT_FOUND", cli.ExitNotFound},
	} {
		args := append([]string{"mcp-jack"}, c.args...)
		if len(c.args) > 0 {
			args = append(args, "--home", home)
		}
		out, err := configDispatch(t, args...)
		var ce *cli.Error
		if !errors.As(err, &ce) || ce.Code != c.code || ce.Exit != c.exit {
			t.Errorf("%s: %v (output %q), want %s exit %d", name, err, out, c.code, c.exit)
		}
	}
	if _, err := os.Stat(fresh); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("a refused add wrote a credential: %v", err)
	}
}

func TestMCPJackAddNeedsAnAddressWhileTheServerIsOff(t *testing.T) {
	home := t.TempDir()
	out := filepath.Join(t.TempDir(), "a.credential")
	_, err := configDispatch(t, "mcp-jack", "add", "agent", "--out", out, "--home", home)
	var ce *cli.Error
	if !errors.As(err, &ce) || ce.Code != "USAGE" || !strings.Contains(ce.Hint, "mcp-jack.port") {
		t.Fatalf("err = %v", err)
	}
	// With an address of its own the key can be made before the server is on.
	data := configData(t, "mcp-jack", "add", "agent", "--out", out, "--url", "http://127.0.0.1:9000/mcp-jack", "--home", home)
	if data["url"] != "http://127.0.0.1:9000/mcp-jack" {
		t.Fatalf("add = %v", data)
	}
}

func TestMCPJackBrokenConfigurationIsReported(t *testing.T) {
	stubAngelStatus(t, angel.Status{}, angel.ErrNotRunning)
	home := t.TempDir()
	if err := os.WriteFile(filepath.Join(home, "config.ktav"), []byte("mcp-jack: {"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"list"}, {"status"}, {"rm", "agent"}, {"add", "agent", "--out", filepath.Join(home, "a"), "--url", "http://127.0.0.1:1/mcp-jack"}} {
		_, err := configDispatch(t, append(append([]string{"mcp-jack"}, args...), "--home", home)...)
		var ce *cli.Error
		if !errors.As(err, &ce) || ce.Code != "CONFIG_INVALID" {
			t.Errorf("%s: %v", args[0], err)
		}
	}
	var ce *cli.Error
	if err := mcpJackError(errors.New("disk")); !errors.As(err, &ce) || ce.Code != "INTERNAL" {
		t.Errorf("an unknown error = %v", err)
	}
	passed := &cli.Error{Code: "CONFIG_INVALID", Exit: cli.ExitUsage}
	if err := mcpJackError(passed); !errors.As(err, &ce) || ce != passed {
		t.Errorf("a command error = %v", err)
	}
}

// publicKeyOf is the key inside a public file.
func publicKeyOf(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Clean(path))
	if err != nil {
		t.Fatal(err)
	}
	key, err := mcpjackauth.ParsePublicFile(data)
	if err != nil {
		t.Fatal(err)
	}
	return key
}

// The users are part of config.ktav: a key given on the command line lands
// there, and one written there by hand is a user.
func TestMCPJackUsersLiveInTheConfiguration(t *testing.T) {
	stubAngelStatus(t, angel.Status{}, angel.ErrNotRunning)
	home := t.TempDir()
	configData(t, "config", "set", "mcp-jack.port", "7895", "--home", home)
	source := filepath.Join(home, "config.ktav")
	before, err := os.ReadFile(filepath.Clean(source))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(source, append([]byte("## keep me\n"), before...), 0o600); err != nil {
		t.Fatal(err)
	}

	key := publicKeyOf(t, publicKeyFile(t))
	imported := configData(t, "mcp-jack", "import", "laptop", "--public-key", key, "--home", home)
	if member(t, imported, "user", "public_key") != key {
		t.Fatalf("import = %v", imported)
	}
	after, err := os.ReadFile(filepath.Clean(source))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"## keep me", "laptop", key} {
		if !strings.Contains(string(after), want) {
			t.Errorf("config.ktav without %q:\n%s", want, after)
		}
	}

	// A second key joins the list, then the first one leaves it.
	second := publicKeyOf(t, publicKeyFile(t))
	configData(t, "mcp-jack", "import", "phone", "--public-key", second, "--home", home)
	configData(t, "mcp-jack", "rm", "laptop", "--home", home)
	users, ok := configData(t, "mcp-jack", "list", "--home", home)["users"].([]any)
	if !ok || len(users) != 1 {
		t.Fatalf("users = %v", users)
	}
	for name, c := range map[string]struct {
		args []string
		code string
	}{
		"the same key": {[]string{"import", "again", "--public-key", second}, "MCP_JACK_USER_EXISTS"},
		"not a key":    {[]string{"import", "x", "--public-key", "short"}, "MCP_JACK_KEY_INVALID"},
		"both forms":   {[]string{"import", "x", "--public-key", second, "--public", "f"}, "USAGE"},
	} {
		_, err := configDispatch(t, append(append([]string{"mcp-jack"}, c.args...), "--home", home)...)
		var ce *cli.Error
		if !errors.As(err, &ce) || ce.Code != c.code {
			t.Errorf("%s: %v, want %s", name, err, c.code)
		}
	}

	// Removing the last user leaves the rest of the section.
	configData(t, "mcp-jack", "rm", "phone", "--home", home)
	status := configData(t, "mcp-jack", "status", "--home", home)
	if status["users"] != 0.0 || status["enabled"] != true {
		t.Fatalf("status = %v", status)
	}
}

// The server's own key cannot be listed as a user.
func TestMCPJackServerKeyIsNoUser(t *testing.T) {
	home := t.TempDir()
	store := mcpjackauth.Open(home)
	if _, err := store.ServerKey(); err != nil {
		t.Fatal(err)
	}
	identity, _, err := store.Identity()
	if err != nil {
		t.Fatal(err)
	}
	_, err = McpJackUserImport(home, "self", "", identity.PublicKey, "http://127.0.0.1:1/mcp-jack", false)
	var ce *cli.Error
	if !errors.As(err, &ce) || ce.Code != "MCP_JACK_USER_EXISTS" {
		t.Fatalf("err = %v", err)
	}
}

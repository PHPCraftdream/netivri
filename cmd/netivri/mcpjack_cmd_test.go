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
		added.Data["encryption"] != "optional" || added.Data["credential"] != credential || added.Data["server_public_key"] == "" {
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
		status["url"] != "http://127.0.0.1:7895/mcp-jack" || status["encryption"] != "optional" || status["access"] != "read" {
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

func TestMCPJackBrokenRegistryIsInternal(t *testing.T) {
	stubAngelStatus(t, angel.Status{}, angel.ErrNotRunning)
	home := t.TempDir()
	configData(t, "mcp-jack", "add", "agent", "--out", filepath.Join(home, "a.credential"), "--url", "http://127.0.0.1:1/mcp-jack", "--home", home)
	if err := os.WriteFile(filepath.Join(home, "mcp-jack", "users.json"), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, sub := range []string{"list", "status"} {
		_, err := configDispatch(t, "mcp-jack", sub, "--home", home)
		var ce *cli.Error
		if !errors.As(err, &ce) || ce.Code != "INTERNAL" {
			t.Errorf("%s: %v", sub, err)
		}
	}
}

func TestMCPJackEncryptionOfAClient(t *testing.T) {
	for url, want := range map[string]string{
		"http://127.0.0.1:1/mcp-jack":  "optional",
		"http://[::1]:1/mcp-jack":      "optional",
		"https://example.org/mcp-jack": "optional",
		"http://192.0.2.1:1/mcp-jack":  "required",
		"http://example.org/mcp-jack":  "required",
		"http://localhost:1/mcp-jack":  "required",
		"://not an address":            "required",
	} {
		if got := mcpJackEncryption(url); got != want {
			t.Errorf("%s: %s, want %s", url, got, want)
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

//go:build e2e

package main

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
)

// buildJack installs the `jack` command of the mcp-jack version netivri uses.
func buildJack(t *testing.T) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 2*angelE2ETimeout)
	defer cancel()
	const module = "github.com/PHPCraftdream/mcp-jack"
	version, err := exec.CommandContext(ctx, "go", "list", "-m", "-f", "{{.Version}}", module).Output()
	if err != nil {
		t.Fatalf("version of %s: %v", module, err)
	}
	bin := t.TempDir()
	install := exec.CommandContext(ctx, "go", "install", module+"/cmd/jack@"+strings.TrimSpace(string(version))) //nolint:gosec // G204: the version comes from go.mod
	install.Env = append(os.Environ(), "GOBIN="+bin)
	if out, err := install.CombinedOutput(); err != nil {
		t.Fatalf("install jack: %v\n%s", err, out)
	}
	return filepath.Join(bin, "jack")
}

// guideBridgeConfig is the bridge.json of `netivri help mcp-jack` filled with
// the answer of `mcp-jack add`: what the guide tells an agent to write.
func guideBridgeConfig(t *testing.T, added map[string]any, credential string) []byte {
	t.Helper()
	value := func(key string) string {
		s, ok := added[key].(string)
		if !ok || s == "" {
			t.Fatalf("mcp-jack add gave no %s: %v", key, added)
		}
		return s
	}
	for _, e := range findHelpTopic("mcp-jack").Examples {
		start := strings.Index(e.Command, "{\n")
		if start < 0 {
			continue
		}
		text := strings.NewReplacer(
			"{URL}", value("url"),
			"{AUDIENCE}", value("audience"),
			"{SERVER_PUBLIC_KEY}", value("server_public_key"),
			"{SERVER_KID}", value("server_kid"),
			"/home/{USER}/netivri-agent/agent.credential", credential,
		).Replace(e.Command[start:])
		if !json.Valid([]byte(text)) {
			t.Fatalf("the guide's bridge.json is not JSON: %s", text)
		}
		return []byte(text)
	}
	t.Fatal("the guide has no bridge.json")
	return nil
}

// TestE2EMCPJackBridge sets up a stdio MCP client the way `netivri help
// mcp-jack` says: the credential of `mcp-jack add`, a `jack bridge`
// configuration made of its output, and the MCP handshake over the bridge.
func TestE2EMCPJackBridge(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("jack bridge does not run on Windows")
	}
	jack := buildJack(t)
	h := newAngelHome(t)
	port := strconv.Itoa(freePort(t))
	e2eData(t, h.dir, "config", "set", "mcp-jack.port", port)
	code, stdout, stderr := angelRun(t, h.dir, "up", "--port", "0")
	if code != 0 {
		t.Fatalf("up exit = %d (stdout %q, stderr %q)", code, stdout, stderr)
	}
	h.pid = angelPID(t, angelData(t, stdout))
	e2eEventually(t, "the mcp-jack server", func() bool {
		return e2eData(t, h.dir, "mcp-jack", "status")["listen"] == "127.0.0.1:"+port
	})

	// A private directory for the key and the configuration.
	dir := t.TempDir()
	if err := os.Chmod(dir, 0o700); err != nil { //nolint:gosec // G302: a directory needs the x bit
		t.Fatal(err)
	}
	credential := filepath.Join(dir, "agent.credential")
	added := e2eData(t, h.dir, "mcp-jack", "add", "agent", "--out", credential)
	bridge := guideBridgeConfig(t, added, credential)
	config := filepath.Join(dir, "bridge.json")
	if err := os.WriteFile(config, bridge, 0o600); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(t.Context(), angelE2ETimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, jack, "bridge", "--config", config) //nolint:gosec // G204: the binary this test built
	in, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	var errs strings.Builder
	cmd.Stderr = &errs
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	replies := bufio.NewReader(out)
	send := func(line string) {
		t.Helper()
		if _, err := io.WriteString(in, line+"\n"); err != nil {
			t.Fatalf("write to the bridge: %v (%s)", err, errs.String())
		}
	}
	ask := func(line, want string) {
		t.Helper()
		send(line)
		reply, err := replies.ReadString('\n')
		if err != nil {
			t.Fatalf("no reply to %s: %v (%s)", line, err, errs.String())
		}
		if !strings.Contains(reply, want) {
			t.Fatalf("reply to %s = %s, want %q", line, reply, want)
		}
	}
	ask(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-11-25","capabilities":{},"clientInfo":{"name":"e2e","version":"1"}}}`, `"protocolVersion":"2025-11-25"`)
	send(`{"jsonrpc":"2.0","method":"notifications/initialized"}`)
	ask(`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`, "netivri_status")
	ask(`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"netivri_status","arguments":{}}}`, "running")
	if err := in.Close(); err != nil {
		t.Fatal(err)
	}
	if err := cmd.Wait(); err != nil {
		t.Fatalf("the bridge ended with %v: %s", err, errs.String())
	}
}

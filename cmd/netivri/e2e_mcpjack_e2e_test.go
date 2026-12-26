//go:build e2e

package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	jack "github.com/PHPCraftdream/mcp-jack"
	"github.com/PHPCraftdream/mcp-jack/client"
	"github.com/PHPCraftdream/mcp-jack/userkey"

	"github.com/PHPCraftdream/netivri/internal/cli"
)

// e2eData runs one command and returns its data.
func e2eData(t *testing.T, home string, args ...string) map[string]any {
	t.Helper()
	code, stdout, stderr := angelRun(t, home, args...)
	if code != 0 {
		t.Fatalf("netivri %v: exit %d (stdout %q, stderr %q)", args, code, stdout, stderr)
	}
	return angelData(t, stdout)
}

type e2eMCPJackClient struct {
	t *testing.T
	c *client.Client
}

// e2eMCPJackConnect makes a client of the credential file `mcp-jack add` wrote.
func e2eMCPJackConnect(t *testing.T, credential string, added map[string]any) e2eMCPJackClient {
	t.Helper()
	text := func(key string) string {
		s, ok := added[key].(string)
		if !ok || s == "" {
			t.Fatalf("mcp-jack add gave no %s: %v", key, added)
		}
		return s
	}
	serverKey, err := jack.DecodeBase64URLFixed(text("server_public_key"), 32)
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Clean(credential))
	if err != nil {
		t.Fatal(err)
	}
	imported, err := userkey.ImportCredential(data, userkey.ExpectedIdentity{
		URL: text("url"), Aud: text("audience"), ServerPublicKey: serverKey, ServerKID: text("server_kid"),
	})
	if err != nil {
		t.Fatalf("import the credential: %v", err)
	}
	c, err := client.NewClient(client.Config{
		BaseURL: imported.Connection.BaseURL, Aud: imported.Connection.Aud,
		Signer: imported.Signer, ServerKey: imported.Connection.ServerKey, Encryption: "required",
	})
	if err != nil {
		t.Fatal(err)
	}
	return e2eMCPJackClient{t: t, c: c}
}

func (m e2eMCPJackClient) request(method string, params map[string]any) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), angelE2ETimeout)
	defer cancel()
	body, err := m.c.Call(ctx, method, params)
	return string(body), err
}

// tool calls a tool and returns its text; a failed tool fails the test.
func (m e2eMCPJackClient) tool(name string, args map[string]any) string {
	m.t.Helper()
	body, err := m.request("tools/call", map[string]any{"name": name, "arguments": args})
	if err != nil {
		m.t.Fatalf("%s: %v", name, err)
	}
	var answer struct {
		Result struct {
			Content []struct {
				Text string `json:"text"`
			} `json:"content"`
			IsError bool `json:"isError"`
		} `json:"result"`
	}
	if err := json.Unmarshal([]byte(body), &answer); err != nil || len(answer.Result.Content) == 0 {
		m.t.Fatalf("%s: unexpected answer %s (%v)", name, body, err)
	}
	if answer.Result.IsError {
		m.t.Fatalf("%s failed: %s", name, answer.Result.Content[0].Text)
	}
	return answer.Result.Content[0].Text
}

func e2eEventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(angelE2ETimeout)
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(200 * time.Millisecond)
	}
}

// TestE2EMCPJackServer runs a real angel with the mcp-jack server: a user
// added with `mcp-jack add` changes an account through it, finds it in the status and
// the log, and loses the access when it is removed.
func TestE2EMCPJackServer(t *testing.T) {
	h := newAngelHome(t)
	port := strconv.Itoa(freePort(t))
	e2eData(t, h.dir, "config", "set", "mcp-jack.port", port)
	e2eData(t, h.dir, "config", "set", "mcp-jack.access", "configure")

	code, stdout, stderr := angelRun(t, h.dir, "up", "--port", "0")
	if code != 0 {
		t.Fatalf("up exit = %d (stdout %q, stderr %q)", code, stdout, stderr)
	}
	h.pid = angelPID(t, angelData(t, stdout))
	e2eEventually(t, "the mcp-jack server", func() bool {
		return e2eData(t, h.dir, "mcp-jack", "status")["listen"] == "127.0.0.1:"+port
	})

	credential := filepath.Join(t.TempDir(), "agent.credential")
	added := e2eData(t, h.dir, "mcp-jack", "add", "agent", "--out", credential)
	agent := e2eMCPJackConnect(t, credential, added)

	list, err := agent.request("tools/list", map[string]any{})
	if err != nil || !strings.Contains(list, "netivri_config_set") || !strings.Contains(list, "netivri_log_search") {
		t.Fatalf("tools/list: %v %s", err, list)
	}

	agent.tool("netivri_account_add", map[string]any{"account": "alice"})
	e2eEventually(t, "the angel to apply the account", func() bool {
		return strings.Contains(agent.tool("netivri_status", map[string]any{}), `"alice"`)
	})
	if got := agent.tool("netivri_account_list", map[string]any{}); !strings.Contains(got, `"alice"`) {
		t.Fatalf("account list: %s", got)
	}

	// The calls are in the log with the user and without their arguments.
	found := agent.tool("netivri_log_search", map[string]any{"query": "tool=netivri_account_add"})
	if !strings.Contains(found, "user=agent") || strings.Contains(found, "alice") {
		t.Fatalf("log search: %s", found)
	}
	if got := agent.tool("netivri_log", map[string]any{"contains": "mcp-jack server on"}); !strings.Contains(got, "access=configure") {
		t.Fatalf("log: %s", got)
	}

	// The tools on the angel itself, with the real core behind them.
	if got := agent.tool("netivri_connections", map[string]any{}); !strings.Contains(got, `"total":0`) {
		t.Fatalf("connections: %s", got)
	}
	agent.tool("netivri_node_probe", map[string]any{})

	// A restart keeps the flags of `up`; the same key works against the new angel.
	agent.tool("netivri_restart", map[string]any{})
	e2eEventually(t, "the restarted angel", func() bool {
		code, stdout, _ := angelRun(t, h.dir, "status")
		if code != 0 {
			return false
		}
		status := angelData(t, stdout)
		pid := angelPID(t, status)
		if pid == h.pid {
			return false
		}
		h.pid = pid
		return true
	})
	e2eEventually(t, "the mcp-jack server of the new angel", func() bool {
		_, err := agent.request("tools/list", map[string]any{})
		return err == nil
	})

	// Lowering the access restarts the server with fewer tools.
	e2eData(t, h.dir, "config", "set", "mcp-jack.access", "read")
	e2eEventually(t, "the read-only tool list", func() bool {
		list, err := agent.request("tools/list", map[string]any{})
		return err == nil && !strings.Contains(list, "netivri_config_set") && strings.Contains(list, "netivri_status")
	})

	e2eData(t, h.dir, "mcp-jack", "rm", "agent")
	if body, err := agent.request("tools/list", map[string]any{}); err == nil {
		t.Fatalf("a removed user got %s", body)
	}

	e2eData(t, h.dir, "config", "set", "mcp-jack.port", "none")
	e2eEventually(t, "the mcp-jack server to stop", func() bool {
		return e2eData(t, h.dir, "mcp-jack", "status")["listen"] == nil
	})

	// down stops the angel and with it the server.
	e2eData(t, h.dir, "config", "set", "mcp-jack.port", port)
	e2eData(t, h.dir, "config", "set", "mcp-jack.access", "configure")
	admin := filepath.Join(t.TempDir(), "admin.credential")
	owner := e2eMCPJackConnect(t, admin, e2eData(t, h.dir, "mcp-jack", "add", "admin", "--out", admin))
	e2eEventually(t, "the mcp-jack server again", func() bool {
		list, err := owner.request("tools/list", map[string]any{})
		return err == nil && strings.Contains(list, "netivri_down")
	})
	owner.tool("netivri_down", map[string]any{"confirm": true})
	e2eEventually(t, "the angel to stop", func() bool {
		code, _, _ := angelRun(t, h.dir, "status")
		return code == cli.ExitNoAngel
	})
}

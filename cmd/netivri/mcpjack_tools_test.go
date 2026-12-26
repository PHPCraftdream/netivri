package main

import (
	"context"
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/mark3labs/mcp-go/mcp"

	"github.com/PHPCraftdream/netivri/internal/angel"
	"github.com/PHPCraftdream/netivri/internal/cli"
	"github.com/PHPCraftdream/netivri/internal/config"
)

func mcpJackToolByName(t *testing.T, name string) mcpJackTool {
	t.Helper()
	i := slices.IndexFunc(mcpJackTools, func(tool mcpJackTool) bool { return tool.name == name })
	if i < 0 {
		t.Fatalf("no tool %s", name)
	}
	return mcpJackTools[i]
}

func mcpJackAnswer(t *testing.T, result *mcp.CallToolResult) string {
	t.Helper()
	if len(result.Content) == 0 {
		t.Fatal("an empty answer")
	}
	text, ok := result.Content[0].(mcp.TextContent)
	if !ok {
		t.Fatalf("content is %T", result.Content[0])
	}
	return text.Text
}

// mcpJackCall runs a tool as the server does and returns its text and whether it
// failed.
func mcpJackCall(t *testing.T, home, name string, args map[string]any) (string, bool) {
	t.Helper()
	request := mcp.CallToolRequest{Params: mcp.CallToolParams{Name: mcpJackToolPrefix + name, Arguments: args}}
	result, err := mcpJackToolByName(t, name).handler(home)(context.Background(), request)
	if err != nil {
		t.Fatal(err)
	}
	return mcpJackAnswer(t, result), result.IsError
}

// Every flag a tool passes is a documented flag of its command, so a renamed
// flag breaks this test and not the remote caller.
func TestMCPJackToolFlagsAreDocumentedFlags(t *testing.T) {
	seen := map[string]bool{}
	for _, tool := range mcpJackTools {
		if seen[tool.name] {
			t.Errorf("two tools %s", tool.name)
		}
		seen[tool.name] = true
		if _, ok := mcpJackCommands[tool.command[0]]; !ok {
			t.Errorf("%s: no command %s", tool.name, tool.command[0])
		}
		if !slices.Contains(mcpJackLevels, tool.level) {
			t.Errorf("%s: level %q", tool.name, tool.level)
		}
		name := strings.Join(tool.command, " ")
		i := slices.IndexFunc(helpTopics, func(topic helpTopic) bool { return topic.Name == name })
		if i < 0 {
			t.Errorf("%s: no help topic %q", tool.name, name)
			continue
		}
		for _, a := range tool.args {
			documented := a.flag == "" || slices.ContainsFunc(helpTopics[i].Flags, func(f helpFlag) bool {
				return f.Name == a.flag || strings.HasPrefix(f.Name, a.flag+" ") || strings.HasPrefix(f.Name, a.flag+"[")
			})
			if !documented {
				t.Errorf("%s: %s is not a documented flag of %q", tool.name, a.flag, name)
			}
		}
	}
	for _, forbidden := range []string{"up", "down", "restart"} {
		if _, ok := mcpJackCommands[forbidden]; ok {
			t.Errorf("a tool could run %s", forbidden)
		}
	}
}

func TestMCPJackAccessLevels(t *testing.T) {
	count := func(access string) (n int) {
		for _, tool := range mcpJackTools {
			if mcpJackAllowed(access, tool.level) {
				n++
				if access == config.MCPJackRead && tool.level != config.MCPJackRead {
					t.Errorf("read has %s", tool.name)
				}
			}
		}
		return n
	}
	read, operate, configure := count(config.MCPJackRead), count(config.MCPJackOperate), count(config.MCPJackConfigure)
	if read == 0 || operate <= read || configure != len(mcpJackTools) || configure <= operate {
		t.Fatalf("tools: read %d, operate %d, configure %d of %d", read, operate, configure, len(mcpJackTools))
	}
}

func TestMCPJackArgumentsNeverBecomeFlags(t *testing.T) {
	home := t.TempDir()
	add := mcpJackToolByName(t, "account_add")
	args, err := add.arguments(home, map[string]any{"account": "alice", "provider": "--home=elsewhere", "pre_hops": []any{"socks5://a:1", "none"}})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"add", "--home=" + home, "--provider=--home=elsewhere", "--pre-socks5=socks5://a:1", "--pre-socks5=none", "alice"}
	if !slices.Equal(args, want) {
		t.Fatalf("args = %q", args)
	}
	for name, given := range map[string]map[string]any{
		"a flag as a value":  {"account": "--home=/tmp"},
		"an unknown key":     {"account": "alice", "home": "/tmp"},
		"a missing required": {},
		"a wrong type":       {"account": 7.0},
	} {
		if _, err := add.arguments(home, given); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
	bulk := mcpJackToolByName(t, "account_set_country")
	args, err = bulk.arguments(home, map[string]any{"accounts": []any{"a", "b"}, "countries": []any{"DE", "NL"}})
	if err != nil || !slices.Equal(args, []string{"set-country", "--home=" + home, "a,b", "DE,NL"}) {
		t.Errorf("bulk: %q %v", args, err)
	}
	if _, err := bulk.arguments(home, map[string]any{"accounts": []any{"a,b"}}); err == nil {
		t.Error("a comma inside one login was accepted")
	}
	server := mcpJackToolByName(t, "server_add")
	args, err = server.arguments(home, map[string]any{"protocol": "shadowsocks", "port": 8388.0, "default": false, "params": map[string]any{"b": "2", "a": "1"}})
	if err != nil || !slices.Equal(args, []string{"add", "--home=" + home, "--protocol=shadowsocks", "--port=8388", "--param=a=1", "--param=b=2"}) {
		t.Errorf("server add: %q %v", args, err)
	}
	if _, err := server.arguments(home, map[string]any{"protocol": "shadowsocks", "port": 1.5}); err == nil {
		t.Error("a fraction was accepted")
	}
}

func TestMCPJackToolsRunTheCommands(t *testing.T) {
	home := t.TempDir()
	text, failed := mcpJackCall(t, home, "account_add", map[string]any{"account": "alice"})
	if failed || !strings.Contains(text, `"alice"`) {
		t.Fatalf("add: %s", text)
	}
	cfg, err := config.Load(config.ConfigPath(home))
	if err != nil {
		t.Fatal(err)
	}
	if a, _ := cfg.Account("alice"); a == nil {
		t.Fatal("the account is not in the configuration")
	}
	text, failed = mcpJackCall(t, home, "account_list", nil)
	var list struct {
		Accounts []struct {
			Login string `json:"login"`
		} `json:"accounts"`
	}
	if err := json.Unmarshal([]byte(text), &list); err != nil || failed || len(list.Accounts) != 1 || list.Accounts[0].Login != "alice" {
		t.Fatalf("list: %s %v", text, err)
	}
	// The error of the command reaches the caller with its code.
	text, failed = mcpJackCall(t, home, "account_show", map[string]any{"account": "bob"})
	if !failed || !strings.HasPrefix(text, "ACCOUNT_NOT_FOUND:") {
		t.Errorf("unknown account: %s", text)
	}
}

// The angel writes Ktav; a tool reads it back with the same values and types.
func TestMCPJackToolsReadKtavOutput(t *testing.T) {
	cli.UseKtav(config.KtavDumps)
	t.Cleanup(cli.UseJSON)
	home := t.TempDir()
	if text, failed := mcpJackCall(t, home, "account_add", map[string]any{"account": "1234"}); failed {
		t.Fatalf("add: %s", text)
	}
	text, failed := mcpJackCall(t, home, "account_list", nil)
	var list struct {
		Accounts []struct {
			Login       string `json:"login"`
			PasswordSet bool   `json:"password_set"`
		} `json:"accounts"`
	}
	if err := json.Unmarshal([]byte(text), &list); err != nil || failed || len(list.Accounts) != 1 || list.Accounts[0].Login != "1234" {
		t.Fatalf("list: %s %v", text, err)
	}
}

func TestMCPJackSecretsStayInside(t *testing.T) {
	home := t.TempDir()
	const secret = "hunter2-very-secret"
	text, failed := mcpJackCall(t, home, "config_set", map[string]any{"key": "fetch.proxy", "value": "socks5://user:" + secret + "@192.0.2.1:1080"})
	if failed || strings.Contains(text, secret) {
		t.Fatalf("set: %s", text)
	}
	text, failed = mcpJackCall(t, home, "config_get", nil)
	if failed || strings.Contains(text, secret) || !strings.Contains(text, "192.0.2.1") {
		t.Fatalf("get: %s", text)
	}
}

func TestMCPJackCannotChangeItsOwnSettings(t *testing.T) {
	home := t.TempDir()
	for _, key := range []string{"mcp-jack.port", "mcp-jack.bind", "mcp-jack.access"} {
		text, failed := mcpJackCall(t, home, "config_set", map[string]any{"key": key, "value": "1"})
		if !failed || !strings.HasPrefix(text, "FORBIDDEN:") {
			t.Errorf("%s: %s", key, text)
		}
	}
	if _, err := os.Stat(config.ConfigPath(home)); err == nil {
		t.Error("a refused change wrote the configuration")
	}
}

func TestMCPJackLogTools(t *testing.T) {
	home := t.TempDir()
	if err := os.MkdirAll(angel.RunDir(home), 0o700); err != nil {
		t.Fatal(err)
	}
	log := "2026-12-01T10:00:00Z INFO Started\n2026-12-01T10:00:01Z WARN node main/a1 is DOWN\n2026-12-01T10:00:02Z DEBUG node main/b2 is down\n"
	if err := os.WriteFile(angel.LogPath(home), []byte(log), 0o600); err != nil {
		t.Fatal(err)
	}
	read := func(args map[string]any) mcpJackLogResult {
		t.Helper()
		result, err := mcpJackLogHandler(home)(context.Background(), mcp.CallToolRequest{Params: mcp.CallToolParams{Arguments: args}})
		if err != nil || result.IsError {
			t.Fatalf("log: %v %s", err, mcpJackAnswer(t, result))
		}
		var out mcpJackLogResult
		if err := json.Unmarshal([]byte(mcpJackAnswer(t, result)), &out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	out := read(map[string]any{})
	if len(out.Entries) != 2 || out.Next != int64(len(log)) {
		t.Fatalf("info and above: %+v", out)
	}
	out = read(map[string]any{"contains": "down", "level": "debug"})
	if len(out.Entries) != 2 {
		t.Fatalf("contains: %+v", out)
	}
	out = read(map[string]any{"after": 0.0, "tail": 1.0})
	if len(out.Entries) != 1 || !out.More || out.Entries[0].Message != "Started" {
		t.Fatalf("first page: %+v", out)
	}
	out = read(map[string]any{"after": float64(out.Next)})
	if len(out.Entries) != 1 || out.More || out.Next != int64(len(log)) {
		t.Fatalf("second page: %+v", out)
	}

	search := func(args map[string]any) (mcpJackSearchResult, bool) {
		t.Helper()
		result, err := mcpJackLogSearchHandler(home)(context.Background(), mcp.CallToolRequest{Params: mcp.CallToolParams{Arguments: args}})
		if err != nil {
			t.Fatal(err)
		}
		if result.IsError {
			return mcpJackSearchResult{}, false
		}
		var found mcpJackSearchResult
		if err := json.Unmarshal([]byte(mcpJackAnswer(t, result)), &found); err != nil {
			t.Fatal(err)
		}
		return found, true
	}
	for name, c := range map[string]struct {
		args map[string]any
		want int
	}{
		"any case":       {map[string]any{"query": "down"}, 2},
		"case sensitive": {map[string]any{"query": "DOWN", "case_sensitive": true}, 1},
		"regex":          {map[string]any{"query": `main/[a-z]\d`, "regex": true}, 2},
		"level":          {map[string]any{"query": "down", "level": "warn"}, 1},
	} {
		found, ok := search(c.args)
		if !ok || found.Total != c.want || len(found.Matches) != c.want {
			t.Errorf("%s: %+v", name, found)
		}
	}
	found, ok := search(map[string]any{"query": "a1", "context": 1.0})
	if !ok || len(found.Matches) != 1 || len(found.Matches[0].Before) != 1 || len(found.Matches[0].After) != 1 {
		t.Errorf("context: %+v", found)
	}
	for name, args := range map[string]map[string]any{
		"no query":  {},
		"bad regex": {"query": "(", "regex": true},
		"bad level": {"query": "x", "level": "loud"},
	} {
		if _, ok := search(args); ok {
			t.Errorf("%s was accepted", name)
		}
	}
}

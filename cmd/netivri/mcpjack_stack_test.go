package main

import (
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/PHPCraftdream/mcp-jack/client"
	"github.com/PHPCraftdream/mcp-jack/userkey"
	"github.com/mark3labs/mcp-go/mcp"

	"github.com/PHPCraftdream/netivri/internal/angel"
	"github.com/PHPCraftdream/netivri/internal/cli"
	"github.com/PHPCraftdream/netivri/internal/config"
	"github.com/PHPCraftdream/netivri/internal/mcpjackauth"
	"github.com/PHPCraftdream/netivri/internal/mcpjackserver"
)

// jackMemory answers the requests of a client straight from a handler.
type jackMemory struct{ handler http.Handler }

func (m jackMemory) RoundTrip(r *http.Request) (*http.Response, error) {
	var body io.Reader
	if r.Body != nil {
		body = r.Body
	}
	req := httptest.NewRequest(r.Method, r.URL.RequestURI(), body).WithContext(r.Context())
	req.Host, req.Header, req.ContentLength = r.URL.Host, r.Header.Clone(), r.ContentLength
	req.RemoteAddr = "127.0.0.1:50000"
	rec := httptest.NewRecorder()
	m.handler.ServeHTTP(rec, req)
	resp := rec.Result()
	resp.Request = r
	return resp, nil
}

// jackStack is the handler the angel serves and a signed client of it.
func jackStack(t *testing.T, home, access string, logf logFunc) *client.Client {
	t.Helper()
	return jackStackProxy(t, home, access, logf, &fakeJackProxy{})
}

// jackStackProxy is jackStack with the angel behind the tools given.
func jackStackProxy(t *testing.T, home, access string, logf logFunc, proxy mcpJackProxy) *client.Client {
	t.Helper()
	const endpoint = "http://127.0.0.1:7895/mcp-jack"
	store := mcpjackauth.Open(home)
	key, err := store.ServerKey()
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "agent.credential")
	publicKey, err := store.Issue(endpoint, path)
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := loadConfig(home)
	if err != nil {
		t.Fatal(err)
	}
	settings := cfg.MCPJackSettings()
	settings.Users = append(settings.Users, config.MCPJackUser{Name: "agent", PublicKey: publicKey})
	cfg.SetMCPJackSettings(settings)
	if err := config.Save(config.ConfigPath(home), cfg); err != nil {
		t.Fatal(err)
	}
	identity, _, err := store.Identity()
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Clean(path))
	if err != nil {
		t.Fatal(err)
	}
	credential, err := userkey.ImportCredential(data, userkey.ExpectedIdentity{
		URL: endpoint, Aud: mcpjackauth.Audience, ServerPublicKey: []byte(key[ed25519.SeedSize:]), ServerKID: identity.KID,
	})
	if err != nil {
		t.Fatal(err)
	}
	handler, err := mcpjackserver.NewHandler(mcpjackserver.Config{
		Bind: "127.0.0.1", Loopback: true, Audience: mcpjackauth.Audience, Key: key,
		Users: store.Registry(), Handler: newMCPJackHandler(home, access, logf, proxy),
	})
	if err != nil {
		t.Fatal(err)
	}
	c, err := client.NewClient(client.Config{
		BaseURL: endpoint, Aud: mcpjackauth.Audience, Signer: credential.Signer,
		ServerKey: credential.Connection.ServerKey, HTTP: &http.Client{Transport: jackMemory{handler}},
		Encryption: "required",
	})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

type jackToolInfo struct {
	Name        string `json:"name"`
	InputSchema struct {
		Properties map[string]struct {
			Type string `json:"type"`
		} `json:"properties"`
		Required []string `json:"required"`
	} `json:"inputSchema"`
	Annotations struct {
		ReadOnly    *bool `json:"readOnlyHint"`
		Destructive *bool `json:"destructiveHint"`
	} `json:"annotations"`
}

func jackRequest(t *testing.T, c *client.Client, method string, params map[string]any) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	body, err := c.Call(ctx, method, params)
	if err != nil {
		t.Fatalf("%s: %v", method, err)
	}
	return string(body)
}

func jackTools(t *testing.T, c *client.Client) map[string]jackToolInfo {
	t.Helper()
	var answer struct {
		Result struct {
			Tools []jackToolInfo `json:"tools"`
		} `json:"result"`
	}
	body := jackRequest(t, c, "tools/list", map[string]any{})
	if err := json.Unmarshal([]byte(body), &answer); err != nil {
		t.Fatalf("%v: %s", err, body)
	}
	out := map[string]jackToolInfo{}
	for _, tool := range answer.Result.Tools {
		out[tool.Name] = tool
	}
	return out
}

func TestMCPJackServerOffersTheToolsOfItsLevel(t *testing.T) {
	for access, count := range map[string]int{config.MCPJackRead: 16, config.MCPJackOperate: 21, config.MCPJackConfigure: 43} {
		tools := jackTools(t, jackStack(t, t.TempDir(), access, func(string, ...any) {}))
		if len(tools) != count {
			t.Errorf("%s: %d tools, want %d", access, len(tools), count)
		}
		for name := range tools {
			if !strings.HasPrefix(name, "netivri_") {
				t.Errorf("tool %s", name)
			}
		}
	}
}

func TestMCPJackToolSchemas(t *testing.T) {
	tools := jackTools(t, jackStack(t, t.TempDir(), config.MCPJackConfigure, func(string, ...any) {}))
	for name, query := range map[string]bool{"netivri_log": false, "netivri_log_search": true} {
		got := tools[name]
		if ro, d := got.Annotations.ReadOnly, got.Annotations.Destructive; ro == nil || !*ro || d == nil || *d {
			t.Errorf("%s: annotations %v %v", name, ro, d)
		}
		if slices.Contains(got.InputSchema.Required, "query") != query {
			t.Errorf("%s: required %v", name, got.InputSchema.Required)
		}
	}
	for _, tool := range mcpJackTools {
		got, ok := tools["netivri_"+tool.name]
		if !ok {
			t.Errorf("%s is not offered", tool.name)
			continue
		}
		if len(got.InputSchema.Properties) != len(tool.args) {
			t.Errorf("%s: properties %v", tool.name, got.InputSchema.Properties)
		}
		for _, a := range tool.args {
			want := map[mcpJackKind]string{
				mcpJackText: "string", mcpJackBool: "boolean", mcpJackInt: "integer",
				mcpJackList: "array", mcpJackCSV: "array", mcpJackNumbers: "array", mcpJackMap: "object",
			}[a.kind]
			if got.InputSchema.Properties[a.name].Type != want {
				t.Errorf("%s.%s: type %q, want %q", tool.name, a.name, got.InputSchema.Properties[a.name].Type, want)
			}
			if a.required != slices.Contains(got.InputSchema.Required, a.name) {
				t.Errorf("%s.%s: required = %v", tool.name, a.name, !a.required)
			}
		}
		if ro := got.Annotations.ReadOnly; ro == nil || *ro != (tool.level == config.MCPJackRead) {
			t.Errorf("%s: read only hint %v", tool.name, ro)
		}
		if d := got.Annotations.Destructive; d == nil || *d != tool.destructive {
			t.Errorf("%s: destructive hint %v", tool.name, d)
		}
	}
}

// A signed call reaches its tool, and the log says who called what, never the
// arguments.
func TestMCPJackSignedCallIsLoggedWithoutArguments(t *testing.T) {
	var mu sync.Mutex
	var lines []string
	home := t.TempDir()
	c := jackStack(t, home, config.MCPJackConfigure, func(format string, args ...any) {
		mu.Lock()
		defer mu.Unlock()
		lines = append(lines, format)
		for _, a := range args {
			if s, ok := a.(string); ok {
				lines = append(lines, s)
			}
		}
	})
	body := jackRequest(t, c, "tools/call", map[string]any{"name": "netivri_account_add", "arguments": map[string]any{"account": "secret-login"}})
	if !strings.Contains(body, "secret-login") {
		t.Fatalf("add = %s", body)
	}
	mu.Lock()
	logged := strings.Join(lines, " ")
	mu.Unlock()
	if !strings.Contains(logged, "agent") || !strings.Contains(logged, "netivri_account_add") || strings.Contains(logged, "secret-login") {
		t.Fatalf("log = %q", logged)
	}
}

// Without the identity mcp-jack puts into the request no tool runs.
func TestMCPJackCallerWithoutAnIdentityIsRefused(t *testing.T) {
	ran := false
	wrapped := mcpJackCaller(func(string, ...any) {})(func(context.Context, mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		ran = true
		return mcp.NewToolResultText("ran"), nil
	})
	if _, err := wrapped(context.Background(), mcp.CallToolRequest{}); err == nil || ran {
		t.Fatalf("ran=%v err=%v", ran, err)
	}
}

func TestMCPJackArgumentTypes(t *testing.T) {
	for name, c := range map[string]struct {
		kind  mcpJackKind
		value any
		want  []string
		bad   bool
	}{
		"text":              {mcpJackText, "a", []string{"a"}, false},
		"text not a string": {mcpJackText, 1.0, nil, true},
		"switch on":         {mcpJackBool, true, []string{"true"}, false},
		"switch off":        {mcpJackBool, false, nil, false},
		"switch text":       {mcpJackBool, "yes", nil, true},
		"int":               {mcpJackInt, 5.0, []string{"5"}, false},
		"int text":          {mcpJackInt, "5", nil, true},
		"list":              {mcpJackList, []any{"a", "b"}, []string{"a", "b"}, false},
		"list text":         {mcpJackList, "a", nil, true},
		"list of numbers":   {mcpJackList, []any{1.0}, nil, true},
		"csv comma":         {mcpJackCSV, []any{"a,b"}, nil, true},
		"numbers":           {mcpJackNumbers, []any{1.0, 2.0}, []string{"1", "2"}, false},
		"numbers fraction":  {mcpJackNumbers, []any{1.5}, nil, true},
		"map":               {mcpJackMap, map[string]any{"b": "2", "a": "1=x"}, []string{"a=1=x", "b=2"}, false},
		"map text":          {mcpJackMap, "a=1", nil, true},
		"map number":        {mcpJackMap, map[string]any{"a": 1.0}, nil, true},
		"map name with =":   {mcpJackMap, map[string]any{"a=b": "1"}, nil, true},
		"map empty name":    {mcpJackMap, map[string]any{"": "1"}, nil, true},
	} {
		got, err := (mcpJackArg{name: "x", kind: c.kind}).values(c.value)
		if (err != nil) != c.bad || !slices.Equal(got, c.want) {
			t.Errorf("%s: %q, %v", name, got, err)
		}
	}
	// An empty list of a comma separated argument is no argument at all.
	bulk := mcpJackToolByName(t, "account_set_provider")
	args, err := bulk.arguments("h", map[string]any{"accounts": []any{}, "providers": nil, "all": false})
	if err != nil || !slices.Equal(args, []string{"set-provider", "--home=h"}) {
		t.Errorf("empty = %q %v", args, err)
	}
}

func TestMCPJackCommandOutput(t *testing.T) {
	for name, c := range map[string]struct {
		out  string
		none bool
		bad  bool
	}{
		"nothing":     {"  \n", true, false},
		"json":        {`{"ok":true,"data":{"a":1}}`, false, false},
		"ktav":        {"ok: true\ndata: {\n    a: 1\n}\n", false, false},
		"broken json": {`{"ok":`, false, true},
		"broken ktav": {"data: {", false, true},
	} {
		data, err := commandData([]byte(c.out))
		if (err != nil) != c.bad || (data == nil) != (c.none || c.bad) {
			t.Errorf("%s: %v, %v", name, data, err)
		}
	}
	if got := mcpJackErrorText(nil); !strings.HasPrefix(got, "INTERNAL:") {
		t.Errorf("nil = %q", got)
	}
	if got := mcpJackErrorText(errors.New("disk")); got != "INTERNAL: disk" {
		t.Errorf("plain = %q", got)
	}
	if got := mcpJackErrorText(&cli.Error{Code: "A", Message: "b", Hint: "c"}); got != "A: b (c)" {
		t.Errorf("command error = %q", got)
	}
}

func TestMCPJackAnswerTooLarge(t *testing.T) {
	result, err := mcpJackResult(map[string]any{"v": strings.Repeat("a", mcpJackMaxResult)})
	if err != nil || !result.IsError || !strings.HasPrefix(mcpJackAnswer(t, result), "TOO_LARGE:") {
		t.Fatalf("%v %v", result, err)
	}
	if _, err := mcpJackResult(map[string]any{"v": make(chan int)}); err == nil {
		t.Error("a value that cannot be encoded was accepted")
	}
}

func jackLogHome(t *testing.T, lines ...string) string {
	t.Helper()
	home := t.TempDir()
	if err := os.MkdirAll(angel.RunDir(home), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(angel.LogPath(home), []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return home
}

func TestMCPJackLogAnswersStayWithinTheLimit(t *testing.T) {
	long := "2026-12-01T10:00:00Z INFO " + strings.Repeat("é", mcpJackMaxLine)
	lines := make([]string, 0, 41)
	lines = append(lines, long)
	for range 40 {
		lines = append(lines, "2026-12-01T10:00:01Z INFO "+strings.Repeat("x", 2000))
	}
	home := jackLogHome(t, lines...)
	call := func(args map[string]any) mcpJackLogResult {
		t.Helper()
		result, err := mcpJackLogHandler(home)(context.Background(), mcp.CallToolRequest{Params: mcp.CallToolParams{Arguments: args}})
		if err != nil || result.IsError {
			t.Fatalf("%v %s", err, mcpJackAnswer(t, result))
		}
		var out mcpJackLogResult
		if err := json.Unmarshal([]byte(mcpJackAnswer(t, result)), &out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	// The newest entries are kept.
	newest := call(map[string]any{})
	if !newest.More || len(newest.Entries) == 0 || len(newest.Entries) >= len(lines) {
		t.Fatalf("%d entries, more %v", len(newest.Entries), newest.More)
	}
	// Reading forward takes fewer at a time and skips none.
	var seen int
	after := 0.0
	for range len(lines) + 1 {
		page := call(map[string]any{"after": after, "tail": 1000.0})
		seen += len(page.Entries)
		after = float64(page.Next)
		if !page.More {
			break
		}
	}
	if seen != len(lines) {
		t.Fatalf("read %d of %d", seen, len(lines))
	}
	first := call(map[string]any{"after": 0.0, "tail": 1.0})
	if len(first.Entries) != 1 || !first.Entries[0].Cut || len(first.Entries[0].Message) > mcpJackMaxLine {
		t.Fatalf("a long line: %+v", first.Entries)
	}
}

func TestMCPJackLogErrors(t *testing.T) {
	empty := t.TempDir()
	run := func(handler func(context.Context, mcp.CallToolRequest) (*mcp.CallToolResult, error), args map[string]any) string {
		t.Helper()
		result, err := handler(context.Background(), mcp.CallToolRequest{Params: mcp.CallToolParams{Arguments: args}})
		if err != nil || !result.IsError {
			t.Fatalf("%v: %v %s", args, err, mcpJackAnswer(t, result))
		}
		return mcpJackAnswer(t, result)
	}
	for _, args := range []map[string]any{{}, {"after": 0.0}} {
		if got := run(mcpJackLogHandler(empty), args); !strings.HasPrefix(got, "LOG_NOT_FOUND:") {
			t.Errorf("no log %v: %s", args, got)
		}
	}
	if got := run(mcpJackLogSearchHandler(empty), map[string]any{"query": "x"}); !strings.HasPrefix(got, "LOG_NOT_FOUND:") {
		t.Errorf("no log: %s", got)
	}
	home := jackLogHome(t, "2026-12-01T10:00:00Z INFO x")
	if got := run(mcpJackLogHandler(home), map[string]any{"since": "soon"}); !strings.HasPrefix(got, "USAGE:") {
		t.Errorf("since: %s", got)
	}
	if got := run(mcpJackLogSearchHandler(home), map[string]any{"query": "x", "until": "later"}); !strings.HasPrefix(got, "USAGE:") {
		t.Errorf("until: %s", got)
	}
	// A log that cannot be read is not reported as missing.
	broken := t.TempDir()
	if err := os.MkdirAll(angel.LogPath(broken), 0o700); err != nil {
		t.Fatal(err)
	}
	if got := run(mcpJackLogSearchHandler(broken), map[string]any{"query": "x"}); !strings.HasPrefix(got, "INTERNAL:") {
		t.Errorf("unreadable: %s", got)
	}
	// An old window leaves nothing out of a fresh search.
	result, err := mcpJackLogSearchHandler(home)(context.Background(), mcp.CallToolRequest{Params: mcp.CallToolParams{
		Arguments: map[string]any{"query": "x", "until": "1m", "since": "300d"},
	}})
	if err != nil || result.IsError {
		t.Fatalf("window: %v %s", err, mcpJackAnswer(t, result))
	}
}

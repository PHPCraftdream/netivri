package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"

	jackserver "github.com/PHPCraftdream/mcp-jack/server"
	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"

	"github.com/PHPCraftdream/netivri/internal/cli"
	"github.com/PHPCraftdream/netivri/internal/config"
)

// The tools of the mcp-jack server (docs/design/mcp-jack.md). A tool runs the
// command of the same name inside the angel, so it validates, changes and
// reports exactly as the command line does (docs/cli.md).

const (
	mcpJackToolPrefix = "netivri_"
	// mcpJackMaxResult bounds one answer: ssjack accepts tool results up to 64 KiB.
	mcpJackMaxResult = 56 << 10
)

type mcpJackKind int

const (
	mcpJackText    mcpJackKind = iota
	mcpJackBool                // a switch: the flag is given when true
	mcpJackInt                 // a whole number
	mcpJackList                // strings; the flag is repeated
	mcpJackCSV                 // strings; one positional argument, comma separated
	mcpJackNumbers             // whole numbers; the flag is repeated
	mcpJackMap                 // names to values; the flag is repeated as name=value
)

type mcpJackArg struct {
	name     string
	flag     string // empty: a positional argument, in the order listed
	kind     mcpJackKind
	required bool
	desc     string
}

type mcpJackTool struct {
	name    string
	level   string // the lowest access level that has the tool
	command []string
	desc    string
	args    []mcpJackArg
	// destructive marks a tool that removes or replaces something.
	destructive bool
}

var mcpJackHopArgs = []mcpJackArg{
	{name: "pre", flag: "--pre", kind: mcpJackList, desc: "Replace the whole pre-hop list: proxy URLs that are alternatives, or one \"none\" or \"inherit\""},
	{name: "post", flag: "--post", kind: mcpJackList, desc: "Replace the whole post-hop list, like pre"},
	{name: "add_pre", flag: "--add-pre", kind: mcpJackList, desc: "Append URLs to the pre-hop list; not with pre"},
	{name: "remove_pre", flag: "--remove-pre", kind: mcpJackNumbers, desc: "Remove pre-hops by their one-based number; not with pre"},
	{name: "add_post", flag: "--add-post", kind: mcpJackList, desc: "Append URLs to the post-hop list; not with post"},
	{name: "remove_post", flag: "--remove-post", kind: mcpJackNumbers, desc: "Remove post-hops by their one-based number; not with post"},
}

var mcpJackAccounts = mcpJackArg{name: "accounts", kind: mcpJackCSV, desc: "Account logins; omit with all"}

var mcpJackAll = mcpJackArg{name: "all", flag: "--all", kind: mcpJackBool, desc: "Change every account"}

var mcpJackNone = mcpJackArg{name: "none", flag: "--none", kind: mcpJackBool, desc: "Clear the value instead of setting one"}

var mcpJackTools = []mcpJackTool{
	// read
	{name: "status", level: config.MCPJackRead, command: []string{"status"},
		desc: "Status of the running proxy: accounts, servers, who is active, node health, reload and refresh errors.",
		args: []mcpJackArg{{name: "full", flag: "--full", kind: mcpJackBool, desc: "Everything, including every node; may be too large for one answer"}}},
	{name: "account_list", level: config.MCPJackRead, command: []string{"account", "list"}, desc: "List the proxy accounts and their routes. Passwords and proxy credentials are not shown."},
	{name: "account_show", level: config.MCPJackRead, command: []string{"account", "show"}, desc: "Route tiers and live state of one account.",
		args: []mcpJackArg{{name: "account", required: true, desc: "Account login"}}},
	{name: "provider_list", level: config.MCPJackRead, command: []string{"sub", "list"}, desc: "List the subscriptions (providers) with node counts, countries and quota. URLs are not shown."},
	{name: "provider_countries", level: config.MCPJackRead, command: []string{"sub", "countries"}, desc: "Count the nodes of each country, for one subscription or for all.",
		args: []mcpJackArg{{name: "provider", desc: "Subscription name"}}},
	{name: "node_list", level: config.MCPJackRead, command: []string{"node", "list"}, desc: "List the stored nodes.",
		args: []mcpJackArg{{name: "provider", flag: "--sub", desc: "Only this subscription"}, {name: "country", flag: "--country", desc: "Only this country, two letters"}}},
	{name: "server_protocols", level: config.MCPJackRead, command: []string{"server", "protocols"}, desc: "List the server protocols and their parameters."},
	{name: "server_list", level: config.MCPJackRead, command: []string{"server", "list"}, desc: "List the server listeners. Secrets are not shown."},
	{name: "server_show", level: config.MCPJackRead, command: []string{"server", "show"}, desc: "Show one server listener.",
		args: []mcpJackArg{{name: "name", required: true, desc: "Server name"}}},
	{name: "stats", level: config.MCPJackRead, command: []string{"stats"}, desc: "Node statistics: connections, failures, latency and traffic.",
		args: []mcpJackArg{
			{name: "since", flag: "--since", desc: "Window such as 90m, 24h (default) or 7d"},
			{name: "by", flag: "--by", desc: "Group by node (default), country, provider or account"},
			{name: "provider", flag: "--sub", desc: "Only this subscription"},
			{name: "country", flag: "--country", desc: "Only this country"},
			{name: "node", flag: "--node", desc: "Only this node, {PROVIDER}/{NODE_ID}"},
			{name: "account", flag: "--account", desc: "Only this account"},
		}},
	{name: "config_get", level: config.MCPJackRead, command: []string{"config", "get"}, desc: "Show the settings. Secrets are redacted.",
		args: []mcpJackArg{{name: "key", desc: "One key such as fetch.mode; all without it"}}},
	{name: "doctor", level: config.MCPJackRead, command: []string{"doctor"}, desc: "Check the whole setup in one pass."},
	{name: "autostart_status", level: config.MCPJackRead, command: []string{"autostart", "status"}, desc: "Whether netivri starts when its user logs in, and with what command."},

	// operate
	{name: "provider_refresh", level: config.MCPJackOperate, command: []string{"sub", "update"}, desc: "Fetch the subscriptions again now.",
		args: []mcpJackArg{{name: "provider", desc: "Subscription name; all without it"}}},
	{name: "diag_dial", level: config.MCPJackOperate, command: []string{"diag", "dial"}, desc: "Measure dialing through the nodes of an account or through one node. Takes seconds.",
		args: []mcpJackArg{
			{name: "account", flag: "--account", desc: "Diagnose the route nodes of this account"},
			{name: "node", flag: "--node", desc: "Diagnose this node, {PROVIDER}/{NODE_ID}"},
			{name: "samples", flag: "--samples", kind: mcpJackInt, desc: "Samples per node, 1 to 20 (default 5)"},
			{name: "max_nodes", flag: "--max-nodes", kind: mcpJackInt, desc: "At most this many nodes of an account, 1 to 50"},
			{name: "idle", flag: "--idle", desc: "Idle times of the survival test such as 500ms,2s, or off"},
		}},

	// configure: providers
	{name: "provider_add", level: config.MCPJackConfigure, command: []string{"sub", "add"}, desc: "Add a subscription and fetch it.",
		args: []mcpJackArg{
			{name: "url", required: true, desc: "Subscription URL, a secret"},
			{name: "name", flag: "--name", desc: "Name; derived from the host without it"},
			{name: "via", flag: "--via", desc: "Proxy URL to fetch through"},
			{name: "pre_hops", flag: "--pre-socks5", kind: mcpJackList, desc: "Pre-hop proxy URLs of this provider"},
			{name: "post_hops", flag: "--post-socks5", kind: mcpJackList, desc: "Post-hop proxy URLs of this provider"},
		}},
	{name: "provider_preview", level: config.MCPJackConfigure, command: []string{"sub", "countries"}, desc: "Fetch a subscription URL and count its countries without storing it.",
		args: []mcpJackArg{{name: "url", flag: "--url", required: true, desc: "Subscription URL, a secret"}, {name: "via", flag: "--via", desc: "Proxy URL to fetch through"}}},
	{name: "provider_set", level: config.MCPJackConfigure, command: []string{"sub", "set"}, destructive: true, desc: "Change the URL or the fetch proxy of a subscription.",
		args: []mcpJackArg{
			{name: "provider", required: true, desc: "Subscription name"},
			{name: "url", flag: "--url", desc: "New URL, a secret"},
			{name: "via", flag: "--via", desc: "Proxy URL to fetch through, or none"},
		}},
	{name: "provider_set_hops", level: config.MCPJackConfigure, command: []string{"sub", "set-socks5"}, destructive: true, desc: "Change the proxy hops of a subscription.",
		args: append([]mcpJackArg{{name: "provider", required: true, desc: "Subscription name"}}, mcpJackHopArgs...)},
	{name: "provider_rename", level: config.MCPJackConfigure, command: []string{"sub", "rename"}, destructive: true, desc: "Rename a subscription; the accounts that use it follow.",
		args: []mcpJackArg{{name: "old", required: true, desc: "Current name"}, {name: "new", required: true, desc: "New name"}}},
	{name: "provider_remove", level: config.MCPJackConfigure, command: []string{"sub", "rm"}, destructive: true, desc: "Remove a subscription that no account uses.",
		args: []mcpJackArg{{name: "provider", required: true, desc: "Subscription name"}}},

	// configure: accounts
	{name: "account_add", level: config.MCPJackConfigure, command: []string{"account", "add"}, desc: "Add a proxy account. The first client that logs in with it sets its password.",
		args: []mcpJackArg{
			{name: "account", required: true, desc: "Account login"},
			{name: "provider", flag: "--provider", desc: "Subscriptions in priority order, comma separated"},
			{name: "country", flag: "--country", desc: "Exit countries in priority order, comma separated"},
			{name: "clients", flag: "--clients", desc: "Client addresses that may use the account"},
			{name: "exit", flag: "--exit", desc: "route (default) or direct"},
			{name: "pre_hops", flag: "--pre-socks5", kind: mcpJackList, desc: "Pre-hop proxy URLs"},
			{name: "post_hops", flag: "--post-socks5", kind: mcpJackList, desc: "Post-hop proxy URLs"},
		}},
	{name: "account_clone", level: config.MCPJackConfigure, command: []string{"account", "clone"}, desc: "Copy an account under a new login.",
		args: []mcpJackArg{
			{name: "source", required: true, desc: "Account to copy"},
			{name: "account", required: true, desc: "New login"},
			{name: "password", flag: "--password", desc: "New password, or init; the source's password without it"},
			{name: "provider", flag: "--provider", desc: "Replace the subscriptions, comma separated"},
			{name: "country", flag: "--country", desc: "Replace the countries, comma separated"},
			{name: "clients", flag: "--clients", desc: "Replace the client rules"},
			{name: "exit", flag: "--exit", desc: "route or direct"},
		}},
	{name: "account_set_provider", level: config.MCPJackConfigure, command: []string{"account", "set-provider"}, destructive: true, desc: "Set or clear the subscriptions of accounts.",
		args: []mcpJackArg{mcpJackAccounts, {name: "providers", kind: mcpJackCSV, desc: "Subscriptions in priority order; omit with none"}, mcpJackAll, mcpJackNone}},
	{name: "account_set_country", level: config.MCPJackConfigure, command: []string{"account", "set-country"}, destructive: true, desc: "Set or clear the exit countries of accounts.",
		args: []mcpJackArg{mcpJackAccounts, {name: "countries", kind: mcpJackCSV, desc: "Country codes in priority order, * for the rest; omit with none"}, mcpJackAll, mcpJackNone}},
	{name: "account_set_exit", level: config.MCPJackConfigure, command: []string{"account", "set-exit"}, destructive: true, desc: "Send accounts through their route or directly.",
		args: []mcpJackArg{mcpJackAccounts, {name: "exit", required: true, desc: "route or direct"}, mcpJackAll}},
	{name: "account_set_clients", level: config.MCPJackConfigure, command: []string{"account", "set-clients"}, destructive: true, desc: "Set or clear the client addresses that may use accounts.",
		args: []mcpJackArg{mcpJackAccounts, {name: "rules", desc: "Allowed-clients rules; omit with none"}, mcpJackAll, mcpJackNone}},
	{name: "account_set_hops", level: config.MCPJackConfigure, command: []string{"account", "set-socks5"}, destructive: true, desc: "Change the proxy hops of accounts.",
		args: append([]mcpJackArg{{name: "accounts", kind: mcpJackCSV, required: true, desc: "Account logins"}}, mcpJackHopArgs...)},
	{name: "account_remove", level: config.MCPJackConfigure, command: []string{"account", "rm"}, destructive: true, desc: "Remove an account.",
		args: []mcpJackArg{{name: "account", required: true, desc: "Account login"}}},

	// configure: servers and settings
	{name: "server_add", level: config.MCPJackConfigure, command: []string{"server", "add"}, desc: "Add a server listener. Its secrets are generated and are not shown here.",
		args: []mcpJackArg{
			{name: "protocol", flag: "--protocol", required: true, desc: "A protocol of netivri_server_protocols"},
			{name: "account", flag: "--account", desc: "Accounts that may use it, comma separated, or *"},
			{name: "port", flag: "--port", kind: mcpJackInt, desc: "Listener port"},
			{name: "name", flag: "--name", desc: "Server name"},
			{name: "bind", flag: "--bind", desc: "Bind address"},
			{name: "public_host", flag: "--public-host", desc: "Host written into client links"},
			{name: "default", flag: "--default", kind: mcpJackBool, desc: "TLS fallback"},
			{name: "params", flag: "--param", kind: mcpJackMap, desc: "Protocol parameters"},
		}},
	{name: "server_update", level: config.MCPJackConfigure, command: []string{"server", "update"}, destructive: true, desc: "Change a server listener.",
		args: []mcpJackArg{
			{name: "name", required: true, desc: "Server name"},
			{name: "public_host", flag: "--public-host", desc: "Host written into client links"},
			{name: "bind", flag: "--bind", desc: "Bind address"},
			{name: "port", flag: "--port", kind: mcpJackInt, desc: "Listener port"},
			{name: "account", flag: "--account", desc: "Accounts that may use it, comma separated, or *"},
			{name: "params", flag: "--param", kind: mcpJackMap, desc: "Protocol parameters"},
		}},
	{name: "server_rotate", level: config.MCPJackConfigure, command: []string{"server", "rotate"}, destructive: true, desc: "Make new server secrets; old client links stop working.",
		args: []mcpJackArg{{name: "name", required: true, desc: "Server name"}, {name: "account", flag: "--account", desc: "Only the secret of this account"}}},
	{name: "server_remove", level: config.MCPJackConfigure, command: []string{"server", "remove"}, destructive: true, desc: "Remove a server listener.",
		args: []mcpJackArg{{name: "name", required: true, desc: "Server name"}}},
	{name: "config_set", level: config.MCPJackConfigure, command: []string{"config", "set"}, destructive: true,
		desc: "Change one setting. The mcp-jack.* keys can be changed only on the machine itself.",
		args: []mcpJackArg{{name: "key", required: true, desc: "A key of netivri_config_get"}, {name: "value", required: true, desc: "New value; none or empty clears where the key allows it"}}},
	{name: "autostart_enable", level: config.MCPJackConfigure, command: []string{"autostart", "enable"}, destructive: true, desc: "Start netivri whenever its user logs in; an earlier entry is replaced. Nothing is started now."},
	{name: "autostart_disable", level: config.MCPJackConfigure, command: []string{"autostart", "disable"}, destructive: true, desc: "Stop starting netivri at logon. The running proxy is left alone."},
}

var mcpJackLevels = []string{config.MCPJackRead, config.MCPJackOperate, config.MCPJackConfigure}

// mcpJackAllowed reports whether access covers the level of a tool.
func mcpJackAllowed(access, level string) bool {
	return slices.Index(mcpJackLevels, level) <= slices.Index(mcpJackLevels, access)
}

// mcpJackChanges serialises the tools that write: each command loads the
// configuration, changes it and saves it.
var mcpJackChanges sync.Mutex

// newMCPJackHandler answers the verified requests: the MCP tools of the access
// level for the state directory home, served by the angel behind proxy. It
// trusts the caller that mcp-jack verified.
func newMCPJackHandler(home, access string, logf logFunc, proxy mcpJackProxy) http.Handler {
	s := server.NewMCPServer("netivri", version, server.WithToolHandlerMiddleware(mcpJackCaller(logf)))
	for _, t := range mcpJackTools {
		if mcpJackAllowed(access, t.level) {
			s.AddTool(t.definition(), t.handler(home))
		}
	}
	addMCPJackLogTools(s, home)
	addMCPJackProxyTools(s, access, proxy)
	// Whole JSON answers only: one signature covers a whole response. The
	// Host and Origin checks are made before the signatures.
	return server.NewStreamableHTTPServer(s,
		server.WithStateLess(true),
		server.WithDisableStreaming(true),
		server.WithDisableLocalhostProtection(true))
}

// mcpJackCaller logs who calls which tool, never the arguments: they can hold
// secrets. Without a verified caller the call is refused.
func mcpJackCaller(logf logFunc) server.ToolHandlerMiddleware {
	return func(next server.ToolHandlerFunc) server.ToolHandlerFunc {
		return func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			caller, ok := jackserver.IdentityFromContext(ctx)
			if !ok {
				return nil, errors.New("the caller is not authenticated")
			}
			logf("mcp-jack call user=%s tool=%s", caller.Name(), request.Params.Name)
			return next(ctx, request)
		}
	}
}

func (t mcpJackTool) definition() mcp.Tool {
	readOnly := t.level == config.MCPJackRead
	options := make([]mcp.ToolOption, 0, 3+len(t.args))
	options = append(options,
		mcp.WithDescription(t.desc),
		mcp.WithReadOnlyHintAnnotation(readOnly),
		mcp.WithDestructiveHintAnnotation(t.destructive))
	for _, a := range t.args {
		props := []mcp.PropertyOption{mcp.Description(a.desc)}
		if a.required {
			props = append(props, mcp.Required())
		}
		var option mcp.ToolOption
		switch a.kind {
		case mcpJackText:
			option = mcp.WithString(a.name, props...)
		case mcpJackBool:
			option = mcp.WithBoolean(a.name, props...)
		case mcpJackInt:
			option = mcp.WithInteger(a.name, props...)
		case mcpJackList, mcpJackCSV:
			option = mcp.WithArray(a.name, append(props, mcp.WithStringItems())...)
		case mcpJackNumbers:
			option = mcp.WithArray(a.name, append(props, mcp.WithIntegerItems())...)
		case mcpJackMap:
			option = mcp.WithObject(a.name, props...)
		}
		options = append(options, option)
	}
	return mcp.NewTool(mcpJackToolPrefix+t.name, options...)
}

func (t mcpJackTool) handler(home string) server.ToolHandlerFunc {
	return func(_ context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		args, err := t.arguments(home, request.GetArguments())
		if err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}
		if t.level != config.MCPJackRead {
			mcpJackChanges.Lock()
			defer mcpJackChanges.Unlock()
		}
		data, err := mcpJackRun(t.command[0], args)
		if data == nil {
			return mcp.NewToolResultError(mcpJackErrorText(err)), nil
		}
		if err != nil {
			// A command can report a result and a failure, like a partly
			// failed update or a failed check.
			data = map[string]any{"result": data, "error": mcpJackErrorText(err)}
		}
		return mcpJackResult(data)
	}
}

// arguments turns the arguments of a call into the command line of the command
// below home. A value can never become a flag of its own: flags are written as
// --flag=value and a positional value that starts with - is refused.
func (t mcpJackTool) arguments(home string, given map[string]any) ([]string, error) {
	for name := range given {
		if !slices.ContainsFunc(t.args, func(a mcpJackArg) bool { return a.name == name }) {
			return nil, fmt.Errorf("USAGE: unknown argument %q", name)
		}
	}
	var flags, positional []string
	for _, a := range t.args {
		value, ok := given[a.name]
		if !ok || value == nil {
			if a.required {
				return nil, fmt.Errorf("USAGE: argument %q is required", a.name)
			}
			continue
		}
		values, err := a.values(value)
		if err != nil {
			return nil, err
		}
		if a.flag == "" {
			if a.kind == mcpJackCSV {
				if len(values) == 0 {
					continue
				}
				values = []string{strings.Join(values, ",")}
			}
			for _, v := range values {
				if strings.HasPrefix(v, "-") {
					return nil, fmt.Errorf("USAGE: argument %q must not start with -", a.name)
				}
				positional = append(positional, v)
			}
			continue
		}
		for _, v := range values {
			flags = append(flags, a.flag+"="+v)
		}
	}
	if t.name == "config_set" && len(positional) > 0 && strings.HasPrefix(positional[0], "mcp-jack.") {
		return nil, errors.New("FORBIDDEN: the mcp-jack.* settings can be changed only on the machine itself")
	}
	args := append([]string{}, t.command[1:]...)
	args = append(args, "--home="+home)
	args = append(args, flags...)
	return append(args, positional...), nil
}

// values are the command line strings of one argument.
func (a mcpJackArg) values(value any) ([]string, error) {
	wrong := func(want string) ([]string, error) {
		return nil, fmt.Errorf("USAGE: argument %q must be %s", a.name, want)
	}
	switch a.kind {
	case mcpJackText:
		s, ok := value.(string)
		if !ok {
			return wrong("a string")
		}
		return []string{s}, nil
	case mcpJackBool:
		b, ok := value.(bool)
		if !ok {
			return wrong("true or false")
		}
		if !b {
			return nil, nil
		}
		return []string{"true"}, nil
	case mcpJackInt:
		n, ok := wholeNumber(value)
		if !ok {
			return wrong("a whole number")
		}
		return []string{n}, nil
	case mcpJackList, mcpJackCSV, mcpJackNumbers:
		items, ok := value.([]any)
		if !ok {
			return wrong("an array")
		}
		out := make([]string, 0, len(items))
		for _, item := range items {
			if a.kind == mcpJackNumbers {
				n, ok := wholeNumber(item)
				if !ok {
					return wrong("an array of whole numbers")
				}
				out = append(out, n)
				continue
			}
			s, ok := item.(string)
			if !ok || a.kind == mcpJackCSV && strings.Contains(s, ",") {
				return wrong("an array of strings without commas")
			}
			out = append(out, s)
		}
		return out, nil
	default: // mcpJackMap
		m, ok := value.(map[string]any)
		if !ok {
			return wrong("an object of names to strings")
		}
		out := make([]string, 0, len(m))
		for name, v := range m {
			s, ok := v.(string)
			if !ok || name == "" || strings.Contains(name, "=") {
				return wrong("an object of names to strings")
			}
			out = append(out, name+"="+s)
		}
		slices.Sort(out)
		return out, nil
	}
}

func wholeNumber(value any) (string, bool) {
	f, ok := value.(float64)
	if !ok || f != float64(int64(f)) {
		return "", false
	}
	return strconv.FormatInt(int64(f), 10), true
}

// mcpJackCommands are the commands a tool can run. Those that start and stop the
// angel are not among them: they would run inside the angel they stop (see
// mcpjack_proxy.go).
var mcpJackCommands = map[string]func(args []string, stdout io.Writer) error{
	"status":    runStatus,
	"sub":       runSub,
	"node":      runNode,
	"account":   runAccount,
	"config":    runConfig,
	"server":    runServer,
	"stats":     runStats,
	"diag":      runDiag,
	"doctor":    runDoctor,
	"autostart": runAutostart,
}

// mcpJackRun runs one command in this process and returns the data it wrote, nil
// when it wrote none.
func mcpJackRun(command string, args []string) (any, error) {
	var out bytes.Buffer
	runErr := mcpJackCommands[command](args, &out)
	data, err := commandData(out.Bytes())
	if err != nil {
		return nil, err
	}
	return data, runErr
}

// commandData is the data member of the document a command wrote, in whichever
// format this process writes.
func commandData(out []byte) (any, error) {
	out = bytes.TrimSpace(out)
	if len(out) == 0 {
		return nil, nil
	}
	var document map[string]any
	if out[0] == '{' {
		dec := json.NewDecoder(bytes.NewReader(out))
		dec.UseNumber()
		if err := dec.Decode(&document); err != nil {
			return nil, fmt.Errorf("read the command output: %w", err)
		}
	} else if err := config.KtavLoadsInto(string(out), &document); err != nil {
		return nil, fmt.Errorf("read the command output: %w", err)
	}
	return document["data"], nil
}

// mcpJackErrorText is CODE: message (hint), as the command line reports it.
func mcpJackErrorText(err error) string {
	if err == nil {
		return "INTERNAL: the command gave no result"
	}
	var e *cli.Error
	if !errors.As(err, &e) {
		return "INTERNAL: " + err.Error()
	}
	text := e.Code + ": " + e.Message
	if e.Hint != "" {
		text += " (" + e.Hint + ")"
	}
	return text
}

// mcpJackResult refuses an answer the client could not read. An answer carries the
// data twice, as structured content and as text.
func mcpJackResult(v any) (*mcp.CallToolResult, error) {
	data, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	if size := 2 * len(data); size > mcpJackMaxResult {
		return mcp.NewToolResultError(fmt.Sprintf("TOO_LARGE: the answer takes %d KiB, the limit is %d KiB; narrow it with the arguments", size>>10, mcpJackMaxResult>>10)), nil
	}
	return mcp.NewToolResultJSON(v)
}

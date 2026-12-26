package main

import (
	"context"
	"errors"
	"os"
	"slices"
	"strconv"
	"time"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"

	"github.com/PHPCraftdream/netivri/internal/angel"
	"github.com/PHPCraftdream/netivri/internal/config"
	"github.com/PHPCraftdream/netivri/internal/core"
)

// The tools of the mcp-jack server that act on the angel serving them: its open
// connections, its nodes and its life. The other tools run commands.

const (
	mcpJackConnections    = 100
	mcpJackConnectionsMax = 500
)

var (
	errMCPJackNoProxy    = errors.New("NOT_RUNNING: the proxy is not running; see netivri_status")
	errMCPJackForeground = errors.New("FOREGROUND: the proxy runs in the foreground; restart it where it was started")
)

// mcpJackProxy is what the tools do to the angel.
type mcpJackProxy interface {
	Connections() ([]core.Connection, error)
	// CloseConnections closes what match accepts and returns how many it closed.
	CloseConnections(match func(core.Connection) bool) (int, error)
	// Probe probes every node again at once.
	Probe() error
	// Restart starts a new angel in place of this one.
	Restart() error
	// Stop asks the angel to shut down; the answer still goes out.
	Stop()
}

// connectionKeeper is a core that can show and close its connections.
type connectionKeeper interface {
	Connections() []core.Connection
	CloseConnections(match func(core.Connection) bool) int
}

var _ connectionKeeper = (*core.Instance)(nil)

// mcpJackStartDetached starts the process that restarts the angel; tests
// replace it to start none.
var mcpJackStartDetached = angel.StartDetached

// angelProxy is the angel of this process.
type angelProxy struct {
	live *liveAngel
	opts upOptions
	stop func()
}

func (p angelProxy) instance() coreInstance {
	p.live.mu.Lock()
	defer p.live.mu.Unlock()
	return p.live.inst
}

func (p angelProxy) keeper() (connectionKeeper, error) {
	k, ok := p.instance().(connectionKeeper)
	if !ok {
		return nil, errMCPJackNoProxy
	}
	return k, nil
}

func (p angelProxy) Connections() ([]core.Connection, error) {
	k, err := p.keeper()
	if err != nil {
		return nil, err
	}
	return k.Connections(), nil
}

func (p angelProxy) CloseConnections(match func(core.Connection) bool) (int, error) {
	k, err := p.keeper()
	if err != nil {
		return 0, err
	}
	return k.CloseConnections(match), nil
}

func (p angelProxy) Probe() error {
	inst := p.instance()
	if inst == nil {
		return errMCPJackNoProxy
	}
	inst.ProbeNow()
	return nil
}

func (p angelProxy) Stop() { p.stop() }

// Restart starts a detached `netivri restart` with the flags this angel was
// started with. What `restart` would refuse is refused here, before anything
// stops.
func (p angelProxy) Restart() error {
	// Without a handshake file the angel is a `up --foreground` run: whoever
	// started it owns it.
	if p.opts.Handshake == "" {
		return errMCPJackForeground
	}
	opts := p.opts
	opts.Foreground, opts.Handshake, opts.Cmd = false, "", "restart"
	cfg, err := loadConfig(opts.Home)
	if err != nil {
		return errors.New(mcpJackErrorText(err))
	}
	if _, _, err := mergeUp(opts, cfg); err != nil {
		return errors.New(mcpJackErrorText(err))
	}
	if _, err := accountRoutePool(opts.Home, cfg); err != nil {
		return errors.New(mcpJackErrorText(err))
	}
	if _, err := resolveServerSpecs(opts.Home, cfg); err != nil {
		return errors.New(mcpJackErrorText(err))
	}
	exe, err := os.Executable()
	if err != nil {
		return errors.New("INTERNAL: resolve executable: " + err.Error())
	}
	args := []string{"restart", "--home=" + opts.Home}
	if opts.PortSet {
		args = append(args, "--port="+strconv.Itoa(opts.Port))
	}
	if opts.BindSet {
		args = append(args, "--bind="+opts.Bind)
	}
	if err := mcpJackStartDetached(opts.Home, exe, args); err != nil {
		return errors.New("INTERNAL: start the restart: " + err.Error())
	}
	return nil
}

type mcpJackConnection struct {
	ID       string `json:"id"`
	Account  string `json:"account,omitempty"`
	Network  string `json:"network"`
	Source   string `json:"source"`
	Target   string `json:"target"`
	Node     string `json:"node"`
	Since    string `json:"since"`
	Upload   int64  `json:"upload"`
	Download int64  `json:"download"`
}

// addMCPJackProxyTools adds the tools on the angel that access covers.
func addMCPJackProxyTools(s *server.MCPServer, access string, proxy mcpJackProxy) {
	add := func(level string, tool mcp.Tool, handler server.ToolHandlerFunc) {
		if mcpJackAllowed(access, level) {
			s.AddTool(tool, handler)
		}
	}
	add(config.MCPJackRead, mcp.NewTool(mcpJackToolPrefix+"connections",
		mcp.WithDescription("List the open connections of the proxy, the newest first: who, where to, through which node, since when and how many bytes."),
		mcp.WithReadOnlyHintAnnotation(true), mcp.WithDestructiveHintAnnotation(false),
		mcp.WithString("account", mcp.Description("Only the connections of this account")),
		mcp.WithInteger("limit", mcp.Description("Maximum number of connections (default 100, at most 500)"))),
		mcpJackConnectionsHandler(proxy))
	add(config.MCPJackOperate, mcp.NewTool(mcpJackToolPrefix+"connection_close",
		mcp.WithDescription("Close open connections of the proxy: one by id, all of one account, or all. Give exactly one of id, account and all."),
		mcp.WithReadOnlyHintAnnotation(false), mcp.WithDestructiveHintAnnotation(true),
		mcp.WithString("id", mcp.Description("An id of netivri_connections")),
		mcp.WithString("account", mcp.Description("Account login")),
		mcp.WithBoolean("all", mcp.Description("Every connection"))),
		mcpJackCloseHandler(proxy))
	add(config.MCPJackOperate, mcp.NewTool(mcpJackToolPrefix+"node_probe",
		mcp.WithDescription("Probe every node again now; netivri_status shows the results as they come."),
		mcp.WithReadOnlyHintAnnotation(false), mcp.WithDestructiveHintAnnotation(false)),
		func(context.Context, mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			if err := proxy.Probe(); err != nil {
				return mcp.NewToolResultError(err.Error()), nil
			}
			return mcpJackResult(map[string]any{"probing": true})
		})
	add(config.MCPJackOperate, mcp.NewTool(mcpJackToolPrefix+"restart",
		mcp.WithDescription("Restart the proxy with the flags it was started with. Open connections end, this server is gone for a few seconds; then netivri_status shows the new pid."),
		mcp.WithReadOnlyHintAnnotation(false), mcp.WithDestructiveHintAnnotation(true)),
		func(context.Context, mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			mcpJackChanges.Lock() // not in the middle of a change of the settings
			defer mcpJackChanges.Unlock()
			if err := proxy.Restart(); err != nil {
				return mcp.NewToolResultError(err.Error()), nil
			}
			return mcpJackResult(map[string]any{"restarting": true})
		})
	add(config.MCPJackConfigure, mcp.NewTool(mcpJackToolPrefix+"down",
		mcp.WithDescription("Stop the proxy. This also stops this mcp-jack server: nothing can start the proxy again from here, only a command on the machine itself."),
		mcp.WithReadOnlyHintAnnotation(false), mcp.WithDestructiveHintAnnotation(true),
		mcp.WithBoolean("confirm", mcp.Required(), mcp.Description("Must be true"))),
		func(_ context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			if confirmed, _ := request.GetArguments()["confirm"].(bool); !confirmed {
				return mcp.NewToolResultError("USAGE: confirm must be true: after down only a command on the machine can start the proxy"), nil
			}
			mcpJackChanges.Lock()
			defer mcpJackChanges.Unlock()
			proxy.Stop()
			return mcpJackResult(map[string]any{"stopping": true})
		})
}

// mcpJackStrict refuses an argument a tool does not have, like the tools that
// run commands.
func mcpJackStrict(given map[string]any, names ...string) error {
	for name := range given {
		if !slices.Contains(names, name) {
			return errors.New("USAGE: unknown argument " + strconv.Quote(name))
		}
	}
	return nil
}

func mcpJackConnectionsHandler(proxy mcpJackProxy) server.ToolHandlerFunc {
	return func(_ context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		given := request.GetArguments()
		if err := mcpJackStrict(given, "account", "limit"); err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}
		account, ok := given["account"].(string)
		if !ok && given["account"] != nil {
			return mcp.NewToolResultError(`USAGE: argument "account" must be a string`), nil
		}
		limit := mcpJackConnections
		if v := given["limit"]; v != nil {
			f, ok := v.(float64)
			if !ok || f < 1 || f > mcpJackConnectionsMax || f != float64(int(f)) {
				return mcp.NewToolResultError(`USAGE: argument "limit" must be a whole number from 1 to 500`), nil
			}
			limit = int(f)
		}
		open, err := proxy.Connections()
		if err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}
		total, list := 0, []mcpJackConnection{}
		for _, c := range open {
			if account != "" && c.Account != account {
				continue
			}
			total++
			if len(list) < limit {
				list = append(list, mcpJackConnection{
					ID: c.ID, Account: c.Account, Network: c.Network, Source: c.Source, Target: c.Target, Node: c.Node,
					Since: c.Start.UTC().Format(time.RFC3339), Upload: c.Upload, Download: c.Download,
				})
			}
		}
		return mcpJackResult(map[string]any{"connections": list, "total": total})
	}
}

func mcpJackCloseHandler(proxy mcpJackProxy) server.ToolHandlerFunc {
	return func(_ context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		given := request.GetArguments()
		if err := mcpJackStrict(given, "id", "account", "all"); err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}
		id, idOK := given["id"].(string)
		account, accountOK := given["account"].(string)
		all, allOK := given["all"].(bool)
		if !idOK && given["id"] != nil || !accountOK && given["account"] != nil || !allOK && given["all"] != nil {
			return mcp.NewToolResultError(`USAGE: "id" and "account" must be strings, "all" true or false`), nil
		}
		chosen := 0
		for _, set := range []bool{id != "", account != "", all} {
			if set {
				chosen++
			}
		}
		if chosen != 1 {
			return mcp.NewToolResultError("USAGE: give exactly one of id, account and all"), nil
		}
		closed, err := proxy.CloseConnections(func(c core.Connection) bool {
			return all || id != "" && c.ID == id || account != "" && c.Account == account
		})
		if err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}
		if id != "" && closed == 0 {
			return mcp.NewToolResultError("NOT_FOUND: no open connection has this id"), nil
		}
		return mcpJackResult(map[string]any{"closed": closed})
	}
}

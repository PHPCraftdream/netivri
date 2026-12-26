package main

import (
	"errors"
	"net"
	"net/url"
	"os"
	"path/filepath"

	"github.com/PHPCraftdream/netivri/internal/angel"
	"github.com/PHPCraftdream/netivri/internal/cli"
	"github.com/PHPCraftdream/netivri/internal/mcpjackauth"
	"github.com/PHPCraftdream/netivri/internal/mcpjackserver"
)

// The operations on the mcp-jack server and its users, shared by the commands
// and the interactive shell. Private keys and credential contents are never
// part of a result.

// McpJackStatusResult is what `netivri mcp-jack status` reports.
type McpJackStatusResult struct {
	Enabled bool   `json:"enabled"`
	Bind    string `json:"bind"`
	Port    int    `json:"port"`
	Access  string `json:"access"`
	// URL is the address a client on this machine uses; empty while off.
	URL string `json:"url,omitempty"`
	// Encryption is what a client of URL must set: optional or required.
	Encryption string `json:"encryption,omitempty"`
	// Listen is where the running angel serves; Error why it does not.
	Listen string `json:"listen,omitempty"`
	Error  string `json:"error,omitempty"`
	// Angel tells whether an angel runs: the server is part of it.
	Angel           bool   `json:"angel"`
	ServerPublicKey string `json:"server_public_key,omitempty"`
	ServerKID       string `json:"server_kid,omitempty"`
	Audience        string `json:"audience"`
	Users           int    `json:"users"`
}

// McpJackUserResult describes a user that was added or imported and what its
// client needs.
type McpJackUserResult struct {
	User mcpjackauth.User `json:"user"`
	// Credential is the file that was written, with the private key.
	Credential      string `json:"credential,omitempty"`
	URL             string `json:"url"`
	Encryption      string `json:"encryption"`
	ServerPublicKey string `json:"server_public_key"`
	ServerKID       string `json:"server_kid"`
	Audience        string `json:"audience"`
}

// McpJackStatus reports the settings of the mcp-jack server, the key a client pins
// and, from a running angel, whether it serves.
func McpJackStatus(home string) (McpJackStatusResult, error) {
	st, err := ServiceProbe(home)
	return mcpJackStatusOf(home, st, err == nil)
}

// mcpJackStatusOf is McpJackStatus with the angel already asked.
func mcpJackStatusOf(home string, st angel.Status, running bool) (McpJackStatusResult, error) {
	cfg, err := loadConfig(home)
	if err != nil {
		return McpJackStatusResult{}, err
	}
	settings := cfg.MCPJackSettings()
	out := McpJackStatusResult{
		Enabled: settings.Enabled(), Bind: settings.EffectiveBind(), Port: settings.Port,
		Access: settings.EffectiveAccess(), Audience: mcpjackauth.Audience,
	}
	if settings.Enabled() {
		out.URL = settings.Endpoint()
		out.Encryption = mcpJackEncryption(out.URL)
	}
	store := mcpjackauth.Open(home)
	identity, ok, err := store.Identity()
	if err != nil {
		return McpJackStatusResult{}, mcpJackError(err)
	}
	if ok {
		out.ServerPublicKey, out.ServerKID = identity.PublicKey, identity.KID
	}
	users, err := store.Users()
	if err != nil {
		return McpJackStatusResult{}, mcpJackError(err)
	}
	out.Users = len(users)
	out.Angel = running
	if running && st.MCPJack != nil {
		out.Listen, out.Error = st.MCPJack.Listen, st.MCPJack.Error
	}
	return out, nil
}

// McpJackUserList lists the users of the mcp-jack server.
func McpJackUserList(home string) ([]mcpjackauth.User, error) {
	users, err := mcpjackauth.Open(home).Users()
	if err != nil {
		return nil, mcpJackError(err)
	}
	return users, nil
}

// McpJackUserAdd makes a key for a new user, registers it and writes its
// credential to the file out, which must not exist. endpoint is the address
// the client will use; empty means this machine at mcp-jack.port.
func McpJackUserAdd(home, name, out, endpoint string) (McpJackUserResult, error) {
	endpoint, err := mcpJackEndpointFor(home, endpoint)
	if err != nil {
		return McpJackUserResult{}, err
	}
	if out == "" {
		return McpJackUserResult{}, cli.Usage("mcp-jack add: --out {FILE} is required")
	}
	path, err := filepath.Abs(out)
	if err != nil {
		return McpJackUserResult{}, cli.Usage("mcp-jack add: invalid --out")
	}
	store := mcpjackauth.Open(home)
	user, err := store.Issue(name, endpoint, path)
	if err != nil {
		return McpJackUserResult{}, mcpJackError(err)
	}
	result, err := mcpJackUserResult(store, user, endpoint)
	result.Credential = path
	return result, err
}

// McpJackUserImport registers the public key in the file public: its owner keeps
// the private one.
func McpJackUserImport(home, name, public, endpoint string) (McpJackUserResult, error) {
	endpoint, err := mcpJackEndpointFor(home, endpoint)
	if err != nil {
		return McpJackUserResult{}, err
	}
	if public == "" {
		return McpJackUserResult{}, cli.Usage("mcp-jack import: --public {FILE} is required")
	}
	data, err := os.ReadFile(public) //nolint:gosec // G304: the file the operator named
	if err != nil {
		return McpJackUserResult{}, &cli.Error{Code: "MCP_JACK_KEY_INVALID", Message: "read the public key file: " + err.Error(), Exit: cli.ExitUsage}
	}
	store := mcpjackauth.Open(home)
	user, err := store.Import(name, data)
	if err != nil {
		return McpJackUserResult{}, mcpJackError(err)
	}
	return mcpJackUserResult(store, user, endpoint)
}

// McpJackUserRemove takes a user out; its next request is refused.
func McpJackUserRemove(home, name string) (mcpjackauth.User, error) {
	user, err := mcpjackauth.Open(home).Remove(name)
	if err != nil {
		return mcpjackauth.User{}, mcpJackError(err)
	}
	return user, nil
}

func mcpJackUserResult(store *mcpjackauth.Store, user mcpjackauth.User, endpoint string) (McpJackUserResult, error) {
	identity, _, err := store.Identity()
	if err != nil {
		return McpJackUserResult{}, mcpJackError(err)
	}
	return McpJackUserResult{
		User: user, URL: endpoint, Encryption: mcpJackEncryption(endpoint),
		ServerPublicKey: identity.PublicKey, ServerKID: identity.KID, Audience: mcpjackauth.Audience,
	}, nil
}

// mcpJackEndpointFor checks the address a client will use, or takes the one of
// this machine.
func mcpJackEndpointFor(home, endpoint string) (string, error) {
	if endpoint == "" {
		cfg, err := loadConfig(home)
		if err != nil {
			return "", err
		}
		settings := cfg.MCPJackSettings()
		if !settings.Enabled() {
			e := cli.Usage("mcp-jack: the mcp-jack server is off, so there is no address for the client")
			e.Hint = "netivri config set mcp-jack.port 7895, or pass --url"
			return "", e
		}
		return settings.Endpoint(), nil
	}
	u, err := url.Parse(endpoint)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.Path != mcpjackserver.Path || u.User != nil {
		return "", cli.Usage("mcp-jack: --url must be http://{ADDRESS}:{PORT}%s", mcpjackserver.Path)
	}
	return endpoint, nil
}

// mcpJackEncryption is what a client of endpoint has to set: plain http to another
// machine is taken with encryption only.
func mcpJackEncryption(endpoint string) string {
	u, err := url.Parse(endpoint)
	if err == nil {
		if ip := net.ParseIP(u.Hostname()); u.Scheme == "https" || ip != nil && ip.IsLoopback() {
			return "optional"
		}
	}
	return "required"
}

// mcpJackError maps the errors of the key store to the documented codes.
func mcpJackError(err error) error {
	fail := func(code, message string, exit int) error {
		return &cli.Error{Code: code, Message: message, Exit: exit}
	}
	switch {
	case errors.Is(err, mcpjackauth.ErrName):
		return fail("MCP_JACK_USER_INVALID", "not a valid user name", cli.ExitUsage)
	case errors.Is(err, mcpjackauth.ErrNameTaken), errors.Is(err, mcpjackauth.ErrKeyTaken):
		return fail("MCP_JACK_USER_EXISTS", err.Error(), cli.ExitConflict)
	case errors.Is(err, mcpjackauth.ErrNotFound):
		return fail("MCP_JACK_USER_NOT_FOUND", err.Error(), cli.ExitNotFound)
	case errors.Is(err, mcpjackauth.ErrPublicKey):
		return fail("MCP_JACK_KEY_INVALID", err.Error(), cli.ExitUsage)
	case errors.Is(err, mcpjackauth.ErrEndpoint):
		return cli.Usage("mcp-jack: %v", err)
	case errors.Is(err, mcpjackauth.ErrExists):
		return fail("FILE_EXISTS", "the credential file already exists", cli.ExitConflict)
	}
	var ce *cli.Error
	if errors.As(err, &ce) {
		return ce
	}
	return fail("INTERNAL", err.Error(), cli.ExitInternal)
}

package main

import (
	"errors"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	jack "github.com/PHPCraftdream/mcp-jack"

	"github.com/PHPCraftdream/netivri/internal/angel"
	"github.com/PHPCraftdream/netivri/internal/cli"
	"github.com/PHPCraftdream/netivri/internal/config"
	"github.com/PHPCraftdream/netivri/internal/mcpjackauth"
	"github.com/PHPCraftdream/netivri/internal/mcpjackserver"
)

// mcpJackEncryption is what every client of the server has to use.
const mcpJackEncryption = "required"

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
	// Encryption is what a client of URL must use: always required.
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
		out.Encryption = mcpJackEncryption
	}
	store := mcpjackauth.Open(home)
	identity, ok, err := store.Identity()
	if err != nil {
		return McpJackStatusResult{}, mcpJackError(err)
	}
	if ok {
		out.ServerPublicKey, out.ServerKID = identity.PublicKey, identity.KID
	}
	out.Users = len(settings.Users)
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

// McpJackUserAdd makes a key for a new user, lists it in config.ktav and writes
// its credential to the file out, which must not exist. endpoint is the address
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
	if err := mcpJackNameFree(home, name); err != nil {
		return McpJackUserResult{}, err
	}
	store := mcpjackauth.Open(home)
	publicKey, err := store.Issue(endpoint, path)
	if err != nil {
		return McpJackUserResult{}, mcpJackError(err)
	}
	result, err := mcpJackRegister(store, home, config.MCPJackUser{Name: name, PublicKey: publicKey}, endpoint, false)
	if err != nil {
		_ = os.Remove(path) // the server would not know the key
		return McpJackUserResult{}, err
	}
	result.Credential = path
	return result, nil
}

// McpJackUserImport lists a key whose owner keeps the private half: publicKey
// itself, or else the one in the file public. With enable a server that is off
// is turned on for clients of endpoint, in the same write.
func McpJackUserImport(home, name, public, publicKey, endpoint string, enable bool) (McpJackUserResult, error) {
	if enable && endpoint == "" {
		var err error
		if endpoint, err = mcpJackEndpointToEnable(home); err != nil {
			return McpJackUserResult{}, err
		}
	}
	endpoint, err := mcpJackEndpointFor(home, endpoint)
	if err != nil {
		return McpJackUserResult{}, err
	}
	if (public == "") == (publicKey == "") {
		return McpJackUserResult{}, cli.Usage("mcp-jack import: give either --public {FILE} or --public-key {KEY}")
	}
	if publicKey == "" {
		data, err := os.ReadFile(public) //nolint:gosec // G304: the file the operator named
		if err != nil {
			return McpJackUserResult{}, &cli.Error{Code: "MCP_JACK_KEY_INVALID", Message: "read the public key file: " + err.Error(), Exit: cli.ExitUsage}
		}
		if publicKey, err = mcpjackauth.ParsePublicFile(data); err != nil {
			return McpJackUserResult{}, mcpJackError(err)
		}
	}
	if err := mcpJackNameFree(home, name); err != nil {
		return McpJackUserResult{}, err
	}
	store := mcpjackauth.Open(home)
	if _, err := store.ServerKey(); err != nil {
		return McpJackUserResult{}, mcpJackError(err)
	}
	return mcpJackRegister(store, home, config.MCPJackUser{Name: name, PublicKey: publicKey}, endpoint, enable)
}

// McpJackUserRemove takes a user out; its next request is refused.
func McpJackUserRemove(home, name string) (mcpjackauth.User, error) {
	cfg, err := loadConfig(home)
	if err != nil {
		return mcpjackauth.User{}, err
	}
	settings := cfg.MCPJackSettings()
	i := slices.IndexFunc(settings.Users, func(u config.MCPJackUser) bool { return u.Name == name })
	if i < 0 {
		return mcpjackauth.User{}, &cli.Error{Code: "MCP_JACK_USER_NOT_FOUND", Message: "no user with this name", Exit: cli.ExitNotFound}
	}
	user, err := mcpjackauth.UserOf(settings.Users[i])
	if err != nil {
		return mcpjackauth.User{}, mcpJackError(err)
	}
	settings.Users = slices.Delete(settings.Users, i, i+1)
	cfg.SetMCPJackSettings(settings)
	if err := config.Save(config.ConfigPath(home), cfg); err != nil {
		return mcpjackauth.User{}, mcpJackError(err)
	}
	return user, nil
}

var errMCPJackUserExists = func(message string) error {
	return &cli.Error{Code: "MCP_JACK_USER_EXISTS", Message: message, Exit: cli.ExitConflict}
}

// mcpJackNameFree refuses a name that is not valid or already listed.
func mcpJackNameFree(home, name string) error {
	if !jack.ValidName(name) {
		return &cli.Error{Code: "MCP_JACK_USER_INVALID", Message: "not a valid user name", Exit: cli.ExitUsage}
	}
	cfg, err := loadConfig(home)
	if err != nil {
		return err
	}
	if slices.ContainsFunc(cfg.MCPJackSettings().Users, func(u config.MCPJackUser) bool { return u.Name == name }) {
		return errMCPJackUserExists("another user has this name")
	}
	return nil
}

// mcpJackRegister adds user to mcp-jack.users of config.ktav and, with enable,
// turns on a server that is off.
func mcpJackRegister(store *mcpjackauth.Store, home string, user config.MCPJackUser, endpoint string, enable bool) (McpJackUserResult, error) {
	added, err := mcpjackauth.UserOf(user)
	if err != nil {
		return McpJackUserResult{}, mcpJackError(err)
	}
	identity, _, err := store.Identity()
	if err != nil {
		return McpJackUserResult{}, mcpJackError(err)
	}
	cfg, err := loadConfig(home)
	if err != nil {
		return McpJackUserResult{}, err
	}
	settings := cfg.MCPJackSettings()
	// The server itself is no user of its own.
	if identity.KID == added.KID || slices.ContainsFunc(settings.Users, func(u config.MCPJackUser) bool { return u.PublicKey == user.PublicKey }) {
		return McpJackUserResult{}, errMCPJackUserExists("this key is already registered")
	}
	settings.Users = append(settings.Users, user)
	if enable && !settings.Enabled() {
		if settings.Bind, settings.Port, err = mcpJackListenFor(endpoint); err != nil {
			return McpJackUserResult{}, err
		}
		settings.Access = config.MCPJackConfigure
	}
	cfg.SetMCPJackSettings(settings)
	if err := config.Save(config.ConfigPath(home), cfg); err != nil {
		return McpJackUserResult{}, mcpJackError(err)
	}
	return McpJackUserResult{
		User: added, URL: endpoint, Encryption: mcpJackEncryption,
		ServerPublicKey: identity.PublicKey, ServerKID: identity.KID, Audience: mcpjackauth.Audience,
	}, nil
}

// mcpJackDefaultPort is where the server listens when nothing says otherwise.
const mcpJackDefaultPort = 7895

// mcpJackEndpointToEnable is the address of this machine once the server is on.
func mcpJackEndpointToEnable(home string) (string, error) {
	cfg, err := loadConfig(home)
	if err != nil {
		return "", err
	}
	settings := cfg.MCPJackSettings()
	if !settings.Enabled() {
		settings = config.MCPJack{Port: mcpJackDefaultPort}
	}
	return settings.Endpoint(), nil
}

// mcpJackListenFor tells where to listen for clients of endpoint, which
// mcpJackEndpointFor has checked. An onion service or a TLS proxy runs beside
// netivri and leads to the default address.
func mcpJackListenFor(endpoint string) (bind string, port int, err error) {
	u, err := url.Parse(endpoint)
	if err != nil {
		return "", 0, cli.Usage("mcp-jack: invalid --url")
	}
	host := u.Hostname()
	if u.Scheme == "https" || strings.HasSuffix(strings.ToLower(host), ".onion") {
		return "", mcpJackDefaultPort, nil
	}
	port = 80
	if text := u.Port(); text != "" {
		if port, err = strconv.Atoi(text); err != nil || port < 1 || port > 65535 {
			return "", 0, cli.Usage("mcp-jack: --url has no usable port")
		}
	}
	ip := net.ParseIP(host)
	switch {
	case strings.EqualFold(host, "localhost"):
		return "", port, nil
	case ip != nil && ip.IsLoopback():
		return ip.String(), port, nil
	case ip != nil && ip.To4() == nil:
		return "::", port, nil
	}
	// The public address may belong to a router in front of this machine.
	return "0.0.0.0", port, nil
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

// mcpJackError maps the errors of the key store to the documented codes.
func mcpJackError(err error) error {
	fail := func(code, message string, exit int) error {
		return &cli.Error{Code: code, Message: message, Exit: exit}
	}
	switch {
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

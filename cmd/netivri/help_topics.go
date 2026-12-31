package main

import (
	"strings"

	"github.com/PHPCraftdream/netivri/internal/cli"
	"github.com/PHPCraftdream/netivri/internal/servers"
)

// The help text is ASCII only on purpose: it must read the same in every
// console code page. help_test.go checks it against the command table and
// the documented flags.

const (
	groupService = "Proxy service"
	groupSubs    = "Subscriptions and nodes"
	groupAccount = "Accounts"
	groupServer  = "Servers"
	groupDiag    = "Statistics and diagnostics"
	groupConfig  = "Configuration"
	groupRemote  = "Remote control"
	// groupConcepts holds the concept topics: not commands, but things an
	// operator with only the binary needs to learn from help alone.
	groupConcepts = "Concepts"
	groupOther    = "Other"
)

// helpGroups is the order of the command list in the overview.
var helpGroups = []string{groupService, groupSubs, groupAccount, groupServer, groupDiag, groupConfig, groupRemote, groupConcepts, groupOther}

const helpSummary = "local proxy service for provider subscriptions"

const helpIntro = "netivri keeps a local proxy running on one port (SOCKS5, SOCKS4 and HTTP) and " +
	"routes each login through the provider and exit country you choose. Every command prints " +
	"one document in Ktav, or in JSON with --json, so it works the same in a terminal, in scripts " +
	"and for AI agents. To let an agent control the running proxy remotely, see " +
	"`netivri help mcp-jack`."

var helpOverviewUsage = []string{
	"netivri {COMMAND} [{ARGUMENTS}] [flags]",
	"netivri help [{COMMAND}]",
	"netivri -i | netivri sub -i | netivri account -i | netivri server -i",
}

var helpQuickStart = []string{
	"# 1. add a subscription (the URL is a credential, keep it private)",
	"netivri sub add https://provider.example/sub/{TOKEN} --name main",
	"# 2. create a login that exits through Germany",
	"netivri account add alice --provider main --country DE",
	"# 3. start the proxy in the background and check it",
	"netivri up",
	"netivri status",
	"# 4. use it; the first password you send as alice becomes her password",
	"curl -x socks5h://alice:choose-a-password@127.0.0.1:7890 https://example.org",
	"# interactive shell (requires a terminal)",
	"netivri -i",
}

var helpGlobalFlags = []helpFlag{
	{"--home {DIR}", `State directory with config.ktav, subscriptions/, run/ and stats.db. ` +
		`Default: a .netivri directory in the current directory if there is one, else $NETIVRI_HOME, ` +
		`else the user config directory plus /netivri ` +
		`(%APPDATA%\netivri on Windows, ~/.config/netivri on Linux, ` +
		`~/Library/Application Support/netivri on macOS).`},
	{"--local", `Use ./.netivri in the current directory as the state directory and create it ` +
		`(owner-only, with a .gitignore that ignores everything in it). A separate directory is a ` +
		`separate netivri: its own settings, tokens, subscriptions, statistics and angel. ` +
		`Once ./.netivri exists, commands run from that directory use it without the flag. ` +
		`Cannot be combined with --home. Only the current directory is looked at, not its parents.`},
	{"--json", "Print results and errors as JSON instead of Ktav (the default). Setting NETIVRI_OUTPUT=json does the same for every run. For help it selects the machine-readable form."},
	{"--quiet", "Accepted for compatibility; changes nothing today."},
	{"--no-color", "Accepted for compatibility; there is no color output."},
	{"-h, --help", "Show help for a command, for example: netivri up --help"},
	{"-i, --interactive[={BOOL}]", "Open the interactive terminal shell; use with no command, sub, account, or server. Requires terminal stdin/stdout and cannot be combined with JSON output. `true` and `false` are the accepted boolean values; the flag is not supported by the JSON Schema. See `netivri help interactive` for screens and keys."},
}

const helpOutput = `Every command prints one document on stdout, in Ktav by default: ` +
	`schema_version, ok and data. With --json it is one JSON object ` +
	`{"schema_version":1,"ok":true,"data":{...}}. A failure prints the same kind of document on ` +
	`stderr with a stable "code" and ends with a non-zero exit code; branch on the code, not on the ` +
	`message. Subscription URLs, passwords and hashes are never printed.`

var helpExitCodes = []helpExit{
	{cli.ExitOK, "success"},
	{cli.ExitInternal, "unexpected internal error"},
	{cli.ExitUsage, "invalid arguments or usage (including NOT_A_TERMINAL when interactive mode has no terminal)"},
	{cli.ExitNetwork, "network error (fetching a subscription, diagnosing a node)"},
	{cli.ExitNoAngel, "the angel is not running (for commands that need it)"},
	{cli.ExitNotFound, "not found (subscription, account, node, nodes for a country)"},
	{cli.ExitConflict, "conflict (port in use, angel already running with other settings, overlapping TLS match keys)"},
	{cli.ExitCheckFailed, "doctor: at least one check failed (the document on stdout says which)"},
}

// helpPlanned lists what docs/cli.md describes but the binary lacks.
var helpPlanned = []string{"use", "node test", "schema"}

func herr(code string, exit int, meaning string) helpError {
	return helpError{Code: code, Exit: exit, Meaning: meaning}
}

var helpTopics = []helpTopic{
	{
		Name: "interactive", Group: groupConcepts, Summary: "Browse and manage providers, accounts, and servers in a terminal",
		Usage:       []string{"netivri -i", "netivri sub -i", "netivri account -i", "netivri server -i"},
		Description: "Opens the interactive terminal shell. The default screen is Accounts; `sub` starts on Providers, `account` on Accounts, and `server` on Servers. Only these entry points are supported. It requires terminal stdin and stdout and cannot be combined with JSON output. State directory options (`--home {DIR}` and `--local`) work as for ordinary commands. `--quiet` and `--no-color` are not accepted in interactive mode.",
		Flags:       []helpFlag{{"-i, --interactive[={BOOL}]", "Enable interactive mode; `=true` enables and `=false` disables it. The accepted values are `true` and `false`."}},
		Examples: []helpExample{
			{"Open the shell at Accounts", "netivri -i"},
			{"Open Providers", "netivri sub -i"},
			{"Open Accounts explicitly with another state directory", "netivri account -i --home {DIR}"},
			{"Open Servers", "netivri server -i"},
		},
		Notes: []string{
			"The frame is fixed: a one-line header (angel state, listen address, uptime, version), " +
				"a tab line (Providers, Accounts, Servers, Service, Logs, Stats, Settings), the body and one-line toast and hint lines. " +
				"From 100 columns the body is two panes, the list on the left and the card of the selected " +
				"item on the right; below that it is a single pane that drills down (Enter opens the card, " +
				"Esc goes back, a breadcrumb names the path); below 60x16 only an enlarge-the-window line. " +
				"Tab/Shift-Tab move between the list and the card (Left/Right switch tabs), Up/Down move over " +
				"rows and lines, Enter does the obvious thing, Esc goes back one level, ? opens the full help, " +
				"q quits. The mouse clicks rows, tabs, field and action lines and buttons and scrolls with the wheel. " +
				"Every list ends with a `+ Add` line (hotkey a), empty lists say what they are with it focused, and " +
				"`/` opens an in-pane filter: typing narrows the rows, Esc clears, Enter keeps and selects the first match. " +
				"Editing a field and every wizard step is one prompt dialog with a hint above the input, an error under " +
				"it and Save/Cancel buttons; adding is a walk of such steps with Back/Next and a final review step. " +
				"Secrets are masked everywhere; the shell never prints a secret except the explicit, warned " +
				"Show client link reveal on the Servers screen.",
			"Service: the list has Angel, Checks and Accounts. The Angel card shows the state, listen address, process, " +
				"uptime and version and has Start (s), Stop... (x), Restart... (t) and turning autostart on and off (a); Stop and Restart ask first and " +
				"name the open connections that will drop. Checks runs the checks of 'netivri doctor' (c) and lists " +
				"each with its status and detail; Accounts shows the live activity of every account and, under an " +
				"account whose route has a hop pool, one line per pool such as 'post 3 hops: 2 up, 1 down'. It is the shell side " +
				"of up, down, status, doctor and autostart.",
			"Logs: the list shows the angel log, one line per entry with time, level and message, oldest first, the newest 200 lines by default. Follow is on (f): new lines appear as the angel writes them and the view stays at the bottom; scrolling up reads in the past, f or End returns to the live tail. l cycles the level filter (debug, info, warn, error: the level and above), / searches the shown lines (Esc clears), s sets a since window (30m, 2h, 7d; empty clears) and n the number of newest lines. It is the shell side of 'netivri logs', through the same reader.",
			"Stats: the table of 'netivri stats' (per node or per account, b toggles) with the window (since) and the subscription, country, node and account filters as prompts, and r to reload; read-only. " +
				"Settings: the global keys of config.ktav (Listen, Auth, Fetch, Chain) with the same validation as 'netivri config set'; secrets are set, never shown, and a change that needs an angel restart says so in the toast.",
			"Providers: the list shows Name, Nodes and State. The card shows the Subscription (masked, " +
				"never the URL), the Via proxy (editable; empty clears it), the Name and Nodes, Countries and " +
				"Updated, and the Pre-hop and Post-hop of the provider (redacted list state/count only; Enter opens an operation picker to replace the list, add a URL, remove an entry by its original position, inherit or disable; URL prompts are masked, list order is not changed and up to 16 candidates per side are supported; Clear pre-hop (P) / Clear post-hop (O) return it to the global value). " +
				"Enter on the Subscription or Via field line opens its edit prompt. Actions: Refresh now (r reload of the selected provider), Refresh all (R), Countries... (c, a multi-choice picker with node counts), Rename... " +
				"(renaming updates the accounts that use the provider and moves the stored snapshot; nothing is " +
				"written when the name is not valid), Remove... (d; the confirm names dependent accounts), Nodes... (n; a read-only dialog of the provider's stored nodes, one row per node with its label, country and name; '/' filters by text, c cycles the country filter, Esc closes; no addresses, ports or credentials are shown; disabled without a stored snapshot) and Diagnose... (g; the dial diagnostics of 'netivri diag dial --node' for one node, through the same operation: a prompt picks the node and an optional one the samples count (default 5, 1..20); the run happens in the background, Esc cancels it; the result shows per phase p50/p90/max in ms and the failure counts, no idle test; errors by message and hint only). " +
				"Adding (a) is a wizard: name, subscription URL (a secret), optional via proxy, a preview of the countries the subscription offers " +
				"(the same fetch as 'sub countries --url': the nodes, each country with its node count and the nodes with no country; a busy state while it runs, " +
				"Esc cancels the fetch; a failed or canceled preview does not block the add), fetch with a " +
				"cancel. Empty state: A provider is a subscription of proxy nodes. Add one to start.",
			"Accounts: the list has a mark column: Space or m marks or unmarks the selected account, A marks all, M clears the marks; marks survive reloads and vanish with their account. " +
				"The list shows Login, Provider and Exit. The card shows Provider, Countries, Exit, " +
				"Allowed clients, Pre-hop and Post-hop (redacted list state/count without proxy addresses; Enter on either opens an operation picker to replace the list, add an entry, remove an entry by its original position, inherit or disable; `none` alone clears inherited candidates; list order is not changed and up to 16 candidates per side are supported) and the Password state " +
				"(set or waiting for the first login). Actions: Route... (v; a read-only dialog of 'account show': the tiers with the providers of each country and every node with label and country, " +
				"while the angel runs also the live state up/down/not probed, the connection count of every node and the total fallback connections; with the angel stopped it says so in one line; Esc closes), " +
				"Apply to marked... (b; disabled while nothing is marked: pick provider, countries, exit, allowed clients, pre-hop or post-hop, answer the same prompt as the single edit " +
				"- any or none clears providers and countries, none clears clients, none cancels an inherited hop and inherit clears the account's own, an empty answer leaves hops unchanged -, " +
				"confirm how many marked accounts change, and the same shared operation as the comma lists and --all of account set-* runs; one invalid account or value changes nothing, reported by message and hint), " +
				"Clear pre-hop (P), Clear post-hop (O, disabled " +
				"when there is no such hop), Clone... (c; the copy gets the route, clients and hops and a fresh " +
				"placeholder password: the first client that authenticates sets it, the password is never copied), " +
				"Remove (d). Passwords are never shown or set in the shell. Adding (a) is a wizard: login, provider, countries, exit, allowed clients, optional " +
				"hops. Empty state: An account needs a provider. Add one on the Providers tab, then add the " +
				"account here.",
			"Servers: the list shows Name, Protocol, Port and State; the card shows Bind, Port, Accounts and " +
				"the protocol's own parameters with secrets masked. Adding (a) is a wizard driven by the " +
				"protocol's parameter schema: protocol choice (with a sentence and the transport per protocol), " +
				"one prompt per parameter with defaults pre-filled and explained, a port step that shows a " +
				"port-conflict error inline, a review step and a result screen with Show client link, the " +
				"explicit, warned reveal of the credential. Actions: Show client link..., Rotate keys..., " +
				"Remove... (the confirm says which clients stop working). The state comes from the running angel " +
				"(running, not applied, angel stopped); with the angel stopped edits are saved and applied when " +
				"it starts. The earlier version's Servers are read-only screens are replaced by this management.",
			"NOT_A_TERMINAL (exit 2) means stdin or stdout is not a terminal; --json with -i is a usage error.",
		},
		Errors: []helpError{herr("NOT_A_TERMINAL", cli.ExitUsage, "interactive mode requires terminal stdin and stdout"), herr("USAGE", cli.ExitUsage, "unsupported command or arguments")},
	},
	{
		Name:        "server",
		Summary:     "Manage protocol server listeners",
		Usage:       []string{"netivri server {protocols|add|update|list|show|link|rotate|remove} [arguments]", "netivri server -i"},
		Description: "Manages protocol server endpoints. `status` and server `list`/`show` expose runtime counters when a local angel is available; zero-valued counters are omitted. `doctor` reports safe aggregate counter summaries. `status --watch` includes its existing server fields when listeners are running; its counter coverage is unchanged.",
		Examples:    []helpExample{{"List registered server protocols", "netivri server protocols"}},
		Notes:       []string{"Registered protocols in this build: " + strings.Join(servers.Names(), ", ")},
	},
	{
		Name: "server protocols", Group: groupServer, Summary: "List registered server protocols",
		Usage:       []string{"netivri server protocols", "netivri server protocols --json"},
		Description: "Lists the protocols registered by this build, including whether they support multiple users. Parameter metadata is unavailable via the protocol interface.",
		Examples:    []helpExample{{"List protocols", "netivri server protocols"}},
		SeeAlso:     []string{"server add"},
	},
	{
		Name: "server add", Group: groupServer, Summary: "Add a server listener",
		Usage:       []string{"netivri server add --protocol {PROTOCOL} --account {ACCOUNT} --port {PORT}", "netivri server add [--name {NAME}] [--bind {ADDR}] [--public-host {HOST}] [--default]", "netivri server add [--param {KEY=VALUE}]"},
		Description: "Validates a new endpoint before persistence; then generates secrets and saves config. Default name: ss-{PORT} (Shadowsocks) or {PROTOCOL}-{PORT}. Eligible shared members are TLS family using protocol-owned SNI/ALPN match keys, Shadowsocks 2022 with any of its three ciphers, and VMess AEAD with alterId 0. Legacy Shadowsocks AEAD, Snell, Sudoku, Mieru and UDP remain exclusive. Shared Shadowsocks uses one PSK, listener and account. VMess allows at most 1024 users; raw PSKs and VMess UUIDs must be distinct. At most 16 trial members. Reused credentials or trial default returns SERVER_PORT_AMBIGUOUS (exit 6) with a safe hint; non-shareable same-transport conflicts return PORT_IN_USE. Existing TLS matching and default rules remain unchanged.",
		Flags: []helpFlag{{"--protocol {PROTOCOL}", "Registered protocol."},
			{"--account {ACCOUNT}", "Account or * for supported multi-user protocols."},
			{"--port {PORT}", "Listener port."}, {"--name {NAME}", "Optional name."},
			{"--bind {ADDR}", "Bind address (default 0.0.0.0)."},
			{"--public-host {HOST}", "Host embedded in links."}, {"--default", "TLS fallback for valid unmatched TLS only; trial protocols cannot be default."}, {"--param {KEY=VALUE}", "Repeat for protocol parameters."}},
		Examples: []helpExample{
			{"Add a TLS listener using host-derived SNI through the shared endpoint default", "netivri server add --protocol trojan --name {NAME} --account {ACCOUNT} --port {PORT} --default"},
			{"Add another TLS protocol on the same port with a distinct SNI", "netivri server add --protocol anytls --account {ACCOUNT} --port {PORT} --param sni={SNI}"},
		},
		Errors:  []helpError{herr("USAGE", cli.ExitUsage, "invalid arguments"), herr("CONFIG_INVALID", cli.ExitUsage, "invalid server configuration or protocol parameters"), herr("SERVER_PORT_AMBIGUOUS", cli.ExitConflict, "shared-port classification is ambiguous: TLS match keys overlap, a trial credential is reused, or trial members are otherwise invalid (including a trial default)")},
		SeeAlso: []string{"server protocols", "server list", "server link", "server update"},
	},
	{
		Name: "server update", Group: groupServer, Summary: "Change fields of a server listener",
		Usage: []string{"netivri server update {NAME} [--public-host {HOST}] [--bind {ADDR}] [--port {PORT}]", "netivri server update {NAME} [--account {ACCOUNT}] [--param {KEY=VALUE}]"},
		Description: "Changes the given fields of an existing server; a field that is not given stays as it is, and secrets are not touched (use 'server rotate' for those). " +
			"The result is validated like 'server add' before anything is saved: a port that collides with another listener or with the proxy port, an account that does not exist " +
			"or a parameter the protocol does not accept changes nothing. The running angel applies the new configuration within a few seconds. " +
			"Client links made earlier keep working when only the account list or public host changes; a new port or protocol parameter needs a fresh 'server link'.",
		Flags: []helpFlag{
			{"--public-host {HOST}", "Host embedded in client links."},
			{"--bind {ADDR}", "Bind address."},
			{"--port {PORT}", "Listener port, 1 to 65535."},
			{"--account {ACCOUNT}", "Accounts that may use the server: logins separated by commas, or * for every account (multi-user protocols)."},
			{"--param {KEY=VALUE}", "Set a protocol parameter; repeat for several."},
		},
		Examples: []helpExample{
			{"Move a server to another port", "netivri server update edge --port 8443"},
			{"Put a new host into the links", "netivri server update edge --public-host edge.example.org"},
			{"Change a protocol parameter and the accounts", "netivri server update edge --param sni={SNI} --account alice,bob"},
		},
		Errors: []helpError{
			herr("USAGE", cli.ExitUsage, "no field given, or an invalid value"),
			herr("CONFIG_INVALID", cli.ExitUsage, "the resulting server configuration is invalid"),
			herr("SERVER_NOT_FOUND", cli.ExitNotFound, "no server with that name"),
			herr("PORT_IN_USE", cli.ExitConflict, "the port is used by another listener or by the proxy port"),
		},
		SeeAlso: []string{"server show", "server rotate", "server link"},
	},
	{
		Name: "server list", Group: groupServer, Summary: "List configured server listeners", Usage: []string{"netivri server list", "netivri server list --json"},
		Description: "Lists server endpoint configuration without secrets or parameter values; params contains keys only. members lists sorted peers sharing the endpoint. When a local angel is available, includes nonzero live runtime counters; zero values are omitted.", Examples: []helpExample{{"List listeners", "netivri server list"}}, SeeAlso: []string{"server show"},
	},
	{
		Name: "server show", Group: groupServer, Summary: "Show a server listener", Usage: []string{"netivri server show {NAME}", "netivri server show {NAME} --json"},
		Description: "Shows a server endpoint without secrets or parameter values; params contains keys only. members lists sorted peers sharing the endpoint. When a local angel is available, includes nonzero live runtime counters; zero values are omitted.", Examples: []helpExample{{"Inspect a listener", "netivri server show edge"}}, SeeAlso: []string{"server list", "server link"},
	},
	{
		Name: "server link", Group: groupServer, Summary: "Generate a client link", Usage: []string{"netivri server link {NAME} [--account {ACCOUNT}] [--host {HOST}]", "netivri server link {NAME} [--format {uri|mihomo}] [--qr]"},
		Description: "Produces a link containing the server credential; it is the one output intended to disclose a generated secret. --host overrides public_host. QR output is unsupported because no encoder is included.",
		Flags: []helpFlag{{"--account {ACCOUNT}", "Required for multi-account servers."},
			{"--host {HOST}", "Overrides public_host; no port/credentials."},
			{"--format {uri|mihomo}", "Format; default uri."}, {"--qr", "Unsupported; no QR encoder."}},
		Examples: []helpExample{{"Generate the client URI", "netivri server link edge --account alice --host edge.example.org"}}, Errors: []helpError{herr("USAGE", cli.ExitUsage, "invalid account, host or format")}, SeeAlso: []string{"server show"},
	},
	{
		Name: "server rotate", Group: groupServer, Summary: "Rotate server credentials", Usage: []string{"netivri server rotate {NAME}", "netivri server rotate {NAME} --account {ACCOUNT}"},
		Flags:       []helpFlag{{"--account {ACCOUNT}", "Rotate one user secret; omit to rotate server material and all users."}},
		Description: "Rotates a server credential; the running watcher observes the secrets file.",
		Examples:    []helpExample{{"Rotate credentials", "netivri server rotate edge --account alice"}}, SeeAlso: []string{"server link"},
	},
	{
		Name: "server remove", Group: groupServer, Summary: "Remove a server listener", Usage: []string{"netivri server remove {NAME}"},
		Description: "Removes a server from config and its secrets; the running watcher observes config changes.",
		Examples:    []helpExample{{"Remove a listener", "netivri server remove edge"}}, SeeAlso: []string{"server list"},
	},
	{
		Name:    "up",
		Group:   groupService,
		Summary: "Start the proxy (a background angel by default)",
		Usage:   []string{"netivri up [--port {N}] [--bind {ADDR}] [--foreground] [--home {DIR} | --local]"},
		Description: "Starts the local proxy: SOCKS5, SOCKS4/4a and HTTP (plain requests and CONNECT) on one TCP port, " +
			"told apart by the first byte of each connection. Without --foreground it starts a detached background " +
			"angel and returns at once; running it again is safe and reports the running instance.\n\n" +
			"Settings come from config.ktav in the state directory; --port and --bind override listen.port and " +
			"listen.bind. An account with a provider or an exit country is routed only through matching nodes, " +
			"never directly. UDP is not relayed.\n\n" +
			"listen.allowed_clients in config.ktav restricts which client addresses may connect at all " +
			"(for example loopback or 10.0.0.0/8); it is checked before any handshake, is not a replacement " +
			"for authentication, and each account's own allowed_clients can only narrow it.",
		Flags: []helpFlag{
			{"--port {N}", "Local port, default 7890. 0 takes any free port; the chosen address is in the output (listen)."},
			{"--bind {ADDR}", "Address to listen on, default 127.0.0.1. Anything but loopback needs proxy authentication (an account, or auth.login and auth.password in config.ktav; an init password also needs auth.allow_init_remote: true), otherwise up fails with AUTH_REQUIRED."},
			{"--foreground", "Run in this terminal until Ctrl+C or 'netivri down'. Prints one document when ready. Fails with ALREADY_RUNNING when an angel is running. Writes run/netivri.log like the background angel; stderr stays silent unless NETIVRI_LOG_STDERR=1, which copies the log there."},
			{"--home {DIR}", "State directory (see the global flags in 'netivri help')."},
			{"--local", "Use ./.netivri in the current directory as the state directory, creating it; a separate angel with its own settings. A new directory has the default port 7890, so give it --port when another angel uses that."},
		},
		Examples: []helpExample{
			{"Start in the background on 127.0.0.1:7890", "netivri up"},
			{"Take any free port and read it from the output", "netivri up --port 0"},
			{"Run in the foreground, for example under a service manager", "netivri up --foreground"},
			{"Run in the foreground and see the angel log on stderr", "NETIVRI_LOG_STDERR=1 netivri up --foreground"},
			{"Keep a separate profile with its own config, subscriptions and statistics", "netivri up --home ./work-profile"},
			{"A separate copy in this directory (./.netivri), on any free port, next to your usual one", "netivri up --local --port 0"},
			{"Then, from the same directory, with no flag (the directory is found on its own)", "netivri status"},
			{"Listen on every interface (needs an account or auth.login and auth.password in config.ktav)", "netivri up --bind 0.0.0.0"},
			{"Check that the angel applied your latest account and subscription changes (see reload)", "netivri status"},
		},
		Errors: []helpError{
			herr("ALREADY_RUNNING", cli.ExitConflict, "an angel is running and --port or --bind differ, or --foreground was given"),
			herr("ANGEL_NOT_RESPONDING", cli.ExitInternal, "an angel is running but did not answer in time; nothing was spawned"),
			herr("PORT_IN_USE", cli.ExitConflict, "the listen port is taken"),
			herr("SERVER_PORT_AMBIGUOUS", cli.ExitConflict, "shared TLS match keys overlap; give one of them another SNI. A default cannot resolve the conflict"),
			herr("AUTH_REQUIRED", cli.ExitUsage, "non-loopback --bind without proxy authentication"),
			herr("NO_NODES_FOR_COUNTRY", cli.ExitNotFound, "an account's provider or country has no stored nodes; run 'netivri sub update'"),
			herr("ANGEL_START_FAILED", cli.ExitInternal, "the angel failed to start; see run/netivri.log in the state directory"),
		},
		Notes: []string{"--port and --bind override the stored listen.port and listen.bind for this run " +
			"only; the stored values are changed with netivri config set (or in the shell's Settings tab)."},
		SeeAlso: []string{"down", "restart", "status", "account add"},
	},
	{
		Name:    "down",
		Group:   groupService,
		Summary: "Stop the angel",
		Usage:   []string{"netivri down [--home {DIR}]"},
		Description: "Stops the angel through its control channel and waits until it is gone, up to 15 seconds. " +
			"It is safe to repeat: with nothing running it succeeds and reports was_running false. It never kills a " +
			"process by pid. It also stops an angel started by another netivri version, so after an update " +
			"'netivri restart' (or 'netivri down' and 'netivri up') moves the angel onto the new version.",
		Examples: []helpExample{
			{"Stop the angel", "netivri down"},
			{"Stop the angel of another profile", "netivri down --home ./work-profile"},
			{"After installing a new version, move the angel onto it", "netivri restart"},
		},
		Errors: []helpError{
			herr("ANGEL_STOP_TIMEOUT", cli.ExitInternal, "the angel did not stop within 15 seconds"),
			herr("ANGEL_NOT_RESPONDING", cli.ExitInternal, "the angel is running but did not answer in time (busy); retry in a moment"),
		},
		SeeAlso: []string{"up", "restart", "status"},
	},
	{
		Name:    "restart",
		Group:   groupService,
		Summary: "Stop the angel and start it again",
		Usage:   []string{"netivri restart [--port {N}] [--bind {ADDR}] [--home {DIR} | --local]"},
		Description: "Stops the angel like 'netivri down', waits until it is gone and starts a new background angel like " +
			"'netivri up'. With nothing running it only starts one and reports was_running false. The new angel " +
			"reads config.ktav again, so it picks up a new version of netivri and the settings that a running angel " +
			"cannot change in place. It does not remember the flags of the earlier 'netivri up': a --port or --bind " +
			"is given again, or the stored listen.port and listen.bind apply.\n\n" +
			"Everything that 'netivri up' would refuse (a bad flag, an invalid configuration, a missing node for an " +
			"account) is refused before the running angel is touched, so a mistake never leaves the proxy stopped. " +
			"Open connections are closed when the angel stops.",
		Flags: []helpFlag{
			{"--port {N}", "Local port, as for up; without it the stored listen.port applies. This is how the port of a running angel is changed."},
			{"--bind {ADDR}", "Address to listen on, as for up; anything but loopback needs proxy authentication."},
			{"--home {DIR}", "State directory (see the global flags in 'netivri help')."},
			{"--local", "Use ./.netivri in the current directory as the state directory."},
		},
		Examples: []helpExample{
			{"Restart the angel", "netivri restart"},
			{"After installing a new version, move the angel onto it", "netivri restart"},
			{"Move a running angel to another port", "netivri restart --port 7891"},
			{"Restart the angel of another profile", "netivri restart --home ./work-profile"},
		},
		Errors: []helpError{
			herr("ANGEL_STOP_TIMEOUT", cli.ExitInternal, "the angel did not stop within 15 seconds; nothing was started"),
			herr("ANGEL_NOT_RESPONDING", cli.ExitInternal, "the angel is running but did not answer in time (busy); nothing was stopped or started, retry in a moment"),
			herr("ANGEL_START_FAILED", cli.ExitInternal, "the old angel was stopped but the new one did not start; see run/netivri.log in the state directory, then run 'netivri up'"),
			herr("AUTH_REQUIRED", cli.ExitUsage, "non-loopback --bind without proxy authentication; the running angel was not touched"),
			herr("NO_NODES_FOR_COUNTRY", cli.ExitNotFound, "an account's provider or country has no stored nodes; the running angel was not touched"),
		},
		SeeAlso: []string{"up", "down", "status"},
	},
	{
		Name:    "wake",
		Group:   groupService,
		Summary: "Say that the device woke up or changed its network",
		Usage:   []string{"netivri wake [--new-network] [--home {DIR} | --local]"},
		Description: "For a program that hosts netivri and hears of these events from its system, such as a phone app. " +
			"The angel probes every node at once instead of waiting for the next round, and for 30 seconds closes the " +
			"connections that send and get nothing back for 5 seconds. The angel notices a sleep by itself too, only a " +
			"little later. With nothing running it succeeds and reports angel stopped. The answer has closed, the number " +
			"of connections closed at once.",
		Flags: []helpFlag{
			{"--new-network", "The device is on another network: every open connection is closed at once, since none can go on, and clients connect again."},
			{"--home {DIR}", "State directory (see the global flags in 'netivri help')."},
			{"--local", "Use ./.netivri in the current directory as the state directory."},
		},
		Examples: []helpExample{
			{"The device woke up", "netivri wake"},
			{"The device moved from Wi-Fi to the mobile network", "netivri wake --new-network"},
		},
		Errors: []helpError{
			herr("ANGEL_NOT_RESPONDING", cli.ExitInternal, "the angel is running but did not answer in time (busy); retry in a moment"),
		},
		SeeAlso: []string{"status", "restart"},
	},
	{
		Name:    "autostart",
		Group:   groupService,
		Summary: "Start netivri when you log in",
		Usage:   []string{"netivri autostart {enable|disable|status} [--home {DIR} | --local]"},
		Description: "Registers 'netivri up' to run when the current user logs in, without administrator rights: a value " +
			"of the Run key of the registry on Windows, a systemd user unit on Linux, a LaunchAgent on macOS. There is " +
			"one entry per user. It names the program file and the state directory of the call that enabled it, so " +
			"the settings at logon are those of its config.ktav; flags of 'up' such as --port are not kept, store " +
			"them with 'netivri config set listen.port'.",
		Examples: []helpExample{
			{"Start netivri at every logon", "netivri autostart enable"},
			{"See what is registered", "netivri autostart status"},
			{"Do not start it any more", "netivri autostart disable"},
		},
		SeeAlso: []string{"autostart enable", "autostart status", "up"},
	},
	{
		Name:    "autostart enable",
		Group:   groupService,
		Summary: "Register netivri to start at logon",
		Usage:   []string{"netivri autostart enable [--home {DIR} | --local]"},
		Description: "Writes the entry, replacing an earlier one (replaced in the answer), and switches it back on when " +
			"the system had switched it off. Nothing is started now: netivri up does that. What 'up' would refuse, " +
			"such as an invalid configuration, is refused here, because at logon nobody would see it. A start that " +
			"fails on Windows is written to the log (netivri logs). On Linux the unit starts at logon; to start it at " +
			"boot without a logon run 'loginctl enable-linger'. After moving the program file, enable again.",
		Flags: []helpFlag{
			{"--home {DIR}", "State directory to start with (see the global flags in 'netivri help')."},
			{"--local", "Start with ./.netivri of the current directory."},
		},
		Examples: []helpExample{
			{"Start netivri at every logon", "netivri autostart enable"},
			{"Start another profile instead", "netivri autostart enable --home ./work-profile"},
		},
		Errors: []helpError{
			herr("AUTOSTART_UNSUPPORTED", cli.ExitInternal, "there is no autostart here: Android, or Linux without systemd"),
			herr("AUTOSTART_FAILED", cli.ExitInternal, "the system refused the entry, for example no systemd user session, or a command too long for Windows"),
			herr("AUTH_REQUIRED", cli.ExitUsage, "the stored listen.bind is not loopback and there is no proxy authentication"),
		},
		SeeAlso: []string{"autostart disable", "autostart status", "config set"},
	},
	{
		Name:    "autostart disable",
		Group:   groupService,
		Summary: "Do not start netivri at logon",
		Usage:   []string{"netivri autostart disable"},
		Description: "Removes the entry, whichever state directory it names. A running angel is left alone. Repeating " +
			"it succeeds with was_enabled false.",
		Examples: []helpExample{{"Remove the entry", "netivri autostart disable"}},
		Errors: []helpError{
			herr("AUTOSTART_UNSUPPORTED", cli.ExitInternal, "there is no autostart here"),
			herr("AUTOSTART_FAILED", cli.ExitInternal, "the entry could not be removed"),
		},
		SeeAlso: []string{"autostart enable", "down"},
	},
	{
		Name:    "autostart status",
		Group:   groupService,
		Summary: "Show what starts at logon",
		Usage:   []string{"netivri autostart status [--home {DIR} | --local]"},
		Description: "Answers autostart (enabled, disabled, or blocked: registered but switched off in the Windows " +
			"'Startup apps' list or with systemctl --user disable), method and location and, when registered, command, " +
			"home, this_home (it names the state directory of this call), executable_exists and executable_current " +
			"(the entry runs the program you ran now).",
		Examples: []helpExample{{"See the entry", "netivri autostart status"}},
		Errors: []helpError{
			herr("AUTOSTART_UNSUPPORTED", cli.ExitInternal, "there is no autostart here"),
			herr("AUTOSTART_FAILED", cli.ExitInternal, "the entry could not be read"),
		},
		SeeAlso: []string{"autostart enable", "status"},
	},
	{
		Name:    "status",
		Group:   groupService,
		Summary: "Show the running angel",
		Usage:   []string{"netivri status [--home {DIR}] [--full] [--watch] [--interval {DURATION}]"},
		Description: "Reports the live state of the angel: listen address and protocols, authentication mode, the " +
			"allowed_clients rule, accounts " +
			"with their provider and exit country, uptime and version and, while accounts have routes, the warm-up " +
			"probes, the statistics store and the sticky-routing counters. Configured server listeners are listed " +
			"with their protocol, listen address, accounts, active connections and dropped clients (the unsigned aggregate " +
			"of clients rejected by allowed-client policy and dropped UDP packets).\n\n" +
			"The 'activity' list shows who is using the proxy now: for every account whether it is active (has open " +
			"connections), how many connections and bytes, and through which nodes, providers and countries, the " +
			"busiest first; a node also carries the display name the subscription gives it, when there is one. " +
			"'active_accounts' counts the active ones.\n\n" +
			"When an account's route has a role (pre or post) with more than one hop, its record carries " +
			"'hop_pools': per role the hop count, how many hops are active and how many quarantined and, per " +
			"hop, its short id (the 8 characters the quarantine log lines print), its state (active, " +
			"quarantined or probing), trips and next_revival_seconds, the wait until the next revival probe " +
			"of a quarantined hop. Routes with single hops show nothing; hops are never shown by URL. The pool of " +
			"the global default route (connections without an account route) is the top-level 'hop_pools'.\n\n" +
			"It exits with 4 when no angel is running, so it works as a check in scripts. By default the answer is " +
			"short; --full adds the complete warm-up node list, the statistics store and the sticky-routing counters.\n\n" +
			"With --watch it keeps running and prints who is active, one frame per --interval (default 2s, between " +
			"1s and 60s). With --json it prints one JSON object per line instead. It ends with 4 when the angel " +
			"stops; --watch cannot be combined with --full. Server listeners and available counters are included when present.",
		Flags: []helpFlag{
			{"--full", "Print everything: the complete warm-up node list with the pool counters, the statistics store and the sticky-routing counters. Scripts that read warm.nodes, stats or affinity need it. Server listeners are included in both short and full views."},
			{"--watch", "Keep running and print who is active, one frame per --interval, until interrupted or the angel stops (exit 4)."},
			{"--interval {DURATION}", "How often --watch polls the angel (default 2s, at least 1s, at most 60s). Without --watch it is a usage error."},
		},
		Examples: []helpExample{
			{"Show the angel and who is using it (see activity)", "netivri status"},
			{"Show everything including the warm node list, stats and affinity", "netivri status --full"},
			{"Read the hop pools (accounts[].hop_pools; default route: hop_pools)", "netivri status --json"},
			{"Watch who is active, refreshed every two seconds", "netivri status --watch"},
			{"Watch as one JSON object per line, every five seconds", "netivri status --watch --interval 5s --json"},
			{"Start the angel only when it is not running (POSIX shell)", "netivri status >/dev/null 2>&1 || netivri up"},
		},
		Errors: []helpError{
			herr("ANGEL_NOT_RUNNING", cli.ExitNoAngel, "nothing is running; start it with 'netivri up'"),
			herr("ANGEL_NOT_RESPONDING", cli.ExitInternal, "the angel is running but did not answer in time (busy reloading); retry in a moment"),
			herr("ANGEL_OUTDATED", cli.ExitInternal, "the angel runs another netivri version whose status this one cannot read; restart it: 'netivri down', then 'netivri up'"),
		},
		SeeAlso: []string{"up", "stats"},
	},

	{
		Name:    "sub",
		Summary: "Manage provider subscriptions",
		Usage:   []string{"netivri sub {add|list|update|rm|countries|set-socks5|rename|set} [arguments]", "netivri sub -i"},
		Description: "A subscription is the link a provider gives you; it lists proxy nodes as Clash/Mihomo YAML or as " +
			"a base64 list of share links (vless://, vmess://, trojan://, ss://, hysteria2://). The URL is a credential: " +
			"netivri never prints or logs it. How a configured proxy (the provider's --via, else fetch.proxy) is used is set by fetch.mode in config.ktav: reserve, the default, fetches directly and takes the proxy automatically only when the direct fetch fails; proxy fetches only through it and never directly; direct never uses it.",
		Examples: []helpExample{
			{"Add a subscription, look at it and refresh it later", "netivri sub add https://provider.example/sub/{TOKEN} --name main\nnetivri sub list\nnetivri sub update --all"},
		},
		SeeAlso: []string{"account", "node list"},
	},
	{
		Name:    "sub add",
		Group:   groupSubs,
		Summary: "Add a subscription",
		Usage:   []string{"netivri sub add {URL} [--name {NAME}] [--via {PROXY}] [--pre-socks5 {URL|none} ...] [--post-socks5 {URL|none} ...]"},
		Description: "Fetches the subscription, parses it, stores its nodes and only then adds it to the config. If " +
			"anything fails nothing is added. By default (fetch.mode reserve) the fetch goes directly first and the " +
			"proxy, --via when given, otherwise fetch.proxy from config.ktav, is the reserve channel: it is used only " +
			"when the direct fetch cannot connect, breaks off, or the server refuses the address (HTTP 403, 429, 451); " +
			"with no proxy there is no reserve. fetch.mode proxy fetches only through the proxy, direct never uses it. " +
			"Environment proxies are never used.\n\n" +
			"It is idempotent by URL: adding a known URL again re-fetches it under its existing name and reports " +
			"existing true. The URL is never printed.",
		Flags: []helpFlag{
			{"--name {NAME}", "Name of the subscription (letters, digits, . _ -; at most 64). Default: derived from the host of the URL. A name used by a different URL is SUB_EXISTS_NAME."},
			{"--via {PROXY}", "Proxy for this provider, an http(s):// or socks5(h):// URL. By default (fetch.mode reserve) it is used when the direct fetch fails."},
			{"--pre-socks5 {URL|none}", "Repeat to set ordered provider pre-list candidates (up to 16); `none` must stand alone to clear inherited candidates. Candidates are alternatives, not serial hops."},
			{"--post-socks5 {URL|none}", "Repeat to set ordered provider post-list candidates (up to 16); `none` must stand alone to clear inherited candidates. Candidates are alternatives, not serial hops."},
		},
		Examples: []helpExample{
			{"Add a subscription; the name comes from the host", "netivri sub add https://provider.example/sub/{TOKEN}"},
			{"Give it a name you will use in accounts", "netivri sub add https://provider.example/sub/{TOKEN} --name main"},
			{"The provider is blocked directly: a local proxy is the reserve channel", "netivri sub add https://provider.example/sub/{TOKEN} --name main --via socks5h://127.0.0.1:1080"},
			{"Set ordered pre candidates for main", "netivri sub add https://provider.example/sub/{TOKEN} --name main \\\n  --pre-socks5 http://p.example:8080 \\\n  --pre-socks5 socks5://b.example:1080"},
			{"Set ordered post candidates for main", "netivri sub add https://provider.example/sub/{TOKEN} --name main \\\n  --post-socks5 socks5://e.example:1080 \\\n  --post-socks5 https://b.example:443"},
		},
		Errors: []helpError{
			herr("FETCH_URL_INVALID", cli.ExitUsage, "the subscription or proxy URL is not valid"),
			herr("FETCH_PROXY_FAILED", cli.ExitNetwork, "the proxy could not be reached"),
			herr("FETCH_FAILED", cli.ExitNetwork, "the request to the provider failed"),
			herr("FETCH_HTTP_STATUS", cli.ExitNetwork, "the provider answered with a non-2xx status"),
			herr("SUBSCRIPTION_EMPTY", cli.ExitNetwork, "no valid nodes in the body"),
			herr("SUB_EXISTS_NAME", cli.ExitConflict, "the name belongs to a different URL"),
		},
		SeeAlso: []string{"sub countries", "sub set-socks5", "sub update", "account add"},
	},
	{
		Name:    "sub set-socks5",
		Group:   groupSubs,
		Summary: "Set or inherit the proxy hops of a provider",
		Usage: []string{
			"netivri sub set-socks5 {SUBSCRIPTION} [--pre {URL|none|inherit} ...] [--post {URL|none|inherit} ...]",
			"netivri sub set-socks5 {SUBSCRIPTION} [--add-pre {URL} ...] [--remove-pre {INDEX} ...] [--add-post {URL} ...] [--remove-post {INDEX} ...]",
		},
		Description: "Sets ordered pre and post proxy candidate lists of one provider (at most 16 hops per side; 16 URLs per side). Repeat --pre or --post to replace the complete side in order; a side not given is unchanged. The nearest configured list replaces the entire less-specific list (global, then provider, then account); lists are never merged. This is full replacement. Use none alone to clear inherited candidates, or inherit alone to clear the provider's own list and use the global list. Repeatable --add-pre / --add-post append URLs; --remove-pre / --remove-post remove one-based indexes from the original list. Repeating an original index rejects the entire operation without saving the list. Do not mix replacement/add/remove operations on one side. Removing the last entry clears the list to inherit. Repeating none or inherit, mixing none with URLs, duplicate entries, and invalid indexes are errors. Candidates are alternatives, not serial hops. URLs use socks5://, http:// or https:// with a required port. Output contains redacted pre_socks5 and post_socks5 arrays, including [] when unset and [\"none\"] when disabled. URLs are credentials and never printed. A running angel applies changes within a few seconds.",
		Flags: []helpFlag{
			{"--pre {URL|none|inherit}", "Repeat to replace the complete pre list with up to 16 URLs; candidates are alternatives, not serial hops. none clears inherited candidates; inherit clears the provider list. URLs use socks5://, http:// or https:// with a required port."},
			{"--post {URL|none|inherit}", "Repeat to replace the complete post list with up to 16 URLs; candidates are alternatives, not serial hops. none clears inherited candidates; inherit clears the provider list. URLs use socks5://, http:// or https:// with a required port."},
			{"--add-pre {URL}", "Repeat to append URLs to the pre list; cannot combine with --pre or --remove-pre."},
			{"--remove-pre {INDEX}", "Repeat to remove a one-based index from the original pre list; cannot combine with --pre or --add-pre."},
			{"--add-post {URL}", "Repeat to append URLs to the post list; cannot combine with --post or --remove-post."},
			{"--remove-post {INDEX}", "Repeat to remove a one-based index from the original post list; cannot combine with --post or --add-post."},
		},
		Examples: []helpExample{
			{"Set one pre proxy for all nodes of main", "netivri sub set-socks5 main --pre socks5://proxy.example:1080"},
			{"Disable main's inherited post proxy", "netivri sub set-socks5 main --post none"},
			{"Clear main's own pre list and inherit global", "netivri sub set-socks5 main --pre inherit"},
			{"Set two alternative pre proxies", "netivri sub set-socks5 main --pre socks5://proxy.example:1080 --pre https://backup.example:443"},
			{"Set two alternative post proxies", "netivri sub set-socks5 main --post http://exit.example:8080 \\\n  --post socks5://backup.example:1080"},
		},
		Errors: []helpError{
			herr("SUB_NOT_FOUND", cli.ExitNotFound, "no subscription with that name"),
			herr("USAGE", cli.ExitUsage, "requires a subscription name and --pre and/or --post"),
		},
		SeeAlso: []string{"sub add", "account set-socks5", "config", "routing"},
	},
	{
		Name:    "sub rename",
		Group:   groupSubs,
		Summary: "Rename a provider",
		Usage:   []string{"netivri sub rename {OLD} {NEW}"},
		Description: "Renames a subscription. The accounts that list it as a provider follow the new name and the stored nodes move with it, so routes keep working. " +
			"The new snapshot is written first, then the configuration, and the old snapshot is removed last: a failure at any step leaves the old name working. " +
			"A new name that is already used, or the same name (a change of letter case only counts as the same), changes nothing. The new name is 1 to 64 letters, digits, dots, underscores or hyphens.",
		Examples: []helpExample{{"Rename a provider", "netivri sub rename main work"}},
		Errors: []helpError{
			herr("SUB_NOT_FOUND", cli.ExitNotFound, "no subscription with the current name"),
			herr("SUB_EXISTS_NAME", cli.ExitConflict, "the new name is already used by another subscription"),
			herr("USAGE", cli.ExitUsage, "two names are required and the new one must differ and be valid"),
		},
		SeeAlso: []string{"sub list", "sub set", "account set-provider"},
	},
	{
		Name:    "sub set",
		Group:   groupSubs,
		Summary: "Change the URL or the reserve proxy of a provider",
		Usage:   []string{"netivri sub set {SUBSCRIPTION} --url {URL}", "netivri sub set {SUBSCRIPTION} --via {PROXY|none}", "netivri sub set {SUBSCRIPTION} --url {URL} --via {PROXY|none}"},
		Description: "Changes the connection settings of one subscription without fetching it: --url replaces the subscription URL (a credential, never printed), " +
			"--via sets the proxy of this provider (by default the reserve, used when the direct fetch fails; see fetch.mode), or none to remove it (fetch.proxy from the config still applies). A side that is not given stays as it is. " +
			"Run 'netivri sub update' afterwards to fetch the nodes from the new URL.",
		Flags: []helpFlag{
			{"--url {URL}", "New subscription URL, http:// or https://."},
			{"--via {PROXY|none}", "Proxy for the fetch (an http(s):// or socks5(h):// URL; by default the reserve after a failed direct fetch), or none to remove it."},
		},
		Examples: []helpExample{
			{"The provider gave a new link", "netivri sub set main --url https://provider.example/sub/{TOKEN}\nnetivri sub update main"},
			{"Use a local proxy as the reserve channel", "netivri sub set main --via socks5h://127.0.0.1:1080"},
			{"Stop using the reserve proxy", "netivri sub set main --via none"},
		},
		Errors: []helpError{
			herr("SUB_NOT_FOUND", cli.ExitNotFound, "no subscription with that name"),
			herr("CONFIG_INVALID", cli.ExitUsage, "the URL or the proxy is not valid"),
			herr("USAGE", cli.ExitUsage, "requires a name and --url and/or --via"),
		},
		SeeAlso: []string{"sub update", "sub rename", "sub set-socks5"},
	},
	{
		Name:    "sub list",
		Group:   groupSubs,
		Summary: "List subscriptions",
		Usage:   []string{"netivri sub list [--home {DIR}]"},
		Description: "Shows each subscription: its name, the host of its URL, whether a --via proxy is set, how many " +
			"nodes are stored, when they were fetched (null until the first fetch) and the quota and expiry the " +
			"provider reports (null without a subscription-userinfo header). The URL and the proxy are never " +
			"printed.",
		Examples: []helpExample{{"List the subscriptions", "netivri sub list"}},
		SeeAlso:  []string{"sub update", "sub rm"},
	},
	{
		Name:    "sub update",
		Group:   groupSubs,
		Summary: "Re-fetch subscriptions",
		Usage:   []string{"netivri sub update [{SUBSCRIPTION} | --all]"},
		Description: "Fetches subscriptions again and replaces their stored nodes. With a {SUBSCRIPTION} only that subscription, " +
			"with --all or no argument every one, in config order. Each result also reports the quota and expiry the " +
			"provider sent in its subscription-userinfo header (null without one). A subscription that fails keeps its " +
			"old nodes. When any fails, the results are still printed and the command ends with SUB_UPDATE_FAILED.\n\n" +
			"A running angel applies the new nodes to its accounts within a few seconds, and re-fetches every " +
			"subscription by itself once an hour (fetch.update_interval in config.ktav), so this command is for " +
			"refreshing on demand.",
		Flags: []helpFlag{{"--all", "Update every subscription (the default without a {SUBSCRIPTION})."}},
		Examples: []helpExample{
			{"Refresh every subscription", "netivri sub update"},
			{"Refresh one subscription", "netivri sub update main"},
		},
		Errors: []helpError{
			herr("SUB_NOT_FOUND", cli.ExitNotFound, "no subscription with that name"),
			herr("SUB_UPDATE_FAILED", cli.ExitNetwork, "at least one subscription failed; the results are printed on stdout"),
		},
		SeeAlso: []string{"sub list", "up"},
	},
	{
		Name:    "sub rm",
		Group:   groupSubs,
		Summary: "Remove a subscription",
		Usage:   []string{"netivri sub rm {SUBSCRIPTION}"},
		Description: "Removes the subscription from the config and deletes its stored nodes. It is not idempotent. " +
			"It refuses while an account uses the subscription as its provider; free the account first with " +
			"'netivri account set-provider {ACCOUNT} --none'.",
		Examples: []helpExample{{"Remove a subscription", "netivri sub rm backup"}},
		Errors: []helpError{
			herr("SUB_NOT_FOUND", cli.ExitNotFound, "no subscription with that name"),
			herr("SUB_IN_USE", cli.ExitConflict, "an account uses it as its provider; nothing was removed"),
		},
		SeeAlso: []string{"account set-provider"},
	},
	{
		Name:    "sub countries",
		Group:   groupSubs,
		Summary: "Show the exit countries of a provider",
		Usage: []string{
			"netivri sub countries [{SUBSCRIPTION}]",
			"netivri sub countries --url {URL} [--via {PROXY}]",
		},
		Description: "Shows which exit countries a provider offers, so you know what to give --country. With a {SUBSCRIPTION} " +
			"it reads that provider's stored nodes without any network. With no argument it lists every provider and " +
			"the union of their countries. With --url it fetches a subscription the same way as " +
			"'sub add' (directly first, the proxy as the reserve) and prints its countries without storing anything.\n\n" +
			"A node's country is read from its name; nodes where that is not possible are counted as unknown.",
		Flags: []helpFlag{
			{"--url {URL}", "Count the countries of this subscription URL without storing it. Cannot be combined with a {SUBSCRIPTION}."},
			{"--via {PROXY}", "Proxy for the --url fetch (by default the reserve after a failed direct fetch). Needs --url."},
		},
		Examples: []helpExample{
			{"Every provider and all countries", "netivri sub countries"},
			{"One provider", "netivri sub countries main"},
			{"Look before you add", "netivri sub countries --url https://provider.example/sub/{TOKEN}"},
		},
		Errors: []helpError{
			herr("SUB_NOT_FOUND", cli.ExitNotFound, "no subscription with that name"),
			herr("SUB_SNAPSHOT_INVALID", cli.ExitInternal, "the stored nodes are corrupt; run 'netivri sub update'"),
		},
		SeeAlso: []string{"account add", "sub add"},
	},
	{
		Name:        "node",
		Summary:     "Inspect the stored nodes",
		Usage:       []string{"netivri node list [--sub {SUBSCRIPTION}] [--country {COUNTRY}]"},
		Description: "Nodes are the proxy servers listed by your subscriptions.",
		Examples:    []helpExample{{"List every stored node", "netivri node list"}},
		SeeAlso:     []string{"sub add"},
	},
	{
		Name:    "node list",
		Group:   groupSubs,
		Summary: "List the stored nodes",
		Usage:   []string{"netivri node list [--sub {SUBSCRIPTION}] [--country {COUNTRY}]"},
		Description: "Prints the stored nodes of every subscription, or of one, in subscription order, with their id, " +
			"name, type, server, port and country. The country is read from the node name, so treat it as a hint " +
			"about the exit, not as proof. Credentials are never printed.",
		Flags: []helpFlag{
			{"--sub {SUBSCRIPTION}", "Only the nodes of this subscription."},
			{"--country {COUNTRY}", "Only nodes of this country: an ISO 3166-1 alpha-2 code, any case."},
		},
		Examples: []helpExample{
			{"Every stored node", "netivri node list"},
			{"Nodes of Germany", "netivri node list --country DE"},
			{"Nodes of the Netherlands in one subscription", "netivri node list --sub main --country nl"},
		},
		Errors:  []helpError{herr("SUB_NOT_FOUND", cli.ExitNotFound, "no subscription with that name")},
		SeeAlso: []string{"sub countries", "stats"},
	},

	{
		Name:    "account",
		Summary: "Manage proxy logins with a provider and an exit country",
		Usage: []string{
			"netivri account {add|clone|list|show|set-exit|set-country}",
			"netivri account {set-provider|set-clients|set-socks5|rm} [arguments]",
			"netivri account -i",
		},
		Description: "An account is a proxy login. Several accounts share one port. Each may name a provider (a " +
			"subscription) and an exit country, and its traffic leaves only through matching nodes, with no fallback " +
			"to a direct connection or to a country or provider it does not name. An account with neither uses the " +
			"default route, which is direct. Its explicit exit mode is route or direct; direct bypasses the VPN and " +
			"exposes this machine's address. Direct requires empty provider and country; switching never clears them " +
			"silently, so clear them first. An effective post proxy may be used directly; inherited pre-proxy is " +
			"ignored, while an explicitly configured account pre-proxy is rejected.\n\n" +
			"Both may be a comma-separated list in priority order: the countries come first, and inside a country " +
			"the providers, so 'main,backup' with 'DE,NL' tries main in DE, backup in DE, main in NL, backup in NL. " +
			"New connections use the first of these that has a node that is up; the later ones are fallbacks. In a " +
			"country list * stands for every country not named in it, so 'DE,*' is Germany first and then anywhere; " +
			"quote it in shells that expand globs.\n\n" +
			"A new account has the password placeholder 'init': the first client that connects with the login sets the " +
			"password, which is stored as an argon2id hash.\n\n" +
			"Direct accounts have no node tiers. `account show` reports effective pre_socks5 with source `direct` and value `none`; its own value is null. Use 'netivri account set-exit {ACCOUNT} {route|direct}' to change the mode. CONFIG_INVALID for an account field change includes a hint to run `netivri account set-exit {ACCOUNT} route` first when it conflicts with a direct exit.\n\n" +
			"A running angel applies account changes by itself within a few seconds. Account writes validate the entire resulting configuration before saving; failures return CONFIG_INVALID and persist no changes. Batch account writes are atomic. A new or removed account or a " +
			"new password restarts its listener on the same port, so open connections end; a new country or " +
			"provider list keeps them. Server-only updates for explicit-direct-only accounts restart when the core reports in-place reconfiguration unsupported; other server transaction errors leave the current configuration running. 'netivri status' shows the outcome under 'reload'.",
		Examples: []helpExample{
			{"Create a login and list the logins", "netivri account add alice --provider main --country DE\nnetivri account list"},
			{"Show one account and its route", "netivri account show alice"},
		},
		SeeAlso: []string{"up", "sub countries"},
	},
	{
		Name:    "account add",
		Group:   groupAccount,
		Summary: "Create an account",
		Usage: []string{
			"netivri account add {ACCOUNT} [--exit {route|direct}]",
			"netivri account add {ACCOUNT} [--provider {SUBSCRIPTION}[,...]] [--country {COUNTRY}[,...]]",
			"netivri account add {ACCOUNT} [--pre-socks5 {URL|none} ...] [--post-socks5 {URL|none} ...]",
			"netivri account add {ACCOUNT} [--password {PASSWORD}|init]",
		},
		Description: "The pre_socks5 and post_socks5 flags each set an ordered candidate list of up to 16 URLs; repeat a flag to add candidates. Candidates are alternatives, not serial hops, and `none` alone clears inherited candidates. `--exit` chooses route (default) or direct; direct exposes this machine's address, requires empty provider/country, rejects an explicitly configured pre proxy, ignores inherited pre proxy, and may use an effective post proxy directly. Adding an account restarts its listener.",
		Flags: []helpFlag{
			{"--exit {route|direct}", "Account exit mode; default route. Direct requires empty provider/country; if changing another field while this account is still invalid, CONFIG_INVALID includes a hint to run 'netivri account set-exit {ACCOUNT} route' first."},
			{"--password {PASSWORD}|init", "Password of the account. Default init: the first password a client sends becomes it."},
			{"--provider {SUBSCRIPTION}[,{SUBSCRIPTION}...]", "Route only through the nodes of this subscription, or of several, separated by commas and in priority order. Each must be a configured subscription."},
			{"--country {COUNTRY}[,{COUNTRY}...]", "Route only through nodes of this country: an ISO 3166-1 alpha-2 code such as DE, NL or FI, any case; or several codes, separated by commas and in priority order. * stands for every country not named in the list: DE,* is Germany first, then anywhere; * alone is any country. Quote it where the shell expands globs."},
			{"--clients {RULES}", "Client addresses that may use this account: an allowed-clients rule list (e.g. 10.0.0.0/8, 192.168.1.*, loopback, *). Default: no account restriction."},
			{"--pre-socks5 {URL|none}", "Repeat to set up to 16 ordered account pre-list candidates. Candidates are alternatives, not serial hops; `none` alone clears inherited candidates."},
			{"--post-socks5 {URL|none}", "Repeat to set up to 16 ordered account post-list candidates. Candidates are alternatives, not serial hops; `none` alone clears inherited candidates."},
		},
		Examples: []helpExample{
			{"Add an account with the default route explicitly selected", "netivri account add alice --exit route"},
			{"Add an account with an explicit direct exit", "netivri account add {ACCOUNT} --exit direct"},
			{"Direct exit can use an optional post proxy", "netivri account add alice --exit direct --post-socks5 socks5://proxy.example:1080"},
			{"Exit through Germany, using the subscription main", "netivri account add alice --provider main --country DE"},
			{"Exit through the Netherlands, any subscription that has such nodes", "netivri account add bob --country NL"},
			{"Any country of one subscription", "netivri account add carol --provider main"},
			{"Germany first, then the Netherlands; main first, then backup", "netivri account add dave --provider main,backup --country DE,NL"},
			{"Connect: the first password you send for alice becomes her password", "curl -x socks5h://alice:choose-a-password@127.0.0.1:7890 https://example.org"},
			{"Only clients from 10.0.0.0/8 may use alice", "netivri account add alice --provider main --clients 10.0.0.0/8"},
			{"Add an account with alternative pre and post proxies", "netivri account add {ACCOUNT} --provider {SUBSCRIPTION} \\\n  --pre-socks5 socks5://p.example:1080 \\\n  --pre-socks5 https://b.example:443 \\\n  --post-socks5 http://e.example:8080 \\\n  --post-socks5 socks5://x.example:1080"},
		},
		Errors: []helpError{
			herr("ACCOUNT_INVALID", cli.ExitUsage, "the login is not valid"),
			herr("COUNTRY_INVALID", cli.ExitUsage, "the country is not an ISO 3166-1 alpha-2 code"),
			herr("SUB_NOT_FOUND", cli.ExitNotFound, "the provider is not a configured subscription"),
			herr("ACCOUNT_EXISTS", cli.ExitConflict, "the login exists with a different provider or country"),
			herr("CONFIG_INVALID", cli.ExitUsage, "invalid --exit, direct-exit fields, proxy-list entries or allowed-clients value"),
		},
		SeeAlso: []string{"account list", "account clone", "sub countries", "up"},
	},
	{
		Name:    "account clone",
		Group:   groupAccount,
		Summary: "Create an account from an existing one",
		Usage: []string{
			"netivri account clone {SOURCE} {ACCOUNT} [--exit {route|direct}]",
			"netivri account clone {SOURCE} {ACCOUNT} [--password {PASSWORD}|init]",
			"netivri account clone {SOURCE} {ACCOUNT} [--provider {SUBSCRIPTION}[,...]] [--country {COUNTRY}[,...]]",
		},
		Description: "Creates {ACCOUNT} with the provider, exit country, exit mode and allowed_clients of {SOURCE} and, unless " +
			"--password says " +
			"otherwise, with the same password: the stored hash is copied, so both logins accept the same password. " +
			"If {SOURCE} still has the placeholder 'init', so does the copy.\n\n" +
			"--password {PASSWORD} gives the new account a password of its own (1 to 1024 bytes, stored as an " +
			"argon2id hash); --password init leaves it to the first client that connects. --provider and --country " +
			"replace the copied route, each as in 'account add', and the new route must have stored nodes, otherwise " +
			"nothing is created. {SOURCE} is never changed. A running angel picks the new account up within a few " +
			"seconds.",
		Flags: []helpFlag{
			{"--exit {route|direct}", "Exit mode to copy over (default) or override; direct requires empty provider and country."},
			{"--password {PASSWORD}", "A new password for {ACCOUNT}. Default: copy the password of {SOURCE}."},
			{"--password init", "Use the placeholder: the first password a client sends for {ACCOUNT} becomes its password."},
			{"--provider {SUBSCRIPTION}[,...]", "Replace the copied provider (or list of providers, in priority order)."},
			{"--country {COUNTRY}[,...]", "Replace the copied exit country (or list, in priority order; * stands for every country not named)."},
			{"--clients {RULES}", "Replace the copied allowed-clients rule list. Clear it afterwards with 'account set-clients --none'."},
		},
		Examples: []helpExample{
			{"Clone alice but keep route mode", "netivri account clone alice bob --exit route"},
			{"Clone an account with an explicit direct exit", "netivri account clone {SOURCE} {ACCOUNT} --exit direct"},
			{"A second login with the same route and the same password", "netivri account clone alice bob"},
			{"The same route, a password of its own", "netivri account clone alice bob --password choose-a-password"},
			{"The same route, the first client sets the password", "netivri account clone alice bob --password init"},
			{"The same login settings, another country", "netivri account clone alice carol --password init --country NL"},
			{"Clone alice but restrict her to loopback clients", "netivri account clone alice bob --clients loopback"},
		},
		Errors: []helpError{
			herr("ACCOUNT_NOT_FOUND", cli.ExitNotFound, "{SOURCE} does not exist"),
			herr("ACCOUNT_EXISTS", cli.ExitConflict, "{ACCOUNT} exists already (or is the login of the proxy authentication)"),
			herr("ACCOUNT_INVALID", cli.ExitUsage, "a login is not valid"),
			herr("COUNTRY_INVALID", cli.ExitUsage, "the country is not an ISO 3166-1 alpha-2 code"),
			herr("SUB_NOT_FOUND", cli.ExitNotFound, "the provider is not a configured subscription"),
			herr("NO_NODES_FOR_COUNTRY", cli.ExitNotFound, "the replaced route has no stored nodes"),
			herr("CONFIG_INVALID", cli.ExitUsage, "invalid account direct-exit configuration"),
		},
		Notes: []string{
			"A password given on the command line is visible in the shell history and to other local users in the " +
				"process list. Use --password init to avoid typing it.",
			"The password is never printed; 'password' in the result says copied, new or init.",
		},
		SeeAlso: []string{"account add", "account list", "account set-country"},
	},
	{
		Name:        "account list",
		Group:       groupAccount,
		Summary:     "List accounts",
		Usage:       []string{"netivri account list [--home {DIR}]"},
		Description: "Shows each account: login, provider, exit_country, exit, allowed_clients (empty when the account has no rule of its own), effective pre_socks5 and post_socks5 chain objects, and password_set, which is false until the first client claims the 'init' placeholder. The effective `value` fields are redacted arrays, even for singleton URLs; `source` and `auth` metadata remain. Passwords and hashes are never shown.",
		Examples:    []helpExample{{"List the accounts", "netivri account list"}},
		SeeAlso:     []string{"account add", "status"},
	},
	{
		Name:    "account show",
		Group:   groupAccount,
		Summary: "Show an account and its route tiers",
		Usage:   []string{"netivri account show {ACCOUNT} [--home {DIR}]"},
		Description: "Shows one account: its login, its configured provider and exit_country lists, and its route " +
			"as ordered tiers. The countries come first in their list order, and inside a country the providers " +
			"in their list order, so a tier is the nodes of one (country, provider) pair. A * in the country list " +
			"is the nodes of every country the list does not name, at its place in the order. Without a provider " +
			"list every provider shares one tier per country.\n\n" +
			"Per node the command shows its label ({PROVIDER}/{NODE_ID}), its display name when the subscription " +
			"gives one, provider, country and tier index and, " +
			"when the angel runs, live data: alive or down with the last probe delay, and the account's live " +
			"connections through the node. Like the route pool, a node that dials UDP behind the account's " +
			"effective pre chain (account, provider or global) is dropped: a pair left without nodes is listed as a skipped tier " +
			"with a reason (every node dials UDP, which cannot pass the TCP-only pre proxy chain) and does not consume a tier index, so the indexes match the order the angel actually " +
			"tries.\n\n" +
			"Without a running angel the static part is still shown and live is false (the live fields are null). " +
			"Direct accounts report exit direct and have no node tiers. " +
			"pre_socks5 and post_socks5 are redacted arrays with source and auth metadata; own is the configured account array or null when inherited. Passwords, hashes and subscription URLs are never shown.",
		Examples: []helpExample{
			{"Show alice and her route tiers", "netivri account show alice"},
			{"While the angel runs: alive, delay and live connections per node", "netivri account show alice"},
		},
		Errors: []helpError{
			herr("ACCOUNT_NOT_FOUND", cli.ExitNotFound, "no account with that login"),
			herr("ACCOUNT_INVALID", cli.ExitUsage, "the login is not valid"),
		},
		SeeAlso: []string{"account list", "status", "stats"},
	},
	{
		Name: "account set-exit", Group: groupAccount, Summary: "Change an account's exit mode",
		Usage:       []string{"netivri account set-exit {ACCOUNT}[,{ACCOUNT}...] {route|direct}", "netivri account set-exit --all {route|direct}"},
		Description: "Changes the exit mode of one or more accounts, or every account with --all. Direct requires empty provider and country; it exposes this machine's address, ignores inherited pre-proxy, and rejects an explicitly configured pre-proxy; an effective post proxy may be used directly. If a change to any account field conflicts with another account's direct exit, it is rejected before saving with CONFIG_INVALID and a hint to run 'netivri account set-exit {ACCOUNT} route' first. The change is prechecked before saving. Switching to direct never clears provider/country implicitly: clear them first or CONFIG_INVALID is returned. Switching to route with empty route fields retains the existing default-route behavior. Route/direct changes apply in place with connections retained only when account routes are nonempty and have stored nodes both before and after; if the first node-backed route appears or last disappears (including the first explicit direct route on a default-only instance), the listener restarts. Direct-only changes or changes after the last node-backed route restart. Keeping another node-backed route through a flip preserves connections. Adding an account always restarts. Default-node changes retain their usual restart behavior.",
		Examples:    []helpExample{{"Set one account to direct after clearing its route", "netivri account set-country {ACCOUNT} --none\nnetivri account set-provider {ACCOUNT} --none\nnetivri account set-exit {ACCOUNT} direct"}, {"Set every eligible account to route mode", "netivri account set-exit --all route"}},
		Flags:       []helpFlag{{"--all", "Apply the new exit mode to every configured account."}},
		Errors: []helpError{
			herr("ACCOUNT_NOT_FOUND", cli.ExitNotFound, "an account does not exist, or --all with no accounts"),
			herr("ACCOUNT_INVALID", cli.ExitUsage, "a login is not valid"),
			herr("NO_NODES_FOR_COUNTRY", cli.ExitNotFound, "the route mode would leave an account without stored nodes"),
			herr("CONFIG_INVALID", cli.ExitUsage, "invalid exit mode, or direct requires empty provider/country and no explicitly configured pre-proxy"),
		},
		SeeAlso: []string{"account add", "account set-country", "account set-provider", "account show"},
	},
	{
		Name:    "account set-country",
		Group:   groupAccount,
		Summary: "Change or clear the exit country of an account",
		Usage: []string{
			"netivri account set-country {ACCOUNT}[,{ACCOUNT}...] {COUNTRY}[,{COUNTRY}...]",
			"netivri account set-country --all {COUNTRY}[,{COUNTRY}...]",
			"netivri account set-country {ACCOUNT}[,{ACCOUNT}...] --none",
		},
		Description: "Sets the exit country of existing accounts, or clears it with --none. The value is one code or " +
			"several, separated by commas and in priority order (DE,NL). {ACCOUNT} is the login of an " +
			"account, for example alice; several logins are separated by commas, with no spaces, and --all means every " +
			"account.\n\n" +
			"Before anything is written, every account is checked against the stored nodes of its own subscription (of " +
			"all subscriptions when it has none), with the account's effective pre chain (account, provider or " +
			"global) applied: nodes that dial UDP behind the TCP-only chain do not count. When it would be left " +
			"without a usable node in the new country, nothing is " +
			"changed for any account and the command ends with NO_NODES_FOR_COUNTRY, naming the account. See what a " +
			"subscription offers with 'netivri sub countries'. An account whose value does not change is not checked. " +
			"A running angel applies the change within a few seconds.\n\n" +
			"With one login the result is {\"account\": ...}; with several logins or --all it is {\"accounts\": [...]}.",
		Flags: []helpFlag{
			{"--all", "Change every account instead of naming them."},
			{"--none", "Clear the country instead of setting one."},
		},
		Examples: []helpExample{
			{"Move alice to the Netherlands", "netivri account set-country alice NL"},
			{"Move alice and bob together", "netivri account set-country alice,bob DE"},
			{"Germany first, the Netherlands as the fallback", "netivri account set-country alice DE,NL"},
			{"Germany first, then any country that has a node", "netivri account set-country alice 'DE,*'"},
			{"Any country at all", "netivri account set-country alice '*'"},
			{"Move every account to Finland", "netivri account set-country --all FI"},
			{"Let alice use every country of her provider", "netivri account set-country alice --none"},
		},
		Errors: []helpError{
			herr("ACCOUNT_NOT_FOUND", cli.ExitNotFound, "an account in the list does not exist, or --all with no accounts"),
			herr("ACCOUNT_INVALID", cli.ExitUsage, "a login in the list is not valid"),
			herr("COUNTRY_INVALID", cli.ExitUsage, "the country is not an ISO 3166-1 alpha-2 code"),
			herr("NO_NODES_FOR_COUNTRY", cli.ExitNotFound, "an account would have no stored node in that country; nothing was changed"),
		},
		SeeAlso: []string{"account set-provider", "sub countries"},
	},
	{
		Name:    "account set-provider",
		Group:   groupAccount,
		Summary: "Change or clear the provider of an account",
		Usage: []string{
			"netivri account set-provider {ACCOUNT}[,{ACCOUNT}...] {SUBSCRIPTION}[,{SUBSCRIPTION}...]",
			"netivri account set-provider --all {SUBSCRIPTION}[,{SUBSCRIPTION}...]",
			"netivri account set-provider {ACCOUNT}[,{ACCOUNT}...] --none",
		},
		Description: "Binds existing accounts to a configured subscription, or to several separated by commas and in " +
			"priority order (main,backup), or clears the binding with --none. " +
			"{ACCOUNT} is the login of an account, for example alice; {SUBSCRIPTION} is the name of a subscription, for " +
			"example main (see 'netivri sub list'). Several logins are separated by commas, with no spaces, and --all " +
			"means every account.\n\n" +
			"Before anything is written, every account is checked against the stored nodes of the new subscription and " +
			"its own exit country: when it would be left without a node, nothing is changed for any account and the " +
			"command ends with NO_NODES_FOR_COUNTRY, naming the account. Refresh the lists with 'netivri sub update'. " +
			"An account whose value does not change is not checked. A running angel applies the change within a few " +
			"seconds.\n\n" +
			"With one login the result is {\"account\": ...}; with several logins or --all it is {\"accounts\": [...]}.",
		Flags: []helpFlag{
			{"--all", "Change every account instead of naming them."},
			{"--none", "Clear the provider instead of setting one."},
		},
		Examples: []helpExample{
			{"Route alice through the subscription main", "netivri account set-provider alice main"},
			{"Switch alice and bob to the subscription own", "netivri account set-provider alice,bob own"},
			{"main first, own as the fallback", "netivri account set-provider alice main,own"},
			{"Switch every account to the subscription own", "netivri account set-provider --all own"},
			{"Free alice from her provider, for example before 'sub rm'", "netivri account set-provider alice --none"},
		},
		Errors: []helpError{
			herr("ACCOUNT_NOT_FOUND", cli.ExitNotFound, "an account in the list does not exist, or --all with no accounts"),
			herr("ACCOUNT_INVALID", cli.ExitUsage, "a login in the list is not valid"),
			herr("SUB_NOT_FOUND", cli.ExitNotFound, "the subscription is not configured"),
			herr("NO_NODES_FOR_COUNTRY", cli.ExitNotFound, "an account would have no stored node on that subscription; nothing was changed"),
		},
		SeeAlso: []string{"account set-country", "sub rm"},
	},
	{
		Name:    "account set-socks5",
		Group:   groupAccount,
		Summary: "Set or inherit account proxy hops",
		Usage: []string{
			"netivri account set-socks5 {ACCOUNT}[,{ACCOUNT}...] [--pre {URL|none|inherit} ...] [--post {URL|none|inherit} ...]",
			"netivri account set-socks5 {ACCOUNT}[,{ACCOUNT}...] [--add-pre {URL} ...] [--remove-pre {INDEX} ...] [--add-post {URL} ...] [--remove-post {INDEX} ...]",
		},
		Description: "Replaces or edits complete ordered proxy candidate lists for one or more accounts (at most 16 hops per side; 16 URLs per side). Repeat --pre or --post to replace the entire side; a side not given is unchanged. The nearest configured list replaces the entire less-specific list (global, provider, account), never merges. Use none alone to clear inherited candidates; inherit alone clears the account list to use the provider list, or global list. Repeatable --add-pre / --add-post append URLs; --remove-pre / --remove-post remove one-based indexes referring to the original list. Repeating an original index rejects the entire operation without saving the list. Do not combine replacement/add/remove on the same side. Removing the last entry clears the list to inherit. Repeated none/inherit, mixing none with URLs, duplicates or invalid indexes are errors. Candidates are alternatives, not serial hops. URLs are credentials and never printed. A running angel applies changes within a few seconds.",
		Flags: []helpFlag{
			{"--pre {URL|none|inherit}", "Repeat to replace the complete pre list with up to 16 URLs; candidates are alternatives, not serial hops. none clears inherited candidates; inherit clears the account list. URLs use socks5://, http:// or https:// with a required port."},
			{"--post {URL|none|inherit}", "Repeat to replace the complete post list with up to 16 URLs; candidates are alternatives, not serial hops. none clears inherited candidates; inherit clears the account list. URLs use socks5://, http:// or https:// with a required port."},
			{"--add-pre {URL}", "Repeat to append URLs to the pre list; cannot combine with --pre or --remove-pre."},
			{"--remove-pre {INDEX}", "Repeat to remove a one-based index from the original pre list; cannot combine with --pre or --add-pre."},
			{"--add-post {URL}", "Repeat to append URLs to the post list; cannot combine with --post or --remove-post."},
			{"--remove-post {INDEX}", "Repeat to remove a one-based index from the original post list; cannot combine with --post or --add-post."},
		},
		Examples: []helpExample{
			{"Set two alternative pre proxies", "netivri account set-socks5 {ACCOUNT} --pre socks5://p.example:1080 \\\n  --pre https://b.example:443"},
			{"Set two alternative post proxies", "netivri account set-socks5 {ACCOUNT} --post http://e.example:8080 \\\n  --post socks5://x.example:1080"},
		},
		Errors: []helpError{
			herr("ACCOUNT_NOT_FOUND", cli.ExitNotFound, "an account in the list does not exist"),
			herr("USAGE", cli.ExitUsage, "requires one or more account logins and --pre and/or --post"),
		},
		SeeAlso: []string{"account add", "account show", "config", "routing"},
	},
	{
		Name:    "account set-clients",
		Group:   groupAccount,
		Summary: "Change or clear the client addresses that may use an account",
		Usage: []string{
			"netivri account set-clients {ACCOUNT}[,{ACCOUNT}...] {RULES}",
			"netivri account set-clients --all {RULES}",
			"netivri account set-clients {ACCOUNT}[,{ACCOUNT}...] --none",
		},
		Description: "Sets which client addresses may use existing accounts, or clears the restriction with --none. " +
			"The value is one comma-separated allowed-clients rule list ('netivri help config' has the full " +
			"grammar: * , loopback, exact addresses, IPv4 whole-octet masks like 192.168.1.*, CIDR). {ACCOUNT} is " +
			"the login of an account, for example alice; several logins are separated by commas, with no spaces, " +
			"and --all means every account.\n\n" +
			"The account rule only narrows what the global listen.allowed_clients already allows; a client allowed by " +
			"neither is refused before the password is verified, so an 'init' account cannot be claimed from a " +
			"disallowed address. A running angel applies the change within a few seconds.\n\n" +
			"With one login the result is {\"account\": ...}; with several logins or --all it is {\"accounts\": [...]}.",
		Flags: []helpFlag{
			{"--all", "Change every account instead of naming them."},
			{"--none", "Clear the rule instead of setting one."},
		},
		Examples: []helpExample{
			{"Only loopback clients may use alice", "netivri account set-clients alice loopback"},
			{"Restrict every account to one network", "netivri account set-clients --all '10.0.0.0/8'"},
			{"Let every client use alice again", "netivri account set-clients alice --none"},
		},
		Errors: []helpError{
			herr("ACCOUNT_NOT_FOUND", cli.ExitNotFound, "an account in the list does not exist, or --all with no accounts"),
			herr("ACCOUNT_INVALID", cli.ExitUsage, "a login in the list is not valid"),
			herr("CONFIG_INVALID", cli.ExitUsage, "the rule list is not a valid allowed-clients value"),
		},
		SeeAlso: []string{"account set-country", "account set-provider", "account set-socks5", "config"},
	},
	{
		Name:    "account rm",
		Group:   groupAccount,
		Summary: "Remove an account",
		Usage:   []string{"netivri account rm {ACCOUNT}"},
		Description: "Removes the account. It is not idempotent. A running angel applies the removal within a few " +
			"seconds and ends the account's open connections.",
		Examples: []helpExample{{"Remove alice", "netivri account rm alice"}},
		Errors:   []helpError{herr("ACCOUNT_NOT_FOUND", cli.ExitNotFound, "no account with that login")},
		SeeAlso:  []string{"account list"},
	},

	{
		Name:    "stats",
		Group:   groupDiag,
		Summary: "Show recorded node health, delay and throughput, per node or per account",
		Usage: []string{
			"netivri stats [--sub {SUBSCRIPTION}] [--country {COUNTRY}] [--node {NODE}] [--account {ACCOUNT}] [--since {DURATION}] [--by {node|country|provider|account}]",
		},
		Description: "Shows what the angel recorded about the exit nodes: the health and delay from the background " +
			"probes, the dial time and outcome of real connections, and the throughput of real traffic. It reads " +
			"{DIR}/stats.db read-only, so it works while the angel runs and after it stopped. Statistics exist " +
			"only for accounts that have a provider or an exit country. The per-node view also shows the display " +
			"name of each node, when the subscription gives one; grouped views do not.\n\n" +
			"The angel also records per account which nodes it used, the dial outcomes and the traffic " +
			"(bytes up and down). With --by account the result has one row per login; with --account the " +
			"node, country and provider rows come from that login's own samples (dials and bytes only).",
		Flags: []helpFlag{
			{"--sub {SUBSCRIPTION}", "Only the nodes of this subscription (provider)."},
			{"--country {COUNTRY}", "Only the nodes of this country."},
			{"--node {NODE}", "Only this node. A label is {PROVIDER}/{NODE_ID}, as in 'netivri node list' (sub and id)."},
			{"--since {DURATION}", "Window: 90m, 24h, 7d and so on. Default 24h, at most 365d."},
			{"--by {GROUP}", "node (default), country, provider or account. Grouped output sums counters and leaves percentiles out."},
			{"--account {ACCOUNT}", "Only this account. Works with every --by mode; with node, country and provider the rows come from the account's own samples: dials and bytes only."},
		},
		Examples: []helpExample{
			{"Every node over the last day", "netivri stats"},
			{"Compare countries", "netivri stats --by country"},
			{"Compare providers over a week", "netivri stats --by provider --since 7d"},
			{"German nodes of one subscription over the last 90 minutes", "netivri stats --sub main --country DE --since 90m"},
			{"One node", "netivri stats --node main/a1b2c3"},
			{"Traffic per account", "netivri stats --by account"},
			{"One account", "netivri stats --by account --account alice"},
		},
		Errors: []helpError{
			herr("STATS_UNAVAILABLE", cli.ExitNotFound, "no statistics database yet: nothing was recorded"),
			herr("USAGE", cli.ExitUsage, "invalid --since, --by or --country"),
		},
		SeeAlso: []string{"diag dial", "status"},
	},
	{
		Name:    "logs",
		Group:   groupDiag,
		Summary: "Show the angel log",
		Usage:   []string{"netivri logs [--follow] [--level {debug|info|warn|error}] [--since {DURATION}] [--tail {N}] [--home {DIR}]"},
		Description: "Shows what the angel wrote to {DIR}/run/netivri.log: start and stop, applied and rejected " +
			"configuration changes, subscription refreshes, storage problems and route nodes going down (with the " +
			"reason) or coming back (with the downtime, not counting the time the computer slept), each with a time and a level. Three or more nodes " +
			"going down within 10 seconds are one 'node burst' warning (an INFO line when none of them is a first-tier node of an account's route), and a node that goes down 3 times within an " +
			"hour is one 'flapping' warning, not a warning per drop, and stays flapping until a whole hour passes without a down; when 6 or more servers (at least half of those " +
			"that have answered) are down at once, as when the network fails slowly, one 'node outage' warning " +
			"says so and the down and back lines of the nodes are DEBUG until most are back; nodes that have never answered are " +
			"reported individually for the first two unique servers, then one INFO summary (with the third node's detail also at DEBUG) and DEBUG details within a 30-second window. " +
			"Twins keep their annotation and the server's chosen level (DEBUG when collapsed), without counting again. " +
			"Two labels for the same server within 10 seconds keep the annotation and follow the server's chosen level. " +
			"The repeats of nodes no " +
			"account uses are DEBUG lines, shown only with --level debug. A subscription that keeps failing to " +
			"refresh is one warning an hour, and the refresh that ends the failures says how many there were. Once a minute it also sums up what went wrong for the " +
			"connections of an account (failed dials, connections broken by their node, sites moved to another node, " +
			"nodes blocked for a site after silent connections or timeout dials, failed proxy logins, and a minute of slow answers), without sites, addresses, error texts or " +
			"passwords (only DEBUG lines name the destinations that get no answer, as host:port), and once an hour a summary per account (a WARN when at least 20 connections ended and half or more of them were broken or got no answer, INFO otherwise): connections ended, broken, closed before any data " +
			"or without an answer (with how many sites, which ports, how long they waited and which nodes they " +
			"went through), failed dials, " +
			"bytes, and how long the node took to start answering (median and 95th percentile); a summary that covers a sleep says since when and how long the computer slept instead of 'last hour'. When the computer " +
			"slept, one line says for how long, the nodes are probed at once and their failures for the next two " +
			"minutes are INFO. A failure names its kind from a fixed list: timeout, connection refused, " +
			"connection reset, dns failure, network unreachable, connection closed, handshake failed, " +
			"proxy auth failed (a hop did not take the credentials), proxy refused (a hop would not connect) or " +
			"error. For a route with a pre or post hop a failed dial also says which stage of the route it came from " +
			"(pre hop, node, post hop, or unknown hop when the error does not tell), also in the reason a node went " +
			"down. It reads the file, so it works while the angel runs and after it stopped or failed to start. Passwords, " +
			"tokens and subscription URLs are never logged.\n\n" +
			"Without --follow the result is one document with the newest entries. With --follow the command keeps " +
			"running and prints new entries as lines until Ctrl+C; with --json each line is one JSON object (NDJSON).",
		Flags: []helpFlag{
			{"--follow", "Keep running and print new entries. Waits for the log when the angel has not started yet."},
			{"--level {LEVEL}", "Only this level and above: debug, info, warn or error. Default: all."},
			{"--since {DURATION}", "Only the last period: 90m, 24h, 7d and so on, at most 365d. Default: no limit."},
			{"--tail {N}", "At most the newest N entries (default 100, 0 for all). With --follow it limits the backlog shown first."},
		},
		Examples: []helpExample{
			{"The newest entries", "netivri logs"},
			{"Problems of the last day", "netivri logs --level warn --since 24h"},
			{"Destinations that get no answer from a node (host:port, DEBUG)", "netivri logs --level debug --since 2h"},
			{"Watch the angel live", "netivri logs --follow"},
			{"Stream to a script, one JSON object per line", "netivri logs --follow --json"},
		},
		Errors: []helpError{
			herr("LOG_NOT_FOUND", cli.ExitNotFound, "the angel has not written a log yet"),
			herr("USAGE", cli.ExitUsage, "invalid --level, --since or --tail"),
		},
		Notes: []string{
			"The log is moved to netivri.log.1 when it grows past 8 MiB at the next start; 'logs' reads the current file only.",
			"A crash of the angel also writes the traceback of all goroutines to run/crash/ in the state directory; the next start keeps it as crash-{TIME}-{PID}.txt and logs one ERROR line with its name (the 10 newest are kept). A killed angel leaves no traceback, only an INFO line at the next start. When the computer booted after that angel had started, the line gives the boot time and says it ended with a restart or a power loss; otherwise it says the angel was killed, or the computer restarted or lost power (the boot time is read from the system, and Windows with Fast Startup keeps it across a shutdown).",
			"A panic inside the protocol layer of one connection does not stop the angel: that connection is closed and a WARN line says which node, what panicked and where.",
		},
		SeeAlso: []string{"status", "stats"},
	},
	{
		Name:        "diag",
		Summary:     "Measure the real connection path",
		Usage:       []string{"netivri diag dial --account {ACCOUNT} | --node {NODE} [flags]"},
		Description: "Diagnostics that measure instead of guess. Only 'dial' exists today.",
		Examples:    []helpExample{{"Where does a new connection spend its time?", "netivri diag dial --account alice"}},
		SeeAlso:     []string{"stats"},
	},
	{
		Name:    "diag dial",
		Group:   groupDiag,
		Summary: "Measure where a new connection spends its time",
		Usage:   []string{"netivri diag dial --account {ACCOUNT} | --node {NODE} [--samples {N}] [--idle {LIST|off}] [--max-nodes {N}] [--url {URL}]"},
		Description: "Takes a few samples of a new connection through a node and reports, per phase, how long it took " +
			"(dns, tcp, tls for nodes that expose it, and first_byte; p50, p90 and max) and how many attempts failed. " +
			"Then it tests whether a prepared connection survives sitting idle for 0.5 s, 1 s, 2 s and so on, and " +
			"suggests a pool TTL. Use it to see whether DNS, the node or the handshake is the slow part.\n\n" +
			"Give exactly one of --account and --node. It runs in its own process, without the angel, and sends a " +
			"few small HTTP requests through each node to the probe URL. The output contains node labels only, " +
			"never addresses.",
		Flags: []helpFlag{
			{"--account {ACCOUNT}", "Diagnose the route nodes of this account, in route order (at most --max-nodes)."},
			{"--node {NODE}", "Diagnose this one node: {PROVIDER}/{NODE_ID}, as in 'netivri stats'."},
			{"--samples {N}", "Samples per node, 1 to 20 (default 5)."},
			{"--idle {LIST}", "Idle times for the survival test: up to 10 durations such as 500ms,2s, ascending; or 'off' to skip the test. Default: a built-in ladder."},
			{"--max-nodes {N}", "At most this many route nodes of an account, 1 to 50 (default 6)."},
			{"--url {URL}", "Probe URL, http only. Default: the warm-up URL (www.gstatic.com)."},
		},
		Examples: []helpExample{
			{"The nodes that account alice would use", "netivri diag dial --account alice"},
			{"One node with more samples", "netivri diag dial --node main/a1b2c3 --samples 10"},
			{"Skip the idle test to finish sooner", "netivri diag dial --account alice --idle off"},
			{"Test idle survival at your own times", "netivri diag dial --account alice --idle 500ms,2s,8s"},
			{"Probe another http URL", "netivri diag dial --node main/a1b2c3 --url http://example.org/"},
		},
		Errors: []helpError{
			herr("ACCOUNT_NOT_FOUND", cli.ExitNotFound, "no account with that login"),
			herr("NO_ROUTE", cli.ExitNotFound, "the account has neither a provider nor an exit country"),
			herr("NODE_NOT_FOUND", cli.ExitNotFound, "no node with that label"),
			herr("DIAG_FAILED", cli.ExitNetwork, "the run could not proceed, for example an unusable stored node"),
		},
		Notes:   []string{"Failed requests are not errors: they are counted in the failures of each node."},
		SeeAlso: []string{"stats", "account add"},
	},
	{
		Name:    "doctor",
		Group:   groupDiag,
		Summary: "One-pass diagnosis of the setup, with an exit code",
		Usage:   []string{"netivri doctor [--home {DIR}]"},
		Description: "Runs every check once and prints one document on stdout: checks, each with a " +
			"name, a status (ok, warn or fail) and a detail, plus a summary count. When a check " +
			"failed, the error envelope goes to stderr and the exit code is 7, so a script can run " +
			"'netivri doctor' and branch on the exit code alone.\n\n" +
			"The checks: config (config.ktav loads and is valid), angel (an angel runs for this " +
			"state directory; fail when status reports core down; its check includes reload.last_error when present), listen (the address the running angel reports, or, when nothing " +
			"runs, whether the configured port is free; fail when its core is down), subscriptions (every configured " +
			"subscription has a stored snapshot no older than twice fetch.update_interval, skipped " +
			"when the interval is off, and every account names configured subscriptions only), one " +
			"check per account (its route has usable stored nodes; nodes that dial UDP behind an " +
			"effective pre chain, account, provider or global, do not count as in 'account show', " +
			"and UDP is named only when filtering leaves the account with no usable nodes; " +
			"with a running angel, a live node " +
			"in the first tier that has nodes; without an angel the stored nodes are counted and " +
			"the liveness part is a warn) and log (no WARN or ERROR entries in the last hour of " +
			"the angel log; reports of nodes going down (bursts and flapping nodes included) are only counted, since the account " +
			"checks cover the routes; the log is read even when the angel is down, and a missing " +
			"log file is fine).\n\n" +
			"Hop pools add checks only when there is something to report: hop state (the " +
			"hops-pre.health and hops-post.health files in the run directory are readable), hop pools " +
			"(warn when every hop of a pool is quarantined, as in the log line 'all N hops are down, " +
			"trying them anyway') and hop persistence (an info for hops whose state cannot be stored). " +
			"Hops are named by role only.\n\n" +
			"A check that cannot run is a warn with the reason, never a failure of the whole " +
			"command. No check contacts anything but the local angel and the local port; " +
			"subscription URLs, passwords and hashes are never printed.",
		Examples: []helpExample{
			{"Check the whole setup; the exit code says whether something failed", "netivri doctor"},
			{"For a script or an agent", "netivri doctor --json"},
		},
		Errors: []helpError{
			herr("DOCTOR_FAILED", cli.ExitCheckFailed, "at least one check failed; the document on stdout says which"),
		},
		Notes:   []string{"A warn means something to look at; only a fail makes the exit code 7."},
		SeeAlso: []string{"status", "stats", "diag dial", "logs"},
	},

	{
		Name:    "mcp-jack",
		Summary: "Remote control of the proxy through mcp-jack: setup guide",
		Usage:   []string{"netivri mcp-jack {status|add|import|list|rm} [arguments]"},
		Description: "With mcp-jack an agent, a script or another computer controls the running proxy: status, open " +
			"connections, the log and, by access level, closing connections, restart, stop and changes of accounts, " +
			"subscriptions, servers and settings. The server is part of the angel and off until you set it up on " +
			"this command line. It is NOT a plain MCP server: a plain MCP client cannot connect to it directly. " +
			"Every request is signed with the key of a user and every connection is encrypted; the client has to " +
			"speak mcp-jack (https://github.com/PHPCraftdream/mcp-jack): jack bridge, ssjack or an mcp-jack SDK. " +
			"These commands manage who may call the server: the users of mcp-jack.users in config.ktav.\n\n" +
			"Step 1, the server: set mcp-jack.port, choose mcp-jack.access (read, operate or configure; the tools " +
			"of each are in the notes) and let the proxy run. It listens on 127.0.0.1 unless mcp-jack.bind is set.\n\n" +
			"Step 2, a key for the client: netivri mcp-jack add {NAME} --out {FILE} --json. Keep url, audience, " +
			"server_public_key and server_kid of the answer: the client needs them. The file holds the private " +
			"key: never print it or send it over an open channel.\n\n" +
			"Step 3, the client: see the examples for Linux and macOS, for Windows and for another computer.\n\n" +
			"Step 4, check: netivri mcp-jack status shows listen, and netivri logs shows a line " +
			"mcp-jack call user={NAME} tool={TOOL} for every call.",
		Examples: []helpExample{
			{"Step 1: turn the server on and let the proxy run",
				"netivri config set mcp-jack.port 7895\n" +
					"netivri config set mcp-jack.access operate\n" +
					"netivri up\n" +
					"netivri mcp-jack status --json"},
			{"Step 2: a key in a directory only you can read",
				"mkdir -m 700 ~/netivri-agent\n" +
					"netivri mcp-jack add agent --out ~/netivri-agent/agent.credential --json"},
			{"Step 3 on Linux and macOS: install jack (needs Go) and write ~/netivri-agent/bridge.json, mode 0600, with the values of step 2; paths are absolute",
				"go install github.com/PHPCraftdream/mcp-jack/cmd/jack@v0.1.0\n" +
					"{\n" +
					"  \"version\": 1,\n" +
					"  \"endpoint\": \"{URL}\",\n" +
					"  \"aud\": \"{AUDIENCE}\",\n" +
					"  \"server_public_key\": \"{SERVER_PUBLIC_KEY}\",\n" +
					"  \"server_kid\": \"{SERVER_KID}\",\n" +
					"  \"key_file\": \"/home/{USER}/netivri-agent/agent.credential\",\n" +
					"  \"key_format\": \"credential\",\n" +
					"  \"call_timeout_ms\": 30000,\n" +
					"  \"encryption\": \"required\"\n" +
					"}"},
			{"Then give the bridge to the MCP client as a stdio server, here Claude Code; jack bridge needs a client that speaks MCP 2025-11-25",
				"claude mcp add netivri -- jack bridge --config ~/netivri-agent/bridge.json"},
			{"Step 3 on Windows, where jack bridge does not run: a person imports the key into ssjack (https://github.com/PHPCraftdream/ssjack) once, with the vault password, then starts the agent through ssjack and marks the connection",
				"ssjack jack import --server proxy --account agent --create \\\n" +
					"    --key-file agent.credential --encryption required\n" +
					"ssjack run claude"},
			{"A client on another computer: listen on a network address of this one and name it in the key",
				"netivri config set mcp-jack.bind 192.0.2.10\n" +
					"netivri mcp-jack add laptop --out laptop.credential --url http://192.0.2.10:7895/mcp-jack"},
			{"Or keep 127.0.0.1 and forward the port over SSH, run on the computer of the client",
				"ssh -L 7895:127.0.0.1:7895 {USER}@{HOST}"},
			{"Take the access away, or turn the server off",
				"netivri mcp-jack rm agent\n" +
					"netivri config set mcp-jack.port none"},
		},
		Notes: []string{
			"Tools of read: netivri_status, netivri_account_list, netivri_account_show, netivri_provider_list, " +
				"netivri_provider_countries, netivri_node_list, netivri_server_protocols, netivri_server_list, " +
				"netivri_server_show, netivri_stats, netivri_config_get, netivri_doctor, netivri_log, " +
				"netivri_log_search, netivri_connections, netivri_autostart_status.",
			"operate adds: netivri_provider_refresh, netivri_diag_dial, netivri_connection_close, " +
				"netivri_node_probe, netivri_restart.",
			"configure adds: netivri_provider_add, netivri_provider_preview, netivri_provider_set, " +
				"netivri_provider_set_hops, netivri_provider_rename, netivri_provider_remove, netivri_account_add, " +
				"netivri_account_clone, netivri_account_set_provider, netivri_account_set_country, " +
				"netivri_account_set_exit, netivri_account_set_clients, netivri_account_set_hops, " +
				"netivri_account_remove, netivri_server_add, netivri_server_update, netivri_server_rotate, " +
				"netivri_server_remove, netivri_config_set, netivri_autostart_enable, netivri_autostart_disable, " +
				"netivri_down. netivri_down needs confirm: true and " +
				"stops this server too: only netivri up on the machine brings it back.",
			"A tool takes the arguments its list shows and answers with the data of the command of the same " +
				"kind; errors are CODE: message (hint). An answer over 56 KiB is refused with TOO_LARGE: narrow it " +
				"with the arguments.",
			"Never through the server: the mcp-jack.* settings and users, client links (netivri server link) " +
				"and reading passwords or subscription URLs (they can be set, never read).",
			"If it does not work: netivri mcp-jack status says in error why the server does not listen. " +
				"encryption_required means the client does not encrypt. A refused key has to be listed by " +
				"netivri mcp-jack list, and the client has to pin server_public_key and server_kid of this state " +
				"directory. A refused Host (403): use the address exactly as in url. jack bridge wants its " +
				"configuration and key with mode 0600 in a directory with mode 0700.",
		},
		SeeAlso: []string{"mcp-jack add", "mcp-jack status", "config set", "logs"},
	},
	{
		Name:    "mcp-jack status",
		Group:   groupRemote,
		Summary: "Show the mcp-jack server, its key and its users",
		Usage:   []string{"netivri mcp-jack status"},
		Description: "The server is part of the running angel and is off until mcp-jack.port is set. Every request must be signed by a registered key and end-to-end encrypted, on this machine too, and every answer is signed by the server (mcp-jack, https://github.com/PHPCraftdream/mcp-jack); there is no other entrance, and a plain MCP client cannot connect. " +
			"mcp-jack.bind is 127.0.0.1 unless set. mcp-jack.access says what its users may do: read (default), operate (also refresh subscriptions, measure and probe nodes, close connections and restart the proxy) or configure (also change accounts, subscriptions, servers and settings and stop the proxy). " +
			"Passwords, subscription URLs and client links are never sent to a caller. The mcp-jack.* settings cannot be changed through the server itself. A change of these settings applies within a few seconds, without restarting the proxy.",
		Examples: []helpExample{
			{"Turn the server on", "netivri config set mcp-jack.port 7895"},
			{"Let its users change the settings", "netivri config set mcp-jack.access configure"},
			{"See the address and the key to pin", "netivri mcp-jack status --json"},
			{"Turn it off", "netivri config set mcp-jack.port none"},
		},
		SeeAlso: []string{"mcp-jack add", "config set", "logs"},
	},
	{
		Name:    "mcp-jack add",
		Group:   groupRemote,
		Summary: "Make a key for a new user of the mcp-jack server",
		Usage:   []string{"netivri mcp-jack add {NAME} --out {FILE} [--url {URL}]"},
		Description: "Creates a key for {NAME}, lists its public half in mcp-jack.users of config.ktav and writes one credential file with the private key, the address and the public key of the server. netivri keeps no copy of the private key: hand the file to the client over a private channel, import it there (for example 'ssjack jack import --key-file {FILE} --encryption required') and delete it. The file must not exist. " +
			"The running angel accepts the user at once.",
		Flags: []helpFlag{
			{"--out {FILE}", "File for the credential; required."},
			{"--url {URL}", "Address the client connects to. Default: this machine at mcp-jack.port. For another machine: http://{ADDRESS}:{PORT}/mcp-jack."},
		},
		Examples: []helpExample{
			{"A key for an agent on this machine", "netivri mcp-jack add agent --out agent.credential"},
			{"A key for another machine", "netivri mcp-jack add laptop --out laptop.credential --url http://192.0.2.10:7895/mcp-jack"},
		},
		Errors: []helpError{
			herr("USAGE", cli.ExitUsage, "missing --out, a bad --url, or the server is off and there is no --url"),
			herr("MCP_JACK_USER_INVALID", cli.ExitUsage, "not a valid user name"),
			herr("MCP_JACK_USER_EXISTS", cli.ExitConflict, "the name is taken"),
			herr("FILE_EXISTS", cli.ExitConflict, "the credential file already exists"),
			herr("CONFIG_INVALID", cli.ExitUsage, "config.ktav cannot be read or changed"),
		},
		SeeAlso: []string{"mcp-jack import", "mcp-jack rm", "mcp-jack status"},
	},
	{
		Name:        "mcp-jack import",
		Group:       groupRemote,
		Summary:     "Register the public key of a client",
		Usage:       []string{"netivri mcp-jack import {NAME} {--public {FILE} | --public-key {KEY}} [--url {URL}] [--enable]"},
		Description: "Lists in mcp-jack.users of config.ktav a key that the client made itself (for example with 'ssjack jack keygen' or 'jack keygen user'), so the private key never leaves it. The result names the address, the audience and the public key of the server to configure in the client. The same entry can be written into config.ktav by hand.",
		Flags: []helpFlag{
			{"--public {FILE}", "Public key file of the client; this or --public-key."},
			{"--public-key {KEY}", "The public key itself, unpadded base64url; this or --public."},
			{"--url {URL}", "Address the client connects to. Default: this machine at mcp-jack.port."},
			{"--enable", "Turn the server on if it is off, with access configure and listening where --url leads. A server that is on keeps its settings."},
		},
		Examples: []helpExample{
			{"Register a key made on the client", "netivri mcp-jack import laptop --public laptop.public.json"},
			{"Register a key given as text", "netivri mcp-jack import laptop --public-key 11qYAYKxCrfVS_7TyWQHOg7hcvPapiMlrwIaaPcHURo"},
			{"Turn the server on for it as well", "netivri mcp-jack import phone --enable --public phone.json --url http://192.0.2.10:7895/mcp-jack"},
		},
		Errors: []helpError{
			herr("USAGE", cli.ExitUsage, "not exactly one of --public and --public-key"),
			herr("MCP_JACK_KEY_INVALID", cli.ExitUsage, "not a public key of a user"),
			herr("MCP_JACK_USER_EXISTS", cli.ExitConflict, "the name or the key is already registered"),
		},
		SeeAlso: []string{"mcp-jack add", "mcp-jack status"},
	},
	{
		Name:        "mcp-jack list",
		Group:       groupRemote,
		Summary:     "List the users of the mcp-jack server",
		Usage:       []string{"netivri mcp-jack list"},
		Description: "Prints the name, the key id and the public key of every user of mcp-jack.users.",
		Examples:    []helpExample{{"Who may call the server", "netivri mcp-jack list --json"}},
		SeeAlso:     []string{"mcp-jack add", "mcp-jack rm"},
	},
	{
		Name:        "mcp-jack rm",
		Group:       groupRemote,
		Summary:     "Remove a user of the mcp-jack server",
		Usage:       []string{"netivri mcp-jack rm {NAME}"},
		Description: "Removes {NAME} from mcp-jack.users of config.ktav. The running angel refuses its next request.",
		Examples:    []helpExample{{"Take the access away", "netivri mcp-jack rm agent"}},
		Errors:      []helpError{herr("MCP_JACK_USER_NOT_FOUND", cli.ExitNotFound, "no user with this name")},
		SeeAlso:     []string{"mcp-jack list"},
	},

	{
		Name:        "config get",
		Group:       groupConfig,
		Summary:     "Show the effective global settings",
		Usage:       []string{"netivri config get [{KEY}]"},
		Description: "`config get` displays the effective settings, grouped by listen, auth, fetch, chain and mcp-jack. `auth.password` is set/not set, never the hash. `fetch.proxy` is a redacted scalar URL plus auth; chain `value`s are redacted arrays, including `[]` when unset, with an `auth` boolean. The array shape applies to singleton values too. With {KEY}, only its group is shown.",
		Examples: []helpExample{
			{"Every key, as JSON", "netivri config get --json"},
			{"Only the listen group", "netivri config get listen.port"},
			{"An empty state directory shows the defaults", "netivri config get --home {DIR}"},
		},
		Errors: []helpError{
			herr("USAGE", cli.ExitUsage, "unknown key or bad arguments"),
			herr("CONFIG_INVALID", cli.ExitUsage, "the configuration file does not load"),
		},
		SeeAlso: []string{"config set", "config", "output"},
	},
	{
		Name:        "config set",
		Group:       groupConfig,
		Summary:     "Change one global setting",
		Usage:       []string{"netivri config set {KEY} {VALUE}"},
		Description: "Changes one global setting and validates the entire candidate config before writing. The error names the key, never the value. auth.password is stored as an argon2id hash and never echoed; init stores the placeholder. none or empty clears keys that allow it. For chain.pre_socks5 / chain.post_socks5, VALUE is one URL, none or empty; edit config.ktav for ordered lists of up to 16 URLs per side. Legacy scalar Ktav URLs load as singleton lists and render back as scalars; `none/[none]` clears inherited candidates. A multi-entry global post list is a pool for the account routes that inherit it and for connections without an account (the default route and legacy auth). Account-route pool changes, including inherited global post changes, apply in place when supported, and so do global post changes while the running core routes in rule mode (account routes or a global post) before and after; the first global post of a core without routes, or removing the last, restarts the listener. A changed chain.post_socks5 conservatively reports restart_needed: true because the config key's static metadata marks it restart-needed; that flag does not describe the in-place cases.",
		Examples: []helpExample{
			{"Move the proxy port", "netivri config set listen.port 8080"},
			{"The plain password is hashed and never echoed", "netivri config set auth.password {PASSWORD}"},
			{"Clear the fetch proxy", "netivri config set fetch.proxy none"},
			{"Fetch subscriptions only through the proxy, never directly", "netivri config set fetch.mode proxy"},
		},
		Errors: []helpError{
			herr("USAGE", cli.ExitUsage, "unknown key, wrong argument count or a malformed number or boolean"),
			herr("CONFIG_INVALID", cli.ExitUsage, "the value fails validation"),
		},
		SeeAlso: []string{"config get", "config", "routing"},
	},

	{
		Name:        "version",
		Group:       groupOther,
		Summary:     "Print the version",
		Usage:       []string{"netivri version"},
		Description: "Prints the version of this binary, and the commit it was built from when the binary knows it (a build in a git checkout; '-dirty' follows it when the tree had uncommitted changes). A build that is not a release reports a dev version. The angel writes the same version and commit in the 'start' line of its log.",
		Examples:    []helpExample{{"Show the version", "netivri version"}},
	},
	{
		Name:    "help",
		Group:   groupOther,
		Summary: "Show this help",
		Usage: []string{
			"netivri help [{COMMAND} [{SUBCOMMAND}]]",
			"netivri {COMMAND} [{SUBCOMMAND}] --help",
		},
		Description: "Without a command prints the overview. With one prints its usage, flags, examples and the " +
			"errors it can return. Running 'netivri' with no arguments does the same as 'netivri help'.\n\n" +
			"Help is text for people. Add --json to get one JSON object instead, for scripts and agents.",
		Flags: []helpFlag{{"--json", "Print the help as one JSON object."}},
		Examples: []helpExample{
			{"The overview", "netivri help"},
			{"One command", "netivri help up"},
			{"A subcommand, either way", "netivri help sub add\nnetivri sub add --help"},
			{"For a script or an agent", "netivri help account add --json"},
		},
	},

	// Concept topics: not commands, but everything an operator with only
	// the binary needs in order to configure and run netivri.
	{
		Name:    "config",
		Group:   groupConcepts,
		Summary: "The config.ktav file and every key it accepts",
		Usage:   []string{"netivri help config"},
		Description: "netivri keeps its settings in config.ktav inside the state directory: the directory given by " +
			"--home {DIR}; else ./.netivri when --local is given or that directory exists in the current directory; " +
			"else $NETIVRI_HOME; else the user config directory plus /netivri (%APPDATA%\\netivri on " +
			"Windows, ~/.config/netivri on Linux, ~/Library/Application Support/netivri on macOS). A missing file " +
			"is not an error: safe defaults apply (proxy on 127.0.0.1:7890, every client address allowed, no " +
			"authentication, manual selection). Every command that changes settings writes this file; a running " +
			"angel notices and applies the change by itself within a few seconds.\n\n" +
			"The file is Ktav, a plain-text key/value format, and safe to edit by hand. Changes preserve " +
			"unrelated comments and formatting. If Ktav cannot edit the file safely, it stays unchanged and " +
			"the command fails with CONFIG_INVALID; comments inside the accounts, subscriptions or servers " +
			"list block adding an item to it, so move them above the list.\n\n" +
			"The keys: listen.bind is the address the proxy binds (default 127.0.0.1), listen.port the port " +
			"(default 7890, 1 to 65535), listen.allowed_clients which client addresses may connect (see below). " +
			"auth.login and auth.password turn proxy authentication on; either both or neither. auth.password is " +
			"either the placeholder init or an argon2id hash (it starts with $argon2id$); a plain password is " +
			"rejected. auth.allow_init_remote (default false) permits the init placeholder on a non-loopback bind. " +
			"fetch.proxy is the proxy for all outgoing subscription fetches, a socks5://, socks5h://, http:// or " +
			"https:// URL with a host. fetch.mode says how a proxy (fetch.proxy, or the provider's subscriptions.via) " +
			"is used: reserve (the default) fetches directly and takes the proxy only after the direct attempt " +
			"failed, proxy fetches only through it and never directly, direct never uses it. " +
			"fetch.update_interval is how often the angel re-fetches every " +
			"subscription: a duration from 5m to 168h, or off; the default is 1h.\n\n" +
			"subscriptions is an array of provider subscriptions, each with subscriptions.name, subscriptions.url " +
			"(a secret, never printed), an optional subscriptions.via, a per-subscription proxy with the " +
			"same rules as fetch.proxy that wins over it, and optional subscriptions.pre_socks5 and subscriptions.post_socks5 (the hops " +
			"of this provider's nodes, same values as chain.*). accounts is an array of proxy accounts: accounts.login (1 to 64 " +
			"characters of A-Za-z0-9._@-, unique, not the reserved init, not a duplicate of a non-init " +
			"auth.login), accounts.password (init or an argon2id hash), and optional accounts.provider (a " +
			"comma-separated list of subscription names in priority order), accounts.exit_country (a " +
			"comma-separated list of two-letter country codes, * allowed), accounts.exit (route by default or direct, requiring empty provider/country; direct rejects explicitly configured account pre-proxy, ignores inherited pre-proxy, and may use effective post-proxy directly) and accounts.allowed_clients (the " +
			"account's own client-address rule). servers is an array of inbound server listeners, each with " +
			"servers.name, servers.protocol (one of netivri server protocols), servers.port, servers.accounts (* or " +
			"a comma-separated list of logins), optional servers.bind (default 0.0.0.0), servers.public_host (the " +
			"host of the client links), servers.default and the protocol's own parameters as further keys; their " +
			"credentials live in server-secrets.ktav next to the file, never in it (netivri help server add). " +
			"mcp-jack is the server of the angel for remote control, which a plain MCP client cannot use: mcp-jack.port (absent or 0 keeps it off), mcp-jack.bind " +
			"(default 127.0.0.1) and mcp-jack.access (read by default, operate or configure); see netivri help mcp-jack status. " +
			"selection.node, selection.country and selection.mode (manual, " +
			"fastest or auto; " +
			"default manual) are reserved for a planned node selection: they are validated, but nothing reads " +
			"them yet.\n\n" +
			"`chain.pre_socks5` and `chain.post_socks5` are ordered candidate arrays at global, provider and account levels; `accounts.pre_socks5` and `accounts.post_socks5` are the accepted account field keys, represented per row as `accounts[].pre_socks5` and `accounts[].post_socks5`; `subscriptions[].pre_socks5` and `subscriptions[].post_socks5` configure per-subscription chains. Each side supports up to 16 candidates. Legacy scalar Ktav URLs remain singleton lists. The nearest configured list replaces the less-specific list; empty/absent inherits and `none` clears inherited candidates. Candidates are alternatives, not serial hops. Weighted health quarantines failures and probes recovery. A multi-entry global post is a pool for the account routes that inherit it and for connections without an account (the default route and legacy auth); the default route has no pre side. URLs use socks5://, http:// or https:// with required ports, and credentials are never printed.\n\n" +
			"listen.allowed_clients and accounts[].allowed_clients are a comma-separated list of rules; spaces " +
			"around a comma are ignored. The rules: * (every address), loopback (127.0.0.0/8 and ::1), an exact " +
			"IPv4 or IPv6 address, an IPv4 whole-octet mask (trailing * octets only: 192.168.1.*, 10.*; a * " +
			"anywhere else, such as 192.*.1.5, is an error - use a CIDR prefix) and a CIDR prefix (10.0.0.0/8, " +
			"fd00::/8). At most 64 rules and 1024 bytes in total. The value is checked against the client " +
			"address before any handshake, so a refused connection is closed without a reply. The global rule and " +
			"the account rule cascade: the account rule can only narrow what the global rule already allows. An " +
			"absent listen.allowed_clients means *; a value that is present but empty, including the raw-string " +
			"spelling listen.allowed_clients::, is a CONFIG_INVALID error naming the key.\n\n" +
			"The init placeholder means the first client that authenticates with that login sets the password: " +
			"the angel stores its argon2id hash in the file. init is accepted only when listen.bind is a " +
			"loopback address, unless auth.allow_init_remote is true, and a client from an address the " +
			"allowed_clients rules refuse can never claim it.\n\n" +
			"The global keys can also be read and changed from the command line: netivri config get [{KEY}] " +
			"prints the effective values and netivri config set {KEY} {VALUE} changes one of them with the " +
			"same validation (netivri help config get, netivri help config set).",
		Examples: []helpExample{
			{"A complete config.ktav; the :: marker keeps a value from being read as a number or boolean", "" +
				"listen.bind: 127.0.0.1\n" +
				"listen.port: 7890\n" +
				"auth.login:: init\n" +
				"auth.password:: init\n" +
				"auth.allow_init_remote: false\n" +
				"subscriptions: [\n" +
				"    {\n" +
				"        name: main\n" +
				"        url:: https://provider.example/sub/SECRET\n" +
				"    }\n" +
				"]\n" +
				"accounts: [\n" +
				"    {\n" +
				"        login: alice\n" +
				"        password:: init\n" +
				"        provider: main\n" +
				"        exit_country: DE\n" +
				"        pre_socks5:: socks5://pre.example:1080\n" +
				"    }\n" +
				"]\n" +
				"selection.node::\n" +
				"selection.country::\n" +
				"selection.mode: manual"},
			{"Limit the proxy to your local network", "listen.allowed_clients: loopback,192.168.1.*"},
			{"Full reference for every key", "https://github.com/PHPCraftdream/netivri/blob/main/docs/config.md"},
		},
		SeeAlso: []string{"config get", "config set", "routing", "up", "account add"},
	},
	{
		Name:    "routing",
		Group:   groupConcepts,
		Summary: "How a connection picks its exit node: tiers, fallback, sticky bindings",
		Usage:   []string{"netivri help routing"},
		Description: "An account with a provider list or an exit-country list is routed through subscription nodes, " +
			"never directly. The exit_country list gives the countries first in list order; inside a country the " +
			"providers of the account follow in their order. A tier is the nodes of one (country, provider) pair, " +
			"and a new connection goes to a node of the first tier that has one up, so a later tier is only a " +
			"fallback. There is no fallback beyond the lists: no direct connection, and no country or provider " +
			"the account does not name. An account with neither a provider nor a country uses its own pre " +
			"proxies as its nodes when it has a pre list, and otherwise the default route, which is direct until " +
			"a node is selected. Explicit exit direct bypasses the VPN; it requires empty " +
			"provider/country, rejects explicitly configured account pre-proxy and ignores inherited pre-proxy, and " +
			"may use an effective post proxy directly. It exposes this machine's address and is never an automatic " +
			"fallback. Direct accounts have no node tiers; `account show` reports effective pre_socks5 with source " +
			"`direct`, value `[\"none\"]`, and own value null. The post proxy is the hop after netivri's exit.\n\n" +
			"The pool supports at most 16 hops per side. " +
			"Each URL requires a host and port. Each ordered pre/post list is a set of alternatives per side; weighted hop health selects one live proxy per side per connection, not serial hops. Empty lists inherit; none disables a side, and status shows redacted effective lists. Three hard failures, or five soft failures without a success, quarantine a hop for 30 seconds with doubling backoff to 600 seconds; probes test recovery. A hop that does not get as far as sending the target within 3 seconds (15 for a pre hop, clamped to the time the connection has left) fails and another hop is tried; a post hop that refuses the password before the target was sent is retried on another hop. A route that chains pre hops allows 25 seconds for the outer TCP dial, and nodes behind a chain are probed with at least a 20-second timeout every third round while they answer. A route with an effective pre chain skips nodes that dial UDP (hysteria, hysteria2, tuic, shadowquic and wireguard always; mieru with transport UDP; openvpn with proto absent, udp or udp4; trusttunnel with quic true; masque except network h2; vmess with network mkcp or kcp; vless with network xhttp and HTTP/3, used only when the TLS ALPN is exactly h3, for the upload or the download transport; ss with exactly the kcptun plugin), because a chain hop is TCP-only; a mixed route keeps its TCP nodes, and the command fails with NO_NODES_FOR_COUNTRY only when no usable node remains, the message saying so and not a missing UDP capability. Host names may contain _; write international names in punycode (xn--). All-down pools still try candidates and never bypass a post proxy. Post hops bind per login and registrable site domain for 24 hours by default. Separate `{HOME}/run/hops-pre.health` and `{HOME}/run/hops-post.health` files persist lowercase 64-hex SHA-256 keys, never URLs. Logs omit URLs: quarantine/re-trip is WARN, recovery INFO, and a rate-limited all-down warning says `all N hops are down, trying them anyway`. Connections without a login share one anonymous site binding namespace. A multi-entry global post is also a pool for connections without an account (the default route and legacy auth); the default route has no pre side. See 'netivri help config' and account/provider set-socks5 topics.\n\n" +
			"A * in the country list stands for every country the list does not name, nodes of an unknown country " +
			"included, at its place in the order: DE,* tries Germany first, then everything else; * alone is any " +
			"country. Quote it in shells that expand globs (--country '*').\n\n" +
			"The binding between an account and a site is sticky: once the angel picked an exit node for the " +
			"(login, site) pair it keeps that node for later connections to the same site while the node is up, " +
			"until a node of a better tier has been up for 5 minutes, when the next connection of the site goes " +
			"back to that tier (open connections stay). The bindings survive restarts and configuration reloads: the " +
			"angel stores them in stats.db and loads them back when it starts or reloads. 'netivri help status' " +
			"describes the affinity counters.\n\n" +
			"A node that passes its probes can still never reach one destination (an address blocked on its side). " +
			"When 3 connections of an account to one site went through a node within 10 minutes, each sent data " +
			"and got nothing back, or a dial to that site timed out, after at least 5 seconds, and no connection to that site was answered through the node in " +
			"that time (data still coming back on an open one counts), while the node itself answered a probe or a dial after the attempt began and " +
			"after the first of them ended, the node is blocked for that " +
			"account and site: the site's next connection takes the next node of the route, a worse tier included, and " +
			"other sites stay where they are. A dial counts from its start, a connection from its first bytes; a successful dial is not an answer. The block lasts 30 minutes and doubles with every repeat up to 8 hours; an " +
			"answer through the node ends it at once, and a site that was answered through the node is not blocked by " +
			"a few stray dead connections. A lossy path is blocked too: when 20 or more connections to the site in 10 minutes " +
			"got no answer after at least 2 seconds (a client such as Telegram gives up after 2-3 seconds and retries) and they are at least 90 percent of those that got none or an answer at their first bytes, the " +
			"node is blocked for the site for the same time, and an answer does not lift that block (it ends with its time). Blocks are kept in memory only (a restart forgets them), and the log tells of each " +
			"one ('netivri logs', the destination itself at DEBUG). A site whose server never answers on purpose (a " +
			"long poll that is always closed first) can be moved too; it keeps working through the next node.\n\n" +
			"The angel probes the route nodes in the background. A node is marked down after 2 consecutive " +
			"failed probes or 3 consecutive failed dials to at least 2 different sites (one unreachable " +
			"destination is not the node's fault) or 10 to one site; a failed probe does not count while data has come back " +
			"through the node within the last minute. A single failed dial is returned to the client as an " +
			"error and the client retries; the connection is not moved on the spot, unless the node just went " +
			"down with that failure, in which case the angel re-binds and retries once on the node it now " +
			"selects. Once a node is down, new connections skip it and existing bindings to it re-bind to the " +
			"next up node or tier; the node comes back as soon as a probe or a dial succeeds. A down node is " +
			"probed with growing pauses: the probe interval doubles twice (base, 2x, 4x) and then caps. A fallback node that carries no traffic " +
			"is probed every 3 minutes while it answers, and a server that two providers list identically is probed once. " +
			"A node behind a proxy chain (a pre hop or a proxy standing for the node) is probed every third round while it answers, " +
			"with at least a 20-second probe and confirm timeout; a failing node keeps the usual interval, so connection failover is unchanged.\n\n" +
			"An account is created with the password placeholder init: the first client that authenticates with " +
			"that login claims it, and the angel stores the argon2id hash of the password it sent. A client from " +
			"an address the allowed_clients rules refuse is turned away before the password is checked, so a " +
			"disallowed address can never claim an init password.\n\n" +
			"The client-address rules cascade: the global listen.allowed_clients is checked first, then the " +
			"account's own allowed_clients. The account rule can only narrow what the global rule already " +
			"allows, never widen it.",
		Examples: []helpExample{
			{"The route of an account, tier by tier", "netivri account show alice"},
			{"See which destinations a node did not reach (DEBUG lines)", "netivri logs --level debug --since 2h"},
			{"Give an account providers and countries in priority order", "netivri account add alice --provider main,backup --country DE,NL"},
			{"Full reference", "https://github.com/PHPCraftdream/netivri/blob/main/docs/cli.md"},
		},
		SeeAlso: []string{"config", "account show", "account set-country", "account set-socks5", "status"},
	},
	{
		Name:    "output",
		Group:   groupConcepts,
		Summary: "The fields each command prints",
		Usage:   []string{"netivri help output"},
		Description: "Every command prints one document with schema_version, ok and data, in Ktav by default and as " +
			"one JSON object with --json; a failure prints the same shape on stderr with a stable error code. " +
			"'netivri help {COMMAND}' gives the document of one command; this topic lists the fields of the " +
			"data objects. Subscription URLs, passwords and hashes are never printed.",
		Examples: []helpExample{
			{"The document of one command, as JSON for a script", "netivri help status --json"},
			{"Full reference", "https://github.com/PHPCraftdream/netivri/blob/main/docs/cli.md"},
		},
		Notes: []string{
			"status: angel, foreground, pid, home and home_source (the state directory and how it was chosen), " +
				"listen, protocols, auth, allowed_clients, accounts[] (login, " +
				"provider, exit_country, exit, allowed_clients, and hop_pools[] when a role has several hops: role, " +
				"hop_count, active_count, quarantined_count, unpersistable_count and hops[] with id, state, trips, " +
				"next_revival_seconds), route, started_at, uptime_seconds, version, " +
				"active_accounts, activity[] (login, active, connections, upload_bytes, download_bytes - byte counts -, " +
				"providers[], countries[], nodes[] with node, name, provider, country, connections and the byte " +
				"counters), warm (alive = nodes whose last probe succeeded, total = the number of nodes, " +
				"probes = probes sent so far, probe_failures = failed probes), refresh (interval_seconds = 0 " +
				"when the refresh is off, ok, failed, last_at, last_error) and reload (count = core restarts " +
				"caused by a changed configuration, last_at, last_error), mcp-jack (only while the mcp-jack server is on: " +
				"listen, access, error), hop_pools[] (the pool of the default route, " +
				"the fields of accounts[].hop_pools, only when a global post list has several hops) and servers[] " +
				"(only while server listeners run: name, protocol, listen, accounts, connections, " +
				"dropped_clients). Timestamps are RFC3339 UTC. --full " +
				"adds the complete warm with nodes[] (name = the internal proxy name, alive, delay_ms, 0 until " +
				"a probe succeeded, label, provider, country, node_name), stats (path, dropped = samples lost " +
				"to a full write queue) and affinity (bindings = current site-to-node bindings held, rebinds = " +
				"how often a binding moved to another node because it was down, returns = how often a binding went " +
				"back to a better tier, hedges = hedge dial attempts started, hedge_wins = " +
				"dials won by the hedge attempt, restored = persisted bindings loaded at the latest core start " +
				"or reload, saved_at = RFC3339 UTC of the last successful bindings write, omitted when none). " +
				"--watch prints one frame per interval: time, active_accounts, accounts[] (login, active, " +
				"connections, up_bytes_per_s, down_bytes_per_s - bytes per second, null on the first frame) " +
				"and nodes[] (node, name, provider, country, connections, byte counters).",
			"stats: since, by, items[]. Timestamps are RFC3339 UTC (last_seen and last_ok are null when never). Percent fields run 0 to 100 with one " +
				"decimal and are null when nothing was measured: uptime_pct is successful probes over all " +
				"probes of the window, dial_ok_pct successful dials over all dials. Per node (by node): " +
				"label, name (only when the subscription gives a display name), provider, country, probes, " +
				"uptime_pct, delay_ms (avg, p50, p95 - milliseconds of probe delays), dials, dial_ok_pct, " +
				"dial_ms_avg (mean milliseconds of successful dials), throughput_kbps (p50, max - KiB/s per " +
				"throughput window), bytes (total bytes moved in the window), last_seen, last_ok. By country " +
				"or provider the group name stands under the --by key and percentiles are left out. By " +
				"account: login, bytes_up, bytes_down (byte counts), dials, dial_ok_pct, nodes (a count), countries, " +
				"providers (comma-joined).",
			"doctor: checks[] (name, status - ok, warn or fail - and detail, omitted when empty) plus " +
				"summary (the ok, warn and fail counts). Exit code 7 when a check failed.",
			"account show: login, provider, exit_country (the raw configured lists), providers and countries " +
				"(the parsed lists in priority order, * included), tiers[] and live (true when the angel " +
				"answered). tiers[]: tier (the index; a tier without nodes is marked skipped true, carries a " +
				"reason and keeps the index it would have had, so it consumes no tier number), country, " +
				"providers[], nodes[] (label, name - only when the subscription gives a display name -, " +
				"provider, country, tier, alive, delay_ms, connections). Without the angel, alive, delay_ms " +
				"and connections are null. With it, connections is the live connection count when the angel tracks the " +
				"account (0 for an idle node) and null when it does not track it; alive and delay_ms are null unless " +
				"the angel's warm-up list contains the node's label.",
			"logs: entries[] (time - RFC3339 UTC -, level, message), oldest first. With --follow the output " +
				"is a stream: log lines, or with --json one object per line (time, level, message).",
			"sub list: subscriptions[] (name, host - of the URL; the URL itself is never printed -, via_set " +
				"(a via proxy is set), pre_socks5 and post_socks5 (always-present redacted arrays, including [] when unset and [\"none\"] when disabled), nodes (a count, null until the first fetch), fetched_at (RFC3339 UTC, " +
				"null until the first fetch), quota). quota is null when the provider sent no " +
				"subscription-userinfo header; otherwise used (upload + download, bytes), total (bytes, null " +
				"when the provider gives none) and expire (RFC3339 UTC, null when the provider gives none).",
			"config get: data.groups, the display values grouped as listen, auth, fetch and chain; " +
				"auth.password is set or not set, never the stored hash; chain values are redacted arrays, including [] when unset, with auth metadata.",
			"config set: key, changed and restart_needed.",
			"node list: nodes[] (id, name - the node name as the provider gave it -, type, server, port, country (read " +
				"from the node name, a hint), sub) and count.",
		},
		SeeAlso: []string{"status", "stats", "account show", "sub list", "node list", "logs", "doctor"},
	},
}

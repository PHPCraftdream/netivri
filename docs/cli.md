# CLI contract

This document is the contract between `netivri` and its callers (humans,
scripts, AI agents). Breaking changes bump `schema_version` (1 in this
release); while the version is 0.x every change of the contract is also listed
in the changelog.

## Global flags

| Flag | Meaning |
|---|---|
| `--json` | Write results and errors as JSON instead of Ktav, the default (see [Output](#output)). Env: `NETIVRI_OUTPUT=json`. |
| `--home {DIR}` | State directory. Default: a `.netivri` directory in the current directory if there is one, else `$NETIVRI_HOME`, else the user config directory (`%APPDATA%\netivri` on Windows, `$XDG_CONFIG_HOME/netivri` or `~/.config/netivri` on Linux, `~/Library/Application Support/netivri` on macOS). See [Separate state directories](#separate-state-directories). |
| `--local` | Use `./.netivri` in the current directory as the state directory, creating it. Cannot be combined with `--home`. |
| `--quiet` | Accepted for compatibility; changes nothing today. |
| `--no-color` | Accepted for compatibility; command output has no color. The interactive shell does not accept it and honors `NO_COLOR` instead. |
| `-h`, `--help` | Help for the command; see [`help`](#help). |
| `-i`, `--interactive[={BOOL}]` | Open the interactive terminal shell (also `sub -i`, `account -i`, `server -i`); requires terminal stdin and stdout and cannot be combined with JSON output. `=true` enables, `=false` disables. |

Commands never prompt and never ask for a confirmation. The explicit exception is the interactive terminal shell,
which handles interaction locally and does not change command behavior.

## Interactive shell

`-i` and `--interactive` enable the interactive terminal shell; the flag may appear before or after the supported command and the last encountered value wins. `-i=true` and `--interactive=true` enable it; `-i=false` and `--interactive=false` disable it. Invalid boolean values are `USAGE` errors. The global scan stops at `--`; flags after it are not scanned. With interactive mode disabled, ordinary command and help behavior is preserved.

Supported entry points are `netivri -i` (starts at Accounts), `netivri sub -i` (starts at Providers), `netivri account -i` (starts at Accounts), and `netivri server -i` (starts at Servers). `--home {DIR}` and `--local` use normal state-directory resolution. The shell requires terminal stdin and stdout; otherwise it returns `NOT_A_TERMINAL` (exit 2), with a hint listing all entry points. Interactive mode rejects `--json` and `NETIVRI_OUTPUT=json` with `USAGE` (exit 2). `--quiet` and `--no-color` are not accepted. Unsupported entry commands such as `status -i`, nested subcommands such as `sub add -i`, positional arguments, and arguments after a bare `--` are `USAGE` errors. Invalid `--home`/`--local` combinations or missing home values are also `USAGE` errors; all interactive usage errors carry the entry-point hint. `NO_COLOR` requests Bubble Tea's ASCII color profile.

The frame tab order is Providers, Accounts, Servers, Service, Logs, Stats, Settings. The layout is fixed: a one-line header (a running angel supplies its listen address, uptime, and version; when stopped, the header shows stopped status and the CLI version fallback), a one-line tab bar, the body, and one-line toast and hint lines that never wrap. From 100 columns the body is two panes: the list on the left and the card of the selected item on the right; below 100 columns it is a single pane that drills down (Enter opens the card as its own screen, Esc goes back, a breadcrumb names the path); below 60x16 only a centred "enlarge the window" line is drawn.

Keys: Up/Down move over rows and card lines, Tab/Shift-Tab move between the list and the card, Left/Right switch tabs, Enter opens or activates, Esc goes back one level, `?` opens the key help, `q` quits. Every list ends with a selectable `+ Add` line (`a` jumps to it), an empty list shows what it is with that line focused, and `/` opens an in-pane filter: typing narrows the rows, Esc clears it, Enter keeps it and selects the first match. The mouse clicks tabs, rows, field and action lines and buttons and scrolls with the wheel. Editing a field and every wizard step is one prompt dialog with a hint above the input and an error under it, with Save/Cancel buttons; adding is a walk of such steps with Back/Next and a final review step. Secrets are masked everywhere: the shell never prints a secret except the explicit, warned `Show client link` reveal on the Servers screen.

### Providers

The list shows Name, Nodes and State. `a` adds (wizard: name, subscription URL — a masked secret — optional via proxy, a preview of the countries the subscription offers — the same fetch as `sub countries --url` with the same figures (nodes, countries with their node counts, nodes with no country), a busy state while it runs and Esc to cancel it; a failed preview does not block the add —, then the fetch with a cancel). The Accounts and Providers card shows pre/post list state without URLs; the picker replaces a list, appends or removes a candidate, inherits or clears with `none`, without reordering. Each side accepts up to 16 candidates, and entries are alternatives rather than serial hops. Changes are account/provider route pools; the global no-account post remains scalar-only. URL prompts are masked. Each action applies to the provider selected when activated, even if the selection changes before it completes. Enter on Subscription or Via opens its edit prompt, and the Name is renamed via Rename... action. Actions: Refresh now (`r`), Refresh all (`R`), Countries... (`c`; a multi-choice picker of the provider's countries with node counts, Space toggles, Enter applies the selection), Rename... (renaming updates the accounts that use the provider and moves the stored snapshot before saving the config; a snapshot failure changes nothing and a config failure leaves the old config and old snapshot), Remove... (`d`; the confirmation names the dependent accounts), Nodes... (`n`; a read-only dialog of the provider's stored nodes, one row per node with its label, country and name — `/` filters by text, `c` cycles the country filter over all and the countries present, Esc closes; no addresses, ports or credentials are shown; disabled while the provider has no stored snapshot) and Diagnose... (`g`; the dial diagnostics of `netivri diag dial --node` for one node of the provider, through the same operation: a prompt picks the node from the provider's stored labels and an optional one asks for the samples count (default 5, 1..20), the run happens in the background with a busy state Esc cancels, and the result dialog shows per phase (dns, tcp, tls, first_byte) p50/p90/max in ms with the sample count plus the failure counts — the idle survival test is not run, as with `--idle off`; errors are shown by message and hint only, Esc closes the result).

### Accounts

The list shows Login, Provider and Exit, plus a mark column: Space or `m` marks or unmarks the selected account, `A` marks all, `M` clears all marks; marks survive reloads and are dropped for accounts that disappear. `a` adds (wizard: login, provider, countries, exit, allowed clients, optional hops). The card shows Provider, Countries, Exit, Allowed clients, Pre-hop and Post-hop (list state is shown without proxy addresses; Enter on either opens an operation picker to replace the list, add an entry, remove an entry by its original position, inherit or disable; URL prompts are masked, and list order is not changed) and the Password state (`set` or `waiting for the first login`). Actions: Route... (`v`; a read-only dialog with the route of `netivri account show`: for every tier the country, the providers in priority order and their nodes with label and country — while the angel runs also the live state `up`/`down`/`not probed`, the connection count of every node and the total fallback connections; with the angel stopped it says so in one line and shows the configured route only; Esc closes), Apply to marked... (`b`; disabled while nothing is marked: a picker of provider, countries, exit, allowed clients, pre-hop and post-hop, then the same value prompt as the single edit — `any` or `none` clears providers and countries, `none` clears clients, `none` cancels an inherited hop and `inherit` clears the account's own, an empty answer leaves hops unchanged —, a confirmation naming how many marked accounts change, and then the same shared operation as the comma lists and `--all` of `account set-country`, `account set-provider`, `account set-clients`, `account set-exit` and `account set-socks5`; one invalid account or value changes nothing and is reported by message and hint), Clear pre-hop (`P`) and Clear post-hop (`O`, disabled when the account has no such hop), Clone... (`c`; the copy gets the provider, countries, exit and clients of the source and a fresh placeholder password — the first client that authenticates sets it; the password is never copied), Remove (`d`). Passwords are never displayed or set by the shell.

### Servers

Full management in the shell. The list shows Name, Protocol, Port and State. `a` adds: a wizard driven by the chosen protocol's parameter schema — protocol choice (with a sentence and the transport per protocol), then one prompt per parameter with the default pre-filled and explained, a port step that shows a port-conflict error inline — followed by a review step, creation and a result screen with `[ Show client link ]`, the explicit, warned reveal of the client credential. The card shows Bind, Port, Accounts and the protocol's own parameters, with secrets masked. Actions: Show client link..., Rotate keys... and Remove... (the confirmation says which clients stop working). The state comes from the running angel (`running`, `not applied`, `angel stopped`); with the angel stopped edits are saved and applied when it starts.

### Service

The angel and its checks, the shell side of `up`, `down`, `status`, `doctor` and `autostart` (the same operations, not copies). The list has three rows: Angel, Checks and Accounts. The Angel card shows the state, listen address, process id, uptime and version of the running angel and the state of autostart (re-read every 3 seconds, including while another tab is selected) and the actions Start (`s`), Stop... (`x`), Restart... (`t`) and Turn autostart on/off (`a`); Stop and Restart ask first and the confirmation names the open connections that will drop, Cancel is the default. Start of a running angel and Stop of a stopped one only say so; Restart of a stopped angel just starts it. The Checks card runs the checks of `netivri doctor` on demand (`c`) and lists each with its status and, for warnings and failures, the detail. The Accounts card shows the live activity of every account (connections and bytes, as in `status`). Under an account whose route has a pool of several hops, one line per pool shows it compactly, for example `post 3 hops: 2 up, 1 down` (a hop being probed counts as down). Errors are shown by message and hint only.

### Logs

The tail of the angel log, the shell side of `netivri logs` (the same reader, not a copy). The list shows one line per entry with time, level and message, oldest first, the newest 200 lines by default (`n` asks for the number, `0` for all); long messages are cut off, never wrapped. Follow is on (`f` toggles): new lines appear as the angel writes them, including while another tab is selected, and the view stays at the bottom; scrolling up (Up, PgUp, Home or the wheel) reads in the past and turns follow off, `f` or End returns to the live tail. `l` cycles the level filter (debug, info, warn, error — the level and above; the current level is in the list and card titles), `/` opens the in-pane search (matching lines only, `q` and `?` are literal search text, Esc clears it), and `s` asks for a since window (`30m`, `2h`, `7d`; empty shows everything) in a one-line prompt like the other screens. Errors are shown by message and hint only.

### Stats

The recorded statistics of `netivri stats` (the same shared operation, not a copy), read-only. The list shows the rows of the command — per node: Node, Name, Probes, Uptime %, Delay (p50/95) and Bytes; per account: Login, Dials, Dial OK %, Nodes, Down and Up — and the card of the selected row shows every figure, formatted like the command. The card also carries the controls: Since (`since`; a one-line prompt for a duration such as 1h, 24h or 7d, pre-filled with the current window; an empty answer resets it to 24h and an invalid one is shown under the input), Subscription, Country (two letters), Node and Account (each a one-line prompt, pre-filled; an empty answer clears the filter), Group by (`by`, `b`; toggles node/account) and Reload (`r`). If grouping, filter or reload requests overlap, older results are discarded so only the latest request takes effect. Without a database yet the empty state explains that statistics appear after the angel has run for a while and names the store, `{DIR}/stats.db`. Nothing is editable here and no secret is ever shown.

### Settings

The four groups of `config.ktav` (Listen, Auth, Fetch, Chain) in one
list; the card shows the group's keys as field lines. Enter opens a
one-line prompt: a text prompt for most keys, a number prompt for the
port, a yes/no choice for the boolean, and a masked prompt for
`auth.password` and the proxy URLs. Values with credentials are only
ever shown as `set`/`not set` or `scheme://host:port`, never in full. An
invalid answer stays in the prompt with the error by message and hint. A
saved change that needs an angel restart says so in the toast; the shell
never restarts the angel itself. The same operations as `config get` /
`config set` run underneath.

See [`design/tui.md`](design/tui.md) for the frame, forms, and implementation details.

## Commands

```
netivri sub add {URL} [--name {NAME}] [--via {PROXY}] [--pre-socks5 {URL|none} ...] [--post-socks5 {URL|none} ...]
                                          add a subscription (idempotent by URL)
netivri sub set-socks5 {SUBSCRIPTION} [--pre {URL|none|inherit} ...] [--post {URL|none|inherit} ...] [--add-pre {URL} ...] [--remove-pre {INDEX} ...] [--add-post {URL} ...] [--remove-post {INDEX} ...]
netivri sub rename {OLD} {NEW}
netivri sub set {SUBSCRIPTION} [--url {URL}] [--via {PROXY|none}]
netivri sub list
netivri sub update [{SUBSCRIPTION} | --all]   re-fetch
netivri sub rm {SUBSCRIPTION}
netivri sub countries [{SUBSCRIPTION} | --url {URL} [--via {PROXY}]]

netivri node list [--sub {SUBSCRIPTION}] [--country {COUNTRY}] [--alive]
netivri node test [{NODE} | --all] [--exit] [--timeout {DURATION}]   (planned)

netivri account add {ACCOUNT} [--exit {route|direct}]
netivri account add {ACCOUNT} [--provider {SUBSCRIPTION}[,...]] [--country {COUNTRY}[,...]]
netivri account add {ACCOUNT} [--clients {RULES}] [--pre-socks5 {URL|none} ...] [--post-socks5 {URL|none} ...]
netivri account add {ACCOUNT} [--password {PASSWORD}|init]
netivri account clone {SOURCE} {ACCOUNT} [--exit {route|direct}] [--password {PASSWORD}|init]
netivri account clone {SOURCE} {ACCOUNT} [--provider {SUBSCRIPTION}[,...]] [--country {COUNTRY}[,...]] [--clients {RULES}]
netivri account list
netivri account show {ACCOUNT}
netivri account set-exit {ACCOUNT}[,{ACCOUNT}...] {route|direct} | --all {route|direct}
netivri account set-country {ACCOUNT}[,{ACCOUNT}...] {COUNTRY}[,{COUNTRY}...] | --all {COUNTRY}[,{COUNTRY}...]
netivri account set-country {ACCOUNT}[,{ACCOUNT}...] --none | --all --none
netivri account set-provider {ACCOUNT}[,{ACCOUNT}...] {SUBSCRIPTION}[,{SUBSCRIPTION}...] | --all {SUBSCRIPTION}[,{SUBSCRIPTION}...]
netivri account set-provider {ACCOUNT}[,{ACCOUNT}...] --none | --all --none
netivri account set-clients {ACCOUNT}[,{ACCOUNT}...] {RULES} | --all {RULES}
netivri account set-socks5 {ACCOUNT}[,{ACCOUNT}...] [--pre {URL|none|inherit} ...] [--post {URL|none|inherit} ...] [--add-pre {URL} ...] [--remove-pre {INDEX} ...] [--add-post {URL} ...] [--remove-post {INDEX} ...]
netivri account set-clients {ACCOUNT}[,{ACCOUNT}...] --none
netivri account rm {ACCOUNT}

netivri stats [--sub {SUBSCRIPTION}] [--country {COUNTRY}] [--node {NODE}] [--since {DURATION}] [--by {node|country|provider|account}] [--account {ACCOUNT}]

netivri diag dial --account {ACCOUNT} | --node {NODE} [--samples {N}] [--idle {LIST|off}] [--max-nodes {N}] [--url {URL}]

netivri server protocols [--json]
netivri server add --protocol {PROTOCOL} --account {ACCOUNT|*} --port {PORT} [--name {NAME}] [--bind {ADDR}] [--public-host {HOST}] [--default] [--param {KEY=VALUE} ...] [--json]
netivri server update {NAME} [--public-host {HOST}] [--bind {ADDR}] [--port {PORT}] [--account {ACCOUNT|*}] [--param {KEY=VALUE} ...] [--json]
netivri server list [--json]
netivri server show {NAME} [--json]
netivri server link {NAME} [--account {ACCOUNT}] [--host {HOST}] [--format {uri|mihomo}] [--qr] [--json]
netivri server rotate {NAME} [--account {ACCOUNT}] [--json]
netivri server remove {NAME} [--json]

netivri config get [{KEY}]                show the global settings (config.ktav values)
netivri config set {KEY} {VALUE}          change one global setting

netivri mcp-jack status                   the mcp-jack server
netivri mcp-jack add {NAME} --out {FILE} [--url {URL}]
netivri mcp-jack import {NAME} --public {FILE} [--url {URL}]
netivri mcp-jack list
netivri mcp-jack rm {NAME}

netivri use {NODE}                        (planned)
netivri use --country {COUNTRY} [--fastest | --auto]
netivri use --fastest | --auto            --auto keeps re-selecting by latency

netivri up [--foreground] [--port {PORT}] [--bind {ADDR}] [--home {DIR} | --local]
netivri down
netivri restart [--port {PORT}] [--bind {ADDR}] [--home {DIR} | --local]
netivri wake [--new-network]              the device woke or changed its network
netivri status [--full] [--watch] [--interval {DURATION}]

netivri logs [--follow] [--level {debug|info|warn|error}] [--since {DURATION}] [--tail {N}]
netivri doctor
netivri schema                            this contract as JSON (planned)
netivri version
netivri help [{COMMAND} [{SUBCOMMAND}]]   also: netivri, netivri {COMMAND} --help
```

Placeholders are written in curly braces, here and in the help of the
program. `{ACCOUNT}` is the login of an account (`alice`) and `{SUBSCRIPTION}`
the name of a subscription (`main`). `{NODE}` is a node id (stable hash) or an
exact node name. `{COUNTRY}` is an ISO 3166-1 alpha-2 country code (`DE`, `NL`,
`FI`). `{RULES}` is an allowed-clients rule list (`loopback`, `10.0.0.0/8`,
`*`; see `netivri help config`). Commands marked (planned) are described here
but not implemented yet. `{URL}`, `{PROXY}`, `{DIR}`, `{ADDR}`, `{PORT}`, `{N}`, `{DURATION}` and
`{LIST}` stand for a value of the kind they name. Brackets mean optional, a
bar means one of, and `{a|b}` is a choice written out.

## Output

Every result and every error is one document with the same keys, in one of two
formats. The default is [Ktav](https://github.com/ktav-lang), the format of the
configuration file; `--json` (after the command, before a bare `--`)
or the environment variable `NETIVRI_OUTPUT=json` selects JSON instead. The
format changes how the document is written, never what is in it, and the
examples in this document are written in JSON.

Success: one document on stdout.

```ktav
schema_version: 1
ok: true
data: {
    version: 0.1.0
}
```

```json
{"schema_version": 1, "ok": true, "data": { ... }}
```

Failure: one document on stderr, non-zero exit code.

```ktav
schema_version: 1
ok: false
error: {
    code: FETCH_HTTP_STATUS
    hint: the subscription server rejected the request
    message: unexpected HTTP status 403
}
```

```json
{"schema_version": 1, "ok": false,
 "error": {"code": "FETCH_HTTP_STATUS", "message": "unexpected HTTP status 403", "hint": "the subscription server rejected the request"}}
```

The unreleased SOCKS5-chain output changes its JSON value shape: pre/post chain
`value` fields, including account `own`, are redacted arrays, even for a single
URL. This is an intentional breaking contract change; `schema_version` remains
1 as directed. Ktav scalar strings for these fields remain the backward-compatible
singleton representation on disk; list values use Ktav arrays.

A Ktav document starts with `schema_version` and `ok`, then holds `data` or
`error`; the keys inside are sorted. Values keep their types (numbers,
booleans, `null`, lists) and a text that looks like a number, such as a login
`123456`, is written with the raw marker (`login:: 123456`), so a Ktav reader
gets the same values a JSON reader would. Scripts and agents that parse the
output should ask for JSON, with `--json` or with `NETIVRI_OUTPUT=json` set
once. If the Ktav renderer ever fails, the document is written as JSON instead,
so that an error is never lost.

Subscription URLs are credentials and are never printed: not on stdout,
not on stderr, not in error messages. The same holds for `--via` proxies.

`netivri logs --follow` and `netivri status --watch` are the streaming commands;
with `--json` they print one JSON object per line (NDJSON) instead of frames
or log lines. `status --watch` includes the optional `servers` array on each
frame when listeners are running; see [`status`](#status).

### `help`

```
netivri help [{COMMAND} [{SUBCOMMAND}]] [--json]
netivri [{COMMAND} [{SUBCOMMAND}]] --help [--json]
```

Every way to ask for help prints it to stdout and exits 0, and no command is
run: no arguments at all, `help`, `-h`, `--help` or `-help` in the first
position, and a help flag anywhere after a command (`netivri sub add --help`).
After a bare `--` a help flag is an ordinary argument. `netivri help` shows
the overview: the quick start, the commands by group, the global flags, the
output contract, the exit codes and the commands that are described here but
not implemented yet. `netivri help sub add` (or `netivri sub add --help`)
shows one command: usage, description, flags, examples with comments, the
errors it can return with their exit codes, and related commands. A command
with subcommands (`sub`, `node`, `account`, `diag`) lists them.

Besides commands, `netivri help` has four concept topics, listed in the
overview under the group "Concepts" and available as `netivri help
{interactive|config|routing|output}` and with `--json`: `interactive` (the
screens and keys of the shell), `config` (the `config.ktav`
file, where it lives and every key it accepts), `routing` (route tiers,
the `*` country, sticky bindings, the `init` claim and the
`allowed_clients` cascade) and `output` (the fields each command prints).

Help is text for people unless `--json` is given, whatever `NETIVRI_OUTPUT`
says, so `netivri help | less` works. The text is ASCII only and not part of
the contract; the JSON is.

```json
{"kind": "overview", "summary": "...", "description": "...", "usage": ["..."],
 "quick_start": ["..."], "planned": ["use", "node test", "schema"],
 "commands": [{"name": "up", "group": "Proxy service", "summary": "...", "usage": ["..."]}],
 "global_flags": [{"name": "--home {DIR}", "meaning": "..."}],
 "exit_codes": [{"code": 0, "meaning": "success"}]}
{"kind": "topic", "name": "sub add", "group": "Subscriptions and nodes", "summary": "...",
 "usage": ["..."], "description": "...",
 "flags": [{"name": "--name {NAME}", "meaning": "..."}],
 "examples": [{"comment": "...", "command": "..."}],
 "errors": [{"code": "SUB_EXISTS_NAME", "exit": 6, "meaning": "..."}],
 "notes": ["..."], "see_also": ["sub countries"],
 "subcommands": [{"name": "sub add", "summary": "...", "usage": ["..."]}]}
```

These are the `data.help` values for the overview and for a topic;
`subcommands` appears only for a command that has some, and `group`, `flags`,
`notes` and `see_also` only when set.

An unknown topic (`netivri help nope`) and an unknown flag after `help` are
`USAGE` errors (exit 2) with the hint `run: netivri help`; so is an unknown
command (`netivri frobnicate`). A command that is described in this document
but not implemented yet (`use`, `node test`, `schema`) is an unknown command.

### `sub countries`

Lists the exit countries of a provider or of a subscription URL. Three
forms; the URL is never printed.

- `sub countries {SUBSCRIPTION}`: the stored snapshot, no network.
- `sub countries`: every configured provider (config order) plus `countries`,
  the summed union of their stored snapshots.
- `sub countries --url {URL} [--via {PROXY}]`: fetches the same way as
  `sub add` (`--via`, else `fetch.proxy`, used as `fetch.mode` says: by default
  directly first with the proxy as the reserve), parses and prints, but stores nothing and touches no config. Fetch and
  parse failures use the `FETCH_*` / `SUBSCRIPTION_*` codes of `sub add`.
  `--url` together with a {SUBSCRIPTION}, `--via` without `--url` and an empty
  `--url` are usage errors.

A configured provider without a stored snapshot is reported with null
fields (like `sub list`); a corrupt snapshot is `SUB_SNAPSHOT_INVALID`.

```json
{"provider": "main", "nodes": 24, "countries": [{"code": "DE", "nodes": 12}, {"code": "NL", "nodes": 8}], "unknown": 4}
{"providers": [{"name": "main", "nodes": 24, "countries": [{"code": "DE", "nodes": 12}], "unknown": 0},
               {"name": "alt", "nodes": null, "countries": null, "unknown": null}],
 "countries": [{"code": "DE", "nodes": 12}]}
{"nodes": 3, "countries": [{"code": "DE", "nodes": 2}, {"code": "NL", "nodes": 1}], "unknown": 0}
```

These are the `data` values for the {SUBSCRIPTION} form, the no-argument form and the
`--url` form.

### `stats`

The recorded health, delay and throughput of the exit nodes
(design: [design/node-stats.md](design/node-stats.md)). While `up` serves
accounts that have a provider or an exit country, it records into
`{HOME}/stats.db`: the background probes of the nodes, the dial time and
outcome of every real connection, and the throughput of real traffic (bytes
moved per 5-second window; there are no synthetic speed tests). `stats` reads
that database read-only, so it works while the angel runs and after it
stopped.

| Flag | Meaning |
|---|---|
| `--sub {SUBSCRIPTION}` | Only the nodes of this subscription (provider). |
| `--country {COUNTRY}` | Only the nodes of this country. |
| `--node {NODE}` | Only this node. A label is `{PROVIDER}/{NODE_ID}`, like the `sub` and `id` of `node list`. |
| `--since D` | Window: `90m`, `24h`, `7d`, ... (default `24h`, at most `365d`). |
| `--by G` | `node` (default), `country`, `provider` or `account`. |
| `--account {ACCOUNT}` | Only this account. Works with every `--by` mode. |

```json
{"since": "24h0m0s", "by": "node", "items": [
  {"label": "main/a1b2c3", "name": "Germany 1", "provider": "main", "country": "DE",
   "probes": 120, "uptime_pct": 99.2,
   "delay_ms": {"avg": 84, "p50": 80, "p95": 140},
   "dials": 340, "dial_ok_pct": 99.1, "dial_ms_avg": 96,
   "throughput_kbps": {"p50": 1200, "max": 8400},
   "bytes": 123456789,
   "last_seen": "2026-10-20T10:00:00Z", "last_ok": "2026-10-20T10:00:00Z"}]}
```

`name` is the display name the subscription gives the node (cleaned of control
characters, at most 64 characters), present only when there is one; the grouped
views (`--by country`, `--by provider`, `--by account`) have no names.
`uptime_pct` is the share of successful probes and `dial_ok_pct` the share of
successful dials of real connections; both are `null` without samples.
`last_seen` and `last_ok` (RFC3339 UTC) are `null` when there was none.
`delay_ms` covers successful probes, `dial_ms_avg` successful dials, and
`throughput_kbps` the per-window rates in KiB/s. Windows longer than the raw
retention (7 days) are answered from hourly summaries: percentiles and
throughput are then `0`.

With `--by country` or `--by provider` each item is one group (`country`,
with `unknown` for nodes without one, or `provider`) with the number of
`nodes`, summed counters and averages weighted by the number of successful
samples; percentiles do not merge and are left out, `throughput_kbps` carries
only `max`. Items are sorted by label or group name.

With `--by account` each item is one login (the authenticated user of the
connection). Per account the store records the dials of real connections
per node with outcome and duration, and the throughput of real traffic as
bytes up and down per 5-second window, attributed by the login and the node
it used; the same 16 KiB window threshold as for node throughput applies.
Each item has `login`, `bytes_up`, `bytes_down`, `dials`, `dial_ok_pct`,
`nodes` (distinct node count), `countries` and `providers` (comma-joined
sorted lists). Items are sorted by login. `dial_ok_pct` is `null` without
dials; `countries` and `providers` are empty strings when unknown.
`--account` selects one login; with `--by account` the other node filters
(`--sub`, `--country`, `--node`) restrict the account rows to samples on
matching nodes. With `--by node`, `--by country` or `--by provider` the rows
are computed from the account samples of that login only and are a documented
subset: dials, `dial_ok_pct`, `dial_ms_avg`, bytes (up plus down combined)
and the nodes; `probes`, `uptime_pct`, `delay_ms` and `throughput_kbps` are
`0` or null because account samples carry no probes or rates. A database
created before this version (schema v1) has no account data.

```json
{"since": "24h0m0s", "by": "account", "items": [
  {"login": "alice", "bytes_up": 123456789, "bytes_down": 987654321,
   "dials": 340, "dial_ok_pct": 99.1, "nodes": 2,
   "countries": "DE", "providers": "main"}]}
```

When no database exists yet: `STATS_UNAVAILABLE`, exit 5. Invalid `--since`,
`--by` or `--country`: usage error, exit 2.

### `server`

The server command contract and operational behavior are documented in [`servers/cli.md`](servers/cli.md), including every subcommand, command-specific flags, secret handling, server account routing, client allowlists, and UDP listener lifecycle. Server protocol rows and transport distinctions are in the [server protocol index](servers/README.md). All seven subcommands are implemented: `protocols`, `add`, `list`, `show`, `link`, `rotate`, and `remove`; they accept the global `--home {DIR}` or `--local` state-directory options and `--json` output.

Server connection filtering requires the global and (when present) account `allowed_clients` policies to allow the peer. Account allowlist-only changes are applied hot to server policy without restarting listeners; existing connections survive. This covers mixed authentication and server endpoints, including when no account route is configured. Changing global policy, account credentials/membership, bind, port, or server definition requires listener restart/reconfiguration. A failed core replacement can leave the angel alive and retrying the last good configuration; see [configuration](config.md#server-listeners).

`SERVER_NOT_FOUND` (exit 5) means the requested server is not configured; `SERVER_EXISTS` (exit 6) means the server name is already configured. `SERVER_PORT_AMBIGUOUS` identifies an ambiguous eligible shared-port classification (including reused raw trial credentials); `PORT_IN_USE` identifies a same-transport conflict that is not eligible to share.

TLS-family, Shadowsocks 2022 (three ciphers) and VMess AEAD (alterId 0) may share with one another. Legacy Shadowsocks AEAD, Snell, Sudoku, Mieru and UDP are exclusive. Shared Shadowsocks requires one PSK, listener and account. VMess supports at most 1024 users. Raw PSKs and VMess UUIDs must be distinct across a group. A group allows up to 16 trial members; reused secrets or a trial default fail with `SERVER_PORT_AMBIGUOUS` (exit 6) and a safe hint. Existing TLS SNI/ALPN and default behavior is unchanged.

Trials are precomputed per lease; timestamps are 28 seconds for Shadowsocks 2022 and 118 seconds for VMess. Replay filters are bounded per endpoint with TTLs of 60 and 240 seconds. Buffers are capped at 64 KiB if TLS is eligible, otherwise 4 KiB; deadline 3 seconds. Do not decide from the first two bytes: `0x16 0x03` can collide with encrypted protocol data. Rejections silently drain without writing or closing first, until peer close or randomized 30–90 second idle. Concurrent drains/bytes and pending trials per endpoint/source are capped; resource limits can force closure. `status` exposes `slow_first_byte`, `replayed` and `ambiguous` counters when a local angel is available; zero values are omitted. `list`/`show` include live counters when available, otherwise configuration only. `doctor` reports safe aggregate counter summaries. Stage 3 UDP/QUIC sharing remains unimplemented.

```sh
netivri server add --protocol trojan --name {NAME} --account {ACCOUNT} --port {PORT} --bind 127.0.0.1 --param sni={TROJAN_SNI} --default
netivri server add --protocol anytls --name {OTHER_NAME} --account {ACCOUNT} --port {PORT} --bind 127.0.0.1 --param sni={ANYTLS_SNI}
```

The examples show two protocols configured on the same port with distinct SNI names; valid configured accounts such as `{ACCOUNT}` must exist before adding either listener.

### `logs`

```
netivri logs [--follow] [--level {debug|info|warn|error}] [--since {DURATION}] [--tail {N}]
```

The angel log, `{HOME}/run/netivri.log`: start and stop, applied and rejected
configuration changes, subscription refreshes, storage problems, and route nodes going
down (`WARN`) or coming back (`INFO`), with the node label, its display name when one is known, the
provider and the country, the reason and how long it was silent, as in
`node own/a970e0d9fef1 (Finland 1, provider own, country FI) is down: 2 probe failures (timeout), last ok 3m12s ago`,
and the downtime when it is back (`... is back after 41s down`; time the computer spent
asleep is not counted and is named: `... is back after 6h10m45s down, not counting
25h46m52s asleep`, the same for the length of a burst or an outage). The reason is `2 probe
failures` with the kind of the last probe error (`timeout`, `connection refused`,
`connection reset`, `dns failure`, `network unreachable`, `connection closed`,
`handshake failed`, `proxy auth failed` when a proxy hop or the node did not take the credentials,
`proxy refused` when a proxy answered but would not connect, `error: {WORDS}` for a cause it does not
know, or none) or `3 dial
failures`. `{WORDS}` is a short excerpt of the error in which every word that could be
an address, host, port, path or credential is replaced by `<addr>`. A node that goes
down 3 times within an hour is flapping: one `WARN`, `node ... is flapping: 3 downs
within the last hour (...); its further down and back reports are INFO`, says so (the line
names the level: `DEBUG` for a node of a later tier and during an outage), and its further
down and back lines follow it until the node has gone a whole hour without a down, so one that
keeps going down every half hour is announced once (a flapping node does not count toward a burst). Only
a node of the first tier of some account's route raises a `WARN` for going down or flapping; the
nodes of later tiers are logged at `INFO`, since no account uses them while its first tier is up,
and what they repeat (the downs and backs of a flapping node after its `flapping` line, the down of a
twin) at `DEBUG`, which `logs` shows only with `--level debug`.

Once an hour each account that had connections gets one summary line, `account alice: last hour: 412
connections ended, 0 broken, 30 closed before any data, 3 without an answer (3 sites; ports 443 x3; waited 2.0s median, 15s longest; via main/us (United States, country US) x3), 0 dials failed,
412.0 MiB down, 38.1 MiB up, answers started after 0.4s median, 1.8s 95th`, so that a log
without a report of broken connections says "none" and not nothing. The bytes are those of the connections that
ended in that hour, so that a count of connections without an answer can be checked against what moved. `closed before any data` is a client that
left without sending a byte (browsers and messengers open connections they do not use); `without an answer` is a
client that sent data and got nothing back from the node's side, the one to watch; the line says how many
different sites they went to (by hash, never named), their ports (the three most used, the rest as `other`) and how
long they waited (median and longest), which tells one dead site that is retried from many, and a client that
gives up quickly from a wait that ran into a timeout. The two nodes most of them went through are named (`via NODE x300, NODE x40, other x5`), which tells a bad node from a bad network; a direct exit has none. The last part says how long the node's side took to
start answering, from the first bytes the client sent to the first byte that came back (median and 95th
percentile over the connections that got an answer; a node that spoke before the client did has none), which
is what "slow" means when nothing failed. At `DEBUG` a second line names the (at most five) destinations the
connections without an answer went to, `account alice: destinations without an answer in the last hour:
149.154.167.51:443 x240, 149.154.175.53:443 x7`, which is how a destination that a node does not reach is told
from a node that is bad.

What happens to the connections of the accounts is reported once a minute, one line per account and
node and kind, only when something went wrong, and at `INFO` and above never with a site, an address, an error text or a
password (the `DEBUG` lines name the destinations that do not answer, see below): `account alice via {NODE}: 3 dials failed (timeout x2, connection reset x1)` (`WARN` from 3
failures, `INFO` below; for a route that has a `pre_socks5` or `post_socks5` hop the line says which stage the
failure came from, `account alice via {NODE}, post hop: 3 dials failed (proxy auth failed x3)`, one line per
stage: `pre hop`, `node`, `post hop`, or `unknown hop` when the error does not tell); `account alice via {NODE}: 98 connections ended, 5 broken (connection reset
x4, timeout x1), 3 closed before any data, 2 without an answer` (a connection is broken when the node's side of it
returned an error; `WARN` from 3 broken and at least a twentieth of the ended ones, or when at least 20
connections ended and half or more were broken or got no answer, and then the line is written even with no
broken one: `account alice via {NODE}: 138 connections ended, 0 broken, 127 without an answer`);
`account alice via {NODE}: slow answers: started after 3.0s median, 8.0s 95th, over 40 connections` (`INFO`;
only when at least 10 connections of the minute got an answer and the median is 2 seconds or more);
`account alice: 3 sites moved from {NODE} to {NODE}: node down` (`WARN`; `better tier` is `INFO`);
when the sites of one account moved between several pairs of nodes in that minute for one reason
(a node went down and its sites were spread over the rest), it is one line with the counts,
`account alice: 41 sites moved from 12 nodes to 9 nodes: node down` (a side that is a single node is named),
and the pairs are `DEBUG` lines;
`account alice via {NODE}: 2 sites got no answer through this node (connections that sent data and heard nothing back, or dials that timed out; none answered); the node is blocked for them, up to 30m, and its connections take the next node of the route`
(`INFO`: a node that passes its probes but never reaches a destination is blocked for that site after connections sent data and got nothing back, or a dial to that site timed out; the site goes on to the next node of the route. A dial counts from its start, a connection from its first bytes; a successful dial is not an answer. See `netivri help routing`; a `DEBUG` line per site names the destination, `account alice: no answer from
149.154.167.51:443 via {NODE}, the node is blocked for it for 30m`; the sites then move with
`account alice: 2 sites moved from {NODE} to {NODE}: no answer`, `INFO`).
A node that answers some connections of a site but not most of them is blocked as well, and its line says
so: `account alice via {NODE}: 1 site got mostly no answer through this node (22 of 24 connections sent data and heard nothing back, the rest were answered); the node is blocked for it, up to 30m, and its connections take the next node of the route`
(`INFO`; the `DEBUG` line gives `in 22 of 24 connections`);
`4 proxy logins failed (alice x2, unknown logins x2)` (`WARN`; only configured accounts are named).
The reason of a down caused by dials is `3 dial failures (timeout)`, with the kind of the last error
(`timeout`, `connection refused`, `connection reset`, `dns failure`, `network unreachable`,
`connection closed`, `handshake failed`, `proxy auth failed`, `proxy refused` or `error`, followed for a node with a pre or post hop by the stage after a comma:
`3 dial failures (timeout, post hop)`, `2 probe failures (connection refused, pre hop)`); dial failures count only when they reached 2
different sites (a run of 10 to one site counts too, so a dead node used for one site still fails over). A node
that takes connections and carries nothing (its dials succeed) goes down with `3 connections without an answer`:
three connections of at least 2 different sites sent data and heard nothing back, with no data back through the
node and no probe answer in between; its `last ok` is the last probe or data that came back, not the last dial. The
stage is found from the address that Mihomo names in the error (each stage wraps the one below it, so the one
named last failed); an error without an address, such as a proxy refusing the credentials, is put down to the one
stage that speaks that protocol (an HTTP proxy's `need auth` to the only HTTP stage), otherwise it is
`unknown hop`. A route that is only a node has no stage in its lines, and a connection that breaks while it
runs is not attributed. The address is matched, never printed. The
same node id under two providers is one server: when its twin goes down within 10 seconds,
that line ends with `, same server as {LABEL}`, and the pair counts once for burst and
flapping. A node
that has never answered since it was added is grouped by distinct server id (the label suffix after its
provider): the first two unique servers in each 30-second window get individual `INFO` lines; the third
emits its node detail at `DEBUG` and one `INFO` summary, and later unique servers emit individual `DEBUG`
details. Twins keep the annotation and the server’s chosen level (`DEBUG` when collapsed), without counting
again. When the window expires, the minute connection-log tick writes one final summary only if the initial
summary was emitted and the total grew, then starts a fresh collection window. All such reports count toward
neither a burst nor flapping. When 3
or more nodes go down within 10 seconds (a lost network on this machine, a shared
outage, or the first probes after a start) the third one raises a single line,
`node burst: 3 of 36 nodes went down within 10s (probe failures (timeout) x3), likely a
lost network or a shared outage` (with `, right after start` in the first minute), a `WARN` when
a node of the first tier of some account's route is among them and an `INFO` when they are all nodes
of later tiers (a first-tier node that joins such a burst raises the `WARN` once); the
nodes of the burst are logged at `INFO` from then on, and `node burst over: 9 nodes
were down, all back after 41s` closes it when the last one is back. A network that fails
slowly (nodes are probed minutes apart, so their downs trickle in over many minutes) is no burst: when
6 or more of the servers that have answered before are down at once, and at least half of them,
one `WARN`, `node outage: 11 of 21 servers that have answered are down, likely a lost network or the
provider; their down and back reports are DEBUG until most are back`, says so, the down and back lines of the
nodes are `DEBUG` while it lasts, and `node outage over: up to 14 of 21 servers were down, 2 still down,
after 6h12m3s` (`INFO`) closes it when fewer than a quarter are still down. A burst in progress keeps its
own lines. When the computer
sleeps the angel is frozen and writes nothing; when it wakes, one `INFO` line,
`the computer was asleep for 26h22m0s (or its clock jumped forward); probing the nodes again at once,
failures in the next 2 minutes are expected`, says so, every node is probed at once, and for the next
2 minutes the failures are `INFO` lines: a node that is down ends with `, right after the computer woke
up`, counts toward neither a burst nor flapping, and the per-minute connection lines are not `WARN`.
It reads the file, so it works while the angel runs and after it stopped or failed to start.
The hourly summary of an account (`account alice: last hour: 978 connections ended, ...`) is a `WARN` when at
least 20 connections ended and half or more of them were broken or got no answer, an `INFO` otherwise (and
right after the computer woke up). When the computer slept during the hour the summary says what it
covers instead of `last hour`, since the angel is frozen while it sleeps and the figures are those of the
time before: `account alice: since 2026-11-13T12:50:18Z, not counting 26h21m38s asleep: 169 connections ended, ...`
(`since ...Z, the computer slept in between` when the sleep has not been noticed yet). A previous angel that
did not stop cleanly is named at the next start in one `INFO` line and there is no crash dump. When the
computer booted after that angel had started, the line says so with the boot time (`the computer booted at
2026-11-14T15:38:02Z, after that angel started at 2026-11-13T09:00:00Z, so it ended with a restart or a power
loss`); otherwise it says the angel was killed, or the computer restarted or lost power (Windows ends a running
angel when it restarts). The boot time comes from the system (`btime` of `/proc/stat`, `kern.boottime`, the
uptime on Windows); with Fast Startup a Windows shutdown followed by a start keeps the uptime, so only a restart
moves it and the general wording stays.
Every line is `{TIME} {LEVEL} {MESSAGE}` with the time in UTC (RFC 3339) and the
level `DEBUG`, `INFO`, `WARN` or `ERROR`. Lines of the older log format are read
as `INFO`, and a line that is not an entry (a panic trace) belongs to the entry
before it. The file is moved to `netivri.log.1` at the next start when it is
bigger than 8 MiB; `logs` reads the current file only.

When the angel crashes (a panic or a fatal runtime error in any goroutine), the
traceback of all goroutines is also written to `{HOME}/run/crash/`, in a file
that starts with the angel's start time, pid and version. A clean stop removes
that file. The next start keeps the dump as `crash-{TIME}-{PID}.txt`, writes one
`ERROR` line (`previous angel (pid …, version …) crashed at …; the dump is
run/crash/…`) and keeps the 10 newest dumps. An angel that was killed or lost
power leaves no traceback: the next start says so in one `INFO` line. The dump
is on only for the background angel; it holds code locations and numbers, no
configuration, passwords or tokens.

A panic inside the protocol layer of one connection (as the VLESS Vision padding
once did) no longer takes the angel down: that connection is closed, the angel
keeps running, and one `WARN` line per node and period says what and where:
`node {NODE}: N connections closed by a panic in the connection layer ({PANIC
TEXT} at {FUNCTION FILE:LINE}); the angel keeps running`.

| Flag | Meaning |
|---|---|
| `--follow` | Keep running and print new entries until interrupted; wait for the log when the angel has not started yet. |
| `--level L` | Only this level and above (default: `info`; `debug` also shows the repeated reports of nodes no account uses). |
| `--since D` | Only the last period: `90m`, `24h`, `7d`, ... (at most `365d`). |
| `--tail N` | At most the newest `N` entries (default `100`, `0` for all). With `--follow` it limits the backlog shown first. |

Without `--follow` the result is one document, oldest entry first:

```json
{"entries": [
  {"time": "2026-10-24T12:00:00Z", "level": "INFO", "message": "start pid=4242 listen=127.0.0.1:7890 route=direct version=0.1.0+05f31ce"},
  {"time": "2026-10-24T12:05:10Z", "level": "WARN", "message": "subscription main: refresh failed: FETCH_HTTP_STATUS: unexpected HTTP status 403"}]}
```

With `--follow` the output is not a document but a stream: the entries as log
lines, or with `--json` one JSON object per line (`time`, `level`, `message`).
`time` is an empty string for a line that has none.

No log yet: `LOG_NOT_FOUND`, exit 5 (not with `--follow`, which waits). Invalid
`--level`, `--since` or `--tail`: usage error, exit 2.

### `diag dial`

```
netivri diag dial --account {ACCOUNT} | --node {NODE} [--samples {N}] [--idle {LIST|off}] [--max-nodes {N}] [--url {URL}]
```

Measures the dial phases of nodes (design: [design/latency.md](design/latency.md),
"per node takes N samples of `dns`, `tcp`, `tls`, `first_byte`"). It runs in
its own process without the angel; a running instance is not touched. Per
node it sends a handful of small HTTP requests (default 5 samples) through
the node and reports per-phase timings and failures; then the idle survival
test reuses the prepared transports after waiting 0.5 s, 1 s, 2 s, ... and
reports the success ratio per idle time and a suggested pool TTL. The idle
test waits up to the largest `--idle` value per node.

Exactly one of `--account` (the route nodes `up` would use, in route order)
or `--node {NODE}` (`{PROVIDER}/{NODE_ID}`, like the label of `stats`) is
required.

| Flag | Meaning |
|---|---|
| `--account {ACCOUNT}` | Diagnose the route nodes of this account (at most `--max-nodes` of them). |
| `--node {NODE}` | Diagnose this single node. |
| `--samples {N}` | Samples per node, 1..20 (default 5). |
| `--idle {LIST}` | Comma-separated idle times for the survival test (at most 10 positive durations like `500ms,2s`, sorted ascending), or `off` to skip it. Default: the built-in ladder. |
| `--max-nodes {N}` | Cap on the number of account route nodes, 1..50 (default 6). |
| `--url {URL}` | Probe URL, `http` only (default: the warm-up URL, `www.gstatic.com`). |

```json
{"url_host": "www.gstatic.com", "samples": 5, "nodes": [
  {"label": "main/a1b2c3", "transport_phases": true, "samples": 5,
   "phases_ms": {"dns": {"n": 5, "p50": 12, "p90": 30, "max": 41},
                 "tcp": {"n": 5, "p50": 20, "p90": 25, "max": 27},
                 "first_byte": {"n": 5, "p50": 84, "p90": 140, "max": 150}},
   "failures": {"dns": 0, "tcp": 0, "tls": 0, "first_byte": 1},
   "idle_survival": [{"idle_ms": 500, "ok": 5, "fail": 0}],
   "suggested_pool_ttl_ms": 250}]}
```

`phases_ms` carries only phases with samples (`tls` appears only for nodes
with transport phases); `idle_survival` and `suggested_pool_ttl_ms` are
omitted when there is no result. All durations are milliseconds with at
most one decimal. The output contains no node addresses: only node labels
and the probe URL host (`url_host`).

Errors: bad flags `USAGE` (exit 2); unknown account `ACCOUNT_NOT_FOUND`;
an account with neither provider nor exit country `NO_ROUTE`; unknown node
`NODE_NOT_FOUND` (all exit 5); a route without stored nodes
`NO_NODES_FOR_COUNTRY` (exit 5); `DIAG_FAILED` (exit 3) when the run itself
cannot proceed (for example a stored node mapping the proxy library rejects).
Failed requests are not errors: they are counted in `failures`.

### `doctor`

```
netivri doctor [--home {DIR} | --local]
```

Runs every check once and prints one document on stdout, in Ktav or with
`--json` in JSON. Each check has a `name`, a `status` (`ok`, `warn` or `fail`)
and a `detail`; `summary` counts them by status. stdout always carries the
document; when a check failed the error envelope goes to stderr and the exit
code is 7, so a script can branch on the exit code alone. A check that cannot
run is a `warn` with the reason, never a failure of the whole command; no
check contacts anything but the local angel and the local port, and
subscription URLs, passwords and hashes are never printed.

```json
{"checks": [
   {"name": "config", "status": "ok", "detail": "config.ktav loaded and valid"},
   {"name": "angel", "status": "ok", "detail": "running, pid 4242, uptime 3600s"},
   {"name": "listen", "status": "ok", "detail": "listen 127.0.0.1:7890, allowed_clients *"},
   {"name": "subscriptions", "status": "ok", "detail": "every configured subscription has a usable snapshot"},
   {"name": "account alice", "status": "ok", "detail": "tier 0 DE (main): 1/1 node(s) alive"},
   {"name": "log", "status": "ok", "detail": "no warn or error entries in the last hour"}],
 "summary": {"ok": 6, "warn": 0, "fail": 0},
 "home": "/home/me/.config/netivri", "home_source": "user config directory"}
```

The check uses the running status when the control channel answers. If the angel
reports `core: "down"` (the failed replacement and rollback case), both `angel`
and `listen` are `fail` rather than claiming the empty listen address is okay;
the `angel` check includes `reload.last_error` when present.

`home` is the state directory the checks looked at and `home_source` how it was
chosen (see [Separate state directories](#separate-state-directories)).

The checks:

| Name | What it covers |
|---|---|
| `config` | `config.ktav` loads and is valid (the message names the bad key, never a secret). |
| `angel` | An angel runs for this state directory (pid, uptime); `fail` when status reports `core: "down"`; the `angel` check includes `reload.last_error` when present. |
| `listen` | The address the running angel reports and its `allowed_clients` rule; `fail` when its core is down; when nothing runs, whether the configured port is free (a local probe). |
| `subscriptions` | Every configured subscription has a stored snapshot no older than twice `fetch.update_interval` (skipped when the interval is `off`), and every account names configured subscriptions only (a `fail` even while the angel is down). |
| `account {ACCOUNT}` | One per account: its route has stored nodes (`fail` otherwise, like `NO_NODES_FOR_COUNTRY`; nodes that dial UDP behind an effective pre chain do not count; UDP is named only when filtering leaves the account with no usable nodes; the pair reason itself is in `account show`); with a running angel, a node in service in the first tier that has nodes (`warn` when only a fallback tier is in service, `fail` when none is; a node is in service unless the routing has taken it out, so a single failed probe does not count against it). Without an angel the stored nodes are counted and the liveness part is a `warn`; until the warm-up has probed the route it is a `warn` too. An explicit direct exit reports `exit: direct`; doctor warns if served by a non-loopback server. An account with neither provider nor exit country uses the default route. |
| `hop state` | Only when `{HOME}/run/hops-pre.health` or `hops-post.health` exists: each file is readable and how many dead hops it holds (`warn` for an unreadable file; the angel then starts without that stored state and rewrites it). The hops are never named. |
| `hop pools` | Only with a running angel that reports a pool (a role with more than one hop on an account route): `ok` with the count of up hops, `warn` when every hop of a pool is quarantined, in the wording of the log line: `hop pre pool (alice, eve): all 3 hops are down, trying them anyway`. The accounts sharing the pool are listed. |
| `hop persistence` | Only when some pool hop cannot be written to the hop state files (a key the store rejects): `ok` with an `info:` detail; such a hop works normally, its quarantine is only forgotten when the angel restarts. |
| `log` | No `WARN` or `ERROR` entries in the last hour of the angel log (count and newest message otherwise). Reports of a node going down, the summary of a burst of them and the warning about a flapping node are only counted ("besides N node-down reports"): the `account` checks already say whether the routes have live nodes. The log is read even when the angel is down; a missing log file is `ok` ("no log yet"). |

Errors: `DOCTOR_FAILED` (exit 7) when at least one check failed; the document
on stdout says which.

### `account`

An account is a proxy login with an optional provider (a subscription name)
and exit country (the design is in [design/accounts.md](design/accounts.md)).

- `add` creates the account with the `init` password placeholder: the first
  client that authenticates with that login sets the password. `--provider
  {SUBSCRIPTION}` binds it to a provider (subscription), `--country
  {COUNTRY}` to an exit country. Each takes one value or **several separated
  by commas, in priority order** (`--provider main,backup --country
  DE,NL`; spaces around a comma are ignored, a repeated item counts once, the
  value is stored in this canonical form, with upper-case codes).
  `--exit {route|direct}` chooses route mode by default or explicit direct mode.
  Direct requires empty provider and country; an explicitly configured
  account pre-proxy is rejected except explicit `none`, and an inherited
  pre-proxy is ignored. An effective post-proxy may be used directly.
  Direct bypasses the VPN, exposing this machine's address to destinations; direct is not a safety fallback. Success includes a security hint.
  `--clients {RULES}` restricts the addresses the account may authenticate
  from: one comma-separated allowed-clients rule list (same grammar as
  `listen.allowed_clients`; see [config.md](config.md), "Allowed clients").
  `--pre-socks5` and `--post-socks5` each take a URL or `none` and are repeatable; repeated URLs form an ordered candidate list of up to 16 URLs per side. `none` must be the only entry for that side. Candidates are alternatives, not serial hops. A legacy scalar Ktav URL still loads as a singleton list and singleton lists render as scalars. Repeating
  `add` with the same providers, country, and exit mode in the same order succeeds with
  `existing: true`; any difference, the order included, is `ACCOUNT_EXISTS`
  (exit 6).
- `clone {SOURCE} {ACCOUNT}` creates `{ACCOUNT}` with the provider, exit
  country, `allowed_clients`, `pre_socks5` and `post_socks5` of `{SOURCE}` and, by default, its password: the stored hash is copied,
  so both logins accept the same password (a source that still has the `init`
  placeholder gives a copy with the placeholder). `--exit {route|direct}`
  overrides the copied exit; otherwise it is inherited. `--password {PASSWORD}` gives
  the new account a password of its own (1 to 1024 bytes, hashed with argon2id
  like any other), and `--password init` leaves it to the first client that
  connects. `--clients {RULES}` replaces the copied `allowed_clients` with the
  same rules as `add`. `--provider` and `--country` replace the copied route with the same
  rules as `add`; a replaced route is checked like `set-country` checks it, and
  with no stored node nothing is created (`NO_NODES_FOR_COUNTRY`). Unlike
  `add`, an existing `{ACCOUNT}` is always `ACCOUNT_EXISTS` (exit 6), and an
  unknown `{SOURCE}` is `ACCOUNT_NOT_FOUND` (exit 5). The result carries
  `account` (as in `list`), `cloned_from` and `password` (`copied`, `new` or
  `init`); the password and its hash are never printed. A password given with
  `--password` is visible in the shell history and the process list: prefer
  `--password init` when that matters. `{SOURCE}` is not changed.
- `list` reports `login`, `provider`, `exit_country`, `exit` (`route` or `direct`),
  `allowed_clients` (empty when the account has no rule of its own), `pre_socks5`
  and `post_socks5` effective chain objects with redacted array `value` fields,
  and `password_set` (`false` until the placeholder is claimed). Credentials and
  hashes are never returned.
- `show {ACCOUNT}` reports one account: its login, its configured provider
  and `exit_country` lists, and its route as ordered tiers (countries in
  list order, inside a country the providers in list order, so a tier is the
  nodes of one (country, provider) pair; a `*` in the country list is the
  nodes of every country the list does not name, at its place in the order;
  without a provider list every provider shares one tier per country). Per
  node it shows the label, the display name when the subscription gives one,
  provider, country and tier index (from 0) and, while the
  angel runs, live data: alive or down with the last probe delay and the
  account's live connections through the node. Without a running angel
  `live` is false and every live field is null. With one, `alive` (the last
  probe succeeded) and `down` (the routing skips the node for new connections:
  a single failed probe makes it not alive but not down) and
  `delay_ms` are null for a node the angel's warm-up list does not hold, and
  `connections` is the account's live count (0 for a node it is not using)
  when the angel tracks the account, null when it does not. A (country,
  provider) pair without nodes is listed as a skipped tier with a reason; it
  keeps the index it would have had and does not consume one, so the indexes
  of the other tiers match the order the angel actually tries. A tier after
  the first one that has nodes carries `"fallback": true`, and the top-level
  `fallback_connections` is the number of the account's open connections on
  such tiers (null without a running angel): traffic sits there while the
  better tiers were down (or while the node of a better tier is blocked for
  that site, see `netivri help routing`), and a site goes back for its next connection once a
  node of a better tier has been up for 5 minutes. `pre_socks5`
  and `post_socks5` give the effective proxy of each side (see
  `set-socks5`); in `show` `own` is the configured account list as a redacted
  array, or null when no own list is configured. For this account's alternate providers, `account show` / `status` can report `varies` with source `provider`; an account list overrides that provider candidate list. See [config.md](config.md#socks5-chain) for the full cascade and the global post pool for connections without an account.
  ```json
  {"login": "alice", "provider": "main,backup", "exit_country": "DE,*",
   "pre_socks5": {"value": ["socks5://pre.example:1080"], "source": "global", "auth": true},
   "post_socks5": {"value": ["socks5://alice-exit.example:1080"], "source": "account", "auth": false,
                   "own": ["socks5://alice-exit.example:1080"]},
   "exit": "route", "providers": ["main", "backup"], "countries": ["DE", "*"], "live": true,
   "tiers": [
     {"tier": 0, "country": "DE", "providers": ["main"],
      "nodes": [{"label": "main/a1b2c3d4e5f6", "name": "Germany 1",
                 "provider": "main", "country": "DE", "tier": 0,
                 "alive": true, "delay_ms": 84, "connections": 2}]},
     {"tier": 1, "country": "DE", "providers": ["backup"], "skipped": true,
      "reason": "no nodes for this country and provider", "nodes": []}]}
  ``` Unknown login: `ACCOUNT_NOT_FOUND` (exit 5);
  malformed login or not exactly one argument: exit 2. Passwords, hashes and
  subscription URLs are never shown.
- `set-clients` takes one comma-separated allowed-clients rule list (same
  grammar as `listen.allowed_clients`: `*`, `loopback`, exact addresses,
  IPv4 whole-octet masks like `192.168.1.*`, CIDR prefixes; IPv4-mapped IPv6
  CIDRs from `/96` through `/128` normalize to the corresponding IPv4 prefix
  (`::ffff:192.0.2.0/120` becomes `192.0.2.0/24`), while broader mapped
  prefixes are rejected; see [config.md](config.md), "Allowed clients"), or
  `--none` to clear the
  account's rule. A malformed list is `CONFIG_INVALID` (exit 2; the message
  names the bad item). Like `set-country` and `set-provider`, it changes
  several accounts at once: `{ACCOUNT}` may be several logins separated by
  commas with no spaces, or `--all` for every account (`ACCOUNT_NOT_FOUND`,
  exit 5, when a named login does not exist or there are no accounts;
  `ACCOUNT_INVALID`, exit 2, for a malformed login). The account rule only
  narrows what the global `listen.allowed_clients` already allows; a client
  allowed by neither is refused before the password is verified, so an
  `init` account cannot be claimed from a disallowed address. A running
  angel applies the change within a few seconds.
- `set-socks5` replaces ordered proxy lists (`socks5://`, `http://` or `https://`) of one or several accounts (`{ACCOUNT}`
  is one login or several separated by commas, as in `set-clients`):
  repeat `--pre {URL}` and/or `--post {URL}` to replace that entire side, in
  order; a side not given is unchanged. At least one operation is required.
  URLs use socks5://, http:// (HTTP CONNECT) or https:// (HTTP CONNECT over TLS),
  with a host, required port 1..65535, and optional percent-encoded credentials.
  A replacement flag sets the complete ordered side; a side not given is
  unchanged. At most 16 hops per side are supported. Candidates are alternatives,
  not serial hops. The nearest configured account/provider/global list replaces
  less-specific lists without merging. `none` clears inherited candidates;
  setter-only `inherit` clears the account list. Repeatable `--add-pre` /
  `--add-post` append, and `--remove-pre` / `--remove-post` remove one-based
  positions in the original list. Duplicate removal indexes reject the
  operation. Replacement/add/remove cannot be mixed on a side; removing the
  last entry restores inheritance. Legacy scalar URLs remain valid. A post
  list on an account without a VPN route is used directly. A running angel
  applies account-route list changes in place, including edits of an account
  pool whose route has no nodes (reorder, add, remove).
  See [design/hop-pools.md](design/hop-pools.md) for exact health, binding, state-file and log semantics, including role-separated files `{HOME}/run/hops-pre.health` and `{HOME}/run/hops-post.health`.
- `set-exit` takes one login or comma-separated logins, or `--all`, followed by
  `route` or `direct`. Direct requires empty provider and country; no
  `--none` form exists. An explicitly configured pre-proxy is rejected, an
  inherited pre-proxy is ignored, and the effective post-proxy may be used
  directly. Changing to direct does not clear provider/country; validate every
  selected account before saving. Invalid exit or direct settings return
  `CONFIG_INVALID`; a route with no stored nodes returns
  `NO_NODES_FOR_COUNTRY`. Route/direct changes apply in place only when at least
  one account route has stored nodes both before and after, retaining open
  connections. The first node-backed route appearing or last disappearing
  (including the first explicit direct route on a default-only instance),
  direct-only changes, and changes after the last node-backed route restart the
  listener. Keeping another account's node-backed route through a flip preserves
  connections. Adding an account always restarts, as with `account add`;
  default-node changes retain their usual restart behavior.
  Direct exits bypass the VPN and expose this machine's address. They may be
  served by the mixed proxy or a server; `doctor` warns for a direct account on a
  non-loopback server bind or mixed proxy bind, without failing the check. When
  adding or changing servers for explicit-direct-only accounts, the listener
  restarts if the core reports the change unsupported in place; other server
  transaction errors leave the current configuration running and appear in `status`.
- `set-country` takes an ISO 3166-1 alpha-2 code, or a comma-separated list of
  codes in priority order, or `--none` to clear it. A malformed code or list
  is `COUNTRY_INVALID`.
  A `*` item stands for every country the list does not name, nodes of an
  unknown country included, at its place in the order: `US,DE,*` is US, then
  DE, then everything else; `*` alone is any country. Quote it where the shell
  expands globs (`--country '*'`).
- `set-provider` binds the accounts to a provider or to a comma-separated list
  of providers in priority order, or `--none` clears it. Each provider must
  match `[A-Za-z0-9._-]{1,64}` (usage error otherwise) and be a configured
  subscription (`SUB_NOT_FOUND`, exit 5). A list holds at most 16 providers,
  a country list at most 32 codes.
- `set-country` and `set-provider` change several accounts at once: the first
  argument is one login or several separated by commas with no spaces
  (`alice,bob`), or `--all` stands for every account (`ACCOUNT_NOT_FOUND`,
  exit 5, when a named login does not exist or there are no accounts;
  `ACCOUNT_INVALID`, exit 2, for a malformed login). A login repeated in the
  list counts once.
- **Check before the change.** Before anything is written, account writes validate
  the entire resulting configuration. If validation fails, the command returns
  `CONFIG_INVALID` (exit 2) and persists no changes; batch writes are atomic.
  For `set-country` and `set-provider`, every account whose provider or country
  would change is also checked as `up` would check it:
  its route (the new providers, or its own, or every subscription when it
  has none, together with the new or its own countries) must have a stored
  node; one listed provider or country without nodes does not matter while
  another one has some. If one account fails, nothing is changed for any
  account and the
  command ends with `NO_NODES_FOR_COUNTRY` (exit 5; the message names the
  account, the hint points to `netivri sub countries` and `netivri sub
  update`). An account whose value stays the same is not checked, so repeating
  a command always succeeds. The nodes need not be alive.
- `rm` of an unknown login is `ACCOUNT_NOT_FOUND` (exit 5); it is not
  idempotent.
- `ACCOUNT_INVALID` and `COUNTRY_INVALID` are usage errors (exit 2).

```json
{"login": "alice", "provider": "main,backup", "exit_country": "DE,NL", "providers": ["main", "backup"], "countries": ["DE", "NL"], "live": false, "tiers": [{"tier": 0, "country": "DE", "providers": ["main"], "nodes": [{"label": "main/de-1", "provider": "main", "country": "DE", "tier": 0, "alive": null, "delay_ms": null, "connections": null}]}, {"tier": 1, "country": "DE", "providers": ["backup"], "nodes": [{"label": "backup/de-2", "provider": "backup", "country": "DE", "tier": 1, "alive": null, "delay_ms": null, "connections": null}]}, {"tier": 2, "country": "NL", "providers": ["main"], "nodes": [{"label": "main/nl-1", "provider": "main", "country": "NL", "tier": 2, "alive": null, "delay_ms": null, "connections": null}]}, {"tier": 3, "country": "NL", "providers": ["backup"], "skipped": true, "reason": "no nodes for this country and provider", "nodes": []}]}
{"account": {"login": "alice", "provider": "main", "exit_country": "DE", "exit": "route", "allowed_clients": "", "pre_socks5": {"value": ["none"], "source": "none", "auth": false}, "post_socks5": {"value": ["none"], "source": "none", "auth": false}, "password_set": false}, "existing": false}
{"accounts": [{"login": "alice", "provider": "main", "exit_country": "DE", "allowed_clients": "", "pre_socks5": {"value": ["none"], "source": "none", "auth": false}, "post_socks5": {"value": ["none"], "source": "none", "auth": false}, "password_set": false}]}
{"account": {"login": "alice", "provider": "main", "exit_country": "DE", "allowed_clients": "", "pre_socks5": {"value": ["socks5://pre.example:1080"], "source": "account", "auth": true}, "post_socks5": {"value": ["none"], "source": "none", "auth": false}, "password_set": false}}
{"login": "alice", "provider": "", "exit_country": "", "exit": "direct", "pre_socks5": {"value": ["none"], "source": "direct", "auth": false, "own": null}, "post_socks5": {"value": ["none"], "source": "none", "auth": false, "own": null}, "providers": [], "countries": [], "tiers": [], "live": false, "fallback_connections": null}
{"removed": "alice"}
```

For the unreleased array contract, account `pre_socks5` and `post_socks5`
objects have redacted `value` arrays (including `["none"]` for an explicitly
disabled side); in `show`, configured `own` is an array and remains null when
inherited. This is an intentional breaking JSON shape change in the unreleased
contract; `schema_version` remains 1, with no bump. These are the `data` values,
respectively, for add, list, set-country/
set-provider with one login, show, rm and, last, `set-socks5 alice --pre
socks5://user:secret@pre.example:1080 --post none` (the credentials are not
in the output; `auth` says the URL had some). `set-country` and `set-provider`
with several logins or `--all` print the `{"accounts": [...]}` form of `list` with
the accounts that were addressed, in the order given (`--all`: config order).
The `show` object with `"exit": "direct"` is the document of a direct account:
its `tiers` are empty and its effective pre hop has source `direct`, value `["none"]`
and own value `null`.

Routing is applied by `up`. An account with providers and/or exit countries
needs stored subscription snapshots that hold matching nodes (providers set:
only those providers; countries set: only nodes of those countries); `up` does
not require those nodes to be alive. If no stored node matches at all, `up`
fails with `NO_NODES_FOR_COUNTRY` (exit 5, hint `netivri sub update`; the
message names the countries and/or the providers, never a URL) before binding
anything.

**Priority.** A route is a list of tiers tried in order, and the order is the
order of the lists. The countries come first: all the nodes of the first
country, then those of the second, and so on. Inside a country the providers
follow in their order, so `--provider main,backup --country DE,NL` tries
`main` in DE, `backup` in DE, `main` in NL, `backup` in NL. A tier is the
nodes of one (country, provider) pair, and a pair without nodes is skipped.
Without a provider list every provider shares one tier per country; without a
country list the tiers are the providers alone. A `*` in the country list is one more tier at its place: the nodes of every country the list does not name (so `DE,*` is DE first, then all the rest, and `*,DE` the rest first and DE last). A new connection goes to a
node of the first tier that has a node not marked down (the fastest of them,
by the usual latency choice), so a later tier is only a fallback; a site that
is already bound to a node keeps it while it is up, until a node of a better
tier has been up for 5 minutes (the site's next connection then goes back to
that tier; open connections stay). A pair whose every node dials UDP behind an
effective pre chain is skipped with that reason, in `account show` as in the
route itself (see Chains and timings below). A route is used only for the accounts that name it: there is no
fallback to a direct connection or to a country or provider that is not in the
lists. Accounts without a provider and country, and
auth's account, take the default route, which is direct until a node is selected.

**Chains and timings.** A route with an effective pre proxy chain (account,
provider or global) is TCP end to end: it skips stored nodes that dial the
node server over UDP — hysteria, hysteria2, tuic, shadowquic and wireguard
always; mieru with `transport: UDP`; openvpn with `proto` absent, `udp` or
`udp4` (the default is UDP); trusttunnel with `quic: true`; masque except
`network: h2`; vmess with `network: mkcp` or `kcp`; vless with
`network: xhttp` and HTTP/3, used only when the TLS ALPN is exactly `h3`, for
the upload or the download transport; ss with exactly the kcptun plugin (no
other plugin). `account show` marks a pair whose every node dials UDP behind
the chain as skipped with that reason; `doctor` counts only the nodes that
remain and mentions UDP only when filtering leaves the account with no
usable nodes. `account set-country`/`set-provider` return
`NO_NODES_FOR_COUNTRY` before writing anything when the account would be left
with no eligible nodes — the global pre chain counts too. Hop timings: one attempt through a
hop has 3 seconds to reach the target request (15 seconds for a pre hop,
clamped to the time the connection has left); a route that chains pre hops
allows 25 seconds for the outer TCP dial (other routes keep 5); nodes behind
a chain are probed with at least a 20-second probe and confirm timeout and,
while they answer, every third probe round (idle nodes still every fourth);
failing probes keep the usual interval, so connection failover is unchanged.
A running angel applies account changes by itself, within a few seconds
(no `down` and `up` needed). A new country or provider list goes into the
running listener and the open connections go on. Account-only `allowed_clients`
changes are applied hot to servers and mixed-proxy authentication; existing
connections stay open. Adding or removing an account, changing its credentials,
or changing the bind or port restarts the listener and ends open connections.
Changes to `listen.allowed_clients` also require a restart. A change of the
global `chain.post_socks5` applies in place while the listener routes in rule
mode (account routes or a global post) before and after the change; the first
global post of a listener without routes, or removing the last one, restarts it.
Route changes are applied in place when supported; existing
connections stay open. Server changes are transactional: unchanged listeners
and their connections are kept, except changed UDP listeners, whose connections
end when their sockets are restarted. A change it cannot apply, such as a route
without nodes, leaves the running configuration in place and is reported as
`reload.last_error` by `status`.

An account route-to-direct or direct-to-route change applies in place only
when at least one account route has stored nodes both before and after, keeping
existing connections. The first node-backed route appearing or last disappearing
(including the first explicit direct route on a default-only instance), direct-
only changes, and changes after the last node-backed route restart the listener.
Keeping another node-backed account route through a flip preserves connections.
Adding an account always restarts, as with `account add`; default-node changes
retain their usual restart behavior.

See [design/live-reload.md](design/live-reload.md)
and [design/socks5-chain.md](design/socks5-chain.md).

### `config get`

```
netivri config get [{KEY}]
```

Prints the effective global settings: the values of `config.ktav`, or the
defaults when the file is missing. Without {KEY} all four groups
(`listen`, `auth`, `fetch`, `chain`) are printed; with a {KEY} only the
group that holds it. The password of the legacy credential is shown only
as `set` or `not set` — never the hash, and the `init` placeholder counts
as `not set`. Proxy setting `fetch.proxy` is shown as `scheme://host:port` without credentials,
plus an `auth` boolean. `chain.pre_socks5` and `chain.post_socks5` are redacted
arrays in `value`, plus `auth` indicating whether any URL had credentials.
An empty `fetch.update_interval` means the default of one hour applies. `fetch.mode` is shown with the default
applied (`reserve` when the key is not set).

```json
{"schema_version": 1, "ok": true,
 "data": {"groups": {
   "listen": {"bind": "127.0.0.1", "port": 7890, "allowed_clients": "*"},
   "auth": {"login": "", "password": "not set", "allow_init_remote": false},
   "fetch": {"proxy": {"value": "", "auth": false}, "mode": "reserve", "update_interval": ""},
   "chain": {"pre_socks5": {"value": [], "auth": false},
             "post_socks5": {"value": ["socks5://post.example:1080"], "auth": false}}}}}
```

Errors: `USAGE` (exit 2) for an unknown {KEY} or more than one argument,
`CONFIG_INVALID` (exit 2) when the configuration file does not load.

`config get` exposes global chain values as redacted JSON arrays, including
`[]` when unset; `auth` indicates credentials. This singleton-array JSON shape
is intentionally breaking in the unreleased contract, but `schema_version`
stays at 1. In Ktav, one URL is a scalar string and multiple URLs use an array.

```ktav
chain.pre_socks5:: socks5://pre.example:1080
chain.post_socks5: [http://first.example:8080]
subscriptions: [{ name: main, url:: https://provider.example/sub/TOKEN, pre_socks5: [socks5://provider.example:1080] }]
accounts: [{ login: alice, password:: init, provider: main, pre_socks5: [none] }]
```

### `config set`

```
netivri config set {KEY} {VALUE}
```

Changes one global setting of `config.ktav` without regenerating the file.
Unrelated comments and formatting are preserved. If Ktav cannot edit the
source safely, the file is left untouched. The whole resulting
configuration is validated exactly as the file is, and nothing is written
when the validation fails. The valid keys and their values are listed by
`netivri help config set`; briefly: `listen.bind` (IP address or
`localhost`), `listen.port` (1–65535), `listen.allowed_clients`
(comma-separated client rules), `auth.login`, `auth.password`
(`auth.allow_init_remote` true/false), `fetch.proxy` (a `socks5://`,
`socks5h://`, `http://` or `https://` URL), `fetch.mode` (`reserve`, `proxy` or
`direct`; `none` or empty restores `reserve`), `fetch.update_interval`
(`off` or `5m`–`168h`), `chain.pre_socks5` / `chain.post_socks5` (one
scalar URL, `none`, or empty to clear; edit `config.ktav` for candidate arrays)
and `mcp-jack.port` (1–65535; `0` or `none` turns the mcp-jack server off),
`mcp-jack.bind` and `mcp-jack.access` (`read`, `operate` or `configure`).
The fields accept up to 16 URLs per side; legacy scalar URLs remain accepted and
singleton lists render as scalars. `none` stands alone to clear inherited
candidates. Entries are alternatives, not serial hops. A multi-entry global post
serves the account routes that inherit it and connections without an account
(the default route and legacy auth) through one pool. A plain `auth.password` is stored as an argon2id hash and is never echoed; the literal value `init` stores the placeholder that waits for the first client.

The answer reports `restart_needed`: `true` when the running angel has to
restart its listener for the change to apply (`listen.bind`, `listen.port`,
`listen.allowed_clients`, `auth.login`, `auth.password`), `false` when it
applies without a listener restart (`auth.allow_init_remote`, `fetch.*`,
route changes including account-route pre/post pools and global/provider list
changes used by account routes, and global post changes while the listener
routes in rule mode before and after). Adding the first global post to a
listener without routes, or removing the last, restarts the listener. See
[design/live-reload.md](design/live-reload.md). The command itself never
restarts anything: a running angel notices the written file within a few
seconds and applies it.

```json
{"schema_version": 1, "ok": true,
 "data": {"key": "listen.port", "changed": true, "restart_needed": true}}
```

Errors: `USAGE` (exit 2) for an unknown {KEY}, a bad {VALUE} or missing
arguments, `CONFIG_INVALID` (exit 2) when the resulting configuration
does not validate (nothing is written then).

### `autostart`

```
netivri autostart enable [--home {DIR} | --local]
netivri autostart disable
netivri autostart status [--home {DIR} | --local]
```

Runs `netivri up` when the current user logs in, without administrator rights.
There is one entry per user.

| System | Entry | `method` |
|---|---|---|
| Windows | value `netivri` of `HKCU\Software\Microsoft\Windows\CurrentVersion\Run` | `registry` |
| Linux | user unit `~/.config/systemd/user/netivri.service`, enabled | `systemd` |
| macOS | `~/Library/LaunchAgents/io.github.phpcraftdream.netivri.plist` | `launchd` |

Android and Linux without `systemctl` answer `AUTOSTART_UNSUPPORTED`.

The entry holds the path of the program and `up --home {DIR}` with the state
directory of the call that enabled it. Flags such as `--port` are not kept:
`listen.port` and `listen.bind` of `config.ktav` apply.

- `autostart enable` writes the entry, replacing an earlier one, and switches it
  back on when the system had switched it off. It starts nothing. What `up`
  would refuse is refused and nothing is written. It answers like `status`, with
  `note` and, when another command was registered, `replaced`.
- `autostart disable` removes the entry, whichever state directory it names, and
  leaves a running angel alone. It answers `autostart`, `method`, `location` and
  `was_enabled`.
- `autostart status` answers `autostart` (`enabled`, `disabled` or `blocked`:
  registered but switched off in the Windows "Startup apps" list or with
  `systemctl --user disable`), `method`, `location` and, when registered,
  `command`, `home`, `this_home`, `executable_exists` and `executable_current`.

On Linux the unit starts at logon; `loginctl enable-linger` starts it at boot.
On Windows the console window of the start is closed at once, so a start that
fails is written to the log of the state directory (`netivri logs`).

Errors: `USAGE` (exit 2), `AUTH_REQUIRED` (2), `AUTOSTART_UNSUPPORTED` (1),
`AUTOSTART_FAILED` (1) and, for `enable`, whatever `up` refuses.

### `mcp-jack`

```
netivri mcp-jack status
netivri mcp-jack add {NAME} --out {FILE} [--url {URL}]
netivri mcp-jack import {NAME} {--public {FILE} | --public-key {KEY}} [--url {URL}] [--enable]
netivri mcp-jack list
netivri mcp-jack rm {NAME}
```

The users of the mcp-jack server, part of the running angel and off until
`mcp-jack.port` is set ([design/mcp-jack.md](design/mcp-jack.md)). It is not a
plain MCP server: a plain MCP client cannot connect, the client has to speak
mcp-jack, and every connection is encrypted. The users are `mcp-jack.users` of
`config.ktav` ([config.md](config.md#mcp-jack-server)). `netivri help mcp-jack`
is the setup guide: server, key, client and the tools of every level.

- `mcp-jack status` reports `enabled`, `bind`, `port`, `access`, `url` and
  `encryption` (always `required`, while the server is on), `angel` (whether one
  runs), `listen` (where it serves) or `error` (why it does not),
  `server_public_key`, `server_kid`, `audience` and `users` (their number).
- `mcp-jack add` makes a key, lists its public half in `mcp-jack.users` and writes
  a credential file (private key, address, server key) to `--out`, which must
  not exist. netivri keeps no copy of the private key. `--url` is the address the
  client will use; without it this machine at `mcp-jack.port`.
- `mcp-jack import` lists the key of a client that made its own: from its public
  key file (`--public`) or given as text (`--public-key`, unpadded base64url).
  Exactly one of the two. `--enable` also turns the server on when it is off, in
  the same write: `mcp-jack.access` becomes `configure` and `mcp-jack.bind` and
  `mcp-jack.port` follow `--url` (a loopback address: this machine only; any
  other: every address; `https` or `.onion`, or no `--url`: 127.0.0.1:7895). A
  server that is on keeps its settings.
- `mcp-jack add` and `mcp-jack import` answer with `user` (`name`, `kid`, `public_key`), `url`,
  `encryption`, `server_public_key`, `server_kid`, `audience` and, for `add`,
  `credential` (the path of the file; its contents are never printed).
- `mcp-jack list` answers `users`; `mcp-jack rm` answers `removed`. A running angel counts
  the change at once.

Errors: `USAGE` (exit 2), `MCP_JACK_USER_INVALID` (2), `MCP_JACK_KEY_INVALID` (2),
`MCP_JACK_USER_NOT_FOUND` (5), `MCP_JACK_USER_EXISTS` (6), `FILE_EXISTS` (6),
`CONFIG_INVALID` (2: `config.ktav` cannot be read or changed).

### `up`

Without `--foreground`, `up` starts the angel: it validates the flags and
the configuration, checks for an already running angel, and otherwise
spawns a detached background process and returns immediately. `up` is safe
to repeat. `--port` and `--bind` override the stored `listen.port` and
`listen.bind` for that run only; the stored values are changed with
`config set` (or in the shell's Settings tab).

```json
{"schema_version": 1, "ok": true,
 "data": {"angel": "running", "pid": 12345, "listen": "127.0.0.1:7890",
          "protocols": ["socks5", "socks4", "http"], "auth": "none",
          "foreground": false, "already_running": false}}
```

`ANGEL_NOT_RESPONDING` (exit 1) means `up` found a state file but the angel's
control endpoint did not answer in time; no angel is spawned or listener started.
Other control-probe failures that do not positively identify an absent angel
(for example a malformed or oversized response) also stop `up` with `INTERNAL`
rather than replacing retained state. Startup is allowed only when the probe
positively confirms that no angel is running. State files are retained for
inconclusive control errors; the control response is capped at 4 MiB.

`foreground` is `true` for `up --foreground`, `false` for the angel. The
foreground mode applies the same control-probe rules: a control timeout returns
`ANGEL_NOT_RESPONDING` before the core or proxy listener starts, and an
inconclusive non-timeout failure returns `INTERNAL`. An angel of another netivri version whose
status answer does not decode in full counts as running when its pid matches the state file:
`up` answers `already_running` (or `ALREADY_RUNNING` for conflicting settings), `--foreground`
refuses with `ALREADY_RUNNING`, and `down` stops it.
`already_running` is `true` when the command found and reused a running
angel (idempotent success, exit 0); these keys are additive and do not
bump `schema_version`. When an angel is already running and the caller
explicitly passed a `--port` / `--bind` that differs from the running
listen address (an explicit `--port 0` means "don't care"), `up` fails with
`ALREADY_RUNNING` (exit 6, hint: `run netivri down first`).

### `up --foreground`

Runs the proxy in the foreground: prints one document on stdout (the same
shape as above, without `already_running`; one line with `--json`), then blocks until SIGINT /
SIGTERM or `netivri down`, then exits 0. It writes the angel log to
`run/netivri.log` as the background angel does, so `netivri logs` shows it, and
keeps the crash traceback the same way; why it did not start is logged too.
It writes nothing to stderr unless the
environment variable `NETIVRI_LOG_STDERR` is set to anything but `0`: then the
log lines (debug included) go to stderr too, for service managers
(`NETIVRI_LOG_STDERR=1 netivri up --foreground`). A log file that cannot be
opened is a warning on stderr, not a failed start. A foreground `up` is not
idempotent: with an angel already running in the same
home it fails with `ALREADY_RUNNING` (exit 6).

`up` also accepts the hidden flag `--handshake {PATH}` (only together with
`--foreground`). It is internal machinery of the angel spawn, not part of
this contract; see [design/angel.md](design/angel.md).

`listen` is the actual bound address: with `--port 0` it is the random free
port that was picked. `netivri status` reports `allowed_clients`, the
effective `listen.allowed_clients` value — which client addresses may
connect; `*` when unrestricted. The angel writes its state to `run/netivri.json` and
its log to `run/netivri.log` inside the state directory. The state file
holds the local control token: mode `0600` on Unix, profile-directory ACL on
Windows; never print it. `auth` is one of:

- `none` — no authentication configured (`auth.login` / `auth.password` empty
  and no `accounts`);
- `enabled` — every configured credential is an argon2id hash (`auth` and
  `accounts` alike);
- `init-pending` — the placeholder `init` is still set for `auth.login`,
  `auth.password` or the password of an account; the first client to
  authenticate claims the credential (see [docs/config.md](config.md), "The
  `init` placeholder").

Credentials, hashes and the config file content are never printed or logged.
A legacy `init` credential claim writes only if both stored fields still match
what the claiming angel loaded; if another command changed either field first,
the claim is refused and the client can retry after the updated configuration
is applied.

### Separate state directories

Everything netivri keeps lives in one state directory: `config.ktav`, the
subscriptions with their URLs (credentials), `stats.db`, the site bindings and
`run/` with the angel's state file, control token and log. A second state
directory is a second, independent netivri: its own settings, tokens, nodes,
statistics and angel, nothing shared with the first. The command line picks the
directory, first match wins:

| # | Source | Directory |
|---|---|---|
| 1 | `--home {DIR}` | `{DIR}`, as given |
| 2 | `--local` | `./.netivri`, created if missing |
| 3 | nothing given, and `./.netivri` is a directory | `./.netivri` |
| 4 | `$NETIVRI_HOME` is set | its value |
| 5 | otherwise | `%APPDATA%\netivri`, `~/.config/netivri` or `~/Library/Application Support/netivri` |

`--home` and `--local` together are a usage error (exit 2). Only the current
directory is looked at in step 3, not its parents, and only a directory counts,
not a file with that name. `--local` creates `./.netivri` with access for the
owner only and a `.gitignore` that ignores everything in it (it holds
credentials); a directory that exists is left as it is. `up` records the
absolute path in the angel it starts, so the angel keeps using that directory
whatever the current directory of later commands is.

`status` and `doctor` print `home` (the directory) and `home_source` (`--home`,
`--local`, `./.netivri`, `NETIVRI_HOME` or `user config directory`), so it is
visible which one a command looked at, which matters once a `.netivri` is picked
up on its own.

```sh
cd ~/work/experiment
netivri up --local --port 0      # a separate angel; ./.netivri is created, any free port
netivri status                   # found through ./.netivri, no flag needed
netivri sub add https://provider.example/sub/{TOKEN} --name main
netivri down                     # stops this directory's angel only

netivri up --home /srv/netivri-a --port 7891   # an explicit directory, any place
netivri status --home /srv/netivri-a
```

A new state directory starts with the defaults, which include port 7890: when
another angel already listens there, give the new one `--port {PORT}` (0 takes
any free port, and `status` shows the address) or set `listen.port` in its
`config.ktav`.

### Flags vs configuration

`up` reads `config.ktav` from the state directory (see [Separate state
directories](#separate-state-directories); [docs/config.md](config.md)). A missing file is
not an error: defaults apply, no proxy authentication, and **no config file
is created**. Explicit `--port` / `--bind` flags override `listen.port` /
`listen.bind`; otherwise the config values are used. Without a config the
defaults stay `127.0.0.1:7890`. A `--bind` that is neither an IP address nor
`localhost` is a usage error. `listen.allowed_clients` from `config.ktav`
applies at start and is picked up by the live reload.

### The dual-protocol port

`up` exposes one local TCP port that speaks both proxy protocols on the same
socket. The protocol is auto-detected from the first byte of each connection:

| First byte | Protocol |
|---|---|
| `0x05` | SOCKS5 |
| `0x04` | SOCKS4 / SOCKS4a |
| anything else | HTTP proxy (plain requests and `CONNECT`) |

Default bind is `127.0.0.1:7890`. TCP only in v1: SOCKS5 `UDP ASSOCIATE` is
accepted but no relay is set up, so UDP through the proxy does not work.

A non-loopback `--bind` is rejected with `AUTH_REQUIRED` unless proxy
authentication is enabled in the configuration: `auth.login` and
`auth.password` set, or at least one account. While any credential is still
the `init` placeholder (the legacy `auth.login`/`auth.password` or the
password of an account) it counts only with `auth.allow_init_remote: true`.
Loopback means `127.0.0.0/8`, `::1` and `localhost`.

### `status`

Reports the live status of the running instance. `home` and `home_source`
say which state directory it asked (see [Separate state
directories](#separate-state-directories)).

The default answer is **short**: enough for people and scripts that want to
know the angel is up and what it serves. The complete view — with the warm
node list, the warm pool counters, `stats` and `affinity` — needs
`netivri status --full`. Both forms accept `--home` (or `--local`) and `--json`; unknown
flags are usage errors.

Short view:

```json
{"schema_version": 1, "ok": true,
 "data": {"angel": "running", "foreground": false, "pid": 12345,
          "listen": "127.0.0.1:7890",
          "protocols": ["socks5", "socks4", "http"], "auth": "none",
          "allowed_clients": "*", "home": "/home/me/.config/netivri",
          "home_source": "user config directory",
          "accounts": [], "route": "direct", "started_at": "2026-10-20T10:00:00Z",
          "uptime_seconds": 3721, "version": "0.1.0",
          "active_accounts": 0, "activity": [],
          "warm": {"alive": 4, "total": 5, "probes": 12, "probe_failures": 1},
          "refresh": {"interval_seconds": 3600, "ok": 3, "failed": 0,
                      "last_at": "2026-10-20T10:45:00Z", "last_error": ""},
          "reload": {"count": 1, "last_at": "2026-10-20T10:02:00Z", "last_error": ""}}}
```

Exactly these fields exist in the short view: `angel` (always `running` on success),
`foreground`, `pid`, `listen`, `protocols`, `auth`, `route` (`direct` or
`node`), `started_at` (RFC3339 UTC), `uptime_seconds` (whole seconds),
`version` (the angel binary's version), `home` and `home_source` (the state
directory this command asked and how it was chosen, see [Separate state
directories](#separate-state-directories)), `allowed_clients` (which client
addresses may connect; `*` when unrestricted), `accounts` (see `account`; each
record has `{"login", "provider", "exit_country", "exit", "allowed_clients", "chain"}`,
sorted by login; `chain` is `{"pre_socks5", "pre_socks5_source",
"pre_socks5_auth", "post_socks5", "post_socks5_source", "post_socks5_auth"}` (a `_source` is `account`, `provider`, `global`, `none` or `direct`; `varies` means providers resolve differently). Pre/post values are redacted arrays of `scheme://host:port`; `auth` says whether any URL had credentials), `active_accounts`, `activity`, the summary form of `warm`, `refresh`
and `reload`. While the mcp-jack server is on (`mcp-jack.port`, see `mcp-jack`),
`mcp-jack` is
`{"listen", "access", "error"}`: where it serves, or why it does not. The full view (`--full`) adds, next to everything above: the full
`warm` (the pool counters and `nodes[]`), `stats` and `affinity`. `servers` is
an optional array in both short and full views: omitted when no server is
running. Each item has `name`, `protocol`, `listen`, `accounts` (account login
array), `connections` (integer active connections), `dropped_clients` (unsigned
integer count combining clients rejected by allowed-client policy and dropped UDP
packets), plus shared-endpoint `members`, `default`, `unclassified` and
`slow_first_byte`. The selection
fields of the planned shape below are not included
yet; they arrive with `netivri use`.

Each account record also has `hop_pools` when the route of the account has a role with more than
one hop (the field is omitted otherwise, so single-hop routes show nothing new): an array with one
item per pool, `pre` pools before `post` pools, each
`{"role", "hop_count", "active_count", "quarantined_count", "unpersistable_count", "hops"}`.
`quarantined_count` also counts the hops being probed; `unpersistable_count` is omitted when zero.
`hops` is sorted by the hop's opaque key and each item is
`{"id", "state", "trips", "next_revival_seconds"}`: `id` is the first eight characters of the
hop's opaque key (the one the `hop pre 1a2b3c4d quarantined` log lines show; omitted for a hop the
hop state files cannot hold), `state` is `active`, `quarantined` or `probing`, `trips` how often the
hop was quarantined in a row, and `next_revival_seconds` the whole seconds (rounded up, `0` when
due) until the next revival probe of a quarantined hop; it is omitted for active and probing
hops. Accounts that share a route report the same pools; two pools with different providers or lists on one
route stay separate items. A hop is never shown by URL, host or credentials. Both the short and the
full view carry these fields.

The top level of the status data has `hop_pools` of the same shape for the global default route
(connections without an account route, the `MATCH` rule) when its post list has more than one hop;
it is omitted otherwise. `doctor` names that pool `default route` where an account pool shows its
logins, and the Service tab lists it as a `default route` line under the accounts.

Example of one account record (`chain` left out) with a post pool of three hops, one of them quarantined:

```json
{"login": "alice", "provider": "main", "exit_country": "DE", "exit": "route", "allowed_clients": "*",
 "hop_pools": [{"role": "post", "hop_count": 3, "active_count": 2, "quarantined_count": 1,
                "hops": [{"id": "1a2b3c4d", "state": "active", "trips": 0},
                         {"id": "5e6f7a8b", "state": "quarantined", "trips": 2, "next_revival_seconds": 42},
                         {"id": "c0ffee00", "state": "active", "trips": 0}]}]}
```

`status` reports effective account exit modes (`route` or `direct`); `account show` reports the configured mode and direct accounts have no node tiers.

Example server item (the same shape appears in short, full and watch JSON):

```json
{"name":"edge","protocol":"shadowsocks","listen":"127.0.0.1:8388","accounts":["alice"],"connections":2,"dropped_clients":0}
```

Text watch adds a `Servers` table for running listeners. Watch JSON includes `servers` only when nonempty. Server
status contains operational details, not credentials.

Scripts that read `warm.nodes`, `stats` or `affinity` must pass `--full`.

`angel` is `running` even while no core is available; during that interval,
status may include `core: "down"`. `reload.last_error` reports why the latest
core start/reload failed. After a failed replacement and failed rollback, the
control process stays running while no core is available and retries the
previous good configuration after 1 second, doubling the delay to a 30-second
cap. It warns on the first and every fifth consecutive failure. A successful
recovery clears `last_error` and logs at INFO. A newer valid configuration on
disk is attempted immediately and replaces the recovery target; `down` cancels
retries.

Even when a replacement fails and the old core is restored (or background
recovery is still retrying), the newest valid file configuration remains the
source for subscription definitions and `fetch.update_interval`. The applied
core may still be running the previous configuration; status `refresh` describes
the current valid file configuration, not necessarily what the core has applied.

`refresh` (`{"interval_seconds", "ok", "failed", "last_at", "last_error"}`) and
`reload` (`{"count", "last_at", "last_error"}`) describe how the angel keeps
itself up to date. The angel re-fetches every subscription once per
`fetch.update_interval` (one hour by default, `interval_seconds` is `0` when
it is `off`; see [config.md](config.md)); `ok` and `failed` count those
refreshes, `last_at` is the time of the latest one (RFC3339 UTC) and
`last_error` its failure (`CODE: message`, never a URL), empty after a success.
A fetch that fails on the way (a timeout, a reset) is tried once more after 5
seconds; a failed refresh is tried again after 10 minutes (sooner than the
interval). While the stored list is younger than twice the interval, the failure
is an `INFO` line (`subscription main: refresh failed after 30.1s (two tries):
FETCH_FAILED: request to sub.example failed: request failed: timeout (direct, waiting for the answer); the list of 41m ago stays, next try in 10m`);
the parenthesis says the path (`direct` or `via proxy`) and the phase the fetch stood in (`resolving the name`,
`connecting`, `TLS handshake`, `sending the request`, `waiting for the answer`, `reading the answer`,
`reading the body`), so a timeout of the host can be told from one on the way to it; it is a `WARN`
with the third failure in a row, with a list older than twice the interval, or
without any list, so `doctor` warns only for a failure that lasts. While the failures go on, a subscription writes one `WARN`
at the first and then one an hour (the line says so: `the next failures are DEBUG, a WARN again in 1h00m`); the
others are `DEBUG` lines. A successful refresh says how long it took (`refreshed, 22 nodes in 4.2s`) and, after
failures, how many it ended (`, after 35 failed refreshes in a row (6h12m)`). A fetched list
that would leave an account without nodes is rejected and the old list stays. `reload.count` is how many times the angel applied changed
files: new nodes and routes in place, keeping the open connections, and
accounts, passwords or the port by restarting its listener; `last_at` the
latest of them, and `last_error` why the newest files are not applied
(an invalid `config.ktav`, a route without nodes); it is empty when the files
on disk are what runs. A refresh that brings the same nodes, or only different
node names, changes nothing and does not count.

`stats` (`{"path", "dropped"}`) is full-only and present while the statistics
store is open;
`dropped` counts samples lost to a full write queue. `affinity`
(`{"bindings", "rebinds", "returns", "hedges", "hedge_wins", "restored", "saved_at"}`) is
also full-only and present while an account has a route: the number of
site-to-node bindings held now, how many times a binding moved to another node
because its node was down, how many times a binding went back to a better tier
(`returns`, see `docs/design/node-stats.md`), how many second dial attempts (to the same node)
were started for a slow handshake and how many dials such an attempt won.
`restored` is how many persisted bindings were loaded when the core last
started (an angel start or a reload); the angel stores the bindings in the
statistics database by node label every 30 seconds and once more before it
closes, so a site keeps its exit node across restarts and reloads. `saved_at`
is the time of the last successful write (RFC3339 UTC), omitted until one
succeeds (see [design/node-stats.md](design/node-stats.md)).

`activity` and `active_accounts` answer "who is using the proxy now, and
through what". `activity` has one record per account, sorted by login, and
`active_accounts` counts those with open connections:

```json
{"active_accounts": 1,
 "activity": [
  {"login": "alice", "active": true, "connections": 3,
   "upload_bytes": 20480, "download_bytes": 1048576,
   "providers": ["main"], "countries": ["DE", "NL"],
   "nodes": [
     {"node": "main/a1b2c3", "name": "Germany 1", "provider": "main", "country": "DE",
      "connections": 2, "upload_bytes": 16384, "download_bytes": 917504},
     {"node": "main/d4e5f6", "provider": "main", "country": "NL",
      "connections": 1, "upload_bytes": 4096, "download_bytes": 131072}]},
  {"login": "bob", "active": false, "connections": 0,
   "upload_bytes": 0, "download_bytes": 0,
   "providers": [], "countries": [], "nodes": []}]}
```

An account is `active` while it has open connections. `nodes`, `providers`
(the subscriptions) and `countries` list what those connections use right now,
the busiest node first, each provider and country once, in the order of the
nodes; they are empty for an idle account, and the byte counts are those of the
open connections, not totals. `node` is the label of `node list` and `stats`
(`{PROVIDER}/{NODE_ID}`); `name` is the display name the subscription gives the node,
cleaned of control characters and capped at 64 characters, and is omitted when
the node has none. Traffic of an account without a route is `direct`
(or `node` when the whole instance goes through one node), with no provider
and country. `activity` is present while the listener runs. The configured
provider and exit-country lists stay in `accounts`.

#### `status --watch`

`netivri status --watch [--interval {DURATION}]` keeps running and prints one
frame per tick (default every 2s, `--interval` between 1s and 60s, Go
durations) until it is interrupted or the angel stops. Each frame is the
activity view: one row per account, sorted by login, with the state
(`active`/`idle`), the open connections, upload and download per second
(the delta of the byte counters of two polls over the real elapsed time,
`B/s`, `KiB/s` or `MiB/s`; blank on the first frame and `0` after a negative
delta, which an angel restart or closed connections causes), the busiest
nodes (at most 3, then `+N more`) and the countries. A header line carries
the listen address, the uptime and `active_accounts`.

On a terminal every frame clears the screen first; otherwise frames are plain
text separated by a blank line, so a redirect keeps every frame. The text
frame is ASCII: a node display name that is not ASCII shows with every
non-ASCII rune as `?` (`??? 1`); `--json` keeps the original name.

`netivri status --watch --json` prints one JSON object per line instead:

```json
{"time": "2026-10-25T12:00:02Z", "active_accounts": 1,
 "accounts": [{"login": "alice", "active": true, "connections": 2,
               "up_bytes_per_s": 2048.0, "down_bytes_per_s": 524288.0,
               "nodes": [{"node": "main/a1b2c3", "name": "Germany 1",
                          "provider": "main", "country": "DE", "connections": 2,
                          "upload_bytes": 4096, "download_bytes": 1048576}]}]}
```

`up_bytes_per_s` and `down_bytes_per_s` are `null` on the first frame.

At the start a not-running angel is the usual `ANGEL_NOT_RUNNING` error,
exit 4. If the angel stops while watching, the watch prints a final line
(`angel stopped`, or `{"stopped": true, "time": ...}` with `--json`) and
ends with `ANGEL_NOT_RUNNING`, exit 4. "Stopped" means the state file is
gone, the control channel answers for another pid, or nothing listens on
the control port (connection refused: a crashed angel leaves its state
file behind). Timeouts and every other error are only a warning line and
are retried on the next tick, and three consecutive failures end the watch
with `INTERNAL`, exit 1. The same retry rule covers a failed first poll;
the watch never removes the state file. `--watch` cannot be combined with
`--full`, and `--interval` without `--watch` is a usage error.

`warm` is present while the angel keeps country nodes warm (an account has an
exit country): background probes of every node proxy through the node itself,
every 45 seconds (a node that stays down is probed less and less often:
45 s, 90 s, 3 m, then every 10 minutes, until a probe or a real dial
succeeds again; a fallback node that carries no traffic is probed every 3 minutes
while it answers; a server that two providers or two accounts list identically is
probed once). The short view carries only the summary
`{"alive", "total", "probes", "probe_failures"}`: how many of the `total`
nodes' last probe succeeded, and how many probes ran and failed. With
`--full`, `warm` has the counters
`{"probes", "probe_failures", "pool_hits", "pool_misses", "pool_discards",
"nodes": [{"name", "alive", "down", "delay_ms", "label", "provider", "country",
"node_name"}]}`. `down` is the routing state (omitted when unknown): a node whose last
probe failed once is not `alive` but not `down` either. `nodes[].name` is an internal proxy
name (`netivri-r{R}-{N}`, the route and the node index), never a provider name; `delay_ms` is `0` until a
probe succeeded. `label` is `{PROVIDER}/{NODE_ID}`, the label of `node list`
and `stats`; `provider` and `country` name the node's subscription and exit
country; `node_name` is the display name the subscription gives the node,
cleaned of control characters and capped at 64 characters, and is omitted when
the node has none. An instance without account routes has no labels, and
`label` is omitted on every node. The pre-dial pool is off in the angel (`pool_*` stay `0`).
The probes request `http://www.gstatic.com/generate_204` through each node. A probe that
fails is tried once more at once, against `http://cp.cloudflare.com/generate_204` and
with twice the timeout (10 s); only a failure of both counts in `probe_failures`, makes
the node count toward going down and shows in `stats` uptime. One slow or unreachable
target does not make a working node look down.

When no angel is running: error `ANGEL_NOT_RUNNING` on stderr, exit 4
(start it with `netivri up`). A stale state file (dead pid, no live control
answer: connection refused, another pid) counts as not running and is removed. An angel that
only answers too slowly (busy reloading) is not gone: `ANGEL_NOT_RESPONDING`, exit 1, and its
state file stays. An angel started by another netivri version whose status this version cannot
decode is running too: `ANGEL_OUTDATED`, exit 1, with its pid and version in the message; `doctor`
fails its `angel` check with the same text. Restart it with `netivri restart`.

Planned shape once node selection and subscriptions are wired in (additive
to the fields above):

```json
{
  "node": {"id": "a1b2c3", "name": "🇩🇪 Germany 1", "protocol": "vless",
           "exit_country": "DE", "exit_ip": "203.0.113.7", "latency_ms": 48},
  "mode": "fastest",
  "country": "DE",
  "subscriptions": [
    {"name": "main", "nodes": 24, "updated_at": "2026-10-19T10:00:00Z",
     "upload": 1073741824, "download": 5368709120, "total": 107374182400,
     "expire": "2026-11-19T00:00:00Z"}
  ]
}
```

### `down`

Stops the angel through its control channel and waits until it is gone.
Idempotent.

```json
{"schema_version": 1, "ok": true,
 "data": {"angel": "stopped", "was_running": true, "pid": 12345}}
```

With nothing running: `{"angel": "stopped", "was_running": false}`, exit 0.
`pid` is present only when something was running. If the angel does not
stop within 15 seconds: `ANGEL_STOP_TIMEOUT` (exit 1). `down` never kills
by pid.

### `restart`

Stops the angel like `down`, waits until it is gone and starts a new
background angel like `up`. With nothing running it only starts one. The new
angel reads `config.ktav` again, so a new version of netivri and the settings
that a running angel cannot change in place take effect. Open connections end
when the old angel stops.

`restart` takes the flags of `up` except `--foreground`, which is a usage
error. It does not remember the flags of the earlier `up`: `--port` and
`--bind` are given again, or the stored `listen.port` and `listen.bind` apply
(this is also how the port of a running angel is changed:
`netivri restart --port 7891`). Everything `up` would refuse (a bad flag,
`AUTH_REQUIRED`, `CONFIG_INVALID`, `NO_NODES_FOR_COUNTRY`) is refused before the
running angel is touched.

```json
{"schema_version": 1, "ok": true,
 "data": {"angel": "running", "pid": 12346, "listen": "127.0.0.1:7890",
          "protocols": ["socks5", "socks4", "http"], "auth": "none",
          "foreground": false, "was_running": true, "previous_pid": 12345}}
```

`was_running` is `false` and `previous_pid` is absent when nothing was running.
Errors: `ANGEL_NOT_RESPONDING` (exit 1) when the angel runs but does not answer in
time (nothing is stopped or started); `ANGEL_STOP_TIMEOUT` (exit 1) when it does not
stop within 15 seconds (nothing is started); a start that fails after the old angel
was stopped (`ANGEL_START_FAILED`, exit 1) says so in its message and hints to run
`netivri up` once the cause is fixed.

### `node list` (after angel integration)

```json
{"nodes": [
  {"id": "a1b2c3", "name": "🇩🇪 Germany 1", "sub": "main", "protocol": "vless",
   "country": "DE", "country_source": "exit",
   "latency_ms": 48, "alive": true, "tested_at": "2026-10-19T10:05:00Z"}
]}
```

Until the angel serves health checks, `node list` prints the stored-node
shape documented below.

`country_source` is one of `exit` (checked through the node), `geoip` (GeoIP
of the server address, i.e. the entry point) or `name` (parsed from the node
name). Prefer `exit`.

### `sub rename`

```
netivri sub rename {OLD} {NEW}
```

Renames a subscription. The accounts that list it as a provider follow the new name and its stored nodes move with it. The new snapshot is written first, then the configuration, and the old snapshot is removed last, so a failure at any step leaves the old name working. A name that is already used is `SUB_EXISTS_NAME` (exit 6), an unknown name `SUB_NOT_FOUND` (exit 5), the same name (also one that differs only in letter case: such names share one snapshot file on case-insensitive filesystems) or an invalid new name `USAGE` (exit 2). Output: `{"name": "work", "renamed_from": "main"}`.

```sh
netivri sub rename main work
```

### `sub set`

```
netivri sub set {SUBSCRIPTION} [--url {URL}] [--via {PROXY|none}]
```

Changes the connection settings of one subscription without fetching it. `--url` replaces the subscription URL (a credential, never printed), `--via` the proxy of this provider (by default the reserve used when the direct fetch fails, see `fetch.mode`; `none` removes it; `fetch.proxy` still applies). At least one is required (exit 2); a side that is not given stays as it is. An invalid URL or proxy is `CONFIG_INVALID` (exit 2) and never echoes the value; an unknown name is `SUB_NOT_FOUND` (exit 5). Output: `{"name": "main", "changed": ["url", "via"]}`. Run `netivri sub update {SUBSCRIPTION}` afterwards to fetch the nodes from the new URL.

```sh
netivri sub set main --url https://provider.example/sub/{TOKEN}
netivri sub update main
netivri sub set main --via none
```

### `sub set-socks5`

```
netivri sub set-socks5 {SUBSCRIPTION} [--pre {URL|none|inherit} ...] [--post {URL|none|inherit} ...]
netivri sub set-socks5 {SUBSCRIPTION} [--add-pre {URL} ...] [--remove-pre {INDEX} ...] [--add-post {URL} ...] [--remove-post {INDEX} ...]
```

Sets up to 16 ordered pre/post candidates per side; repeat replacement flags
for the full list. Entries are alternatives, not serial hops. `none` clears
inherited candidates, and setter-only `inherit` clears the provider's own list.
The account/provider/global cascade uses full replacement, never merging.
Add/remove operations use one-based positions in the original list; duplicate
indexes reject the operation. Replacement/add/remove cannot be mixed on a side,
and removing the final scoped entry restores inheritance. Legacy scalar URLs
remain supported. The Providers shell picker supports replacement, add,
remove, inherit and none without reordering. Results contain redacted arrays;
a running angel applies changes within a few seconds.

### `sub add`

```
netivri sub add {URL} [--name {NAME}] [--via {PROXY}] [--pre-socks5 {URL|none} ...] [--post-socks5 {URL|none} ...]
```

`--pre-socks5` and `--post-socks5` set the provider's ordered candidate lists;
repeat flags for up to 16 URLs per side, and use `none` alone to clear
inherited candidates. These flags are ignored when the subscription URL is
already configured.

Fetches the subscription through `--via` if given, otherwise through
`fetch.proxy` from `config.ktav`; strict: with no proxy the fetch is
direct and environment proxies are never consulted. The body is parsed
and stored; only then is the subscription appended to the config. A
missing config file is created by the first successful add. If anything
fails, nothing is added and the config file is not touched.

Idempotent by URL: an already configured URL is re-fetched and re-stored
under its existing name (a given `--name` is ignored) and reported with
`"existing": true`. A different URL with an already used explicit
`--name` is `SUB_EXISTS_NAME`. Without `--name` the name is derived from
the URL host (lower-case, characters outside `A-Za-z0-9._-` become `-`,
at most 64 characters, made unique with a numeric suffix).

```json
{"name": "provider.example", "added": true, "existing": false,
 "nodes": 24, "skipped": 2, "countries": {"DE": 12, "NL": 8, "unknown": 4}}
```

`skipped` counts banner and invalid entries dropped by the parser; nodes
without an inferable country are counted under `"unknown"`.

### `sub list`

```json
{"subscriptions": [
  {"name": "main", "host": "provider.example", "via_set": true,
   "pre_socks5": ["socks5://proxy.example:1080"], "post_socks5": [],
   "nodes": 24, "fetched_at": "2026-10-19T10:00:00Z",
   "quota": {"used": 123, "total": 107374182400, "expire": "2026-12-31T00:00:00Z"}},
  {"name": "backup", "host": "other.example", "via_set": false,
   "pre_socks5": [], "post_socks5": ["none"],
   "nodes": null, "fetched_at": null, "quota": null}
]}
```

The URL and the via proxy are never printed: only the host of the
subscription URL and a `via_set` boolean. `pre_socks5` and `post_socks5` are always-present redacted arrays,
including `[]` when unset and `["none"]` when disabled. `nodes` / `fetched_at`
are `null` when no snapshot is stored for the subscription. `quota` carries
what the provider reports in its `subscription-userinfo` header: `used`
(upload plus download bytes), `total` (bytes, `null` when the provider
sends none) and `expire` (RFC3339 UTC, `null` when absent). It is `null`
when the provider sends no such header.

### `sub update`

```
netivri sub update [{SUBSCRIPTION} | --all]
```

Re-fetches and re-stores; with a name only that subscription, with
`--all` or no argument all subscriptions in config order. A failed
subscription keeps its old stored snapshot. A running angel does the same by
itself once per `fetch.update_interval` and applies the stored result to its
routes within a few seconds, so this command is for refreshing on demand.

```json
{"results": [
  {"name": "main", "ok": true, "nodes": 24, "skipped": 1, "error": null,
   "quota": {"used": 123, "total": 107374182400, "expire": "2026-12-31T00:00:00Z"}},
  {"name": "backup", "ok": false, "nodes": null, "skipped": null, "quota": null,
   "error": {"code": "FETCH_HTTP_STATUS", "message": "unexpected HTTP status 403"}}
]}
```

`quota` carries what the provider reports in its `subscription-userinfo`
header: `used` (upload plus download bytes), `total` (bytes, `null` when
the provider sends none) and `expire` (RFC3339 UTC, `null` when absent).
It is `null` when the provider sends no such header or the fetch failed.

Exit 0 when all succeeded. When any subscription fails, the results
object is still printed on stdout and the command ends with
`SUB_UPDATE_FAILED` (exit 3) on stderr.

### `sub rm`

```json
{"removed": "backup"}
```

Removes the subscription from the config and deletes its stored
snapshot. `SUB_NOT_FOUND` when the name is not configured.

### `node list`

```
netivri node list [--sub {SUBSCRIPTION}] [--country {COUNTRY}] [--alive]
```

Prints the stored nodes of all configured subscriptions (or only
`--sub {SUBSCRIPTION}`), in a stable order: subscription order, then provider order.
`--country` filters case-insensitively by ISO 3166-1 alpha-2 code parsed
from the node names. `--alive` is reserved for future health checks and
is rejected as a usage error for now.

```json
{"nodes": [
  {"id": "a1b2c3d4e5f6", "name": "🇩🇪 Frankfurt 1", "type": "ss",
   "server": "provider.example", "port": 8388, "country": "DE", "sub": "main"}
], "count": 24}
```

Raw proxy mappings (credentials) are never printed.

## Exit codes

| Code | Meaning |
|---|---|
| 0 | Success |
| 1 | Unexpected internal error |
| 2 | Invalid arguments or usage, including `NOT_A_TERMINAL` when interactive mode has no terminal |
| 3 | Network error (subscription fetch, node test) |
| 4 | Angel not running (for commands that need it) |
| 5 | Not found (subscription, node, country with no nodes) |
| 6 | Conflict (port in use, angel already running with other settings) |
| 7 | `doctor`: at least one check failed (the document on stdout says which) |

## Error codes

| Code | Exit | Meaning |
|---|---|---|
| `USAGE` | 2 | Bad flags or arguments |
| `NOT_A_TERMINAL` | 2 | Interactive mode requested without terminal stdin and stdout; the hint recommends plain commands or `--json` |
| `AUTH_REQUIRED` | 2 | Non-loopback `--bind` rejected because no proxy authentication is configured |
| `FETCH_URL_INVALID` | 2 | Subscription or proxy URL is not a valid http(s)/socks5(h) URL |
| `FETCH_PROXY_FAILED` | 3 | The configured proxy could not be reached or negotiated with |
| `FETCH_FAILED` | 3 | Request to the subscription server failed |
| `FETCH_HTTP_STATUS` | 3 | Subscription URL returned a non-2xx status |
| `SUBSCRIPTION_EMPTY` | 3 | No valid nodes in the subscription body |
| `SUBSCRIPTION_TOO_LARGE` | 3 | Subscription body exceeds 16 MiB |
| `SUBSCRIPTION_TOO_MANY` | 3 | Subscription has more than 5000 nodes |
| `SUB_NOT_FOUND` | 5 | No subscription with that name |
| `SERVER_NOT_FOUND` | 5 | No server with that name (`server show`, `update`, `link`, `rotate`, `remove`) |
| `ACCOUNT_INVALID` | 2 | Invalid account login |
| `COUNTRY_INVALID` | 2 | Invalid country code |
| `CONFIG_INVALID` | 2 | Invalid configuration or account fields. When another field change conflicts with a direct account exit, the error carries a hint to run `netivri account set-exit {ACCOUNT} route` first. |
| `ACCOUNT_NOT_FOUND` | 5 | No account with that login |
| `ACCOUNT_EXISTS` | 6 | Account already exists with conflicting settings; `account clone` onto an existing login |
| `SUB_EXISTS_NAME` | 6 | `sub add --name` already used by a different URL |
| `SUB_IN_USE` | 6 | `sub rm` of a subscription that is the provider, or one of the providers in the list, of an account (nothing is removed; hint: `netivri account set-provider {ACCOUNT} --none`) |
| `SUB_UPDATE_FAILED` | 3 | At least one subscription failed to update (results still printed on stdout) |
| `SUB_SNAPSHOT_INVALID` | 1 | A stored snapshot exists but is corrupt or unreadable (a missing one is not an error); `sub update` rewrites it |
| `NODE_NOT_FOUND` | 5 | No node with that id or name |
| `NODE_INVALID` | 2 | A stored node cannot be used by the core (unsupported type or a malformed mapping); the message names only the type and the server shape, never a secret |
| `NO_NODES_FOR_COUNTRY` | 5 | `up`: an account has no route because no stored node matches its provider and/or country (a bound provider that is not configured or holds no snapshot counts too); the nodes need not be alive. A route with an effective pre proxy chain skips nodes that dial UDP (hysteria, hysteria2, tuic, shadowquic, wireguard always; mieru with `transport: UDP`; openvpn with `proto` absent, `udp` or `udp4`; trusttunnel with `quic: true`; masque except `network: h2`; vmess with `network: mkcp` or `kcp`; vless with `network: xhttp` and HTTP/3, only when the TLS ALPN is exactly `h3`, upload or download; ss with exactly kcptun) because a chain hop is TCP-only; a mixed route keeps its TCP nodes, and the error appears only when no usable node remains, the message saying the nodes dial UDP and not a missing UDP capability. `account set-country` and `account set-provider` return it, before writing anything, when an account would be left in that state — the global pre chain counts too |
| `NO_ROUTE` | 5 | `diag dial`: the account has no route (neither provider nor exit country) |
| `DIAG_FAILED` | 3 | `diag dial`: the run could not proceed (for example an unusable node mapping) |
| `NODE_UNREACHABLE` | 3 | Test through the node failed |
| `ANGEL_NOT_RUNNING` | 4 | Run `netivri up` first |
| `STATS_UNAVAILABLE` | 5 | `stats`: no statistics database exists yet (nothing was recorded) |
| `LOG_NOT_FOUND` | 5 | `logs`: the angel has not written a log yet |
| `ALREADY_RUNNING` | 6 | An angel is already running; `up` requested conflicting settings (or was `--foreground`) |
| `ANGEL_START_FAILED` | 1 | The angel child exited or failed before reporting startup; details in `run/netivri.log` of the state directory |
| `ANGEL_START_TIMEOUT` | 1 | The angel did not report startup within 15 s |
| `ANGEL_STOP_TIMEOUT` | 1 | The angel did not stop within 15 s after `down` |
| `ANGEL_NOT_RESPONDING` | 1 | `status`, `down` or `up`: the state file names an angel whose control endpoint did not answer within 2 s (busy, for example reloading); retry in a moment. Nothing is removed, stopped or spawned |
| `ANGEL_OUTDATED` | 1 | `status`: the angel runs another netivri version and its status answer does not decode in this one; the message names its pid and version. Restart it with `netivri restart`. `down` and `restart` stop such an angel and `up` reports it as already running |
| `PORT_IN_USE` | 6 | Listen port is taken |
| `SERVER_PORT_AMBIGUOUS` | 6 | A shared TCP port cannot be classified: TLS match keys overlap, or a member that is not the default has no explicit SNI that its link sends (an IP literal is never sent as SNI). Set or change `sni`, or mark one member as the default; a default does not resolve overlapping keys. |
| `MCP_JACK_USER_INVALID` | 2 | `mcp-jack add` / `mcp-jack import`: not a valid user name |
| `MCP_JACK_KEY_INVALID` | 2 | `mcp-jack import`: the file cannot be read, or the file or `--public-key` is not the public key of a user |
| `MCP_JACK_USER_NOT_FOUND` | 5 | `mcp-jack rm`: no user with this name |
| `MCP_JACK_USER_EXISTS` | 6 | `mcp-jack add` / `mcp-jack import`: the name or the key is already registered |
| `FILE_EXISTS` | 6 | `mcp-jack add`: the credential file already exists; nothing is overwritten |
| `AUTOSTART_UNSUPPORTED` | 1 | `autostart`: this system has no autostart netivri can use (Android, Linux without systemd) |
| `AUTOSTART_FAILED` | 1 | `autostart`: the system refused to read, write or remove the entry |
| `DOCTOR_FAILED` | 7 | `doctor`: at least one check failed (the document is still printed on stdout) |
| `INTERNAL` | 1 | Bug; details in `netivri logs` |

## Idempotency

- `sub add` with an existing URL returns the existing subscription, exit 0.
- `up` when the angel already runs is idempotent: it reports the running
  instance with `already_running: true`, exit 0. Explicit `--port` / `--bind`
  flags that differ from the running listen address are `ALREADY_RUNNING`
  (exit 6); `--port 0` explicitly means "don't care". `up --foreground` is
  not idempotent and always fails with `ALREADY_RUNNING` (exit 6) when a
  angel runs.
- `down` when not running: exit 0.
- `status` when not running: `ANGEL_NOT_RUNNING`, exit 4.
- `use` with the current selection: exit 0.
- `account add` with the same login, provider and country, repeated `account
  set-country` with the same country and repeated `account set-provider` with
  the same provider: exit 0; `account clone`, `account rm` and `sub rm` are not
  idempotent.

## Security

- The proxy binds to `127.0.0.1` by default. Binding elsewhere requires
  configured proxy authentication (`auth.login` / `auth.password` in
  `config.ktav`; the password may be `init`), otherwise `up` exits with
  `AUTH_REQUIRED`.
- Proxy authentication guards who may **use** the proxy; `listen.allowed_clients`
  (and the per-account `allowed_clients`) guard which addresses may **connect at
  all**. A refused connection is closed before any handshake, before
  authentication, and an account rule is enforced before a password is verified
  or an `init` placeholder claimed (see [config.md](config.md), "Allowed
  clients").
- The control channel is a loopback HTTP server (`127.0.0.1` only, random
  port) guarded by a bearer token that lives only in
  `{HOME}/run/netivri.json` (mode `0600` on Unix). Every request must carry
  the token; the Host header must match the listener. No remote control API.
- The angel log (`{HOME}/run/netivri.log`, read with `netivri logs`) records
  lifecycle and housekeeping lines only: start and stop with pid, listen
  address and reason, applied and rejected configuration changes, subscription
  refreshes. No tokens, no credentials, no subscription URLs.
- Subscription URLs contain secrets: they are stored in the state directory
  only and are redacted in all output (`https://provider.example/sub/****`).
- The statistics database holds, besides traffic counters, the persisted
  site bindings: which sites (hostnames) each account visited and when.
  They stay in `{HOME}/stats.db` only, expire with the binding lifetime
  (24 hours idle; stale rows are deleted on every write and load) and are
  never printed: `status` reports only counts and times, `netivri stats` has
  no binding view, and the angel log names no sites at `INFO` or above (at
  `DEBUG` it names, as `host:port`, the destinations that get no answer from a
  node, see `netivri help logs`).

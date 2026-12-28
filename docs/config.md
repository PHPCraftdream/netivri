# Configuration file reference

netivri stores its settings in [Ktav](https://github.com/ktav-lang/spec)
0.9.0, a plain-text key/value format with `##` whole-line comments and
dotted keys (`docs/design/config-ktav.md` records why Ktav was chosen).
The file is read with the official Go binding
(`github.com/ktav-lang/golang`) and is safe to edit by hand. Changes to existing settings preserve unrelated comments and formatting.

## Location

- `netivri config path` prints it; it is always
  `{HOME}/config.ktav`.
- `{HOME}` is, first match wins: `--home {DIR}`; `./.netivri` with `--local`
  (created) or when that directory exists in the current directory; `$NETIVRI_HOME`;
  otherwise `%APPDATA%\netivri` (Windows) or `$XDG_CONFIG_HOME/netivri`
  (`os.UserConfigDir()`). A separate directory is a separate netivri, see
  [cli.md](cli.md), "Separate state directories".
- A missing file is not an error: safe defaults apply
  (`netivri config get` shows the effective values).

## Editing from the command line

`netivri config get [{KEY}]` prints the effective values: those of the
file, or the defaults when the file is missing. Without {KEY} all five
groups (`listen`, `auth`, `fetch`, `chain`, `mcp-jack`) are printed; with a {KEY} only
the group that holds it. `auth.password` appears only as `set` or
`not set` — the hash and the `init` placeholder are never shown. `fetch.proxy`
appears as `scheme://host:port` with an `auth` boolean. The redacted value
fields of `chain.pre_socks5` and `chain.post_socks5` are arrays of
`scheme://host:port`; their `auth` boolean indicates whether a URL contained
credentials. This output shape applies to singleton values too. An empty
`fetch.update_interval` means the default of one hour applies.

`netivri config set {KEY} {VALUE}` changes one global setting. The whole
candidate configuration is validated exactly like this file, and it is
written only when valid. For `chain.pre_socks5` / `chain.post_socks5`, this
command accepts one URL, `none`, or empty to clear; edit the Ktav field as an
array to configure multiple URLs. Up to 16 URLs per side are accepted. A
legacy scalar URL loads as a singleton list and singleton lists render back as
scalars. `none` or `[none]` disables a side and must stand alone. Empty or
absent scoped lists inherit. A plain `auth.password` is stored as an argon2id
hash and never echoed; the literal value `init` stores the placeholder that
waits for the first client.

The answer reports `restart_needed` from the config key's static metadata, not
from the routes currently using the value: `listen.*`, `auth.login`/`auth.password`
and `chain.post_socks5` are marked restart-needed; `auth.allow_init_remote`,
`fetch.proxy`, `fetch.mode`, `fetch.update_interval` and `chain.pre_socks5` are not. Thus a
changed `chain.post_socks5` conservatively reports `restart_needed: true`, even
when the running core applies the change in place (it does while the listener
routes in rule mode, with account routes or a global post, before and after the
change; the first global post of a listener without routes, or removing the
last, restarts it). A running angel notices the written file within a few
seconds and applies it; the command itself never restarts anything.

## Fields

| Field | Type | Default | Meaning |
| --- | --- | --- | --- |
| `listen.bind` | string | `127.0.0.1` | Address the mixed HTTP/SOCKS5 proxy binds. An IP address or `localhost`. Keep it on loopback unless you understand the exposure. |
| `listen.port` | integer | `7890` | Proxy port, 1–65535. HTTP and SOCKS5 are served on the same port. |
| `listen.allowed_clients` | string | `*` | Client addresses that may connect to the proxy: comma-separated rules (`*`, `loopback`, an exact address, an IPv4 whole-octet mask such as `192.168.1.*`, or a CIDR prefix such as `10.0.0.0/8`); see below. |
| `auth.login` | string | *(empty)* | Proxy username. A literal, or the placeholder `init` (see below). Empty together with `auth.password` means: no authentication. |
| `auth.password` | string | *(empty)* | Proxy password: `init`, or an argon2id PHC hash (starts with `$argon2id$`). Plaintext passwords are rejected by validation. |
| `auth.allow_init_remote` | boolean | `false` | Permit the `init` placeholder on a non-loopback bind. |
| `fetch.proxy` | string | *(empty)* | Proxy for all outgoing subscription fetches; `fetch.mode` says how it is used. One of `socks5://`, `socks5h://`, `http://`, `https://`, optionally with `user:password@` credentials. |
| `fetch.mode` | string | *(empty)* = `reserve` | How a subscription fetch uses a proxy (`fetch.proxy`, or the `via` of the provider). `reserve`: the fetch goes directly and takes the proxy only after the direct attempt could not connect, broke off, or was refused for the address (HTTP 403, 429, 451); with no proxy there is no reserve. `proxy`: only through the proxy, never directly (the provider never sees this machine's address). `direct`: never through a proxy; the configured proxies stay in the file but are not used. |
| `fetch.update_interval` | string | *(empty)* = `1h` | How often the running angel re-fetches every subscription. A duration from `5m` to `168h` (`30m`, `1h`, `12h`), or `off`. See [`docs/design/live-reload.md`](design/live-reload.md). |
| `chain.pre_socks5` | ordered array of strings (legacy scalar accepted) | `[]` | Default proxy list netivri connects through to reach a VPN node: `socks5://`, `http://` or `https://` `[user:password@]host:port` URLs, or `none` to disable this side. See "SOCKS5 chain" below. |
| `chain.post_socks5` | ordered array of strings (legacy scalar accepted) | `[]` | Default proxy list for traffic after the VPN node (or directly, for traffic without a route): same entries as `chain.pre_socks5`. |
| `mcp-jack.port` | integer | `0` = off | Port of the mcp-jack server of the angel; a plain MCP client cannot connect to it ([design/mcp-jack.md](design/mcp-jack.md)). Must differ from `listen.port` and the server ports. |
| `mcp-jack.bind` | string | `127.0.0.1` | Address of the mcp-jack server, an IP address or `localhost`. On every address the connections are encrypted. |
| `mcp-jack.access` | string | `read` | What the users of the mcp-jack server may do: `read`, `operate` or `configure`. |
| `mcp-jack.users` | list | empty | The keys that may call the mcp-jack server: `name` (1–64 of `A-Z a-z 0-9 . _ -`) and `public_key` (Ed25519, unpadded base64url), each unique. Not changed by `config set`: use `netivri mcp-jack add`, `import` and `rm`, or edit the file. |
| `subscriptions` | array | `[]` | Provider subscriptions: objects with `name`, `url` (secret!) and optional `via` (a per-subscription proxy, same scheme rules as `fetch.proxy`, wins over it; `fetch.mode` says how it is used) and optional ordered `pre_socks5` and `post_socks5` arrays (same entries as `chain.*`; legacy scalar URLs load as singleton lists). Names must be unique and non-empty. |
| `accounts` | array | `[]` | Proxy accounts: objects with required unique `login` (1–64 ASCII letters, digits, `.`, `_`, `@`, `-`), required `password` (`init` or argon2id PHC hash), optional `provider` (the name of a subscription: 1–64 characters of `A-Za-z0-9._-`; or up to 16 names separated by commas, in priority order), and optional `exit_country` (two ASCII letters, normalized uppercase; or up to 32 codes separated by commas, in priority order, with `*` for "any other country"), optional `exit` (empty/absent for default `route`, or `direct`), optional `allowed_clients` (the same rule list as `listen.allowed_clients`, restricting the addresses this account may authenticate from; enforced before password verification, so an `init` account cannot be claimed from a disallowed address), and optional ordered `pre_socks5` and `post_socks5` arrays (same entries as `chain.*`, or `none` to disable and replace the inherited list for that side). Legacy scalar URLs load as singleton lists. Direct requires empty provider and exit_country; explicitly configured account pre-proxy is rejected except `none`, inherited pre-proxy is ignored, and effective post-proxy may be used directly. |
| `servers` | array | `[]` | Inbound server endpoint objects; see [Server listeners](#server-listeners). Each has `name`, `protocol`, optional `bind`, `port`, `accounts`, optional `public_host`, and flattened protocol-specific option keys. Credentials/material are kept separately in `{HOME}/server-secrets.ktav`. |
| `selection.node` | string | *(empty)* | Reserved for the planned `netivri use {NODE}`: validated, but nothing reads it yet. |
| `selection.country` | string | *(empty)* | Reserved for the planned `netivri use --country {COUNTRY}`: validated, but nothing reads it yet. |
| `selection.mode` | string | `manual` | Reserved for the planned `netivri use`: `manual`, `fastest` or `auto`; validated, but nothing reads it yet. Routing today comes from the accounts. |

`accounts` is separate from `auth`; either or both may be configured. Account logins are unique, and cannot collide with a non-`init` `auth.login`. The reserved login `init` cannot be used for an account. `exit_country` may be omitted or empty to use the default route; codes are normalized to uppercase when loaded. Shape validation checks two ASCII letters per code, not whether that code represents a real country. Config validation checks the provider's shape only; `up` and the `account` commands check that the named subscriptions exist.

`provider` and `exit_country` may each hold a list: items separated by commas, blanks around a comma ignored, a repeated item kept once. In `exit_country` a `*` item stands for every country the list does not name, nodes of an unknown country included, at its place in the order (`DE,*` is DE first, then everything else; `*` alone is any country). On load the lists are normalized in memory to the canonical form (`DE,NL`, `main,backup`), and the commands store them that way. The order is the priority: the countries first, then, inside a country, the providers (`provider: main,backup` with `exit_country: DE,NL` tries `main` in DE, `backup` in DE, `main` in NL, `backup` in NL). See [`docs/design/accounts.md`](design/accounts.md).

Account writes validate the entire resulting configuration before saving; validation failures return `CONFIG_INVALID` and persist no changes. Batch account writes are atomic. An account route-to-direct or direct-to-route change applies in place only when at least one account route has stored nodes both before and after, keeping existing connections. The first node-backed route appearing or last disappearing (including the first explicit direct route on a default-only instance), direct-only changes, and changes after the last node-backed route restart the listener. Keeping another account's node-backed route through a flip preserves connections. Adding an account always restarts, as with `account add`; default-node changes retain their usual restart behavior. When adding or changing servers for explicit-direct-only accounts, the listener restarts if the core reports the change unsupported in place; other server transaction errors leave the current configuration running and appear in `status`.

## mcp-jack server

```
mcp-jack: {
    port: 7895
    access: configure
    users: [
        {
            name: laptop
            public_key: 11qYAYKxCrfVS_7TyWQHOg7hcvPapiMlrwIaaPcHURo
        }
    ]
}
```

Off unless `port` is set. A user is a name and the public half of a key; the
file holds no secret. `netivri mcp-jack add` makes a key and lists it,
`netivri mcp-jack import laptop --public-key {KEY}` lists a key the client made
itself, and an entry written by hand counts the same. A running angel reads the
list for every request. See [design/mcp-jack.md](design/mcp-jack.md).

## Server listeners

Each server's protocol-specific options are written as flattened keys in the endpoint object, alongside `name`, `protocol`, and other server fields. Eligible shared TCP members are TLS-family (Trojan, AnyTLS, TrustTunnel, VLESS-Reality), Shadowsocks 2022 with any of its three ciphers, and VMess AEAD (`alterId=0`). Legacy Shadowsocks AEAD, Snell, Sudoku, Mieru and UDP-bound protocols are exclusive. Shared Shadowsocks uses one PSK, listener and account; VMess allows at most 1024 users. Raw PSKs and VMess UUIDs must be distinct across the group. A group allows at most 16 trial members. Reused secrets or default on a trial member returns `SERVER_PORT_AMBIGUOUS` (exit 6) with a safe hint. Protocol parameter keys are flattened; credentials are stored separately in `{HOME}/server-secrets.ktav`.

| Key | Type | Default | Validation and meaning |
| --- | --- | --- | --- |
| `servers[].name` | string | required | 1-32 ASCII letters, digits, `.`, `_`, `-`; unique. |
| `servers[].protocol` | string | required | Must match one of the registered names in [the server index](servers/README.md). |
| `servers[].bind` | string (IP address) | `0.0.0.0` | Must parse as an IP address. Empty means `0.0.0.0`. |
| `servers[].port` | integer | required | 1-65535. Same-transport overlap is rejected (`PORT_IN_USE`) unless all members meet shared eligibility; ambiguous groups return `SERVER_PORT_AMBIGUOUS`. TCP and UDP-bound servers may share a port number. |
| `servers[].accounts` | string | required | `*` expands to all configured accounts for multi-user protocols only, or a comma-separated list of unique, existing account logins. Logins are 1-64 ASCII letters, digits, `.`, `_`, `@`, `-`; `init` is reserved. Single-user protocols require exactly one resolved account. |
| `servers[].public_host` | string | empty | Optional link host. Config accepts a scalar string; `server link` strictly validates the host as a hostname or IP without a port or credentials; `--host` overrides it. |
| `servers[].default` | boolean | `false` | Marks the TLS fallback for valid unmatched ClientHello. Trial members cannot be default. |
| `servers[].{PARAMETER}` | string, boolean, integer | protocol-dependent | Protocol-specific option as a flattened Ktav key. Arbitrary unrecognized keys are collected into the Go `Server.Params` map; scalar booleans and integers are converted to strings. Maps, sequences, and floats are rejected. Reserved server field names are not parameters. Values must also pass protocol validation. See each protocol page under [Server protocols](servers/README.md). |

TLS sharing retains the existing explicit protocol-owned SNI/ALPN match rules. For Trojan/AnyTLS, SNI is required unless default; VLESS-Reality uses explicit SNI or destination-derived servername. TrustTunnel without explicit SNI matches h2 at any SNI; with explicit SNI it matches exactly. An absent-SNI key otherwise matches only absent SNI. A sole TLS server may be default; a shared member without an explicit usable key must itself be the default. Explicit SNI is recommended for certificate-TLS. A no-SNI default link may use host-derived SNI and fall back when unmatched. Default handles valid unmatched TLS only and never resolves overlap. Missing explicit key hint: `set sni on {NAME} or mark it as the default`; overlap requires changing `sni`.

Trial timestamps are 28 seconds (Shadowsocks 2022) and 118 seconds (VMess). Replay-filter TTLs are 60 and 240 seconds per endpoint. Buffers are capped at 64 KiB when TLS is eligible, otherwise 4 KiB; deadline 3 seconds. Rejection silently drains without writing or closing first, until peer close or randomized 30–90 second idle, subject to bounded concurrent drain/byte permits. Pending trials are capped per endpoint/source. When a local angel is available, `status` exposes `slow_first_byte`, `replayed` and `ambiguous` counters; zero values are omitted. `list`/`show` include live counters when available, otherwise configuration only. `doctor` reports safe aggregate counter summaries.
Listener startup failures make `up` fail closed. A failed live restart leaves the angel/control process running; if both replacement and rollback cores fail, status can show `core: "down"` and `reload.last_error`, and the angel retries the prior good configuration with backoff. `allowed_clients`-only changes on an existing account apply hot to server policy without restarting listeners; existing connections survive. This applies for mixed authentication and server endpoints, including when no account route is configured. Global `listen.allowed_clients`, server credentials, account membership, bind and port changes require restart/reconfiguration. A failed server reconfiguration keeps prior servers where possible; UDP restoration after a failed restart is best-effort.

`allowed_clients` for a server connection is the intersection of global `listen.allowed_clients` and the authenticated account's optional rule; either may deny the peer. See [Allowed clients](#allowed-clients) for the shared rule syntax.

`server add`, `list`, `link`, `rotate` and `remove` examples and parameters are in the [server CLI reference](servers/cli.md). TLS sharing still requires valid distinct SNI/ALPN matches; a default only catches valid unmatched TLS. Trial members must satisfy shared eligibility and unique credential constraints. Link output is credential-bearing; protect generated links and Mihomo YAML.

This shared configuration example defines a Shadowsocks 2022 listener and a VMess AEAD listener on the same endpoint, both for the same account. Use distinct PSKs and UUIDs across the group. TLS family members may also join when eligible; legacy AEAD and UDP servers may not.

```ktav
accounts: [
    {
        login: alice
        password:: init
    }
]

servers: [
    {
        name: ss2022-edge
        protocol: shadowsocks
        bind: 127.0.0.1
        port: 8443
        accounts: alice
        cipher: 2022-blake3-aes-128-gcm
    }
    {
        name: vmess-edge
        protocol: vmess
        bind: 127.0.0.1
        port: 8443
        accounts: alice
        cipher: auto
    }
]
```

## SOCKS5 chain

`chain.pre_socks5` and `chain.post_socks5` (global), `pre_socks5` and
`post_socks5` of a provider (a `subscriptions` entry) and of an account are
ordered arrays of proxy candidates (the names say SOCKS5, the values may also be
HTTP or HTTPS proxies):

```text
client -> netivri -> [selected pre proxy, if any] -> VPN node -> [selected post proxy, if any] -> destination
```

Every list entry is `{SCHEME}://[user:password@]host:port`; the sole non-URL
entry is `none`. Schemes are `socks5`, `http` (HTTP CONNECT) or `https` (HTTP
CONNECT over TLS, certificate checked). Hosts may be names, IPv4 or `[IPv6]`;
ports are required (1..65535). User name and password are percent-encoded;
paths, queries and fragments are not allowed. Legacy scalar Ktav URLs load as
singleton lists and one-entry lists render back as scalar values. Each side
accepts up to 16 URLs. Absent or empty scoped lists inherit; `none` or `[none]`
explicitly clears inherited candidates and must stand alone. Duplicate URLs
are invalid. Candidates are alternatives, not serial hops. Weighted health
reduces selection weight after soft failures (30-second score half-life); three
hard failures quarantine a hop for 30 seconds, doubling to 600 seconds.
Quarantined hops are probed for revival. When all candidates are down, netivri
still tries them rather than bypassing a post proxy. Post-hop bindings are per
login and public-suffix-aware site domain, with a default 24-hour lifetime.
Parse/validation errors are `CONFIG_INVALID`, name the key (such as
`chain.pre_socks5` or `accounts[2].post_socks5`) and never echo values. Ktav
scalar strings use the `::` raw marker; a legacy scalar loads as a singleton
and the renderer writes singleton scalars or multi-entry arrays.

- `pre_socks5` is how netivri reaches the VPN node: the node's own connection
  uses the configured pre proxy, if any. It applies to accounts with a route (a provider
  and/or an exit country). An account without a route has no VPN node: its own
  pre list, if it has one, takes the node's place (see "Direct and post-only
  scope"); the global pre list never applies to it.
- `post_socks5` is where traffic goes after the VPN node: the node hands the
  connection to the configured post proxy, if any; that proxy connects to the destination. It
  applies to accounts with a route, to accounts without one (their traffic
  goes to the post list directly) and to unauthenticated traffic (the global
  value).

**Cascade.** Each side resolves independently: a configured provider list
replaces the global list, and a configured account list replaces the provider
list; a node uses its provider's own list when the account has no override.
Lists are always full replacements, never merged. Empty or absent scoped lists
inherit. `none` or `[none]` explicitly clears inherited candidates; `inherit`
is setter-only and clears a scoped list. It is not a Ktav list entry.

| Global list | Provider list | Account list | Effective |
| --- | --- | --- | --- |
| *(empty)* | *(absent)* | *(absent)* | no proxy |
| `[socks5://g.example:1080]` | *(absent)* | *(absent)* | global value |
| `[socks5://g.example:1080]` | `[http://p.example:8080]` | *(absent)* | provider value, replacing global |
| `[socks5://g.example:1080]` | `[http://p.example:8080]` | `[socks5://a.example:1081]` | account value, replacing provider and global |
| `[socks5://g.example:1080]` | *(absent)* | `[none]` | no proxy (source `none`) |
| `[none]` | *(absent)* | *(absent)* | no proxy |

The node's provider supplies the fallback list for each side. When providers
resolve differently for an account, `account show` and `status` report
`varies` with source `provider`. An account's configured list overrides the
provider list for every node.

`none` clears inherited candidates; setter-only `inherit` clears a scoped list. Duplicate URLs, more than 16 URLs per side, repeated/mixed `none` or `inherit`, invalid indexes, and replacement/add/remove combinations on one side are rejected. Add/remove operations use one-based indexes into the original list; duplicate indexes reject the update. Removing the final scoped entry restores inheritance. The Accounts and Providers pickers support replacement, add, remove, inherit and none without reordering. Effective and configured JSON values remain redacted arrays with source/auth metadata; `account show` and `status` report `varies` with source `provider` when providers differ.


## Health and bindings

Pools select candidates by weighted health. A soft failure adds to a score
capped at 8; its half-life is 30 seconds, and success halves the score. The
weight is exponentially lower as the score rises (minimum 0.05), but a
weighted choice still gives a non-quarantined candidate a chance. Three hard
failures in a row quarantine a hop for 30 seconds; so do five soft failures
without a success in between (a hop behind a VPN node often fails only
ambiguously, because the node reports nothing until the hop answers). Each
re-trip doubles the backoff to a 600-second cap.

One attempt through a hop has 3 seconds to get as far as sending the target:
connecting to the hop, TLS setup of an `https://` hop and the SOCKS5 method and
password exchange. A pre hop gets 15 seconds, because a slow hop plus the node
it reaches answers well inside it; the budget is clamped to the time the
connection has left either way. A hop that stays silent fails at once (a connect or TLS
timeout is a hard failure, a silent SOCKS5 negotiation a soft one) and the
connection tries another hop with the time it has left. A post hop is also
retried after it refuses the password before the target was sent; the target
request of an `http://` hop is its first message, so such a hop is not
retried once it was sent. Hop host names may contain `_`; an international
name must be written in its punycode (`xn--`) form. Once due, a quarantined hop is probed under a
single 25-second lease. A successful probe revives it; a failed probe re-trips
it with the longer backoff. If every candidate is quarantined, the pool tries
the quarantined hops anyway: a post pool never bypasses its post proxy.

A route that chains pre hops — an effective pre hop pool or a proxy-only
route — also gets 25 seconds (instead of Mihomo's 5) for the enclosing TCP
dial, so a slow chained hop can answer. Nodes behind a chain are probed with
at least a 20-second probe and confirm timeout and, while they answer, every
third probe round; idle nodes still wait every fourth round, and failing
probes keep the usual interval, so connection failover is unchanged.

A route with an effective pre chain skips nodes that dial UDP: hysteria,
hysteria2, tuic, shadowquic and wireguard always; mieru with
`transport: UDP`; openvpn with `proto` absent, `udp` or `udp4` (the default
is UDP); trusttunnel with `quic: true`; masque except `network: h2`; vmess
with `network: mkcp` or `kcp`; vless with `network: xhttp` and HTTP/3, used
only when the TLS ALPN is exactly `h3`, for the upload or the download
transport; ss with exactly the kcptun plugin (no other plugin) — a chain hop
is TCP-only, so the node could never connect. A mixed route keeps its TCP
nodes and works; the command fails with
`NO_NODES_FOR_COUNTRY` only when no usable node remains, and its message says
the nodes dial UDP; it does not mean a UDP capability is missing. `account
show` marks a pair whose every node dials UDP behind the chain as skipped
with that reason; `doctor` counts only the nodes that remain and mentions UDP
only when filtering leaves the account with no usable nodes. `account
set-country`/`set-provider` validation counts the global pre chain, so an
account that only the global pre would strand is refused before anything is
written.

Post-hop bindings use `(login, site)`, where `site` is the registrable domain
from the Public Suffix List (or the IP literal), and last 24 hours by default.
A healthy binding is retained even when a new weighted draw would differ; an
unhealthy/quarantined binding is removed and replaced before dialing.

Quarantine state is stored separately by role in
`{HOME}/run/hops-pre.health` and `{HOME}/run/hops-post.health`. The records
contain only lowercase 64-character hexadecimal SHA-256 keys, trip counts and
probe times; unsupported roles, keys and records are ignored. The hash identity
is canonical `scheme://host:port` and excludes URL credentials. Logs likewise
omit URLs and credentials: quarantine/re-trip is WARN with role and the first
eight key characters plus trips/backoff; recovery is INFO with downtime; an
all-down pool warns `all N hops are down, trying them anyway` (rate-limited per
pool state).

## Seeing the pools

A running angel reports every pool (a role with more than one hop on an account
route) in `netivri status`: per account, `hop_pools` lists for each role the
hop count, how many hops are active and how many quarantined, and per hop its
short id, state (`active`, `quarantined` or `probing`), trips and the seconds
until the next revival probe. The short id is the first eight characters of the
opaque key that the quarantine log lines print; URLs, hosts and credentials are
never shown. Single-hop routes show nothing. `netivri doctor` adds the checks
`hop state` (the two `.health` files are readable), `hop pools` (a warning when
every hop of a pool is down) and `hop persistence` (an `info` for hops whose
state cannot be stored). The Service tab of the shell shows one line per pool
under the account, e.g. `post 3 hops: 2 up, 1 down`. The pool of the global
default route (a `chain.post_socks5` list of several hops serving connections
without an account route) is the top-level `hop_pools` of the status and is
named `default route` in `doctor` and on the Service tab. See
[`docs/cli.md`](cli.md#status) for the JSON fields.

To read the state of a pool:

```
netivri status --json    # accounts[].hop_pools[].hops[].state / next_revival_seconds
netivri doctor           # "hop pools": warn when every hop of a pool is down
netivri logs --level warn
```

## Direct and post-only scope

A direct account can use its effective post candidates directly and rejects a
pre list.

An account that has neither a provider nor a country, is not `exit direct`, and
has its own `pre_socks5` list uses those proxies as the nodes of its route,
followed by its effective post hop:
`client -> netivri -> one of pre -> [post] -> destination`. They are probed,
chosen and failed over like subscription nodes, and `status` lists them under
the provider `@proxy`. A multi-entry `chain.post_socks5` is a pool for
the account routes that inherit it and for connections without an account (the
default route when no account route matches, and legacy auth), with the same
weighted health and quarantine. Connections without a login share one anonymous
site binding namespace, so each site keeps its hop for them, as it does per
login for accounts. The default route has no pre side. A single-hop global post
keeps its scalar mapping. See [`docs/design/hop-pools.md`](design/hop-pools.md)
and [`docs/design/live-reload.md`](design/live-reload.md), "Applying routes in
place", for how pool edits are applied.

## Allowed clients

`listen.allowed_clients` says which client addresses may connect to the
proxy at all. The value is a comma-separated list of rules; spaces around
a comma are ignored:

- `*` — every address. It may appear anywhere in the list and allows
  everything.
- `loopback` — `127.0.0.0/8` and `::1`.
- an exact IPv4 or IPv6 address — `192.168.1.5`, `fd00::1`.
- an IPv4 whole-octet mask — trailing `*` octets, whole octets only:
  `192.168.1.*` is `/24`, `192.168.*` and `192.168.*.*` are `/16`,
  `10.*` is `/8`. A `*` anywhere else (`192.*.1.5`, `19*`) is an error;
  use a CIDR prefix instead.
- a CIDR prefix — `10.0.0.0/8`, `fd00::/8` (IPv4 or IPv6).

Limits: at most 64 rules, at most 1024 bytes in total. An absent key
means `*` (every address may connect); the key is then not rendered to
the file, and the loaded value of an absent key is the effective `*`.
Any present value that is empty or whitespace-only — including the
raw-string spelling `listen.allowed_clients::` and a nested-table
form — is `CONFIG_INVALID` naming `listen.allowed_clients`: omit the
key or set it to `*`. The value is stored as written,
after trimming the spaces around the commas; `netivri status` shows it
as `allowed_clients` (`*` when unset). An empty item or an unparsable
item is `CONFIG_INVALID` naming the key and the bad item.

The rule is checked against the real TCP peer address (an IPv4-mapped
IPv6 peer is unmapped first) in the listener's accept loop, before any
SOCKS or HTTP handshake and before authentication: a refused connection
is closed without a single reply byte. It is an additional gate, not a
replacement for authentication — a non-loopback `listen.bind` still
requires proxy authentication (`AUTH_REQUIRED` is unchanged). A change
takes effect through the live reload, which restarts the listener.

Each account may carry its own optional `allowed_clients` with the same
grammar and limits. Unlike the global key, an empty account value is not
an error — it means the account has no rule of its own — but a value
that is present and unparsable is `CONFIG_INVALID`
(`accounts[i].allowed_clients: ...`). The two rules cascade: the peer
must match the global rule and, when the account has one, the account
rule, so an account rule can only narrow what the global rule already
allows, never widen it. To let one account in from a wider set than the
others, keep the global rule `*` and restrict the other accounts
individually. The account rule is enforced during authentication,
before the password is verified and before an `init` placeholder can be
claimed: a client from a disallowed address sees the same failure as a
wrong password and can never claim the init password. The legacy
`auth.login` / `auth.password` credential has no per-account rule; only
the global one applies. Account allowlist-only changes apply hot to proxy and
server policy without restarting listeners; existing connections survive.

## The `init` placeholder

Writing `auth.login: init` / `auth.password: init` means "the first
local client that authenticates fills the field in": the angel hashes
the supplied password with argon2id and replaces the placeholder in the
file; nothing else in the file is touched. An account object's
`password: init` similarly accepts a first password for that fixed login
and stores its argon2id hash. Defaults are safe: `init`
is only accepted when `listen.bind` is a loopback address, unless
`auth.allow_init_remote: true`. Once a real credential is stored, later
connections must match it. Any configured account enables authentication
for a non-loopback bind.

## Example

```ktav
## netivri configuration — Ktav 0.9.0
## Values that would otherwise parse as numbers/booleans/null but are
## meant as strings use the raw marker `::` (spec § 5.4).

listen.bind: 127.0.0.1
listen.port: 7890
## Who may connect: * (anyone), loopback, addresses, masks, CIDR.
listen.allowed_clients: loopback

auth.login:: init
auth.password:: init
auth.allow_init_remote: false

## The proxy of the subscription fetches (see fetch.mode).
## fetch.proxy:: socks5://user:secret@proxy.example:1080
## How the proxy is used: reserve (default, after a failed direct fetch), proxy (only through it) or direct (never).
## fetch.mode: reserve
## Re-fetch every subscription this often (5m to 168h, or off).
fetch.update_interval: 1h

subscriptions: [
    {
        name: main
        url:: https://provider.example/sub/SECRET
        ## Optional: every node of this provider is reached through / leaves through these.
        ## pre_socks5:: http://proxy.example:8080
        ## post_socks5:: none
    }
]

accounts: [
    {
        login: alice
        password:: init
        provider: main
        exit_country: DE
    }
    {
        login: bob
        password:: init
        provider: main,backup
        exit_country: DE,NL,*
        allowed_clients: 10.0.0.0/8
    }
]

selection.node::
selection.country::
selection.mode: manual
```

## Direct account example

```ktav
accounts: [
    {
        login: alice
        password:: init
        exit: direct
    }
]
```

Direct exits require empty provider and exit_country. An explicitly configured account pre-proxy is rejected, inherited pre-proxy is ignored, and an effective post-proxy may be used directly (including a candidate list). Direct accounts have no node tiers; `account show` reports effective `pre_socks5` as `{"value":["none"],"source":"direct","auth":false,"own":null}`. If changing another account field while an account's direct exit remains invalid, `CONFIG_INVALID` includes a hint to run `netivri account set-exit {ACCOUNT} route` first. An account route-mode toggle applies in place only when at least one route has stored nodes both before and after; first node-backed route appearing, last disappearing, and direct-only changes restart. Another node-backed account route preserves connections through flips. Adding an account always restarts.

Chain settings in a file (global in dotted form, per account inside the
object):

The Ktav fields are ordered arrays, up to 16 candidate URLs on each side.
Legacy scalar URLs remain accepted and singleton lists render as scalars.
Candidates are alternatives, not serial hops. See [SOCKS5 chain](#socks5-chain)
for weighted selection, quarantine/revival, bindings and the global-post pool.

```ktav
chain: {
    pre_socks5: [
        socks5://pre.example:1080
        http://backup-pre.example:8080
    ]
    post_socks5: [
        socks5://post.example:1080
        https://backup-post.example:443
    ]
}

subscriptions: [
    {
        name: main
        url:: https://provider.example/sub/TOKEN
        pre_socks5: [
            http://proxy.example:8080
            socks5://backup-proxy.example:1080
        ]
    }
]

accounts: [
    {
        login: carol
        password:: init
        provider: main
        exit_country: NL
        pre_socks5: none
        post_socks5: [
            socks5://carol-exit.example:1080
            https://carol-backup.example:443
        ]
    }
]
```

## Value types and the `::` marker

Ktav infers scalar types from spelling: `7890` is an integer, `true` a
boolean, `null` null. Where a string is intended (URLs, names,
passwords), netivri writes the value with the raw marker `key:: value`,
which forces the String type. The strict parser (`LoadsStrict`) rejects
lossy numeric spellings such as `0x1ED2` or `1_000` for real numbers,
so nothing is silently coerced.

## How netivri saves the file

A new file is rendered from the typed configuration. For an existing file,
netivri edits only changed values. For example, `netivri config set listen.port 9000`
changes the port in `listen.port: 7890` without filling in absent defaults.
Comments, key order and spelling outside the edit stay intact. Ktav can expand
inline containers when a longer value needs more space.

Ktav cannot insert an item into an array, so adding an item to `accounts`,
`subscriptions` or `servers` replaces that array, not the rest of the file.
The items that stay keep their source, unrecognised fields included, even
when the same command also changes one of them. If an edit would discard
comments inside the array or cannot be represented safely, the command fails
with `CONFIG_INVALID` ("the configuration file was not changed") and writes
nothing. Move those comments above the array, or edit `config.ktav` by hand,
and retry. The result must parse strictly and decode to the intended
configuration.

Files written by netivri 0.1.1 and earlier start with a header that says the
file is rewritten and comments are not preserved. That is no longer true:
the first change that edits such a file replaces those two header lines with
`## Managed by netivri.`. A header you have edited is left alone, and a save
that changes nothing does not touch the file.

Other properties of a save:

- Values that would otherwise be misread (a password like `123456`)
  are written with Ktav's raw String marker `key:: value` by the
  renderer itself.
- New files omit optional fields at their default values.
- The write is atomic: a 0600 temporary file in the same directory,
  fsynced, renamed over the target; the parent directory is created
  0700.

Error messages from the config package never echo user-supplied values
(names, URLs, passwords, proxy credentials) or document text: parse
errors are reported from the binding's structured fields only (error
class, reason, line number, spec section, key path), e.g.
`subscriptions[1] duplicates subscriptions[0]`.

## Parser

Reading and writing the file uses the pure-Go backend of the official Ktav
binding, built into the `netivri` binary: no native library is loaded,
downloaded or shipped, and nothing can be fetched behind your back.

## Redaction

Subscription URLs contain secrets and are never printed in full. Logs,
errors and status output show them redacted: scheme + host + `/****`
(path and query dropped). Proxy URLs with credentials keep only the
username with the password masked: `socks5://user:****@host:port`.
Chain hop URLs are redacted harder: the whole user name and password are
dropped, `scheme://host:port` (`socks5`, `http` or `https`) is all that is shown.
Parse errors are reported only from the parser's structured fields
(error class, reason, line number, spec section, key path) and never
contain document text, so passwords and URLs cannot leak through them.

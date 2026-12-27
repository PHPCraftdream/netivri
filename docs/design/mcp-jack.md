# Remote control through mcp-jack

The angel can serve an [mcp-jack](https://github.com/PHPCraftdream/mcp-jack)
server, with which an agent, a script or another computer sees the status and the
open connections, reads and searches the log and, if allowed, closes
connections, restarts or stops the proxy and changes accounts, subscriptions,
servers and settings. It is off until `mcp-jack.port` is set.

**It is not a plain MCP server.** mcp-jack wraps the Model Context Protocol:
every request is signed with the Ed25519 key of its user and every answer with
the key of the server. A plain MCP client cannot connect to it, neither over
HTTP nor over stdio. The client has to speak mcp-jack: for example
[ssjack](https://github.com/PHPCraftdream/ssjack), `jack bridge`, or a program
built with the mcp-jack SDKs.

```sh
netivri config set mcp-jack.port 7895
netivri config set mcp-jack.access configure
netivri mcp-jack add agent --out agent.credential
netivri up
```

**`netivri help mcp-jack` is the setup guide** (`--json` for the same as data),
written for an agent that has only the binary. The clients it describes:

- `jack bridge` (Linux and macOS; `go install
  github.com/PHPCraftdream/mcp-jack/cmd/jack@v0.1.0`) is a stdio MCP server any
  MCP client can start. Its configuration is made of the output of
  `netivri mcp-jack add`, and the credential file is its key (`key_format:
  "credential"`). The configuration and the key have mode 0600 in a directory
  with mode 0700. The MCP client has to speak MCP 2025-11-25. An e2e test runs
  the configuration of the guide against a real angel.
- [ssjack](https://github.com/PHPCraftdream/ssjack), on Windows too: a person
  imports the key once, with the vault password:

  ```sh
  ssjack jack import --server proxy --account agent --create --key-file agent.credential --encryption required
  ```

  and then starts the agent with `ssjack run`.
- A program built with the mcp-jack SDKs.

A client that made its own key is listed by its public half instead:
`netivri mcp-jack import laptop --public laptop.public.json` (or
`--public-key {KEY}`); it needs the address, the audience `netivri` and the
public file of the server key, `{HOME}/mcp-jack/server.public.json`.

The endpoint is `http://{ADDRESS}:{PORT}/mcp-jack`.

## The only entrance

There is no token, no unauthenticated method and no other transport. The
combination of standard algorithms of mcp-jack has had no independent review.

- Encryption is forced: on every address, loopback included, a request that is
  not encrypted end to end (mcp-jack encrypted sessions) is refused. Plain
  `http` therefore works without a certificate. The client sets
  `encryption: required` (`optional` also encrypts, as the server offers it;
  `off`, the default of the SDK clients, is refused). Sizes, times and key ids
  stay visible; a session is opened with a signed request that carries no secret.
- `mcp-jack.bind` is `127.0.0.1` unless set.
- Every answer is one line: `jack bridge` refuses an answer with a line break.
- Before a signature is checked, requests are limited in number and size, a
  network address shares them between source addresses, and a `Host` or
  `Origin` that a web page could use (DNS rebinding) is refused.

## Keys and users

The users are `mcp-jack.users` of `config.ktav`: a name and the public half of a
key, so the file holds nothing secret ([config.md](../config.md#mcp-jack-server)).
`netivri mcp-jack add` makes a key for a user, lists it and writes a credential
file with the private key, the address and the server key; netivri keeps no copy
of the private key. `netivri mcp-jack import` lists a public key the client made
itself, `netivri mcp-jack rm` removes a user, and editing the file does the same.
The angel reads the list for every request, so a change counts at once; a file
that cannot be read lets nobody in.

`{HOME}/mcp-jack/` holds only the server key (`server.seed`, with its public half
in `server.public.json`). The directory is private (mode 0700; on Windows it
inherits the profile's access rules).

The `jack.*` tools of mcp-jack are not served, `jack.whoami` excepted: users are
managed on the machine only.

## Access levels

`mcp-jack.access` applies to every user. The server offers only the tools of its
level.

| Level | Tools |
|---|---|
| `read` (default) | status, accounts, subscriptions, countries, nodes, servers, protocols, statistics, settings, doctor, log, log search, open connections, autostart status |
| `operate` | also: refresh subscriptions, dial diagnostics, probe the nodes, close connections, restart |
| `configure` | also: add, change and remove accounts, subscriptions and servers; change settings; turn autostart on and off; stop (`netivri_down`) |

Tool names start with `netivri_`. A change of the configuration applies by
itself, as after a command ([live-reload.md](live-reload.md)).

## The angel itself

`netivri_connections`, `netivri_connection_close`, `netivri_node_probe`,
`netivri_restart` and `netivri_down` act on the angel that serves them.

- `netivri_restart` starts `netivri restart` as a process of its own, with the
  `--port` and `--bind` the angel was started with; what `restart` would refuse
  is refused before anything stops. The server comes back with the new angel. A
  `up --foreground` run is not restarted: whoever started it owns it.
- `netivri_down` needs `confirm: true`. It stops this server too: only a command
  on the machine can start the proxy again, there is no tool for `up`.

## The tools are the commands

Apart from these and the two log tools, a tool runs the command of the same name
inside the angel: the same validation, the same errors (`CODE: message (hint)`) and the same data as
[cli.md](../cli.md). The arguments are passed as `--flag=value`, and a
positional value that starts with `-` is refused, so a value cannot turn into a
flag such as `--home`. Tools that write run one at a time.

An answer is limited to 56 KiB; a larger one is refused with `TOO_LARGE`, and
the arguments narrow it.

## What never leaves

- Passwords, subscription URLs, proxy credentials and server secrets are shown
  as the commands show them: not at all, or redacted. They can be written.
- There is no tool for `netivri server link`: a client link is a credential.
- The `mcp-jack.*` settings cannot be changed through the server itself.
- The log records who called which tool, never the arguments.

## Logs

`netivri_log` reads the angel log: the newest entries, or everything after a
position (`after`, the `next` of the previous answer) to follow it.
`netivri_log_search` searches the whole log, the rotated `netivri.log.1`
included, for a text or a regular expression, with a level, a time window and
the entries around each match.

## Settings

`mcp-jack.port` (0 or `none`: off), `mcp-jack.bind`, `mcp-jack.access`
([config.md](../config.md)). The server follows them without a restart of the
angel. `netivri mcp-jack status` shows whether it serves and why not.

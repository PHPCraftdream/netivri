# Remote control through mcp-jack

The angel can serve an [mcp-jack](https://github.com/PHPCraftdream/mcp-jack)
server, with which an agent, a script or another computer sees the status, reads
and searches the log and, if allowed, changes accounts, subscriptions, servers
and settings. It is off until `mcp-jack.port` is set.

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

The client imports `agent.credential`, for example with ssjack:

```sh
ssjack jack import --server proxy --account agent --create --key-file agent.credential
```

The endpoint is `http://{ADDRESS}:{PORT}/mcp-jack`.

## The only entrance

There is no token, no unauthenticated method and no other transport. The
combination of standard algorithms of mcp-jack has had no independent review.

- `mcp-jack.bind` is `127.0.0.1` unless set. On any other address every request
  must also be encrypted end to end (mcp-jack encrypted sessions), so plain
  `http` works without a certificate; the client has to set
  `encryption: required`. Sizes, times and key ids stay visible.
- On the loopback address encryption is optional.
- Before a signature is checked, requests are limited in number and size, a
  network address shares them between source addresses, and a `Host` or
  `Origin` that a web page could use (DNS rebinding) is refused.

## Keys and users

`{HOME}/mcp-jack/` holds the server key (`server.seed`, with its public half in
`server.public.json`) and the registry `users.json`. The directory is private
(mode 0700; on Windows it inherits the profile's access rules).

`netivri mcp-jack add` makes a key for a user and writes a credential file with
the private key, the address and the server key; netivri keeps no copy of the
private key. `netivri mcp-jack import` registers a public key the client made
itself. `netivri mcp-jack rm` removes a user. The angel reads the registry for
every request under a lock shared with these commands, so a change counts at
once, and a registry that cannot be read lets nobody in.

The `jack.*` tools of mcp-jack are not served, `jack.whoami` excepted: users are
managed on the machine only.

## Access levels

`mcp-jack.access` applies to every user. The server offers only the tools of its
level.

| Level | Tools |
|---|---|
| `read` (default) | status, accounts, subscriptions, countries, nodes, servers, protocols, statistics, settings, doctor, log, log search |
| `operate` | also: refresh subscriptions, dial diagnostics |
| `configure` | also: add, change and remove accounts, subscriptions and servers; change settings |

Tool names start with `netivri_`. There is no tool to start, stop or restart the
angel: a remote caller could not undo it. A change of the configuration applies
by itself, as after a command ([live-reload.md](live-reload.md)).

## The tools are the commands

A tool runs the command of the same name inside the angel: the same validation,
the same errors (`CODE: message (hint)`) and the same data as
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

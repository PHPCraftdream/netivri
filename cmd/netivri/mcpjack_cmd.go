package main

import (
	"flag"
	"io"

	"github.com/PHPCraftdream/netivri/internal/cli"
)

// runMCPJack implements `mcp-jack`: the mcp-jack server of the angel and its users
// (docs/design/mcp-jack.md). The server itself is configured with `config set mcp-jack.*`.
func runMCPJack(args []string, stdout io.Writer) error {
	if len(args) == 0 {
		e := cli.Usage("mcp-jack: missing subcommand (status, add, import, list, rm)")
		e.Hint = "run: netivri help mcp-jack"
		return e
	}
	sub := args[0]
	home, rest, err := parseHomeArgs("mcp-jack "+sub, args[1:])
	if err != nil {
		return err
	}
	fs := flag.NewFlagSet("mcp-jack "+sub, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	var out, public, publicKey, endpoint string
	var enable bool
	switch sub {
	case "add":
		fs.StringVar(&out, "out", "", "file to write the client credential to")
		fs.StringVar(&endpoint, "url", "", "address the client connects to")
	case "import":
		fs.StringVar(&public, "public", "", "public key file of the client")
		fs.StringVar(&publicKey, "public-key", "", "public key of the client")
		fs.StringVar(&endpoint, "url", "", "address the client connects to")
		fs.BoolVar(&enable, "enable", false, "turn the server on when it is off")
	case "status", "list", "rm":
	default:
		e := cli.Usage("mcp-jack: unknown subcommand %q", sub)
		e.Hint = "run: netivri help mcp-jack"
		return e
	}
	pos, err := parseFlags(fs, rest)
	if err != nil {
		return cli.Usage("mcp-jack %s: %v", sub, err)
	}
	named := sub == "add" || sub == "import" || sub == "rm"
	switch {
	case named && len(pos) != 1:
		return cli.Usage("mcp-jack %s: requires {NAME}", sub)
	case !named && len(pos) != 0:
		return cli.Usage("mcp-jack %s: unexpected argument %q", sub, pos[0])
	}

	var data any
	switch sub {
	case "status":
		data, err = McpJackStatus(home)
	case "list":
		users, e := McpJackUserList(home)
		data, err = map[string]any{"users": users}, e
	case "add":
		data, err = McpJackUserAdd(home, pos[0], out, endpoint)
	case "import":
		data, err = McpJackUserImport(home, pos[0], public, publicKey, endpoint, enable)
	case "rm":
		user, e := McpJackUserRemove(home, pos[0])
		data, err = map[string]any{"removed": user}, e
	}
	if err != nil {
		return err
	}
	cli.Success(stdout, data)
	return nil
}

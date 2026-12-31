package main

import (
	"io"
	"os"
	"strconv"
	"strings"

	"github.com/PHPCraftdream/netivri/internal/cli"
	"github.com/PHPCraftdream/netivri/internal/config"
)

var version = "0.0.0-dev"

// commands maps every command to its runner. `help` is not here: it is
// answered by parseHelpRequest before a command is looked up, and
// help_test.go checks that this table and the help topics agree.
var commands = map[string]func(args []string, stdout io.Writer) error{
	"up":        runUp,
	"down":      runDown,
	"restart":   runRestart,
	"wake":      runWake,
	"status":    runStatus,
	"sub":       runSub,
	"node":      runNode,
	"account":   runAccount,
	"config":    runConfig,
	"server":    runServer,
	"stats":     runStats,
	"logs":      runLogs,
	"diag":      runDiag,
	"doctor":    runDoctor,
	"mcp-jack":  runMCPJack,
	"autostart": runAutostart,
	"version": func(args []string, stdout io.Writer) error { //nolint:unparam // the commands table fixes the runner signature; version has no failure path
		runVersion(args, stdout)
		return nil
	},
}

func runVersion(_ []string, stdout io.Writer) {
	data := map[string]string{"version": version}
	if commit := buildCommit(); commit != "" {
		data["commit"] = commit
	}
	cli.Success(stdout, data)
}

// dispatch routes the arguments and returns the failure to report, if any.
// The global interactive flag scan precedes help and command lookup.
func dispatch(args []string, stdout io.Writer) error {
	cleaned, interactive, scanErr := scanInteractiveArgs(args)
	if scanErr != nil {
		return interactiveUsageHint(scanErr)
	}
	args = cleaned
	if interactive {
		return interactiveUsageHint(runInteractive(args, stdout))
	}
	if req, ok := parseHelpRequest(args); ok {
		return runHelp(req, stdout)
	}
	run, ok := commands[args[0]]
	if !ok {
		e := cli.Usage("unknown command %q", args[0])
		e.Hint = "run: netivri help"
		return e
	}
	return run(args[1:], stdout)
}

// wantsJSON reports whether results and errors are written as JSON instead of
// Ktav: with --json among the arguments (before a bare --), or with
// NETIVRI_OUTPUT=json in the environment, which scripts can set once.
func wantsJSON(args []string, getenv func(string) string) bool {
	if getenv("NETIVRI_OUTPUT") == "json" {
		return true
	}
	for _, a := range args {
		if a == "--" {
			break
		}
		name, value, hasValue := strings.Cut(a, "=")
		if name != "--json" && name != "-json" {
			continue
		}
		if !hasValue {
			return true
		}
		on, err := strconv.ParseBool(value)
		return err != nil || on
	}
	return false
}

func main() {
	if !wantsJSON(os.Args[1:], os.Getenv) {
		cli.UseKtav(config.KtavDumps)
	}
	if err := dispatch(os.Args[1:], os.Stdout); err != nil {
		cli.Fail(err)
	}
}

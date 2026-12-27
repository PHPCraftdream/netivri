package main

import (
	"context"
	"errors"
	"io"
	"os"

	"github.com/PHPCraftdream/netivri/internal/angel"
	"github.com/PHPCraftdream/netivri/internal/cli"
)

// runRestart stops the angel of the state directory, when one runs, and starts
// it again in the background with the configuration and the flags of this call
// (not those of the earlier `up`). Everything `up` would refuse is refused
// before the running angel is touched, so a mistake in a flag or in the
// configuration never leaves the proxy stopped.
func runRestart(args []string, stdout io.Writer) error {
	opts, err := parseUpFlags("restart", args, os.Getenv, os.UserConfigDir)
	if err != nil {
		return err
	}
	if opts.Foreground {
		return cli.Usage("restart: --foreground is not supported: the angel is restarted in the background")
	}
	if err := checkStartable(opts); err != nil {
		return err
	}

	wasRunning, previous, err := stopAngel(opts.Home)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), angel.DefaultSpawnTimeout+angel.ProbeTimeout)
	defer cancel()
	st, err := spawnAngel(ctx, opts, args)
	if err != nil {
		return stoppedNotStarted(err, wasRunning)
	}
	cli.Success(stdout, restartData(st, wasRunning, previous))
	return nil
}

// checkStartable refuses what `up` would refuse, without starting anything.
func checkStartable(opts upOptions) error {
	cfg, err := loadConfig(opts.Home)
	if err != nil {
		return err
	}
	if _, _, err := mergeUp(opts, cfg); err != nil {
		return err
	}
	if _, err := accountRoutePool(opts.Home, cfg); err != nil {
		return err
	}
	if _, err := resolveServerSpecs(opts.Home, cfg); err != nil {
		return err
	}
	return nil
}

// restartData is the success data of `restart`: the keys of the angel `up`
// (without already_running, which has no meaning here) plus was_running and,
// when an angel was stopped, previous_pid.
func restartData(st angel.Status, wasRunning bool, previousPID int) map[string]any {
	data := map[string]any{
		"angel":       st.Angel,
		"pid":         st.PID,
		"listen":      st.Listen,
		"protocols":   st.Protocols,
		"auth":        st.Auth,
		"foreground":  st.Foreground,
		"was_running": wasRunning,
	}
	if wasRunning {
		data["previous_pid"] = previousPID
	}
	return data
}

// stoppedNotStarted says on a failed start that the earlier angel is already
// gone, so nothing is left running.
func stoppedNotStarted(err error, wasRunning bool) error {
	var ce *cli.Error
	if !errors.As(err, &ce) {
		ce = &cli.Error{Code: "INTERNAL", Message: err.Error(), Exit: cli.ExitInternal}
	}
	if wasRunning {
		ce.Message += "; the previous angel was stopped, so no angel is running"
	}
	if ce.Hint == "" {
		ce.Hint = "fix the cause and run netivri up"
	}
	return ce
}

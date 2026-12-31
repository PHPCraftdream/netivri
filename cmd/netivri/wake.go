package main

import (
	"context"
	"errors"
	"io"

	"github.com/PHPCraftdream/netivri/internal/angel"
	"github.com/PHPCraftdream/netivri/internal/cli"
)

// angelControlWake is a seam like angelControlStop.
var angelControlWake = func(ctx context.Context, addr, token string, newNetwork bool) (int, error) {
	return (angel.Client{Addr: addr, Token: token}).Wake(ctx, newNetwork)
}

// runWake tells the angel that the device woke up or changed its network.
func runWake(args []string, stdout io.Writer) error {
	home, rest, err := parseHomeArgs("wake", args)
	if err != nil {
		return err
	}
	newNetwork := false
	for _, arg := range rest {
		if arg != "--new-network" && arg != "-new-network" {
			return cli.Usage("wake: unexpected argument %q", arg)
		}
		newNetwork = true
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*angel.ProbeTimeout)
	defer cancel()
	st, err := angelProbe(ctx, home)
	switch {
	case errors.Is(err, angel.ErrControlTimeout):
		return angelNotResponding()
	case errors.Is(err, angel.ErrNotRunning):
		cli.Success(stdout, map[string]any{"angel": "stopped", "probing": false, "closed": 0})
		return nil
	case err != nil:
		return &cli.Error{Code: "INTERNAL", Message: err.Error(), Exit: cli.ExitInternal}
	}
	closed, err := angelControlWake(ctx, st.Control, st.Token, newNetwork)
	if err != nil {
		return &cli.Error{Code: "INTERNAL", Message: "wake request failed: " + err.Error(), Exit: cli.ExitInternal}
	}
	cli.Success(stdout, map[string]any{"angel": "running", "probing": true, "closed": closed})
	return nil
}

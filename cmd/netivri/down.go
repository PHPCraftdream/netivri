package main

import (
	"context"
	"errors"
	"io"
	"time"

	"github.com/PHPCraftdream/netivri/internal/angel"
	"github.com/PHPCraftdream/netivri/internal/cli"
)

var (
	// downStopWait bounds how long `down` waits for the angel to disappear
	// after the stop request was accepted.
	downStopWait = 15 * time.Second
	// downPollInterval is how often `down` re-probes during that wait.
	downPollInterval = 100 * time.Millisecond
)

// runDown stops the angel idempotently. Only the control channel stops it:
// there is no kill by pid.
func runDown(args []string, stdout io.Writer) error {
	home, rest, err := parseHomeArgs("down", args)
	if err != nil {
		return err
	}
	if len(rest) > 0 {
		return cli.Usage("down: unexpected argument %q", rest[0])
	}
	wasRunning, pid, err := stopAngel(home)
	if err != nil {
		return err
	}
	if !wasRunning {
		cli.Success(stdout, map[string]any{"angel": "stopped", "was_running": false})
		return nil
	}
	cli.Success(stdout, map[string]any{"angel": "stopped", "was_running": true, "pid": pid})
	return nil
}

// stopAngel asks the angel of home to stop through its control channel and
// waits until it is gone, up to downStopWait. wasRunning is false when none
// ran, and pid is then 0.
func stopAngel(home string) (wasRunning bool, pid int, err error) {
	ctx, cancel := context.WithTimeout(context.Background(), downStopWait+angel.ProbeTimeout)
	defer cancel()

	st, err := angelProbe(ctx, home)
	if errors.Is(err, angel.ErrControlTimeout) {
		return false, 0, angelNotResponding()
	}
	if errors.Is(err, angel.ErrNotRunning) {
		return false, 0, nil
	}
	if err != nil {
		return false, 0, &cli.Error{Code: "INTERNAL", Message: err.Error(), Exit: cli.ExitInternal}
	}
	if err := angelControlStop(ctx, st.Control, st.Token); err != nil {
		return false, 0, &cli.Error{Code: "INTERNAL", Message: "stop request failed: " + err.Error(), Exit: cli.ExitInternal}
	}

	timeout := &cli.Error{
		Code:    "ANGEL_STOP_TIMEOUT",
		Message: "angel did not stop within " + downStopWait.String(),
		Exit:    cli.ExitInternal,
	}
	deadline := time.Now().Add(downStopWait)
	for {
		if _, err := angelProbe(ctx, home); errors.Is(err, angel.ErrNotRunning) {
			return true, st.PID, nil
		}
		if time.Now().After(deadline) {
			return false, 0, timeout
		}
		select {
		case <-ctx.Done():
			return false, 0, timeout
		case <-time.After(downPollInterval):
		}
	}
}

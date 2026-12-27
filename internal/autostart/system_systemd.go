//go:build linux && !android

package autostart

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// systemctlTimeout bounds one call of systemctl.
const systemctlTimeout = 20 * time.Second

// System is the autostart of the current user.
func System() (Manager, error) {
	path, err := exec.LookPath("systemctl")
	if err != nil {
		return nil, fmt.Errorf("%w: systemctl is not installed", ErrUnsupported)
	}
	config, err := os.UserConfigDir()
	if err != nil {
		return nil, err
	}
	return systemd{dir: filepath.Join(config, "systemd", "user"), systemctl: func(args ...string) error {
		ctx, cancel := context.WithTimeout(context.Background(), systemctlTimeout)
		defer cancel()
		out, err := exec.CommandContext(ctx, path, append([]string{"--user"}, args...)...).CombinedOutput() //nolint:gosec // G204: systemctl with fixed arguments
		if err != nil {
			return fmt.Errorf("systemctl --user %s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(string(out)))
		}
		return nil
	}}, nil
}

//go:build darwin && !ios

package autostart

import (
	"os"
	"path/filepath"
)

// System is the autostart of the current user.
func System() (Manager, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	return launchd{dir: filepath.Join(home, "Library", "LaunchAgents")}, nil
}

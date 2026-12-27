//go:build !windows && !(linux && !android) && !(darwin && !ios)

package autostart

// System reports that there is no autostart here.
func System() (Manager, error) { return nil, ErrUnsupported }

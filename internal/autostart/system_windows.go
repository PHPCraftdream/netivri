//go:build windows

package autostart

import (
	"errors"

	"golang.org/x/sys/windows/registry"
)

const (
	runPath      = `Software\Microsoft\Windows\CurrentVersion\Run`
	approvedPath = `Software\Microsoft\Windows\CurrentVersion\Explorer\StartupApproved\Run`
)

// System is the autostart of the current user.
func System() (Manager, error) { return newRegistry(runPath, approvedPath), nil }

// newRegistry keeps the entry below two keys of HKEY_CURRENT_USER.
func newRegistry(run, approved string) Manager {
	return runKey{store: registryStore{run: run, approved: approved}, location: `HKCU\` + run + `\` + Name}
}

type registryStore struct{ run, approved string }

func (r registryStore) command() (string, bool, error) {
	key, err := registry.OpenKey(registry.CURRENT_USER, r.run, registry.QUERY_VALUE)
	if errors.Is(err, registry.ErrNotExist) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	defer func() { _ = key.Close() }()
	value, _, err := key.GetStringValue(Name)
	if errors.Is(err, registry.ErrNotExist) {
		return "", false, nil
	}
	return value, err == nil, err
}

func (r registryStore) setCommand(value string) error {
	key, _, err := registry.CreateKey(registry.CURRENT_USER, r.run, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer func() { _ = key.Close() }()
	return key.SetStringValue(Name, value)
}

// blocked: Windows marks an entry switched off with an odd first byte.
func (r registryStore) blocked() (bool, error) {
	key, err := registry.OpenKey(registry.CURRENT_USER, r.approved, registry.QUERY_VALUE)
	if errors.Is(err, registry.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	defer func() { _ = key.Close() }()
	data, _, err := key.GetBinaryValue(Name)
	if errors.Is(err, registry.ErrNotExist) {
		return false, nil
	}
	return err == nil && len(data) > 0 && data[0]&1 == 1, err
}

func (r registryStore) unblock() error { return deleteValue(r.approved) }

func (r registryStore) remove() error {
	if err := deleteValue(r.run); err != nil {
		return err
	}
	return deleteValue(r.approved)
}

func deleteValue(path string) error {
	key, err := registry.OpenKey(registry.CURRENT_USER, path, registry.SET_VALUE)
	if errors.Is(err, registry.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer func() { _ = key.Close() }()
	if err := key.DeleteValue(Name); err != nil && !errors.Is(err, registry.ErrNotExist) {
		return err
	}
	return nil
}

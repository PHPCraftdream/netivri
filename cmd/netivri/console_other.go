//go:build !windows

package main

// hideOwnConsole does nothing: only Windows opens a window for a command.
func hideOwnConsole() {}

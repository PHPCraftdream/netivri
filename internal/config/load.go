package config

import (
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/ktav-lang/golang/pure"

	"github.com/PHPCraftdream/netivri/internal/cli"
)

// configFromBindingError builds the CONFIG_INVALID message from the
// binding's STRUCTURED error fields only (Class, Reason, Line,
// SpecSection, Path). Free-form fields of *pure.Error (Msg, LineText,
// Body, Canonical) can embed source text — a password, a subscription
// URL — and are never included. A non-*pure.Error gets a fixed generic
// message.
func configFromBindingError(err error) *cli.Error {
	var kerr *pure.Error
	if !errors.As(err, &kerr) {
		return invalid("config parse error: the document is not valid Ktav")
	}
	var b strings.Builder
	b.WriteString("config parse error")
	if kerr.Class != "" {
		b.WriteString(": " + kerr.Class)
	}
	if kerr.Reason != "" {
		b.WriteString(" (" + kerr.Reason + ")")
	}
	if kerr.Line > 0 {
		fmt.Fprintf(&b, " at line %d", kerr.Line)
	}
	if kerr.SpecSection != "" {
		b.WriteString(" [" + kerr.SpecSection + "]")
	}
	if len(kerr.Path) > 0 {
		b.WriteString(" at key " + strings.Join(kerr.Path, "."))
	}
	return invalid("%s", b.String())
}

// bindingErrorSummary is the part of a Ktav binding error that is safe to
// show: the structured fields only, never the quoted source text.
func bindingErrorSummary(err error) string {
	var kerr *pure.Error
	if !errors.As(err, &kerr) {
		return "the document is not valid Ktav"
	}
	var b strings.Builder
	b.WriteString("Ktav parse error")
	if kerr.Class != "" {
		b.WriteString(": " + kerr.Class)
	}
	if kerr.Reason != "" {
		b.WriteString(" (" + kerr.Reason + ")")
	}
	if kerr.Line > 0 {
		fmt.Fprintf(&b, " at line %d", kerr.Line)
	}
	return b.String()
}

func exitAccountValues(src string) ([]*string, error) {
	value, err := pure.Loads(src)
	if err != nil {
		return nil, configFromBindingError(err)
	}
	raw, ok := value.(map[string]any)
	if !ok {
		return nil, invalid("config must be a table")
	}
	items, exists := raw["accounts"]
	if !exists {
		return nil, nil
	}
	accounts, ok := items.([]any)
	if !ok {
		return nil, invalid("accounts must be an array")
	}
	exits := make([]*string, len(accounts))
	for i, item := range accounts {
		account, ok := item.(map[string]any)
		if !ok {
			return nil, invalid("accounts[%d] must be a table", i)
		}
		value, exists := account["exit"]
		if !exists {
			continue
		}
		text, ok := value.(string)
		if !ok {
			return nil, invalid("accounts[%d].exit must be a string", i)
		}
		exits[i] = &text
	}
	return exits, nil
}

// Load reads and validates the configuration file at path. A missing
// file is reported as an error wrapping os.ErrNotExist; parse or
// validation problems are *cli.Error with code CONFIG_INVALID.
func Load(path string) (*Config, error) {
	src, err := os.ReadFile(path) //nolint:gosec // G304: path is the operator-chosen config file (flag or default location)
	if err != nil {
		return nil, fmt.Errorf("read config %s: %w", path, err)
	}
	// Strict parse first: lossy numeric spellings are rejected instead
	// of silently coerced (docs/design/config-ktav.md).
	if err := ktavLoadsStrict(string(src)); err != nil {
		return nil, configFromBindingError(err)
	}
	exits, err := exitAccountValues(string(src))
	if err != nil {
		return nil, err
	}
	cfg, err := ktavLoadsIntoConfig(string(src))
	if err != nil {
		return nil, err
	}
	for i, exit := range exits {
		if exit != nil {
			cfg.Accounts[i].Exit = *exit
		}
	}
	cfg.normalizeAccountLists()
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	// An explicitly empty value was already rejected by Validate; a loaded
	// value is never "" for this key, so this normalizer only documents
	// that state (an absent key decoded onto Default() as "*").
	if cfg.Listen.AllowedClients == "" {
		cfg.Listen.AllowedClients = AllowedClientsAny
	}
	cfg.SetMCPJackSettings(cfg.MCPJackSettings()) // an empty section is none
	return cfg, nil
}

// LoadOrDefault loads the configuration file, falling back to Default()
// when the file does not exist. Any other error is propagated.
func LoadOrDefault(path string) (*Config, error) {
	if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
		return Default(), nil
	}
	cfg, err := Load(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return Default(), nil
		}
		return nil, err
	}
	return cfg, nil
}

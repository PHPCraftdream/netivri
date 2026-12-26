package mcpjackauth

import (
	"errors"

	jack "github.com/PHPCraftdream/mcp-jack"
	jackserver "github.com/PHPCraftdream/mcp-jack/server"

	"github.com/PHPCraftdream/netivri/internal/config"
)

var errReadOnly = errors.New("the mcp-jack users are changed in config.ktav only")

// registry is the users as mcp-jack reads them. Every call reads config.ktav
// anew, so a user that was added or removed counts for the next request of a
// running angel. A file that cannot be read lets nobody in.
type registry struct{ path string }

var _ jackserver.AdmissionStateStore = registry{}

// Registry is the users for the verifier of the mcp-jack server.
func (s *Store) Registry() jackserver.AdmissionStateStore {
	return registry{config.ConfigPath(s.home)}
}

// state is the users the file lists now.
func (r registry) state() *jackserver.MemoryState {
	state := jackserver.NewMemoryState()
	cfg, err := config.LoadOrDefault(r.path)
	if err != nil {
		return state
	}
	_ = state.Update(func(e *jackserver.StateEdit) error {
		for _, u := range cfg.MCPJackSettings().Users {
			if key, err := u.Key(); err == nil {
				e.PutKey(jackserver.RegistryEntry{Kid: jack.KeyID(key), PublicKey: u.PublicKey, Name: u.Name})
			}
		}
		return nil
	})
	return state
}

func (r registry) View() jackserver.StateView { return r.state().View() }

func (r registry) Lookup(kid string) (jackserver.RegistryEntry, bool) { return r.state().Lookup(kid) }

func (r registry) LookupInvite(id string) (jackserver.InviteRecord, bool) {
	return r.state().LookupInvite(id)
}

// Update refuses: jack.* tools that would change users are not served.
func (r registry) Update(jackserver.StateUpdate) error { return errReadOnly }

func (r registry) WithAdmission(kid string, check func(jackserver.RegistryEntry, bool) error) error {
	return r.state().WithAdmission(kid, check)
}

package mcpjackauth

import (
	jackserver "github.com/PHPCraftdream/mcp-jack/server"
)

// registry is the user registry as mcp-jack reads it. Every call loads the
// file under the lock of all processes, so what a command changed counts for
// the next request of a running angel. A file that cannot be read lets nobody
// in.
type registry struct{ store *Store }

var _ jackserver.AdmissionStateStore = registry{}

// Registry is the users for the verifier of the mcp-jack server.
func (s *Store) Registry() jackserver.AdmissionStateStore { return registry{s} }

// with runs f on the registry as it is on disk, holding the lock.
func (r registry) with(f func(*jackserver.FileState) error) error {
	unlock, err := r.store.lock()
	if err != nil {
		return err
	}
	defer unlock()
	state, err := r.store.open()
	if err != nil {
		return err
	}
	return f(state)
}

func (r registry) View() (view jackserver.StateView) {
	_ = r.with(func(s *jackserver.FileState) error { view = s.View(); return nil })
	return view
}

func (r registry) Lookup(kid string) (entry jackserver.RegistryEntry, ok bool) {
	_ = r.with(func(s *jackserver.FileState) error { entry, ok = s.Lookup(kid); return nil })
	return entry, ok
}

func (r registry) LookupInvite(id string) (invite jackserver.InviteRecord, ok bool) {
	_ = r.with(func(s *jackserver.FileState) error { invite, ok = s.LookupInvite(id); return nil })
	return invite, ok
}

func (r registry) Update(update jackserver.StateUpdate) error {
	return r.with(func(s *jackserver.FileState) error { return s.Update(update) })
}

// WithAdmission keeps the lock while check runs, so a user cannot be removed
// between the lookup and the admission of its request.
func (r registry) WithAdmission(kid string, check func(jackserver.RegistryEntry, bool) error) error {
	return r.with(func(s *jackserver.FileState) error {
		entry, ok := s.Lookup(kid)
		return check(entry, ok)
	})
}

package mcpjackauth

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	jackserver "github.com/PHPCraftdream/mcp-jack/server"
	"github.com/PHPCraftdream/mcp-jack/userkey"
)

const endpoint = "http://127.0.0.1:7895/mcp-jack"

func names(t *testing.T, s *Store) string {
	t.Helper()
	users, err := s.Users()
	if err != nil {
		t.Fatal(err)
	}
	out := make([]string, len(users))
	for i, u := range users {
		out[i] = u.Name
	}
	return strings.Join(out, ",")
}

func TestIssueWritesACredentialThatTheServerKnows(t *testing.T) {
	home := t.TempDir()
	s := Open(home)
	if _, ok, err := s.Identity(); err != nil || ok {
		t.Fatalf("identity of an empty store: ok=%v err=%v", ok, err)
	}
	if got := names(t, s); got != "" {
		t.Fatalf("users of an empty store = %q", got)
	}
	if _, err := os.Stat(s.Dir()); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("reading an empty store created %s", s.Dir())
	}

	path := filepath.Join(home, "agent.credential")
	user, err := s.Issue("agent", endpoint, path)
	if err != nil {
		t.Fatal(err)
	}
	id, ok, err := s.Identity()
	if err != nil || !ok {
		t.Fatalf("identity: ok=%v err=%v", ok, err)
	}
	data, err := os.ReadFile(filepath.Clean(path))
	if err != nil {
		t.Fatal(err)
	}
	key, err := s.ServerKey()
	if err != nil {
		t.Fatal(err)
	}
	imported, err := userkey.ImportCredential(data, userkey.ExpectedIdentity{
		URL: endpoint, Aud: Audience, ServerPublicKey: []byte(key[32:]), ServerKID: id.KID,
	})
	if err != nil {
		t.Fatalf("import the credential: %v", err)
	}
	if imported.Signer == nil {
		t.Fatal("no signer in the credential")
	}
	entry, known := s.Registry().Lookup(user.KID)
	if !known || entry.Name != "agent" || entry.Admin {
		t.Fatalf("registry entry = %+v known=%v", entry, known)
	}
}

func TestIssueRefusals(t *testing.T) {
	home := t.TempDir()
	s := Open(home)
	path := filepath.Join(home, "a.credential")
	if _, err := s.Issue("agent", endpoint, path); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(filepath.Clean(path))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Issue("other", endpoint, path); !errors.Is(err, ErrExists) {
		t.Errorf("over an existing file: %v", err)
	}
	after, err := os.ReadFile(filepath.Clean(path))
	if err != nil || string(after) != string(before) {
		t.Errorf("the existing credential changed: %v", err)
	}
	second := filepath.Join(home, "b.credential")
	if _, err := s.Issue("agent", endpoint, second); !errors.Is(err, ErrNameTaken) {
		t.Errorf("a taken name: %v", err)
	}
	if _, err := s.Issue("bad name\n", endpoint, second); !errors.Is(err, ErrName) {
		t.Errorf("a bad name: %v", err)
	}
	if _, err := s.Issue("other", "ftp://nowhere", second); !errors.Is(err, ErrEndpoint) {
		t.Errorf("a bad address: %v", err)
	}
	if _, err := os.Stat(second); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("a refused issue left a credential: %v", err)
	}
	if got := names(t, s); got != "agent" {
		t.Errorf("users = %q", got)
	}
}

func TestImportAndRemove(t *testing.T) {
	s := Open(t.TempDir())
	client, err := userkey.GenerateClientKey()
	if err != nil {
		t.Fatal(err)
	}
	public, err := userkey.ExportPublicEnvelope(client)
	if err != nil {
		t.Fatal(err)
	}
	user, err := s.Import("laptop", append(public, '\n'))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Import("again", public); !errors.Is(err, ErrKeyTaken) {
		t.Errorf("the same key: %v", err)
	}
	if _, err := s.Import("junk", []byte(`{"a":1}`)); !errors.Is(err, ErrPublicKey) {
		t.Errorf("not a public key: %v", err)
	}
	// Another process: a second store over the same files.
	other := Open(filepath.Dir(s.Dir()))
	if _, known := other.Registry().Lookup(user.KID); !known {
		t.Fatal("the other store does not see the user")
	}
	removed, err := other.Remove("laptop")
	if err != nil || removed.KID != user.KID {
		t.Fatalf("remove: %+v %v", removed, err)
	}
	if _, known := s.Registry().Lookup(user.KID); known {
		t.Error("the removed user is still known")
	}
	if _, err := s.Remove("laptop"); !errors.Is(err, ErrNotFound) {
		t.Errorf("remove twice: %v", err)
	}
}

// Parallel changes must not lose each other: every one of them loads the file.
func TestConcurrentChanges(t *testing.T) {
	home := t.TempDir()
	if _, err := Open(home).ServerKey(); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for _, name := range []string{"a", "b", "c", "d", "e", "f"} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := Open(home).Issue(name, endpoint, filepath.Join(home, name+".credential")); err != nil {
				t.Errorf("issue %s: %v", name, err)
			}
		}()
	}
	wg.Wait()
	if got := names(t, Open(home)); got != "a,b,c,d,e,f" {
		t.Fatalf("users = %q", got)
	}
}

func TestBrokenRegistryLetsNobodyIn(t *testing.T) {
	home := t.TempDir()
	s := Open(home)
	user, err := s.Issue("agent", endpoint, filepath.Join(home, "a.credential"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(s.Dir(), usersName), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, known := s.Registry().Lookup(user.KID); known {
		t.Error("a broken registry still knows the user")
	}
	if _, err := s.Users(); err == nil {
		t.Error("a broken registry lists users")
	}
}

func TestServerKeyIsMadeOnceWithItsPublicFile(t *testing.T) {
	s := Open(t.TempDir())
	first, err := s.ServerKey()
	if err != nil {
		t.Fatal(err)
	}
	second, err := s.ServerKey()
	if err != nil || !first.Equal(second) {
		t.Fatalf("the key changed: %v", err)
	}
	id, ok, err := s.Identity()
	if err != nil || !ok {
		t.Fatalf("identity: %v %v", ok, err)
	}
	data, err := os.ReadFile(filepath.Join(s.Dir(), publicName))
	if err != nil {
		t.Fatal(err)
	}
	var public Identity
	if err := json.Unmarshal(data, &public); err != nil || public != id {
		t.Fatalf("public file = %s, identity = %+v (%v)", data, id, err)
	}
}

func TestBrokenServerKeyStopsEverything(t *testing.T) {
	home := t.TempDir()
	s := Open(home)
	if _, err := s.ServerKey(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(s.Dir(), seedName), []byte("short"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ServerKey(); err == nil {
		t.Error("a short seed gave a key")
	}
	if _, _, err := s.Identity(); err == nil {
		t.Error("a short seed gave an identity")
	}
	path := filepath.Join(home, "a.credential")
	if _, err := s.Issue("agent", endpoint, path); err == nil {
		t.Error("a short seed issued a key")
	}
	client, err := userkey.GenerateClientKey()
	if err != nil {
		t.Fatal(err)
	}
	public, err := userkey.ExportPublicEnvelope(client)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Import("laptop", public); err == nil {
		t.Error("a short seed imported a key")
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("a credential was written: %v", err)
	}
}

func TestUnusableDirectoryLetsNobodyIn(t *testing.T) {
	home := t.TempDir()
	// A file where the directory has to be.
	if err := os.WriteFile(filepath.Join(home, dirName), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	s := Open(home)
	if _, err := s.ServerKey(); err == nil {
		t.Error("a key was made")
	}
	if _, err := s.Remove("agent"); err == nil {
		t.Error("a user was removed")
	}
	registry := s.Registry()
	if _, ok := registry.Lookup("kid"); ok {
		t.Error("a user is known")
	}
	if _, ok := registry.LookupInvite("id"); ok {
		t.Error("an invite is known")
	}
	if view := registry.View(); len(view.Keys) != 0 {
		t.Errorf("view = %+v", view)
	}
	called := false
	err := registry.WithAdmission("kid", func(jackserver.RegistryEntry, bool) error { called = true; return nil })
	if err == nil || called {
		t.Errorf("admission: called=%v err=%v", called, err)
	}
}

func TestRegistry(t *testing.T) {
	home := t.TempDir()
	s := Open(home)
	user, err := s.Issue("agent", endpoint, filepath.Join(home, "a.credential"))
	if err != nil {
		t.Fatal(err)
	}
	registry := s.Registry()
	if view := registry.View(); len(view.Keys) != 1 || view.Keys[0].Name != "agent" {
		t.Errorf("view = %+v", view)
	}
	if _, ok := registry.LookupInvite("none"); ok {
		t.Error("an invite appeared")
	}
	for kid, want := range map[string]bool{user.KID: true, "other": false} {
		var known bool
		if err := registry.WithAdmission(kid, func(_ jackserver.RegistryEntry, ok bool) error { known = ok; return nil }); err != nil || known != want {
			t.Errorf("admission of %s: known=%v err=%v", kid, known, err)
		}
	}
	refusal := errors.New("no")
	if err := registry.Update(func(*jackserver.StateEdit) error { return refusal }); !errors.Is(err, refusal) {
		t.Errorf("update = %v", err)
	}
}

type publicOnly []byte

func (p publicOnly) PublicKey() []byte { return p }

func TestImportRefusesTheServerItselfAndBadNames(t *testing.T) {
	home := t.TempDir()
	s := Open(home)
	key, err := s.ServerKey()
	if err != nil {
		t.Fatal(err)
	}
	own, err := userkey.ExportPublicEnvelope(publicOnly(publicOf(key)))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Import("self", own); !errors.Is(err, ErrKeyTaken) {
		t.Errorf("the server key as a user: %v", err)
	}
	if _, err := s.Import("bad\nname", own); !errors.Is(err, ErrName) {
		t.Errorf("a bad name: %v", err)
	}
	if got := names(t, s); got != "" {
		t.Errorf("users = %q", got)
	}
}

func TestIssueThatCannotWriteRegistersNobody(t *testing.T) {
	home := t.TempDir()
	s := Open(home)
	_, err := s.Issue("agent", endpoint, filepath.Join(home, "missing", "a.credential"))
	if err == nil || errors.Is(err, ErrExists) {
		t.Fatalf("err = %v", err)
	}
	if got := names(t, s); got != "" {
		t.Fatalf("users = %q", got)
	}
}

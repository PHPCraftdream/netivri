package mcpjackauth

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	jack "github.com/PHPCraftdream/mcp-jack"
	jackserver "github.com/PHPCraftdream/mcp-jack/server"
	"github.com/PHPCraftdream/mcp-jack/userkey"

	"github.com/PHPCraftdream/netivri/internal/config"
)

const endpoint = "http://127.0.0.1:7895/mcp-jack"

// list writes users into config.ktav of home.
func list(t *testing.T, home string, users ...config.MCPJackUser) {
	t.Helper()
	cfg, err := config.LoadOrDefault(config.ConfigPath(home))
	if err != nil {
		t.Fatal(err)
	}
	cfg.SetMCPJackSettings(config.MCPJack{Users: users})
	if err := config.Save(config.ConfigPath(home), cfg); err != nil {
		t.Fatal(err)
	}
}

func newUser(t *testing.T, name string) config.MCPJackUser {
	t.Helper()
	key, err := userkey.GenerateClientKey()
	if err != nil {
		t.Fatal(err)
	}
	return config.MCPJackUser{Name: name, PublicKey: jack.EncodeBase64URL(key.PublicKey())}
}

func kid(t *testing.T, u config.MCPJackUser) string {
	t.Helper()
	user, err := UserOf(u)
	if err != nil {
		t.Fatal(err)
	}
	return user.KID
}

func TestIssueWritesACredentialForTheReturnedKey(t *testing.T) {
	home := t.TempDir()
	s := Open(home)
	if _, ok, err := s.Identity(); err != nil || ok {
		t.Fatalf("identity of an empty store: ok=%v err=%v", ok, err)
	}
	if users, err := s.Users(); err != nil || len(users) != 0 {
		t.Fatalf("users of an empty store = %v, %v", users, err)
	}
	if _, err := os.Stat(s.Dir()); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("reading an empty store created %s", s.Dir())
	}

	path := filepath.Join(home, "agent.credential")
	public, err := s.Issue(endpoint, path)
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
	if got := jack.EncodeBase64URL(imported.Signer.PublicKey()); got != public {
		t.Fatalf("credential key %s, returned %s", got, public)
	}
	// Issue lists nobody: the configuration does that.
	if users, err := s.Users(); err != nil || len(users) != 0 {
		t.Fatalf("users = %v, %v", users, err)
	}
}

func TestIssueRefusals(t *testing.T) {
	home := t.TempDir()
	s := Open(home)
	path := filepath.Join(home, "a.credential")
	if _, err := s.Issue(endpoint, path); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(filepath.Clean(path))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Issue(endpoint, path); !errors.Is(err, ErrExists) {
		t.Errorf("over an existing file: %v", err)
	}
	after, err := os.ReadFile(filepath.Clean(path))
	if err != nil || string(after) != string(before) {
		t.Errorf("the existing credential changed: %v", err)
	}
	second := filepath.Join(home, "b.credential")
	if _, err := s.Issue("ftp://nowhere", second); !errors.Is(err, ErrEndpoint) {
		t.Errorf("a bad address: %v", err)
	}
	if _, err := os.Stat(second); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("a refused issue left a credential: %v", err)
	}
	_, err = s.Issue(endpoint, filepath.Join(home, "missing", "a.credential"))
	if err == nil || errors.Is(err, ErrExists) {
		t.Errorf("an unwritable path: %v", err)
	}
}

func TestParsePublicFile(t *testing.T) {
	key, err := userkey.GenerateClientKey()
	if err != nil {
		t.Fatal(err)
	}
	public, err := userkey.ExportPublicEnvelope(key)
	if err != nil {
		t.Fatal(err)
	}
	got, err := ParsePublicFile(append(public, '\n'))
	if err != nil || got != jack.EncodeBase64URL(key.PublicKey()) {
		t.Fatalf("key = %q, %v", got, err)
	}
	if _, err := ParsePublicFile([]byte(`{"a":1}`)); !errors.Is(err, ErrPublicKey) {
		t.Errorf("not a public key: %v", err)
	}
}

// The angel keeps one registry while commands and the operator change the file.
func TestRegistryReadsTheFileForEveryCall(t *testing.T) {
	home := t.TempDir()
	s := Open(home)
	registry := s.Registry()
	agent := newUser(t, "agent")
	if _, known := registry.Lookup(kid(t, agent)); known {
		t.Fatal("a user of a missing file is known")
	}

	list(t, home, agent)
	entry, known := registry.Lookup(kid(t, agent))
	if !known || entry.Name != "agent" || entry.Admin {
		t.Fatalf("entry = %+v known=%v", entry, known)
	}
	if view := registry.View(); len(view.Keys) != 1 || view.Keys[0].Name != "agent" {
		t.Errorf("view = %+v", view)
	}
	if _, ok := registry.LookupInvite("none"); ok {
		t.Error("an invite appeared")
	}
	for id, want := range map[string]bool{kid(t, agent): true, "other": false} {
		var known bool
		if err := registry.WithAdmission(id, func(_ jackserver.RegistryEntry, ok bool) error { known = ok; return nil }); err != nil || known != want {
			t.Errorf("admission of %s: known=%v err=%v", id, known, err)
		}
	}
	if err := registry.Update(func(*jackserver.StateEdit) error { return nil }); err == nil {
		t.Error("the registry took a change")
	}

	list(t, home)
	if _, known := registry.Lookup(kid(t, agent)); known {
		t.Error("the removed user is still known")
	}
}

func TestBrokenConfigurationLetsNobodyIn(t *testing.T) {
	home := t.TempDir()
	s := Open(home)
	agent := newUser(t, "agent")
	list(t, home, agent)
	if err := os.WriteFile(config.ConfigPath(home), []byte("mcp-jack: {"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, known := s.Registry().Lookup(kid(t, agent)); known {
		t.Error("a broken file still knows the user")
	}
	if _, err := s.Users(); err == nil {
		t.Error("a broken file lists users")
	}
}

func TestUsersAreSortedByName(t *testing.T) {
	home := t.TempDir()
	list(t, home, newUser(t, "zed"), newUser(t, "amy"))
	users, err := Open(home).Users()
	if err != nil {
		t.Fatal(err)
	}
	names := make([]string, len(users))
	for i, u := range users {
		names[i] = u.Name
		if u.KID == "" || u.PublicKey == "" {
			t.Errorf("user = %+v", u)
		}
	}
	if got := strings.Join(names, ","); got != "amy,zed" {
		t.Errorf("users = %q", got)
	}
	if _, err := UserOf(config.MCPJackUser{Name: "x", PublicKey: "short"}); !errors.Is(err, ErrPublicKey) {
		t.Errorf("a bad key: %v", err)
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
	if _, err := s.Issue(endpoint, path); err == nil {
		t.Error("a short seed issued a key")
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("a credential was written: %v", err)
	}
}

func TestUnusableDirectoryGivesNoServerKey(t *testing.T) {
	home := t.TempDir()
	// A file where the directory has to be.
	if err := os.WriteFile(filepath.Join(home, dirName), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(home).ServerKey(); err == nil {
		t.Error("a key was made")
	}
}

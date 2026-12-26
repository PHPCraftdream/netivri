// Package mcpjackauth keeps the mcp-jack keys and users of one state directory:
// the response-signing key of the mcp-jack server and the registry of the keys
// that may call it (docs/design/mcp-jack.md). The angel and the commands work on the
// same files, so a change of users takes effect without a restart.
package mcpjackauth

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	jack "github.com/PHPCraftdream/mcp-jack"
	jackserver "github.com/PHPCraftdream/mcp-jack/server"
	"github.com/PHPCraftdream/mcp-jack/userkey"
)

// Audience is signed into every request to the mcp-jack server.
const Audience = "netivri"

const (
	dirName    = "mcp-jack"
	seedName   = "server.seed"
	publicName = "server.public.json"
	usersName  = "users.json"
	lockName   = "users.lock"
)

// Errors a caller can act on.
var (
	ErrName      = errors.New("not a valid user name")
	ErrNameTaken = errors.New("another user has this name")
	ErrKeyTaken  = errors.New("this key is already registered")
	ErrNotFound  = errors.New("no user with this name")
	ErrPublicKey = errors.New("not the public file of a user key")
	ErrEndpoint  = errors.New("not a valid address of the mcp-jack server")
	ErrExists    = errors.New("the file already exists")
)

// Store is the keys and users below one state directory.
type Store struct{ dir string }

// Open returns the store of the state directory home; nothing is created
// until it is needed.
func Open(home string) *Store { return &Store{dir: filepath.Join(home, dirName)} }

// Dir is the directory the store keeps its files in.
func (s *Store) Dir() string { return s.dir }

// Identity is what a client pins: the public half of the server key, in the
// format of `jack keygen server --public`.
type Identity struct {
	PublicKey string `json:"server_public_key"`
	KID       string `json:"server_kid"`
}

// User is one key that may call the mcp-jack server.
type User struct {
	Name string `json:"name"`
	KID  string `json:"kid"`
}

// publicOf is the public half of key: an ed25519 private key is its seed
// followed by the public key.
func publicOf(key ed25519.PrivateKey) ed25519.PublicKey {
	return ed25519.PublicKey(bytes.Clone(key[ed25519.SeedSize:]))
}

func identityOf(key ed25519.PrivateKey) Identity {
	public := publicOf(key)
	return Identity{PublicKey: jack.EncodeBase64URL(public), KID: jack.KeyID(public)}
}

// lock takes the registry lock of all processes of this state directory.
func (s *Store) lock() (func(), error) {
	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		return nil, fmt.Errorf("create the mcp-jack directory: %w", err)
	}
	file, err := os.OpenFile(filepath.Join(s.dir, lockName), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, fmt.Errorf("open the registry lock: %w", err)
	}
	if err := lockFile(file); err != nil {
		_ = file.Close()
		return nil, fmt.Errorf("lock the registry: %w", err)
	}
	return func() { unlockFile(file) }, nil
}

// LoadServerKey returns the response-signing key; an error wrapping
// os.ErrNotExist means there is none yet.
func (s *Store) LoadServerKey() (ed25519.PrivateKey, error) {
	seed, err := os.ReadFile(filepath.Join(s.dir, seedName))
	if err != nil {
		return nil, fmt.Errorf("read the server key: %w", err)
	}
	defer clear(seed)
	if len(seed) != ed25519.SeedSize {
		return nil, fmt.Errorf("the server key is not a %d-byte seed", ed25519.SeedSize)
	}
	return ed25519.NewKeyFromSeed(seed), nil
}

// ServerKey returns the response-signing key and creates it on first use,
// together with its public file.
func (s *Store) ServerKey() (ed25519.PrivateKey, error) {
	unlock, err := s.lock()
	if err != nil {
		return nil, err
	}
	defer unlock()
	key, err := s.LoadServerKey()
	if !errors.Is(err, os.ErrNotExist) {
		return key, err
	}
	seed := make([]byte, ed25519.SeedSize)
	defer clear(seed)
	if _, err := rand.Read(seed); err != nil {
		return nil, fmt.Errorf("generate the server key: %w", err)
	}
	key = ed25519.NewKeyFromSeed(seed)
	public, err := json.Marshal(identityOf(key))
	if err != nil {
		return nil, err
	}
	// The public file first: it is rewritten if the seed does not follow.
	if err := os.WriteFile(filepath.Join(s.dir, publicName), public, 0o600); err != nil {
		return nil, fmt.Errorf("write the server public key: %w", err)
	}
	if err := createFile(filepath.Join(s.dir, seedName), seed); err != nil {
		return nil, fmt.Errorf("write the server key: %w", err)
	}
	return key, nil
}

// Identity returns the public half of the server key; ok is false while there
// is no key.
func (s *Store) Identity() (id Identity, ok bool, err error) {
	key, err := s.LoadServerKey()
	if errors.Is(err, os.ErrNotExist) {
		return Identity{}, false, nil
	}
	if err != nil {
		return Identity{}, false, err
	}
	return identityOf(key), true, nil
}

// Users lists the registered keys, by name.
func (s *Store) Users() ([]User, error) {
	if _, err := os.Stat(filepath.Join(s.dir, usersName)); errors.Is(err, os.ErrNotExist) {
		return []User{}, nil
	}
	unlock, err := s.lock()
	if err != nil {
		return nil, err
	}
	defer unlock()
	state, err := s.open()
	if err != nil {
		return nil, err
	}
	keys := state.View().Keys
	users := make([]User, 0, len(keys))
	for _, k := range keys {
		users = append(users, User{Name: k.Name, KID: k.Kid})
	}
	slices.SortFunc(users, func(a, b User) int { return strings.Compare(a.Name, b.Name) })
	return users, nil
}

func (s *Store) open() (*jackserver.FileState, error) {
	return jackserver.OpenFileState(filepath.Join(s.dir, usersName))
}

// Issue creates a user key, registers it and writes the client credential: the
// private key together with the address and the key of this server. The file
// must not exist. The private key is kept nowhere else.
func (s *Store) Issue(name, endpoint, credentialPath string) (User, error) {
	if !jack.ValidName(name) {
		return User{}, ErrName
	}
	key, err := s.ServerKey()
	if err != nil {
		return User{}, err
	}
	public := publicOf(key)
	issued, err := userkey.IssueUserKey(userkey.ExpectedIdentity{
		URL: endpoint, Aud: Audience, ServerPublicKey: public, ServerKID: jack.KeyID(public),
	}, rand.Reader)
	if err != nil {
		return User{}, ErrEndpoint
	}
	credential := issued.CredentialBytes()
	defer clear(credential)
	written := false
	user, err := s.register(name, issued.PublicIdentity.PublicKey(), func() error {
		if err := createFile(credentialPath, credential); err != nil {
			if errors.Is(err, os.ErrExist) {
				return ErrExists
			}
			return fmt.Errorf("write the credential file: %w", err)
		}
		written = true
		return nil
	})
	if err != nil && written {
		_ = os.Remove(credentialPath)
	}
	return user, err
}

// Import registers a key that its owner made, from the public file of
// `jack keygen user` or `ssjack jack keygen`.
func (s *Store) Import(name string, publicFile []byte) (User, error) {
	if !jack.ValidName(name) {
		return User{}, ErrName
	}
	identity, err := userkey.ImportServerPublicEnvelope(bytes.TrimSpace(publicFile))
	if err != nil {
		return User{}, ErrPublicKey
	}
	if _, err := s.ServerKey(); err != nil {
		return User{}, err
	}
	return s.register(name, identity.PublicKey(), nil)
}

// register adds one user; before runs when the entry was found acceptable and
// keeps it out of the registry when it fails.
func (s *Store) register(name string, publicKey []byte, before func() error) (User, error) {
	server, ok, err := s.Identity()
	if err != nil {
		return User{}, err
	}
	kid := jack.KeyID(publicKey)
	if ok && server.KID == kid {
		return User{}, ErrKeyTaken // nobody may be the server itself
	}
	err = s.Registry().Update(func(e *jackserver.StateEdit) error {
		if _, exists := e.Key(kid); exists {
			return ErrKeyTaken
		}
		if _, exists := e.KeyByName(name); exists {
			return ErrNameTaken
		}
		e.PutKey(jackserver.RegistryEntry{Kid: kid, PublicKey: jack.EncodeBase64URL(publicKey), Name: name})
		if before != nil {
			return before()
		}
		return nil
	})
	if err != nil {
		return User{}, err
	}
	return User{Name: name, KID: kid}, nil
}

// Remove takes a user out: its next request is refused.
func (s *Store) Remove(name string) (User, error) {
	var removed User
	err := s.Registry().Update(func(e *jackserver.StateEdit) error {
		entry, ok := e.KeyByName(name)
		if !ok {
			return ErrNotFound
		}
		e.RemoveKey(entry.Kid)
		removed = User{Name: entry.Name, KID: entry.Kid}
		return nil
	})
	return removed, err
}

// createFile writes a private file that must not exist yet.
func createFile(path string, data []byte) (err error) {
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600) //nolint:gosec // G304: a path of the state directory or the one the operator named
	if err != nil {
		return err
	}
	defer func() {
		if cerr := file.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			_ = os.Remove(path)
		}
	}()
	if _, err = file.Write(data); err != nil {
		return err
	}
	return file.Sync()
}

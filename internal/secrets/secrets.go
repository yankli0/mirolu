// Package secrets provides pure-Go age decryption and lazy identity resolution
// on the controller without writing plaintext to disk.
package secrets

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"filippo.io/age"
	"filippo.io/age/agessh"
	"filippo.io/age/armor"
)

// EnvIdentity is the environment variable specifying the age identity file path.
const EnvIdentity = "MIROLU_AGE_IDENTITY"

// Decryptor decrypts encrypted files on disk into plaintext bytes in memory.
type Decryptor interface {
	DecryptFile(path string) ([]byte, error)
}

// Option customizes a Store.
type Option func(*Store)

// WithEnv overrides environment lookup (used in deterministic tests).
func WithEnv(fn func(string) string) Option {
	return func(s *Store) { s.envFn = fn }
}

// WithHomeDir overrides os.UserHomeDir (used in deterministic tests).
func WithHomeDir(fn func() (string, error)) Option {
	return func(s *Store) { s.homeDirFn = fn }
}

// Store lazily loads an age (or explicit agessh) identity file on first decryption
// and decrypts .age payloads strictly in memory.
type Store struct {
	flagPath  string
	envFn     func(string) string
	homeDirFn func() (string, error)

	once       sync.Once
	identities []age.Identity
	loadErr    error
}

// NewStore constructs a lazy Store using the identity precedence chain:
// explicit flagPath (--identity) -> $MIROLU_AGE_IDENTITY -> ~/.config/mirolu/age.txt.
// No identity file is read until a decryption method is invoked.
func NewStore(flagPath string, opts ...Option) *Store {
	s := &Store{
		flagPath:  flagPath,
		envFn:     os.Getenv,
		homeDirFn: os.UserHomeDir,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(s)
		}
	}
	return s
}

// ResolveIdentityPath resolves the configured identity file path without reading it.
func (s *Store) ResolveIdentityPath() (string, error) {
	if p := strings.TrimSpace(s.flagPath); p != "" {
		return s.expandHome(p)
	}
	if p := strings.TrimSpace(s.envFn(EnvIdentity)); p != "" {
		return s.expandHome(p)
	}
	home, err := s.homeDirFn()
	if err != nil {
		return "", fmt.Errorf("resolve home directory for default age identity: %w", err)
	}
	if strings.TrimSpace(home) == "" {
		return "", errors.New("home directory is empty; specify --identity or $MIROLU_AGE_IDENTITY")
	}
	return filepath.Join(home, ".config", "mirolu", "age.txt"), nil
}

// DecryptFile reads an age-encrypted file from disk and decrypts it in memory.
func (s *Store) DecryptFile(path string) ([]byte, error) {
	ciphertext, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read encrypted file %s: %w", path, err)
	}
	plain, err := s.Decrypt(ciphertext)
	if err != nil {
		return nil, fmt.Errorf("decrypt %s: %w", path, err)
	}
	return plain, nil
}

// Decrypt decrypts binary or ASCII-armored age ciphertext strictly in memory.
func (s *Store) Decrypt(ciphertext []byte) ([]byte, error) {
	ids, err := s.loadIdentities()
	if err != nil {
		return nil, err
	}

	var r io.Reader = bytes.NewReader(ciphertext)
	if bytes.HasPrefix(bytes.TrimSpace(ciphertext), []byte(armor.Header)) {
		r = armor.NewReader(bytes.NewReader(ciphertext))
	}

	plainReader, err := age.Decrypt(r, ids...)
	if err != nil {
		return nil, fmt.Errorf("age decrypt: %w", err)
	}
	plain, err := io.ReadAll(plainReader)
	if err != nil {
		return nil, fmt.Errorf("read decrypted stream: %w", err)
	}
	return plain, nil
}

func (s *Store) loadIdentities() ([]age.Identity, error) {
	s.once.Do(func() {
		path, err := s.ResolveIdentityPath()
		if err != nil {
			s.loadErr = err
			return
		}
		ids, err := parseIdentityFile(path)
		if err != nil {
			s.loadErr = err
			return
		}
		s.identities = ids
	})
	return s.identities, s.loadErr
}

func (s *Store) expandHome(path string) (string, error) {
	if path == "~" || strings.HasPrefix(path, "~/") {
		home, err := s.homeDirFn()
		if err != nil {
			return "", fmt.Errorf("expand home directory in %q: %w", path, err)
		}
		if path == "~" {
			return home, nil
		}
		return filepath.Join(home, path[2:]), nil
	}
	return path, nil
}

func parseIdentityFile(path string) ([]age.Identity, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read age identity %s: %w", path, err)
	}

	// Explicit-only SSH private key support (never auto-scans ~/.ssh/).
	if bytes.Contains(data, []byte("-----BEGIN ")) {
		id, err := agessh.ParseIdentity(data)
		if err != nil {
			return nil, fmt.Errorf("parse ssh identity %s: %w", path, err)
		}
		return []age.Identity{id}, nil
	}

	ids, err := age.ParseIdentities(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("parse age identity %s: %w", path, err)
	}
	if len(ids) == 0 {
		return nil, fmt.Errorf("parse age identity %s: no identities found", path)
	}
	return ids, nil
}

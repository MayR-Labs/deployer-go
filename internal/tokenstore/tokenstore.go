// Package tokenstore keeps platform auth tokens encrypted in the user's data
// directory (never in a project), and remembers which token each deploy
// configuration uses on this machine.
//
//	password ──Argon2id──▶ KEK ──XChaCha20-Poly1305──▶ store key
//	store key ──XChaCha20-Poly1305(AD = store|token|platform)──▶ each token
//
// One password unlocks every token. Changing it rewraps the store key only.
package tokenstore

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/MayR-Labs/deployer-go/internal/crypto"
	"github.com/MayR-Labs/deployer-go/internal/ulid"
	"github.com/MayR-Labs/deployer-go/internal/utils"
)

// CurrentVersion is the store format version this build writes
const CurrentVersion = 1

// MinPasswordLength is enforced when creating a store or changing its password
const MinPasswordLength = 8

// ErrNotSetUp means the store file doesn't exist yet
var ErrNotSetUp = errors.New("token store not set up")

// ErrWrongPassword means the password (or a cached key) doesn't open the store
var ErrWrongPassword = errors.New("wrong password")

// checkPlaintext is sealed with the store key so a cached key can be verified
const checkPlaintext = "deployer-store-check"

// Store is the decoded tokens.json
type Store struct {
	Version    int               `json:"version"`
	ID         string            `json:"id"`
	Hint       string            `json:"hint,omitempty"`
	KDF        crypto.KDFParams  `json:"kdf"`
	Salt       []byte            `json:"salt"`
	WrappedKey []byte            `json:"wrapped_key"`
	Check      []byte            `json:"check"`
	Tokens     map[string]*Token `json:"tokens"`
	// Bindings maps a deploy configuration's ULID to the token it uses here
	Bindings map[string]string `json:"bindings"`

	path string
}

// Token is one encrypted auth token
type Token struct {
	Label      string    `json:"label"`
	Platform   string    `json:"platform"`
	Owner      string    `json:"owner,omitempty"` // who the platform said owns it, for display
	Ciphertext []byte    `json:"ciphertext"`
	CreatedAt  time.Time `json:"created_at"`
	UpdatedAt  time.Time `json:"updated_at"`
}

// Entry pairs a token with its ID
type Entry struct {
	ID string
	*Token
}

// Exists reports whether a store file is present at path
func Exists(path string) bool { return utils.FileExists(path) }

// Load reads the store at path
func Load(path string) (*Store, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, ErrNotSetUp
	}
	if err != nil {
		return nil, fmt.Errorf("failed to read token store: %w", err)
	}
	s := &Store{}
	if err := json.Unmarshal(data, s); err != nil {
		return nil, fmt.Errorf("invalid token store %s: %w", path, err)
	}
	if s.Version > CurrentVersion {
		return nil, fmt.Errorf("token store %s uses format version %d; upgrade deployer", path, s.Version)
	}
	if err := s.KDF.Validate(); err != nil {
		return nil, fmt.Errorf("token store %s: %w", path, err)
	}
	if s.Tokens == nil {
		s.Tokens = map[string]*Token{}
	}
	if s.Bindings == nil {
		s.Bindings = map[string]string{}
	}
	s.path = path
	return s, nil
}

// Create makes a new, empty store protected by password and returns it with
// its store key. It is not written until Save.
func Create(path, password, hint string) (*Store, []byte, error) {
	if len(password) < MinPasswordLength {
		return nil, nil, fmt.Errorf("password must be at least %d characters", MinPasswordLength)
	}
	key, err := crypto.NewKey()
	if err != nil {
		return nil, nil, err
	}
	s := &Store{Version: CurrentVersion, ID: ulid.New(), Tokens: map[string]*Token{}, Bindings: map[string]string{}, path: path}
	if err := s.wrap(key, password, hint); err != nil {
		return nil, nil, err
	}
	return s, key, nil
}

func (s *Store) wrapAD() []byte  { return []byte("deployer-store-key|" + s.ID) }
func (s *Store) checkAD() []byte { return []byte("deployer-store-check|" + s.ID) }
func (s *Store) tokenAD(id string, t *Token) []byte {
	return []byte("deployer-token|" + s.ID + "|" + id + "|" + t.Platform)
}

// wrap encrypts key under password with fresh salt and KDF parameters
func (s *Store) wrap(key []byte, password, hint string) error {
	salt, err := crypto.RandomBytes(crypto.SaltSize)
	if err != nil {
		return err
	}
	kdf := crypto.DefaultKDF
	kek, err := crypto.DeriveKey(password, salt, kdf)
	if err != nil {
		return err
	}
	defer crypto.Zero(kek)
	wrapped, err := crypto.Seal(kek, key, s.wrapAD())
	if err != nil {
		return err
	}
	check, err := crypto.Seal(key, []byte(checkPlaintext), s.checkAD())
	if err != nil {
		return err
	}
	s.KDF, s.Salt, s.WrappedKey, s.Check, s.Hint = kdf, salt, wrapped, check, hint
	return nil
}

// Unlock derives the store key from password
func (s *Store) Unlock(password string) ([]byte, error) {
	kek, err := crypto.DeriveKey(password, s.Salt, s.KDF)
	if err != nil {
		return nil, err
	}
	defer crypto.Zero(kek)
	key, err := crypto.Open(kek, s.WrappedKey, s.wrapAD())
	if err != nil {
		return nil, ErrWrongPassword
	}
	return key, nil
}

// VerifyKey checks that key (e.g. from the unlock cache) opens this store
func (s *Store) VerifyKey(key []byte) error {
	pt, err := crypto.Open(key, s.Check, s.checkAD())
	if err != nil || string(pt) != checkPlaintext {
		return ErrWrongPassword
	}
	return nil
}

// ChangePassword rewraps the store key under a new password
func (s *Store) ChangePassword(key []byte, password, hint string) error {
	if err := s.VerifyKey(key); err != nil {
		return err
	}
	if len(password) < MinPasswordLength {
		return fmt.Errorf("password must be at least %d characters", MinPasswordLength)
	}
	return s.wrap(key, password, hint)
}

// Save writes the store atomically with owner-only permissions
func (s *Store) Save() error {
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	return utils.WriteFileAtomic(s.path, append(data, '\n'), 0o600)
}

// Path returns where the store lives
func (s *Store) Path() string { return s.path }

// Add encrypts value as a new token and returns its ID
func (s *Store) Add(key []byte, label, platform, owner, value string) (string, error) {
	if err := s.VerifyKey(key); err != nil {
		return "", err
	}
	label = strings.TrimSpace(label)
	if label == "" {
		return "", errors.New("a token needs a label")
	}
	if _, err := s.Lookup(label); err == nil {
		return "", fmt.Errorf("a token labelled %q already exists", label)
	}
	id := ulid.New()
	now := time.Now().UTC()
	t := &Token{Label: label, Platform: platform, Owner: owner, CreatedAt: now, UpdatedAt: now}
	ct, err := crypto.Seal(key, []byte(value), s.tokenAD(id, t))
	if err != nil {
		return "", err
	}
	t.Ciphertext = ct
	s.Tokens[id] = t
	return id, nil
}

// Replace swaps a token's value (rotation), keeping its ID and bindings
func (s *Store) Replace(key []byte, id, owner, value string) error {
	t := s.Tokens[id]
	if t == nil {
		return fmt.Errorf("no token %s", id)
	}
	ct, err := crypto.Seal(key, []byte(value), s.tokenAD(id, t))
	if err != nil {
		return err
	}
	t.Ciphertext, t.UpdatedAt = ct, time.Now().UTC()
	if owner != "" {
		t.Owner = owner
	}
	return nil
}

// Reveal decrypts a token
func (s *Store) Reveal(key []byte, id string) (string, error) {
	t := s.Tokens[id]
	if t == nil {
		return "", fmt.Errorf("no token %s", id)
	}
	pt, err := crypto.Open(key, t.Ciphertext, s.tokenAD(id, t))
	if err != nil {
		return "", fmt.Errorf("token %q: %w", t.Label, err)
	}
	return string(pt), nil
}

// Remove deletes a token and every binding to it
func (s *Store) Remove(id string) {
	delete(s.Tokens, id)
	for cfg, tok := range s.Bindings {
		if tok == id {
			delete(s.Bindings, cfg)
		}
	}
}

// Lookup finds a token by ID or label (case-insensitive)
func (s *Store) Lookup(ref string) (Entry, error) {
	if t := s.Tokens[strings.ToUpper(ref)]; t != nil {
		return Entry{ID: strings.ToUpper(ref), Token: t}, nil
	}
	for id, t := range s.Tokens {
		if strings.EqualFold(t.Label, ref) {
			return Entry{ID: id, Token: t}, nil
		}
	}
	return Entry{}, fmt.Errorf("no token %q (run `deployer tokens list`)", ref)
}

// List returns tokens sorted by label, optionally for one platform
func (s *Store) List(platform string) []Entry {
	var out []Entry
	for id, t := range s.Tokens {
		if platform == "" || t.Platform == platform {
			out = append(out, Entry{ID: id, Token: t})
		}
	}
	sort.Slice(out, func(i, j int) bool { return strings.ToLower(out[i].Label) < strings.ToLower(out[j].Label) })
	return out
}

// Bind records that configuration configID uses token tokenID on this machine
func (s *Store) Bind(configID, tokenID string) error {
	if s.Tokens[tokenID] == nil {
		return fmt.Errorf("no token %s", tokenID)
	}
	s.Bindings[configID] = tokenID
	return nil
}

// Bound returns the token a configuration uses, if any
func (s *Store) Bound(configID string) (Entry, bool) {
	id, ok := s.Bindings[configID]
	if !ok || s.Tokens[id] == nil {
		return Entry{}, false
	}
	return Entry{ID: id, Token: s.Tokens[id]}, true
}

// UsedBy returns how many configurations use a token
func (s *Store) UsedBy(tokenID string) int {
	n := 0
	for _, t := range s.Bindings {
		if t == tokenID {
			n++
		}
	}
	return n
}

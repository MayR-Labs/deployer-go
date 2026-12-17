package tokenstore

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/MayR-Labs/deployer-go/internal/crypto"
)

func TestMain(m *testing.M) {
	crypto.DefaultKDF = crypto.KDFParams{Time: 1, MemoryKiB: 8 * 1024, Threads: 1}
	os.Exit(m.Run())
}

func newStore(t *testing.T) (*Store, []byte, string) {
	t.Helper()
	p := filepath.Join(t.TempDir(), "tokens.json")
	s, key, err := Create(p, "correct horse", "a horse")
	if err != nil {
		t.Fatal(err)
	}
	return s, key, p
}

func TestRoundTrip(t *testing.T) {
	s, key, p := newStore(t)
	id, err := s.Add(key, "Netlify - Ada", "netlify", "Ada <ada@example.com>", "nfp_secret")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Bind("01JF0000000000000000000000", id); err != nil {
		t.Fatal(err)
	}
	if err := s.Save(); err != nil {
		t.Fatal(err)
	}

	raw, _ := os.ReadFile(p)
	if strings.Contains(string(raw), "nfp_secret") {
		t.Fatal("token stored in plain text")
	}
	if fi, _ := os.Stat(p); fi.Mode().Perm() != 0o600 {
		t.Fatalf("store permissions %v", fi.Mode().Perm())
	}

	loaded, err := Load(p)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := loaded.Unlock("wrong password"); !errors.Is(err, ErrWrongPassword) {
		t.Fatalf("wrong password: %v", err)
	}
	k2, err := loaded.Unlock("correct horse")
	if err != nil {
		t.Fatal(err)
	}
	e, ok := loaded.Bound("01JF0000000000000000000000")
	if !ok {
		t.Fatal("binding lost")
	}
	if v, err := loaded.Reveal(k2, e.ID); err != nil || v != "nfp_secret" {
		t.Fatalf("Reveal = %q, %v", v, err)
	}
	if loaded.Hint != "a horse" {
		t.Fatalf("hint = %q", loaded.Hint)
	}
}

func TestTokenBoundToItsID(t *testing.T) {
	s, key, _ := newStore(t)
	a, _ := s.Add(key, "a", "netlify", "", "token-a")
	b, _ := s.Add(key, "b", "netlify", "", "token-b")
	// Swapping ciphertexts between entries must not decrypt
	s.Tokens[a].Ciphertext, s.Tokens[b].Ciphertext = s.Tokens[b].Ciphertext, s.Tokens[a].Ciphertext
	if _, err := s.Reveal(key, a); err == nil {
		t.Fatal("swapped ciphertext decrypted")
	}
}

func TestChangePasswordKeepsTokens(t *testing.T) {
	s, key, p := newStore(t)
	id, _ := s.Add(key, "a", "netlify", "", "value")
	if err := s.ChangePassword(key, "short", ""); err == nil {
		t.Fatal("short password accepted")
	}
	if err := s.ChangePassword(key, "new password!", "new hint"); err != nil {
		t.Fatal(err)
	}
	if err := s.Save(); err != nil {
		t.Fatal(err)
	}
	loaded, _ := Load(p)
	if _, err := loaded.Unlock("correct horse"); err == nil {
		t.Fatal("old password still works")
	}
	k, err := loaded.Unlock("new password!")
	if err != nil {
		t.Fatal(err)
	}
	if v, err := loaded.Reveal(k, id); err != nil || v != "value" {
		t.Fatalf("Reveal after password change = %q, %v", v, err)
	}
}

func TestVerifyKeyRejectsOtherStores(t *testing.T) {
	s1, _, _ := newStore(t)
	_, k2, _ := newStore(t)
	if err := s1.VerifyKey(k2); err == nil {
		t.Fatal("another store's key verified")
	}
}

func TestRemoveDropsBindingsAndLabelsAreUnique(t *testing.T) {
	s, key, _ := newStore(t)
	id, _ := s.Add(key, "Work", "netlify", "", "v")
	if _, err := s.Add(key, "work", "netlify", "", "v2"); err == nil {
		t.Fatal("duplicate label accepted")
	}
	_ = s.Bind("cfg1", id)
	_ = s.Bind("cfg2", id)
	if s.UsedBy(id) != 2 {
		t.Fatalf("UsedBy = %d", s.UsedBy(id))
	}
	s.Remove(id)
	if len(s.Bindings) != 0 {
		t.Fatalf("bindings left: %v", s.Bindings)
	}
}

func TestLoadMissing(t *testing.T) {
	if _, err := Load(filepath.Join(t.TempDir(), "none.json")); !errors.Is(err, ErrNotSetUp) {
		t.Fatalf("missing store: %v", err)
	}
}

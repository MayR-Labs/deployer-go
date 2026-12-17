package crypto

import (
	"errors"
	"os"
	"testing"
)

func TestMain(m *testing.M) {
	DefaultKDF = KDFParams{Time: 1, MemoryKiB: 8 * 1024, Threads: 1}
	os.Exit(m.Run())
}

func TestSealOpenBindsAD(t *testing.T) {
	key, _ := NewKey()
	ct, err := Seal(key, []byte("secret"), []byte("ctx-a"))
	if err != nil {
		t.Fatal(err)
	}
	if pt, err := Open(key, ct, []byte("ctx-a")); err != nil || string(pt) != "secret" {
		t.Fatalf("Open = %q, %v", pt, err)
	}
	if _, err := Open(key, ct, []byte("ctx-b")); !errors.Is(err, ErrDecrypt) {
		t.Fatalf("different AD must fail, got %v", err)
	}
	other, _ := NewKey()
	if _, err := Open(other, ct, []byte("ctx-a")); !errors.Is(err, ErrDecrypt) {
		t.Fatalf("wrong key must fail, got %v", err)
	}
}

func TestKDFLimits(t *testing.T) {
	if _, err := DeriveKey("pw", make([]byte, 16), KDFParams{Time: 1, MemoryKiB: 1 << 30, Threads: 1}); err == nil {
		t.Fatal("huge memory must be rejected")
	}
}

package secret

import (
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"testing"
)

func newTestBox(t *testing.T) *Box {
	t.Helper()
	key := make([]byte, KeySize)
	if _, err := rand.Read(key); err != nil {
		t.Fatalf("rand key: %v", err)
	}
	b, err := NewBox(key)
	if err != nil {
		t.Fatalf("NewBox: %v", err)
	}
	return b
}

func TestSealOpenRoundTrip(t *testing.T) {
	b := newTestBox(t)
	plain := []byte(`{"username":"svc","password":"s3cr3t"}`)
	sealed, err := b.Seal(plain)
	if err != nil {
		t.Fatalf("Seal: %v", err)
	}
	if bytes.Contains(sealed, []byte("s3cr3t")) {
		t.Fatal("ciphertext leaks plaintext")
	}
	got, err := b.Open(sealed)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	if !bytes.Equal(got, plain) {
		t.Fatalf("round trip mismatch: %q != %q", got, plain)
	}
}

func TestSealIsNondeterministic(t *testing.T) {
	b := newTestBox(t)
	a, _ := b.Seal([]byte("x"))
	c, _ := b.Seal([]byte("x"))
	if bytes.Equal(a, c) {
		t.Fatal("two seals of the same plaintext are identical; nonce not random")
	}
}

func TestOpenRejectsTamperedCiphertext(t *testing.T) {
	b := newTestBox(t)
	sealed, _ := b.Seal([]byte("hello"))
	sealed[len(sealed)-1] ^= 0xff // flip a byte in the tag
	if _, err := b.Open(sealed); err == nil {
		t.Fatal("Open accepted tampered ciphertext")
	}
}

func TestOpenRejectsShortInput(t *testing.T) {
	b := newTestBox(t)
	if _, err := b.Open([]byte{0x00}); err == nil {
		t.Fatal("Open accepted a too-short ciphertext")
	}
}

func TestNewBoxWrongKeySize(t *testing.T) {
	if _, err := NewBox([]byte("short")); err == nil {
		t.Fatal("NewBox accepted a wrong-size key")
	}
}

func TestNewBoxFromBase64(t *testing.T) {
	// Empty -> nil box, no error (feature disabled).
	b, err := NewBoxFromBase64("")
	if err != nil || b != nil {
		t.Fatalf("empty key: want (nil,nil), got (%v,%v)", b, err)
	}
	key := make([]byte, KeySize)
	rand.Read(key)
	enc := base64.StdEncoding.EncodeToString(key)
	if b, err = NewBoxFromBase64(enc); err != nil || b == nil {
		t.Fatalf("valid key: %v", err)
	}
	if _, err := NewBoxFromBase64("not-base64!!!"); err == nil {
		t.Fatal("accepted invalid base64")
	}
}

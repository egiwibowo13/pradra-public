package auth

import (
	"testing"
	"time"
)

func TestTokenIssueAndVerify(t *testing.T) {
	m := New("test-secret", time.Minute, time.Hour)
	access, err := m.IssueAccess("user-1", "alice@example.com", "standard")
	if err != nil {
		t.Fatalf("IssueAccess: %v", err)
	}
	c, err := m.Verify(access)
	if err != nil {
		t.Fatalf("Verify access: %v", err)
	}
	if c.Subject != "user-1" || c.Email != "alice@example.com" || c.TokenType != TokenAccess {
		t.Errorf("unexpected claims: %+v", c)
	}
	if c.ExpiresAt <= c.IssuedAt {
		t.Error("exp not after iat")
	}
}

func TestTokenRejectsBadSignature(t *testing.T) {
	signer := New("secret-a", time.Minute, time.Hour)
	verifier := New("secret-b", time.Minute, time.Hour)
	tok, _ := signer.IssueAccess("u", "e@x.com", "standard")
	if _, err := verifier.Verify(tok); err == nil {
		t.Fatal("expected signature mismatch error")
	}
}

func TestTokenRejectsTampered(t *testing.T) {
	m := New("s", time.Minute, time.Hour)
	tok, _ := m.IssueAccess("u", "e@x.com", "standard")
	// Flip a character in the payload.
	tampered := tok[:30] + "X" + tok[31:]
	if _, err := m.Verify(tampered); err == nil {
		t.Fatal("expected tamper error")
	}
}

func TestTokenRejectsExpired(t *testing.T) {
	m := New("s", 1*time.Second, time.Hour)
	tok, _ := m.IssueAccess("u", "e@x.com", "standard")
	time.Sleep(1100 * time.Millisecond)
	if _, err := m.Verify(tok); err == nil {
		t.Fatal("expected expiry error")
	}
}

func TestRefreshTokenCarriesJTI(t *testing.T) {
	m := New("s", time.Minute, time.Hour)
	jti := NewJTI()
	fam := NewFamilyID()
	tok, err := m.IssueRefresh("u", jti, fam)
	if err != nil {
		t.Fatalf("IssueRefresh: %v", err)
	}
	c, err := m.Verify(tok)
	if err != nil {
		t.Fatalf("Verify: %v", err)
	}
	if c.TokenType != TokenRefresh || c.JTI != jti || c.FamilyID != fam {
		t.Errorf("unexpected refresh claims: %+v", c)
	}
}

func TestPasswordHashAndCompare(t *testing.T) {
	hash, err := HashPassword("correct horse battery staple")
	if err != nil {
		t.Fatalf("HashPassword: %v", err)
	}
	if err := ComparePassword(hash, "correct horse battery staple"); err != nil {
		t.Errorf("ComparePassword match: %v", err)
	}
	if err := ComparePassword(hash, "wrong password"); err == nil {
		t.Fatal("expected mismatch error")
	}
	// Each hash is salted → distinct for same password.
	h2, _ := HashPassword("correct horse battery staple")
	if hash == h2 {
		t.Error("expected distinct hashes due to random salt")
	}
}

func TestComparePasswordMalformed(t *testing.T) {
	if err := ComparePassword("not-a-hash", "x"); err == nil {
		t.Fatal("expected error for malformed hash")
	}
}

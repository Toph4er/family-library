package auth

import (
	"crypto/sha256"
	"strings"
	"testing"
)

// TestDeriveKey_Sha256Stable pins B5: the 32-byte cookie key is
// sha256(sessionSecret) — deterministic (same secret → same key across
// "restarts") and full-width for any secret length, removing the old
// copy()-based truncation cliff.
func TestDeriveKey_Sha256Stable(t *testing.T) {
	secret := []byte("some-session-secret") // shorter than 32 bytes

	k1 := deriveKey(secret)
	k2 := deriveKey(secret)

	if len(k1) != 32 {
		t.Fatalf("derived key length = %d, want 32", len(k1))
	}
	if string(k1) != string(k2) {
		t.Error("deriveKey is not deterministic — sessions would break across restarts")
	}
	want := sha256.Sum256(secret)
	if string(k1) != string(want[:]) {
		t.Error("deriveKey must equal sha256(secret)")
	}

	// Long secret: the old copy() truncated at 32 bytes; sha256 keeps the
	// full entropy and never collides with a truncated prefix.
	long := []byte(strings.Repeat("x", 100))
	if string(deriveKey(long)) == string(deriveKey(long[:32])) {
		t.Error("deriveKey must not behave like copy()-truncation for long secrets")
	}
}

// TestDeriveKey_DifferentSecretsDifferentKeys is a sanity companion.
func TestDeriveKey_DifferentSecretsDifferentKeys(t *testing.T) {
	if string(deriveKey([]byte("secret-a"))) == string(deriveKey([]byte("secret-b"))) {
		t.Error("distinct secrets must derive distinct keys")
	}
}
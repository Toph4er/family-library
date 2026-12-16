// Package tests provides integration and unit tests for the library backend.
package tests

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/Toph4er/family-library/internal/auth"
	"github.com/Toph4er/family-library/internal/handlers"
)

// TestHTMLLoginHandler_UnknownUsernameGenericError pins the user-visible
// contract for the login timing equalizer: an unknown username must return
// the same 401 + generic "Invalid credentials" toast as a wrong password
// for an existing user, so the response reveals nothing about whether the
// username exists.
func TestHTMLLoginHandler_UnknownUsernameGenericError(t *testing.T) {
	env := setupTestEnv(t)

	// Wrong password on an EXISTING user.
	formBad := url.Values{}
	formBad.Set("username", testUsername)
	formBad.Set("password", "totally-wrong")

	recBad := httptest.NewRecorder()
	reqBad := httptest.NewRequest("POST", "/auth/login", strings.NewReader(formBad.Encode()))
	reqBad.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	handlers.HTMLLoginHandler(env.auth).ServeHTTP(recBad, reqBad)

	if recBad.Code != http.StatusUnauthorized {
		t.Fatalf("wrong-password: expected 401, got %d", recBad.Code)
	}
	var payloadBad map[string]string
	if err := json.Unmarshal(recBad.Body.Bytes(), &payloadBad); err != nil {
		t.Fatalf("wrong-password: expected JSON toast payload: %v - %q", err, recBad.Body.String())
	}

	// Unknown username — same shape, same message.
	formUnknown := url.Values{}
	formUnknown.Set("username", "no-such-user")
	formUnknown.Set("password", "totally-wrong")

	recUnknown := httptest.NewRecorder()
	reqUnknown := httptest.NewRequest("POST", "/auth/login", strings.NewReader(formUnknown.Encode()))
	reqUnknown.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	handlers.HTMLLoginHandler(env.auth).ServeHTTP(recUnknown, reqUnknown)

	if recUnknown.Code != http.StatusUnauthorized {
		t.Fatalf("unknown-username: expected 401, got %d: %s", recUnknown.Code, recUnknown.Body.String())
	}
	var payloadUnknown map[string]string
	if err := json.Unmarshal(recUnknown.Body.Bytes(), &payloadUnknown); err != nil {
		t.Fatalf("unknown-username: expected JSON toast payload: %v - %q", err, recUnknown.Body.String())
	}
	if payloadUnknown["error"] != payloadBad["error"] {
		t.Errorf("error messages differ: unknown=%q bad-credentials=%q — response leaks username existence", payloadUnknown["error"], payloadBad["error"])
	}
	if payloadUnknown["error"] != auth.ErrInvalidCredentials.Message {
		t.Errorf("expected the generic %q message, got %q", auth.ErrInvalidCredentials.Message, payloadUnknown["error"])
	}
}

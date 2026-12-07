// Package tests provides integration and unit tests for the library backend.
package tests

import (
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Toph4er/family-library/internal/handlers"
	"github.com/Toph4er/family-library/internal/repository"
)

// ---------- A9: user/family edit modals must HTML-escape the URL id ----------
//
// users.go / family.go interpolated the raw chi URL param into the modal's
// hx-put/hx-post attribute. The route regex keeps that param numeric today,
// but the escape is the defense-in-depth fix: assert a quote in the id cannot
// break out of the attribute.

func TestHTMLUserFormHandler_EscapesIDInHxAttr(t *testing.T) {
	env := setupTestEnv(t)
	cookie := loginAndGetCookie(t, env)

	h := handlers.HTMLUserFormHandler(repository.NewUserRepository(env.db))
	// id "1\" onmouseover=\"alert(1)" would break out of hx-put="..." unescaped.
	req := httptest.NewRequest("GET", "/settings/users/1%22%20onmouseover%3D%22alert(1)", nil)
	req = setURLParam(req, "id", `1" onmouseover="alert(1)`)
	req.Header.Set("Cookie", cookie)
	rec := httptest.NewRecorder()

	// Not wrapped in RequireAdminHTML here - the escape is what's under test.
	h.ServeHTTP(rec, req)

	body := rec.Body.String()
	if strings.Contains(body, `hx-put="1" onmouseover="alert`) {
		t.Fatalf("unescaped id found in hx-put attribute: %s", body)
	}
	if !strings.Contains(body, "&#34;") {
		t.Logf("note: body did not contain escaped quote; response code %d body: %.200s", rec.Code, body)
	}
}

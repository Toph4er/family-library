package handlers

import (
	"html/template"
	"path/filepath"
	"runtime"
	"sync"

	"github.com/Toph4er/family-library/internal/webtpl"
)

// webTemplateDir locates internal/web from this source file's own path so the
// fragment loader works regardless of the process working directory (go test
// runs each package from its own directory; the server runs from the repo
// root). This file lives at <root>/internal/handlers/fragments.go.
func webTemplateDir() string {
	_, thisFile, _, _ := runtime.Caller(0)
	return filepath.Join(filepath.Dir(filepath.Dir(thisFile)), "web")
}

// fragments holds the parsed HTMX fragment templates (partials/*.html) used
// by the modal/form handlers. Parsed lazily once via the shared webtpl
// loader (production FuncMap included), then executed per request - the
// Batch D5 replacement for the fmt.Sprintf + HTMLEscapeString hand-rolled
// modal HTML.
var fragments = struct {
	once     sync.Once
	userForm *template.Template
	family   *template.Template
	selector *template.Template
	logForm  *template.Template
	logEdit  *template.Template
	err      error
}{}

func initFragments() {
	fragments.once.Do(func() {
		t, err := webtpl.LoadFragments(webTemplateDir())
		if err != nil {
			fragments.err = err
			return
		}
		fragments.userForm = t.Lookup("partials/user-form")
		fragments.family = t.Lookup("partials/family-form")
		fragments.selector = t.Lookup("partials/reading-log-selector")
		fragments.logForm = t.Lookup("partials/reading-log-form")
		fragments.logEdit = t.Lookup("partials/reading-log-edit-form")
	})
}

// fragmentTemplate returns the named fragment template, panicking on the
// first load failure (template files are part of the build; a parse failure
// at startup is a deploy error, not a per-request condition).
func fragmentTemplate(name string) *template.Template {
	initFragments()
	if fragments.err != nil {
		panic("webtpl fragments: " + fragments.err.Error())
	}
	switch name {
	case "user-form":
		return fragments.userForm
	case "family-form":
		return fragments.family
	case "reading-log-selector":
		return fragments.selector
	case "reading-log-form":
		return fragments.logForm
	case "reading-log-edit-form":
		return fragments.logEdit
	default:
		panic("unknown fragment template: " + name)
	}
}

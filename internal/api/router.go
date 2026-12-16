// Package api provides the HTTP router and route registration.
package api

import (
	"database/sql"
	"html/template"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"
	chimiddleware "github.com/go-chi/chi/v5/middleware"
	"github.com/go-chi/cors"

	"github.com/Toph4er/family-library/internal/auth"
	"github.com/Toph4er/family-library/internal/handlers"
	pages "github.com/Toph4er/family-library/internal/handlers/pages"
	"github.com/Toph4er/family-library/internal/middleware"
	"github.com/Toph4er/family-library/internal/repository"
	"github.com/Toph4er/family-library/internal/services"
)

// RouterConfig holds optional dependencies for the router.
type RouterConfig struct {
	Templates map[string]*template.Template
}

// NewRouter constructs and returns the application router with all routes
// and middleware configured.
func NewRouter(database *sql.DB, authSvc *auth.Auth, cfg *RouterConfig) http.Handler {
	r := chi.NewRouter()

	bookRepo := repository.NewBookRepository(database)
	wishlistRepo := repository.NewWishlistRepository(database)
	userRepo := repository.NewUserRepository(database)
	familyRepo := repository.NewFamilyMemberRepository(database)
	readingLogRepo := repository.NewReadingLogRepository(database)
	settingsRepo := repository.NewSettingsRepository(database)

	// -- Standard chi middleware --
	r.Use(chimiddleware.RequestID)
	// H1 fix + per-visitor keying: chi v5.3.x DEPRECATED RealIP — it mutates
	// r.RemoteAddr from attacker-controlled True-Client-IP / X-Real-IP /
	// X-Forwarded-For, which let an attacker reset the login rate limiter
	// (spoofed IP) and poison logs (see GO-2026-5777/5775/5774, GHSA-3fxj-6jh8-hvhx /
	// GHSA-rjr7-jggh-pgcp / GHSA-9g5q-2w5x-hmxf).
	//
	// The topology is confirmed (client → Cloudflare → cloudflared → nginx →
	// library) and nginx forwards CF-Connecting-IP — the real visitor IP that
	// Cloudflare sets. ClientIPFromHeader is chi's safe replacement when you
	// trust exactly one header: it stores that header's value in the request
	// context (read via chi middleware GetClientIP) and reads NO other client
	// header, so r.RemoteAddr is never mutated and X-Real-IP / True-Client-IP /
	// X-Forwarded-For are ignored. This is safe because Cloudflare
	// unconditionally overwrites CF-Connecting-IP itself. If the header is
	// absent (a request that did not come through Cloudflare/nginx), ClientIP()
	// falls back gracefully to the host part of r.RemoteAddr — the TCP peer —
	// which is still non-spoofable.
	r.Use(chimiddleware.ClientIPFromHeader("CF-Connecting-IP"))
	r.Use(chimiddleware.Recoverer)

	// -- Custom middleware --
	r.Use(middleware.GenerateCSPNonce)
	r.Use(middleware.SecurityHeaders)
	r.Use(middleware.RequestLogger)
	r.Use(middleware.RateLimiter)

	// -- CORS --
	corsOrigin := os.Getenv("CORS_ORIGIN")
	if corsOrigin == "" {
		corsOrigin = "https://example.com"
	}

	r.Use(cors.Handler(cors.Options{
		AllowedOrigins:   []string{corsOrigin},
		AllowedMethods:   []string{"GET", "POST", "PUT", "PATCH", "DELETE", "OPTIONS"},
		AllowedHeaders:   []string{"Accept", "Authorization", "Content-Type", "X-CSRF-Token"},
		ExposedHeaders:   []string{"Link", "X-CSRF-Token"},
		AllowCredentials: true,
		MaxAge:           300,
	}))

	// CSRF middleware factory (M2). Applied to the state-changing HTML routes
	// below so they carry the same CSRF protection as the /api/v1 sub-mux.
	// Order is authz-first (RequireAdminHTML → 403) then CSRF → 403, so an
	// unauthenticated/guest request fails the authz check before CSRF.
	csrf := middleware.CSRFProtection(authSvc.Store(), auth.SessionID)

	// -- Static files --
	// Serve only real asset types (CSS/JS/images/fonts) from internal/web and
	// 404 everything else — this closes the L3 issue where the bare
	// http.FileServer would auto-list the directory and serve the .html
	// template sources to anyone who requested them.
	r.Handle("/static/*", http.StripPrefix("/static/", staticAssetServer("internal/web")))

	// -- Health check (public) --
	healthHandler := handlers.NewHealthHandler(database)
	r.Get("/health", healthHandler.Check)

	// -- Per-request handler construction hoisted to setup (E7) --
	//
	// Previously every route was a closure that re-ran its handler factory,
	// RequireAuthHTML/RequireAdminHTML, and the csrf factory on EVERY
	// request. All factories are pure (state lives in the repositories and
	// stores captured at construction), and the auth/CSRF middlewares read
	// per-request state only from r/w, so wrapping once at setup is
	// behavior-identical — and it is what makes the E2 dashboard cache
	// actually live: NewDashboardService now exists once, not per request.
	guardAuth := func(h http.Handler) http.HandlerFunc {
		return authSvc.RequireAuthHTML(h).ServeHTTP
	}
	guardAdmin := func(h http.Handler) http.HandlerFunc {
		return authSvc.RequireAdminHTML(h).ServeHTTP
	}
	guardAdminCSRF := func(h http.Handler) http.HandlerFunc {
		return authSvc.RequireAdminHTML(csrf(h)).ServeHTTP
	}

	// -- Page routes (template-rendered) --
	r.Get("/login", handlers.RenderLoginPage(cfg.Templates["login"], database, authSvc.Store(), auth.SessionID))
	r.Get("/guest-login", handlers.RenderGuestLoginPage(cfg.Templates["guest-login"], database, authSvc.Store(), auth.SessionID))
	// Logout is a state-changing operation → POST + CSRF (A6). GET /logout
	// now 405s via chi's method routing.
	r.Post("/logout", csrf(handlers.RenderLogoutSuccess(cfg.Templates["logout"], database, authSvc)).ServeHTTP)
	r.Get("/dashboard", guardAuth(pages.RenderDashboardPage(cfg.Templates["dashboard"], database, services.NewDashboardService(database), authSvc.Store(), auth.SessionID)))

	// -- HTMX UI routes (form-encoded, return HTML fragments or HX-Redirect) --
	r.Post("/auth/login", handlers.HTMLLoginHandler(authSvc))
	r.Post("/auth/guest-login", handlers.HTMLGuestLoginHandler(authSvc))
	r.Put("/settings/update/{key}", guardAdminCSRF(handlers.HTMLUpdateSettingHandler(settingsRepo)))
	r.Post("/settings/guest-visibility/update", guardAdminCSRF(handlers.HTMLUpdateGuestVisibilityHandler(settingsRepo)))

	// User management (HTMX, under /settings)
	userForm := guardAdmin(handlers.HTMLUserFormHandler(userRepo))
	r.Get("/settings/users/new-form", userForm)
	r.Get("/settings/users/{id}/edit", userForm)
	r.Post("/settings/users", guardAdminCSRF(handlers.HTMLCreateUserHandler(userRepo)))
	r.Put("/settings/users/{id}", guardAdminCSRF(handlers.HTMLUpdateUserHandler(userRepo)))
	r.Delete("/settings/users/{id}", guardAdminCSRF(handlers.HTMLDeleteUserHandler(userRepo)))

	// Family member management (HTMX, under /settings)
	familyForm := guardAdmin(handlers.HTMLFamilyMemberFormHandler(familyRepo))
	r.Get("/settings/family-members/new-form", familyForm)
	r.Get("/settings/family-members/{id}/edit", familyForm)
	r.Post("/settings/family-members", guardAdminCSRF(handlers.HTMLCreateFamilyMemberHandler(familyRepo)))
	r.Put("/settings/family-members/{id}", guardAdminCSRF(handlers.HTMLUpdateFamilyMemberHandler(familyRepo)))
	r.Delete("/settings/family-members/{id}", guardAdminCSRF(handlers.HTMLDeleteFamilyMemberHandler(familyRepo)))

	// / — public landing page; authenticated users are redirected to /books
	r.Get("/", pages.RenderLandingPage(cfg.Templates["landing"], database, authSvc.Store(), auth.SessionID))

	// Protected page routes use HTML-aware middleware (redirects instead of JSON)
	r.Get("/books", guardAuth(pages.RenderBooksPage(cfg.Templates["books"], database, authSvc.Store(), auth.SessionID)))
	r.Get("/books/search", guardAuth(pages.BookSearchHandler(database)))
	r.Get("/books/{id}", guardAuth(pages.RenderBookDetailPage(cfg.Templates["book-detail"], database, authSvc.Store(), auth.SessionID)))
	// Standalone book form pages (admin only)
	r.Get("/books/add-book", guardAdmin(pages.RenderBookFormPage(cfg.Templates["book-form"], database, authSvc.Store(), auth.SessionID, false, 0)))
	r.Get("/books/{id}/edit-book", guardAdmin(editFormHandler(func(id int64) http.Handler {
		return pages.RenderBookFormPage(cfg.Templates["book-form"], database, authSvc.Store(), auth.SessionID, true, id)
	})))

	// Book form POST handlers (admin only)
	r.Post("/books/create", guardAdminCSRF(handlers.HTMLCreateBookHandler(bookRepo)))
	r.Post("/books/{id}/update", guardAdminCSRF(handlers.HTMLUpdateBookHandler(bookRepo)))
	// Wishlist (session-auth required for viewing — Guests or Admin;
	// anonymous visitors are redirected to /login exactly like /books and
	// /reading-log. Admin-only for management.)
	r.Get("/wishlist", guardAuth(pages.RenderWishlistPage(cfg.Templates["wishlist"], database, authSvc.Store(), auth.SessionID)))
	r.Get("/wishlist/add", guardAdmin(pages.RenderWishlistFormPage(cfg.Templates["wishlist-form"], database, authSvc.Store(), auth.SessionID, false, 0)))
	r.Get("/wishlist/{id}/edit", guardAdmin(editFormHandler(func(id int64) http.Handler {
		return pages.RenderWishlistFormPage(cfg.Templates["wishlist-form"], database, authSvc.Store(), auth.SessionID, true, id)
	})))
	r.Post("/wishlist/create", guardAdminCSRF(handlers.HTMLCreateWishlistItemHandler(wishlistRepo)))
	r.Post("/wishlist/{id}/update", guardAdminCSRF(handlers.HTMLUpdateWishlistItemHandler(wishlistRepo)))
	r.Get("/settings", guardAdmin(pages.RenderSettingsPage(cfg.Templates["settings"], database, authSvc.Store(), auth.SessionID)))

	// Reading log (Guests can view; admin-only for write operations)
	r.Get("/reading-log", guardAuth(pages.RenderReadingLogPage(cfg.Templates["reading-log"], database, authSvc.Store(), auth.SessionID)))
	r.Get("/reading-logs/book-selector", guardAdmin(handlers.HTMLBookSelectorHandler(database)))
	r.Get("/reading-logs/{book_id}/new-form", guardAdmin(handlers.HTMLReadingLogFormHandler(database)))
	r.Post("/reading-logs", guardAdminCSRF(handlers.HTMLCreateReadingLogHandler(database, readingLogRepo)))
	r.Delete("/reading-logs/{id}", guardAdminCSRF(handlers.HTMLDeleteReadingLogHandler(readingLogRepo)))
	r.Get("/reading-logs/{id}/edit-form", guardAdmin(handlers.HTMLReadingLogEditFormHandler(database)))
	r.Put("/reading-logs/{id}", guardAdminCSRF(handlers.HTMLUpdateReadingLogHandler(readingLogRepo)))

	// -- API routes --
	// Same hoist as the page routes (E7), but with the JSON-shaped guards the
	// API surface has always used (RequireAdmin, not RequireAdminHTML) so
	// auth failures keep answering 401/403 JSON.
	apiGuard := func(h http.Handler) http.HandlerFunc {
		return authSvc.RequireAdmin(h).ServeHTTP
	}
	apiGuardCSRF := func(h http.Handler) http.HandlerFunc {
		return authSvc.RequireAdmin(csrf(h)).ServeHTTP
	}
	lookupISBN := apiGuard(handlers.LookupISBNHandler(database))
	rateChild := apiGuardCSRF(handlers.RateChildHandler(database))
	deleteBook := apiGuard(handlers.DeleteBookHandler(bookRepo))
	deleteWishlist := apiGuard(handlers.DeleteWishlistItemHandler(wishlistRepo))
	fulfillWishlist := apiGuard(handlers.FulfillWishlistItemHandler(wishlistRepo, cfg.Templates["wishlist"]))

	r.Route("/api/v1", func(r chi.Router) {
		// Theme CSS (public, returns CSS override block for instant theme switching)
		r.Get("/theme/{id}/css", handlers.ThemeCSSHandler())

		// ISBN lookup (admin, returns JSON metadata for client-side form population)
		r.Get("/books/lookup-isbn", lookupISBN)

		// CSRF-protected routes (middleware applied before any routes on this sub-mux)
		r.Route("/", func(r chi.Router) {
			r.Use(middleware.CSRFProtection(authSvc.Store(), auth.SessionID))

			// Rate child (admin, updates child_rating for a book). A7: moved
			// inside the CSRF sub-mux — it mutates state, same as its siblings.
			r.Post("/books/rate-child", rateChild)

			// Book delete (HTMX hx-delete, returns JSON with success message)
			r.Delete("/books/{id}", deleteBook)

			// Wishlist ISBN lookup (auth, returns JSON metadata for client-side form population)
			r.Get("/wishlist/lookup-isbn", lookupISBN)

			// Wishlist (all require auth)
			r.Route("/wishlist", func(r chi.Router) {
				r.Use(authSvc.RequireAuth)
				r.Delete("/{id}", deleteWishlist)
				r.Post("/{id}/fulfill", fulfillWishlist)
			})
		})
	})

	return r
}

// editFormHandler wraps the parse-id-then-render-edit-form route body
// (E7): the URL-param parse stays per-request (the id changes), but the
// render factory is invoked per request from a hoisted wrapper instead of
// re-wrapping auth middleware per request at the call site.
func editFormHandler(render func(id int64) http.Handler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		idStr := chi.URLParam(r, "id")
		id, err := strconv.ParseInt(idStr, 10, 64)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		render(id).ServeHTTP(w, r)
	}
}

// staticAssetExts is the set of file extensions the /static route will serve.
// Anything not listed — most importantly .html template sources — is 404'd.
var staticAssetExts = map[string]bool{
	".css":   true,
	".js":    true,
	".png":   true,
	".jpg":   true,
	".jpeg":  true,
	".gif":   true,
	".webp":  true,
	".svg":   true,
	".ico":   true,
	".woff":  true,
	".woff2": true,
	".ttf":   true,
	".eot":   true,
}

// staticImmutableRE matches content-hashed filenames — name.<12-64 hex>.ext
// (the vite/webpack convention). Such files never change in place, so they
// get a year of immutable freshness. None ship today; the rule is in place
// for when the asset pipeline starts fingerprinting.
var staticImmutableRE = regexp.MustCompile(`\.[0-9a-f]{12,64}\.[A-Za-z0-9]+$`)

// staticFreshness returns the Cache-Control for a static asset path:
//   - content-hashed names           -> immutable for a year
//   - images/fonts (rarely churn)    -> 7 days
//   - css/js (edited in place today) -> 1 hour
//
// Nothing is content-hashed yet, so the non-immutable values are deliberately
// modest: http.FileServer also emits Last-Modified/ETag, so once max-age
// expires the browser revalidates and gets a cheap 304 instead of a full
// body ("revalidation-friendly" per the plan).
func staticFreshness(path string) string {
	if staticImmutableRE.MatchString(path) {
		return "public, max-age=31536000, immutable"
	}
	switch strings.ToLower(filepath.Ext(path)) {
	case ".png", ".jpg", ".jpeg", ".gif", ".webp", ".svg", ".ico",
		".woff", ".woff2", ".ttf", ".eot":
		return "public, max-age=604800"
	default: // .css, .js
		return "public, max-age=3600"
	}
}

// staticAssetServer serves static assets from dir but refuses any file whose
// extension is not in staticAssetExts. This keeps the internal/web template
// sources (base.html, book-detail.html, …) and any directory listing from
// being exposed under /static/*, while still serving the real assets
// (tailwind.css, styles.css, and any future images/fonts).
//
// E6: every served asset gets an explicit Cache-Control (see
// staticFreshness). It is set before delegating to the file server so even
// 304 revalidation responses carry the freshness policy.
func staticAssetServer(dir string) http.Handler {
	fileServer := http.FileServer(http.Dir(dir))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !staticAssetExts[strings.ToLower(filepath.Ext(r.URL.Path))] {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Cache-Control", staticFreshness(r.URL.Path))
		fileServer.ServeHTTP(w, r)
	})
}

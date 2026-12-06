# Code-Review Remediation Plan — library (2026-12-06)

Branch: code-review-2026-12. Each batch = one child workstream, one commit theme, tests green at every step. Visual regression via playwright-mcp before/after.

## Batch A — Quick correctness fixes
- A1 missing `return` after generic db.Exec error path, books_forms.go:104-107 and :191-194 (nil-interface panic)
- A2 missing `return` after empty-query response, pages/books.go:344-351 (double JSON body on live search)
- A3 move SQLite PRAGMAs (foreign_keys, busy_timeout, journal_mode=WAL) into the DSN so every pool connection gets them, db/database.go:30-53
- A4 pool size MaxOpenConns(2) -> 8 (WAL scales readers; writes serialize via busy_timeout)
- A5 request_id logging: use chimiddleware.GetRequestID, middleware.go:117 (currently always nil)
- A6 logout GET -> POST (router.go:98) + update any templates/forms
- A7 CSRF: wrap POST /api/v1/books/rate-child in the CSRF sub-mux (router.go:247)
- A8 indexes migration 00018: reading_logs(book_id), reading_logs(read_at DESC), books(created_at DESC)
- A9 errors.Is for sql.ErrNoRows, auth.go:82; escape idStr into hx-put URL, users.go:81 + family.go:58

## Batch B — Session lifecycle & auth hardening
- B1 Logout clears session.Values (user_id, role, username, is_guest, csrf_token) before Save with MaxAge=-1
- B2 Rotate session on successful login + GuestLogin: new CSRF token, fresh values (kills session fixation / stale privilege)
- B3 RequireAdmin validates user+role against DB (revocation actually revokes); add password_changed_at/token_version column + migration if needed
- B4 Guard self-delete and last-admin-delete in users handlers; validate role values on user create/update
- B5 sha256(sessionSecret) into the 32-byte cookie key (removes truncation cliff), auth.go:30-32
- B6 CSRF token rotates with B2 (token no longer static for 30 days)

## Batch C — Dead-code removal (verified zero-reference)
- C1 delete JSON reading-log handler layer (~320 LOC) + CreateReadingLogRequest/UpdateReadingLogRequest DTOs
- C2 delete repository layer: 5 phantom interfaces, unused BookRepository methods, or wire handlers through it (DECISION PENDING — default: delete, keep handlers' inline SQL as canonical)
- C3 delete unused models DTOs, db/nulls.go dead funcs, validation dead funcs, auth ErrNotAuthenticated/ErrForbidden, empty stub files handlers/books.go + handlers/csrf.go
- C4 delete unused template funcs year/parseJSONArray; dead partials toast/tag-chips/settings-row (KEEP modal.html — Batch D adopts it)
- C5 frontend dead weight: TagInput module, dead CSS (.animate-fade-in, .animate-sparkle+keyframes, .modal-xl), unreachable hx-confirm-toast branch, [x-cloak] vestige, tailwind.config.js (v4 ignores it)
- C6 .dockerignore: add the stray binaries + node_modules; remove checked-in stale binaries from repo root
- C7 fix rate-limiter docs drift (/api/v1/auth dead branch, 30/hr vs 10/hr comments)

## Batch D — Pattern unification
- D1 one error responder: HTMXError vs renderHTMXError twins + raw w.Write(htmlErrorFragment) + bare http.Error -> single helpers in handlers package
- D2 one CSRF path: middleware.CSRFProtection canonical; fold validateLoginCSRF semantics in or document the exception; unify token provisioning
- D3 guest visibility: collapse 4 encodings to one source (settings row + ApplyVisibility); deprecate per-book guest_visible_fields column (migration to drop or keep-as-default; DECISION PENDING)
- D4 data access: decide repository-layer future (DECISION PENDING; default = delete, document inline-sql+sqlx convention); pick one DB handle type (*sql.DB)
- D5 adopt partials/modal.html for the ~400 LOC of fmt.Sprintf modal HTML in reading_log.go/users.go/family.go (html/template, context-aware escaping); fix option value=name -> value=id
- D6 collapse pages shim: handlers.RenderXxxPage indirection + exported/unexported twins + pageContext alias; one naming layer
- D7 unify duplicate SQL builders (books INSERT/UPDATE duplicated repo vs forms), ISBN normalize triplication, settings accessor
- D8 fix wishlist fulfill/delete JSON-vs-HTML swap mismatch (return fragments or fix hx-target); reading-log delete swap conventions; duplicate #loading-indicator ids; pagination hx-push-url; stray <style> outside {{define}} in settings.html

## Batch E — Performance
- E1 thread r.Context() through ~90 non-context DB calls (repository layer pattern)
- E2 dashboard: single sql.Conn or errgroup for its ~15 queries + 10-30s aggregate cache
- E3 settings micro-cache (30s TTL) — removes 2-3 pool round-trips per page render
- E4 /reading-log: LIMIT + keyset pagination (pattern exists in RenderBooksPage)
- E5 OL lookups: request context, drop terminal backoff sleep, bound limiter queue
- E6 static assets: Cache-Control (immutable for hashed files); scope nonce middleware to HTML routes
- E7 hoist per-request handler construction out of route closures; strings.Builder in modal loops

## Validation (after every batch, final pass at the end)
- go build/vet/test green; add regression tests for A1/A2/B1-B3
- playwright-mcp visual pass: landing, login, books list/search, book detail, dashboard, reading log, wishlist, settings — compare against pre-change baseline screenshots
- CI configs (.gitlab-ci.yml, .github) must stay green on the branch

## Conventions for all batches
- Read PLAN.md before starting; touch only your batch's files; tests green before commit
- No push — chris reviews the branch on ai-box first
- Never read image files; cap tool stdout (head/sed); deliverables stay under /workspace/

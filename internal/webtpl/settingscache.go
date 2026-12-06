package webtpl

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sync"
	"time"
)

// Settings micro-cache (Batch E3).
//
// SettingString/SettingGuestVisibility are called 2-4x per page render
// (active_theme + user_timezone on every page, site_name/tagline on the
// landing page, guest visibility for guest requests). Each call used to be
// a pool round-trip; the cache collapses those to at most one query per key
// per settingsCacheTTL.
//
// Staleness model (deliberate, documented per the remediation plan):
//   - Reads served from this cache can be up to settingsCacheTTL (30s)
//     behind a settings write performed through
//     repository.SettingsRepository (which does not know about this cache).
//   - repository.SettingsRepository.Set calls webtpl.InvalidateSetting for
//     the key it writes, so the guest-visibility toggle and every
//     settings-page edit are visible immediately — the TTL only bounds
//     staleness for writes made out-of-band (direct SQL, a second process).
//   - Missing/empty keys are cached as negative entries for the same TTL,
//     so a not-yet-seeded key does not hammer the DB on every render.
//   - Query errors are NOT cached (the next call retries), so a transient
//     failure cannot stick for 30s.
const settingsCacheTTL = 30 * time.Second

type settingEntry struct {
	value   string
	found   bool
	expires time.Time
}

type settingCacheStore struct {
	mu      sync.Mutex
	entries map[string]settingEntry
}

var settingCache = &settingCacheStore{entries: make(map[string]settingEntry)}

// get returns a fresh cached entry for key, if present.
func (c *settingCacheStore) get(key string) (settingEntry, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, hit := c.entries[key]
	if !hit || !time.Now().Before(e.expires) {
		return settingEntry{}, false
	}
	return e, true
}

// store caches a lookup result (positive or negative) for the TTL.
func (c *settingCacheStore) store(key, value string, found bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.entries[key] = settingEntry{value: value, found: found, expires: time.Now().Add(settingsCacheTTL)}
}

// settingKey scopes a cache entry to one *sql.DB instance: tests (and any
// hypothetical multi-DB process) open several databases in one process, and
// entries must never cross them.
func settingKey(db *sql.DB, key string) string {
	return fmt.Sprintf("%p|%s", db, key)
}

// cachedSetting returns the settings value for key, consulting the
// micro-cache first and the DB on a miss. ok=false means the key is
// missing/empty or the lookup failed — callers substitute their fallback.
func cachedSetting(ctx context.Context, db *sql.DB, key string) (value string, ok bool) {
	ck := settingKey(db, key)
	if e, hit := settingCache.get(ck); hit {
		return e.value, e.found
	}

	var val string
	err := db.QueryRowContext(ctx, "SELECT value FROM settings WHERE key = ?", key).Scan(&val)
	if err != nil {
		// Missing key: cache the negative so it isn't re-queried every render.
		// Other errors (busy, closed pool): do not cache — retry next call.
		if errors.Is(err, sql.ErrNoRows) {
			settingCache.store(ck, "", false)
		}
		return "", false
	}
	if val == "" {
		settingCache.store(ck, "", false)
		return "", false
	}
	settingCache.store(ck, val, true)
	return val, true
}

// InvalidateSetting drops one key from the settings micro-cache. The
// settings mutation handlers call it after a successful write so toggles
// (guest visibility, theme, site name) take effect immediately instead of
// after the TTL. Safe to call for any key, cached or not.
func InvalidateSetting(key string) {
	// Invalidate across every *sql.DB instance — callers know the key, not
	// the handle, and the entry count is tiny (settings are a dozen keys).
	settingCache.mu.Lock()
	defer settingCache.mu.Unlock()
	suffix := "|" + key
	for ck := range settingCache.entries {
		if len(ck) >= len(suffix) && ck[len(ck)-len(suffix):] == suffix {
			delete(settingCache.entries, ck)
		}
	}
}

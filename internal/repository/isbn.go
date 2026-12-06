package repository

import "strings"

// NormalizeISBN canonicalizes a user-supplied ISBN: surrounding whitespace is
// trimmed and hyphens removed (the storage format for the isbn column and its
// UNIQUE constraint). The single call site for all ISBN entry points (book
// form create/update, ISBN lookup API) so normalization can never diverge.
func NormalizeISBN(s string) string {
	return strings.ReplaceAll(strings.TrimSpace(s), "-", "")
}

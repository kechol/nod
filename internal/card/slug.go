// Package card reads and writes cards: the YAML file of allow rules, ask
// rules, notes and examples for one key (spec §8.2).
package card

import (
	"path/filepath"
	"strings"
)

// Slug returns the file name stem of the card for key: lowercase, ":" and
// "/" as "--", spaces as "-", and any other character outside [a-z0-9._-]
// as "_". A leading "." becomes "_" so that no card is a hidden file.
// Different keys can share a slug, so a card's own key field decides whether
// it belongs to a key.
func Slug(key string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(key) {
		switch {
		case r == ':' || r == '/':
			b.WriteString("--")
		case r == ' ':
			b.WriteByte('-')
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == '.', r == '_', r == '-':
			b.WriteRune(r)
		default:
			b.WriteByte('_')
		}
	}
	s := b.String()
	if s == "" {
		return "_"
	}
	if s[0] == '.' {
		s = "_" + s[1:]
	}
	return s
}

// Path returns the card file for key under the data directory root.
func Path(root, key string) string {
	return filepath.Join(root, "cards", Slug(key)+".yaml")
}

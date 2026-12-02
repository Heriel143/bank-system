// Package page makes keyset pagination cursors. A cursor is the sequence
// number of the last row on the previous page, encoded so it's opaque:
// clients pass it back but never build one, so what's inside can change
// without breaking them.
package page

import (
	"encoding/base64"
	"errors"
	"strconv"
)

// ErrInvalidCursor is a cursor we didn't write.
var ErrInvalidCursor = errors.New("invalid cursor")

// Encode returns the cursor for the page after the row with sequence seq.
func Encode(seq int64) string {
	return base64.RawURLEncoding.EncodeToString([]byte(strconv.FormatInt(seq, 10)))
}

// Decode returns the sequence number in cursor, or 0 for "", the first page.
func Decode(cursor string) (int64, error) {
	if cursor == "" {
		return 0, nil // the first page
	}
	b, err := base64.RawURLEncoding.DecodeString(cursor)
	if err != nil {
		return 0, ErrInvalidCursor
	}
	seq, err := strconv.ParseInt(string(b), 10, 64)
	// Only the one cursor we'd write for a number: base64 has more than one
	// spelling for the same bytes, and ParseInt takes a +, or leading zeros.
	if err != nil || seq <= 0 || Encode(seq) != cursor {
		return 0, ErrInvalidCursor
	}
	return seq, nil
}

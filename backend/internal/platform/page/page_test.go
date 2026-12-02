package page

import "testing"

// Cursors come back from clients, so anything at all can arrive. Decode must
// never panic, and must only accept cursors that Encode could have written:
// anything else, a client should hear is invalid.
func FuzzDecode(f *testing.F) {
	f.Add("")
	f.Add(Encode(1))
	f.Add(Encode(1_234_567))
	f.Fuzz(func(t *testing.T, cursor string) {
		seq, err := Decode(cursor)
		if err != nil || cursor == "" {
			return // refused, or the first page
		}
		if seq <= 0 || Encode(seq) != cursor {
			t.Errorf("Decode(%q) = %d, but we'd write %d as %q", cursor, seq, seq, Encode(seq))
		}
	})
}

package docstore_test

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/Heriel143/bank-system/backend/internal/core/docstore"
	"github.com/google/uuid"
)

func TestDisk(t *testing.T) {
	dir := t.TempDir()
	d, err := docstore.NewDisk(dir)
	if err != nil {
		t.Fatal(err)
	}
	key := uuid.NewString()
	if err := d.Put(t.Context(), key, []byte("passport")); err != nil {
		t.Fatalf("put: %v", err)
	}
	if err := d.Put(t.Context(), key, []byte("again")); err == nil {
		t.Error("put over an existing key: no error")
	}
	f, err := d.Open(t.Context(), key)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	got, _ := io.ReadAll(f)
	f.Close()
	if string(got) != "passport" {
		t.Errorf("read %q, want passport", got)
	}
	if info, _ := os.Stat(filepath.Join(dir, key)); info.Mode().Perm()&0o077 != 0 {
		t.Errorf("file mode %v: others can read it", info.Mode())
	}
	if err := d.Delete(t.Context(), key); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if _, err := d.Open(t.Context(), key); !errors.Is(err, docstore.ErrNotFound) {
		t.Errorf("open after delete: err = %v, want ErrNotFound", err)
	}
	// Temporary files never stay behind.
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Errorf("left behind: %v", entries)
	}
}

// Only UUIDs are keys: nothing can name a path outside the store.
func TestDiskKeys(t *testing.T) {
	d, err := docstore.NewDisk(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"", "../../etc/passwd", "passport.jpg", "A1B2C3D4-0000-4000-8000-000000000000"} {
		if err := d.Put(t.Context(), key, []byte("x")); err == nil {
			t.Errorf("put %q: no error", key)
		}
		if _, err := d.Open(t.Context(), key); err == nil {
			t.Errorf("open %q: no error", key)
		}
	}
}

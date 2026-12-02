// Package docstore keeps the files customers upload: their ID documents and
// selfies. The database knows about each file; the store holds its bytes.
package docstore

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/google/uuid"
)

// ErrNotFound is a key with no file.
var ErrNotFound = errors.New("document not found")

// A Store holds files by key. Keys are UUIDs that the core service makes up:
// never a name a customer chose.
type Store interface {
	Put(ctx context.Context, key string, data []byte) error
	Open(ctx context.Context, key string) (io.ReadCloser, error)
	Delete(ctx context.Context, key string) error
}

// Disk is a Store in a directory: a Docker volume in Compose. In production,
// an object store with encryption at rest would take its place.
type Disk struct {
	dir string
}

// NewDisk returns a Store in dir, which it creates, readable by us alone.
func NewDisk(dir string) (*Disk, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("docstore: %w", err)
	}
	return &Disk{dir: dir}, nil
}

// path returns where key's file lives. Only a UUID is a key, so no key can
// reach outside dir.
func (d *Disk) path(key string) (string, error) {
	id, err := uuid.Parse(key)
	if err != nil || id.String() != key {
		return "", fmt.Errorf("docstore: %q is not a key", key)
	}
	return filepath.Join(d.dir, key), nil
}

// Put writes data under key. A file appears whole, or not at all: it's
// written to a temporary file first, synced, and renamed into place. A key
// that exists already is an error.
func (d *Disk) Put(_ context.Context, key string, data []byte) error {
	path, err := d.path(key)
	if err != nil {
		return err
	}
	if _, err := os.Stat(path); err == nil {
		return fmt.Errorf("docstore: %s exists", key)
	}
	tmp, err := os.CreateTemp(d.dir, ".upload-*")
	if err != nil {
		return fmt.Errorf("docstore: %w", err)
	}
	defer os.Remove(tmp.Name()) // a no-op once renamed
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return fmt.Errorf("docstore: write %s: %w", key, err)
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return fmt.Errorf("docstore: sync %s: %w", key, err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("docstore: close %s: %w", key, err)
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		return fmt.Errorf("docstore: %w", err)
	}
	return nil
}

// Open returns key's file. The caller closes it.
func (d *Disk) Open(_ context.Context, key string) (io.ReadCloser, error) {
	path, err := d.path(key)
	if err != nil {
		return nil, err
	}
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("docstore: %w", err)
	}
	return f, nil
}

// Delete removes key's file, for an upload whose database row never made it.
// A missing file is not an error.
func (d *Disk) Delete(_ context.Context, key string) error {
	path, err := d.path(key)
	if err != nil {
		return err
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("docstore: %w", err)
	}
	return nil
}

package sync

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

var objectKey = regexp.MustCompile(`^[a-zA-Z0-9_-]+(?:/[a-zA-Z0-9_.-]+)*$`)

// LocalFS stores encrypted objects in a private folder, suitable for a NAS or
// a development two-device harness. Immutable segments cannot be overwritten.
type LocalFS struct{ Root string }

func (s LocalFS) path(key string) (string, error) {
	if !objectKey.MatchString(key) || strings.Contains(key, "..") {
		return "", errors.New("sync: invalid object key")
	}
	return filepath.Join(s.Root, filepath.FromSlash(key)), nil
}

func (s LocalFS) Get(ctx context.Context, key string) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	path, err := s.path(key)
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("sync: read object: %w", err)
	}
	return data, nil
}

func (s LocalFS) Put(ctx context.Context, key string, data []byte) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	path, err := s.path(key)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return fmt.Errorf("sync: create object directory: %w", err)
	}
	if strings.Contains(key, "/segments/") || strings.Contains(key, "/blobs/") {
		old, err := os.ReadFile(path)
		if err == nil {
			if bytes.Equal(old, data) {
				return nil
			}
			return errors.New("sync: immutable segment already exists with different bytes")
		}
		if !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".sync-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if err := tmp.Chmod(0600); err != nil {
		tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		return fmt.Errorf("sync: commit object: %w", err)
	}
	return nil
}

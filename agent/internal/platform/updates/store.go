package updates

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/snipwise/agent/internal/platform"
)

type FileStore struct{ Dir string }

func (s FileStore) Path(name string) (string, error) {
	if name == "" || filepath.Base(name) != name || name == "." || name == ".." {
		return "", errors.New("update: invalid installer filename")
	}
	if err := os.MkdirAll(s.Dir, 0700); err != nil {
		return "", fmt.Errorf("update: create staging directory: %w", err)
	}
	return filepath.Join(s.Dir, name), nil
}

func (FileStore) Verify(path string, expectedHash []byte, size int64) bool {
	file, err := os.Open(path)
	if err != nil {
		return false
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || info.Size() != size {
		return false
	}
	hash := sha256.New()
	if _, err := io.Copy(hash, file); err != nil {
		return false
	}
	return hex.EncodeToString(hash.Sum(nil)) == hex.EncodeToString(expectedHash)
}

func (s FileStore) Stage(name string, source io.Reader, expectedHash []byte, size int64) (string, error) {
	path, err := s.Path(name)
	if err != nil {
		return "", err
	}
	temporary, err := os.CreateTemp(s.Dir, ".download-*")
	if err != nil {
		return "", err
	}
	temporaryPath := temporary.Name()
	defer os.Remove(temporaryPath)
	hash := sha256.New()
	written, copyErr := io.Copy(io.MultiWriter(temporary, hash), io.LimitReader(source, size+1))
	closeErr := temporary.Close()
	if copyErr != nil {
		return "", copyErr
	}
	if closeErr != nil {
		return "", closeErr
	}
	if written != size || hex.EncodeToString(hash.Sum(nil)) != hex.EncodeToString(expectedHash) {
		return "", errors.New("update: installer checksum or size mismatch")
	}
	if _, err := os.Stat(path); err == nil {
		if err := os.Remove(path); err != nil {
			return "", err
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	if err := os.Rename(temporaryPath, path); err != nil {
		return "", err
	}
	return path, nil
}

var _ platform.UpdateStore = FileStore{}

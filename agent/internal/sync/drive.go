package sync

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"sync"

	"google.golang.org/api/drive/v3"
	"google.golang.org/api/googleapi"
)

// DriveStore writes opaque encrypted objects directly to the owner's hidden
// appDataFolder. The caller supplies a Drive service authorized with only the
// drive.appdata scope. Google identity and Snipwise identity remain separate.
// IDs can be persisted by the caller between launches to avoid a Drive search
// on every object access; cache misses are recovered by exact-name lookup.
type DriveStore struct {
	Files *drive.FilesService
	mu    sync.Mutex
	ids   map[string]string
}

func NewDriveStore(files *drive.FilesService, knownIDs map[string]string) *DriveStore {
	ids := make(map[string]string, len(knownIDs))
	for key, id := range knownIDs {
		ids[key] = id
	}
	return &DriveStore{Files: files, ids: ids}
}

func (s *DriveStore) KnownIDs() map[string]string {
	s.mu.Lock()
	defer s.mu.Unlock()
	copy := make(map[string]string, len(s.ids))
	for key, id := range s.ids {
		copy[key] = id
	}
	return copy
}

func (s *DriveStore) lookup(ctx context.Context, key string) (string, error) {
	if !objectKey.MatchString(key) {
		return "", errors.New("sync: invalid object key")
	}
	if s.Files == nil {
		return "", errors.New("sync: Drive service is required")
	}
	s.mu.Lock()
	id := s.ids[key]
	s.mu.Unlock()
	if id != "" {
		return id, nil
	}
	// An encoded flat name avoids relying on Drive folder paths and makes the
	// query safe to embed: base64url contains no quote character.
	name := driveName(key)
	list, err := s.Files.List().Context(ctx).Spaces("appDataFolder").Q("name = '" + name + "' and 'appDataFolder' in parents and trashed = false").Fields("nextPageToken,files(id,name)").PageSize(2).Do()
	if err != nil {
		return "", fmt.Errorf("sync: find Drive object: %w", err)
	}
	if len(list.Files) == 0 {
		return "", ErrNotFound
	}
	if len(list.Files) != 1 || list.NextPageToken != "" {
		return "", errors.New("sync: duplicate Drive object names")
	}
	id = list.Files[0].Id
	s.mu.Lock()
	s.ids[key] = id
	s.mu.Unlock()
	return id, nil
}

func (s *DriveStore) Get(ctx context.Context, key string) ([]byte, error) {
	id, err := s.lookup(ctx, key)
	if err != nil {
		return nil, err
	}
	response, err := s.Files.Get(id).Context(ctx).Download()
	if isDriveNotFound(err) {
		s.mu.Lock()
		delete(s.ids, key)
		s.mu.Unlock()
		id, err = s.lookup(ctx, key)
		if err != nil {
			return nil, err
		}
		response, err = s.Files.Get(id).Context(ctx).Download()
	}
	if err != nil {
		return nil, fmt.Errorf("sync: download Drive object: %w", err)
	}
	defer response.Body.Close()
	data, err := io.ReadAll(io.LimitReader(response.Body, (64<<20)+1))
	if err != nil {
		return nil, fmt.Errorf("sync: read Drive object: %w", err)
	}
	if len(data) > 64<<20 {
		return nil, errors.New("sync: Drive object exceeds limit")
	}
	return data, nil
}

func (s *DriveStore) Put(ctx context.Context, key string, data []byte) error {
	if !objectKey.MatchString(key) {
		return errors.New("sync: invalid object key")
	}
	if s.Files == nil {
		return errors.New("sync: Drive service is required")
	}
	if len(data) > 64<<20 {
		return errors.New("sync: Drive object exceeds limit")
	}
	id, err := s.lookup(ctx, key)
	if err != nil && !errors.Is(err, ErrNotFound) {
		return err
	}
	if err == nil {
		if bytes.Contains([]byte(key), []byte("/segments/")) || bytes.Contains([]byte(key), []byte("/blobs/")) {
			existing, err := s.Get(ctx, key)
			if err != nil {
				return err
			}
			if bytes.Equal(existing, data) {
				return nil
			}
			return errors.New("sync: immutable Drive object already exists with different bytes")
		}
		_, err = s.Files.Update(id, &drive.File{}).Context(ctx).Media(bytes.NewReader(data)).Do()
		if err != nil {
			return fmt.Errorf("sync: update Drive object: %w", err)
		}
		return nil
	}
	created, err := s.Files.Create(&drive.File{Name: driveName(key), Parents: []string{"appDataFolder"}, MimeType: "application/octet-stream"}).Context(ctx).Media(bytes.NewReader(data)).Fields("id").Do()
	if err != nil {
		return fmt.Errorf("sync: create Drive object: %w", err)
	}
	if created.Id == "" {
		return errors.New("sync: Drive create returned no file ID")
	}
	s.mu.Lock()
	s.ids[key] = created.Id
	s.mu.Unlock()
	return nil
}

func driveName(key string) string { return "sw1_" + base64.RawURLEncoding.EncodeToString([]byte(key)) }

func isDriveNotFound(err error) bool {
	var apiErr *googleapi.Error
	return errors.As(err, &apiErr) && apiErr.Code == 404
}

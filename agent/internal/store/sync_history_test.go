package store

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestSyncHistoryPersistsPartialFailureAndPaginatesItems(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "snipwise.db")
	s, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	at := time.Now().UTC().Truncate(time.Second)
	items := []SyncRunItem{
		{Direction: "uploaded", EntityKind: "clip", EntityID: uuid.NewString(), Title: "Draft"},
		{Direction: "uploaded", EntityKind: "clip", EntityID: uuid.NewString(), Title: "Notes"},
		{Direction: "downloaded", EntityKind: "folder", EntityID: uuid.NewString(), Title: "Projects"},
	}
	detail := SyncRunDetail{UploadedOps: 2, DownloadedOps: 1, UploadedClips: 2, DownloadedFolders: 1, Items: items}
	if err := s.RecordSyncRunDetail(ctx, at, detail, errors.New("Drive interrupted after three items")); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	runs, err := s.ListSyncRuns(ctx, 10)
	if err != nil || len(runs) != 1 || runs[0].Outcome != "failed" || runs[0].UploadedClips != 2 || runs[0].DownloadedFolders != 1 || runs[0].FinishedAt != at.Format(time.RFC3339) {
		t.Fatalf("runs=%+v err=%v", runs, err)
	}
	first, err := s.ListSyncRunItems(ctx, runs[0].ID, 0, 2)
	if err != nil || len(first) != 2 {
		t.Fatalf("first page=%+v err=%v", first, err)
	}
	second, err := s.ListSyncRunItems(ctx, runs[0].ID, 2, 2)
	if err != nil || len(second) != 1 || second[0].Title == "" {
		t.Fatalf("second page=%+v err=%v", second, err)
	}
	if _, err := s.ListSyncRunItems(ctx, runs[0].ID+1, 0, 2); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing run: %v", err)
	}
}

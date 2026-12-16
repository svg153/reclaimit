package history

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

func TestStorePersistsVersionedInterruptedQuarantine(t *testing.T) {
	dir := t.TempDir()
	store := Store{Directory: filepath.Join(dir, "history")}
	operation := Operation{
		ID:        "operation-1",
		PlanID:    "plan-1",
		StartedAt: time.Date(2026, 12, 16, 10, 0, 0, 0, time.UTC),
		UpdatedAt: time.Date(2026, 12, 16, 10, 0, 1, 0, time.UTC),
		Root:      filepath.Join(dir, "workspace"),
		Actor:     "cli",
		Status:    StatusInterrupted,
		Items: []Item{{
			ID:             "item-1",
			Path:           filepath.Join(dir, "workspace", "cache"),
			QuarantinePath: filepath.Join(dir, "workspace", ".reclaimit-quarantine-1", "candidate"),
			Status:         StatusQuarantined,
			Bytes:          42,
			Measured:       true,
		}},
	}
	if err := store.Save(operation); err != nil {
		t.Fatalf("Save: %v", err)
	}

	got, err := store.Load(operation.ID)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	want := operation
	want.Version = CurrentVersion
	want.Sequence = 1
	want.UpdatedAt = got.UpdatedAt
	if got.Version != CurrentVersion || !reflect.DeepEqual(got, want) {
		t.Fatalf("loaded operation = %#v, want %#v", got, want)
	}
	listed, err := store.List()
	if err != nil || len(listed) != 1 || listed[0].ID != operation.ID {
		t.Fatalf("List = %#v, %v; want persisted interrupted operation", listed, err)
	}
}

func TestStoreCreatesPrivateFilesAndDirectory(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "state", "reclaimit")
	store := Store{Directory: dir}
	operation := Operation{ID: "private", StartedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC(), Root: t.TempDir(), Actor: "cli", Status: StatusRunning}
	if err := store.Save(operation); err != nil {
		t.Fatalf("Save: %v", err)
	}
	if info, err := os.Stat(dir); err != nil {
		t.Fatalf("stat history directory: %v", err)
	} else if info.Mode().Perm()&0o077 != 0 {
		t.Fatalf("history directory permissions = %o, want owner-only", info.Mode().Perm())
	}
	if info, err := os.Stat(filepath.Join(dir, operation.ID+".json")); err != nil {
		t.Fatalf("stat journal file: %v", err)
	} else if info.Mode().Perm()&0o077 != 0 {
		t.Fatalf("journal file permissions = %o, want owner-only", info.Mode().Perm())
	}
}

func TestStoreRejectsMalformedAndUnsupportedJournal(t *testing.T) {
	dir := t.TempDir()
	store := Store{Directory: dir}
	if err := store.Save(Operation{ID: "bad/id", Root: dir}); err == nil {
		t.Fatal("Save accepted an unsafe operation identifier")
	}
	if err := os.WriteFile(filepath.Join(dir, "future-00000001.json"), []byte(`{"version":99,"id":"future","sequence":1,"started_at":"2026-12-16T10:00:00Z","updated_at":"2026-12-16T10:00:00Z","root":"/root","actor":"cli","status":"running","items":[]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := store.List(); err == nil {
		t.Fatal("List accepted an unsupported journal version")
	}
}


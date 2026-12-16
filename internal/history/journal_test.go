package history

import (
	"os"
	"path/filepath"
	"reflect"
	"runtime"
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
		Status:    "interrupted",
		Items: []Item{{
			ID:             "item-1",
			Path:           filepath.Join(dir, "workspace", "cache"),
			QuarantinePath: filepath.Join(dir, "workspace", ".reclaimit-quarantine-1", "candidate"),
			Status:         "quarantined",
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
	operation := Operation{ID: "private", StartedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC(), Root: t.TempDir(), Actor: "cli", Status: "running"}
	if err := store.Save(operation); err != nil {
		t.Fatalf("Save: %v", err)
	}
	if info, err := os.Stat(dir); err != nil {
		t.Fatalf("stat history directory: %v", err)
	} else if runtime.GOOS != "windows" && info.Mode().Perm()&0o077 != 0 {
		t.Fatalf("history directory permissions = %o, want owner-only", info.Mode().Perm())
	}
	if info, err := os.Stat(filepath.Join(dir, recordName(operation.ID, 1))); err != nil {
		t.Fatalf("stat journal file: %v", err)
	} else if runtime.GOOS != "windows" && info.Mode().Perm()&0o077 != 0 {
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

func TestStoreListHandlesMissingDirectoryAndNotFound(t *testing.T) {
	store := Store{Directory: filepath.Join(t.TempDir(), "missing")}
	operations, err := store.List()
	if err != nil || len(operations) != 0 {
		t.Fatalf("List missing directory = %#v, %v", operations, err)
	}
	if _, err := store.Load("valid-id"); err != ErrNotFound {
		t.Fatalf("Load missing operation error = %v, want ErrNotFound", err)
	}
	if _, err := store.Load("../escape"); err != ErrNotFound {
		t.Fatalf("Load unsafe identifier error = %v, want ErrNotFound", err)
	}
	path := filepath.Join(t.TempDir(), "history-file")
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := (Store{Directory: path}).Save(Operation{ID: "operation", StartedAt: time.Now(), Root: "/root", Actor: "cli", Status: "running"}); err == nil {
		t.Fatal("Save accepted a regular file as its directory")
	}
}

func TestStoreWritesIncreasingSnapshotsAndLoadsLatest(t *testing.T) {
	store := Store{Directory: filepath.Join(t.TempDir(), "history")}
	operation := Operation{ID: "repeat", StartedAt: time.Now().UTC(), Root: t.TempDir(), Actor: "cli", Status: "running", Items: []Item{}}
	if err := store.Save(operation); err != nil {
		t.Fatal(err)
	}
	operation.Status = "complete"
	if err := store.Save(operation); err != nil {
		t.Fatal(err)
	}
	loaded, err := store.Load(operation.ID)
	if err != nil || loaded.Sequence != 2 || loaded.Status != "complete" {
		t.Fatalf("latest snapshot = %#v, %v", loaded, err)
	}
	if err := os.Mkdir(filepath.Join(store.Directory, recordName("blocked", 1)), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := store.Save(Operation{ID: "blocked", StartedAt: time.Now().UTC(), Root: t.TempDir(), Actor: "cli", Status: "running"}); err == nil {
		t.Fatal("Save succeeded despite an occupied snapshot path")
	}
}

func TestStoreListRejectsMalformedRecordAndFilenameMismatch(t *testing.T) {
	for _, test := range []struct {
		name    string
		file    string
		content string
	}{
		{name: "malformed json", file: "broken-00000001.json", content: `{`},
		{name: "filename mismatch", file: "other-00000001.json", content: `{"version":1,"id":"record","sequence":1,"started_at":"2026-12-16T10:00:00Z","updated_at":"2026-12-16T10:00:00Z","root":"/root","actor":"cli","status":"running","items":[]}`},
	} {
		t.Run(test.name, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, test.file), []byte(test.content), 0o600); err != nil {
				t.Fatal(err)
			}
			if _, err := (Store{Directory: dir}).List(); err == nil {
				t.Fatal("List accepted invalid journal data")
			}
		})
	}
}

func TestHistoryIdentifiersAndValidation(t *testing.T) {
	for _, test := range []struct {
		name string
		id   string
		want bool
	}{
		{name: "letters and digits", id: "history-1", want: true},
		{name: "empty", id: ""},
		{name: "path separator", id: "../history"},
		{name: "unsupported character", id: "history_1"},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got := validID(test.id); got != test.want {
				t.Fatalf("validID(%q) = %v, want %v", test.id, got, test.want)
			}
		})
	}
	if _, sequence, okay := parseRecordName("history-1-00000002.json"); !okay || sequence != 2 {
		t.Fatal("parseRecordName rejected a valid history snapshot")
	}
	if _, _, okay := parseRecordName("invalid_name.json"); okay {
		t.Fatal("parseRecordName accepted an unsafe snapshot name")
	}
	if err := validate(Operation{ID: "valid", Root: "/root", Actor: "cli", Status: "running"}); err == nil {
		t.Fatal("validate accepted an operation without a start time")
	}
	if err := validate(Operation{ID: "valid", StartedAt: time.Now(), Root: "/root", Actor: "cli", Status: "running", Items: []Item{{ID: "one", Path: "/path", Status: "pending", Bytes: -1}}}); err == nil {
		t.Fatal("validate accepted a negative byte count")
	}
}
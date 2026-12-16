package history

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"strings"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func TestStoreRoundTripAndPrivatePermissions(t *testing.T) {
	root, dir := t.TempDir(), filepath.Join(t.TempDir(), "history")
	store := Store{Directory: dir}
	op := Operation{ID: "operation-1", PlanID: "plan-1", StartedAt: time.Now().UTC(), Root: root, Actor: "cli", Status: "interrupted", Items: []Item{{ID: "item-1", Path: filepath.Join(root, "cache"), QuarantinePath: filepath.Join(root, "quarantine", "cache"), Status: "quarantined", Bytes: 42, Measured: true}}}
	must(t, store.Save(op))
	op.Status = "complete"
	must(t, store.Save(op))
	got, err := store.Load(op.ID)
	if err != nil || got.Sequence != 2 || got.Status != "complete" || got.Version != CurrentVersion || got.PlanID != op.PlanID || got.Items[0].Bytes != 42 {
		t.Fatalf("Load = %#v, %v", got, err)
	}
	if runtime.GOOS != "windows" {
		for _, path := range []string{dir, filepath.Join(dir, recordName(op.ID, 2))} {
			info, err := os.Stat(path)
			must(t, err)
			if info.Mode().Perm()&0o077 != 0 {
				t.Fatalf("%s permissions = %o", path, info.Mode().Perm())
			}
		}
	}
}

func TestStoreRejectsBadRecords(t *testing.T) {
	mismatch, err := json.Marshal(Operation{Version: 1, ID: "record", Sequence: 1, StartedAt: time.Now(), Root: "/root", Actor: "cli", Status: "running"})
	must(t, err)
	future, err := json.Marshal(Operation{Version: 99, ID: "future", Sequence: 1, StartedAt: time.Now(), Root: "/root", Actor: "cli", Status: "running"})
	must(t, err)
	records := map[string][]byte{"broken-00000001.json": []byte("{"), "future-00000001.json": future, "other-00000001.json": mismatch}
	for name, data := range records {
		path := filepath.Join(t.TempDir(), name)
		must(t, os.WriteFile(path, data, 0o600))
		if _, err := (Store{Directory: filepath.Dir(path)}).List(); err == nil {
			t.Fatalf("accepted invalid record %s", name)
		}
	}
	if err := (Store{}).Save(Operation{ID: "bad/id"}); err == nil {
		t.Fatal("accepted unsafe identifier")
	}
}

func TestStoreFilesystemErrors(t *testing.T) {
	root, file := t.TempDir(), filepath.Join(t.TempDir(), "history-file")
	must(t, os.WriteFile(file, nil, 0o600))
	if _, err := (Store{Directory: file}).List(); err == nil {
		t.Fatal("List accepted a file directory")
	}
	op := Operation{ID: "operation", StartedAt: time.Now(), Root: root, Actor: "cli", Status: "running"}
	if err := (Store{Directory: file}).Save(op); err == nil {
		t.Fatal("Save accepted a file directory")
	}
	missing := Store{Directory: filepath.Join(root, "missing")}
	if rows, err := missing.List(); err != nil || len(rows) != 0 {
		t.Fatalf("missing List = %#v, %v", rows, err)
	}
	for _, id := range []string{"valid-id", "../escape"} {
		if _, err := missing.Load(id); err != ErrNotFound {
			t.Fatalf("Load(%q) error = %v", id, err)
		}
	}
}
func TestStoreListSkipsUnrelatedEntriesAndOrdersTies(t *testing.T) {
	dir, now := t.TempDir(), time.Now().UTC()
	must(t, os.Mkdir(filepath.Join(dir, "subdirectory"), 0o700))
	must(t, os.WriteFile(filepath.Join(dir, "notes.txt"), nil, 0o600))
	must(t, os.WriteFile(filepath.Join(dir, "unsafe_name.json"), []byte("{"), 0o600))
	for _, id := range []string{"zeta", "alpha"} {
		data, err := json.Marshal(Operation{Version: 1, ID: id, Sequence: 1, StartedAt: now, UpdatedAt: now, Root: "/root", Actor: "cli", Status: "complete"})
		must(t, err)
		must(t, os.WriteFile(filepath.Join(dir, recordName(id, 1)), data, 0o600))
	}
	rows, err := (Store{Directory: dir}).List()
	if err != nil || len(rows) != 2 || rows[0].ID != "alpha" || rows[1].ID != "zeta" {
		t.Fatalf("stable order = %#v, %v", rows, err)
	}
}

type failingTempFile struct {
	*os.File
	stage string
}

func (file failingTempFile) Chmod(mode os.FileMode) error {
	if file.stage == "chmod" {
		return os.ErrInvalid
	}
	return file.File.Chmod(mode)
}
func (file failingTempFile) Write(data []byte) (int, error) {
	if file.stage == "write" {
		return 0, os.ErrInvalid
	}
	return file.File.Write(data)
}
func (file failingTempFile) Sync() error {
	if file.stage == "sync" {
		return os.ErrInvalid
	}
	return file.File.Sync()
}
func (file failingTempFile) Close() error {
	err := file.File.Close()
	if file.stage == "close" {
		return os.ErrInvalid
	}
	return err
}

func TestStoreSaveReturnsTemporaryFileFailures(t *testing.T) {
	defer func() { journalTempFactory = defaultJournalTempFactory }()
	for _, stage := range []string{"create", "chmod", "write", "sync", "close"} {
		t.Run(stage, func(t *testing.T) {
			store := Store{Directory: filepath.Join(t.TempDir(), "history")}
			journalTempFactory = func(dir, pattern string) (journalTempFile, error) {
				if stage == "create" {
					return nil, os.ErrPermission
				}
				file, err := os.CreateTemp(dir, pattern)
				if err != nil {
					return nil, err
				}
				return failingTempFile{File: file, stage: stage}, nil
			}
			if err := store.Save(Operation{ID: "operation", StartedAt: time.Now(), Root: t.TempDir(), Actor: "cli", Status: "running"}); err == nil {
				t.Fatal("Save accepted temporary file failure")
			}
		})
	}
}

func TestHistoryIdentifiersAndValidation(t *testing.T) {
	for _, name := range []string{"history-1-00000002.json", "no-extension.jsonx", "-00000001.json", "bad_id-00000001.json", "history-id.json", "history-00000000.json"} {
		_, _, ok := parseRecordName(name)
		if ok != (name == "history-1-00000002.json") {
			t.Fatalf("parseRecordName(%q) accepted=%v", name, ok)
		}
	}
	if err := validate(Operation{ID: "valid", Root: "/root", Actor: "cli", Status: "running"}); err == nil {
		t.Fatal("accepted zero start time")
	}
	if err := validate(Operation{ID: "valid", StartedAt: time.Now(), Root: "/root", Actor: "cli", Status: "running", Items: []Item{{ID: "one", Path: "/path", Status: "pending", Bytes: -1}}}); err == nil {
		t.Fatal("accepted negative bytes")
	}
}

func TestStorePruneRejectsNonDirectory(t *testing.T) {
	path := filepath.Join(t.TempDir(), "history")
	if err := os.WriteFile(path, []byte("block"), 0o600); err != nil { t.Fatal(err) }
	if err := (Store{Directory: path}).prune(); err == nil { t.Fatal("prune accepted a regular file") }
}

type failingRandomReader struct{}
func (failingRandomReader) Read([]byte) (int, error) { return 0, errors.New("random source unavailable") }

func TestNewOperationReportsIdentifierFailure(t *testing.T) {
	original := rand.Reader
	rand.Reader = failingRandomReader{}
	t.Cleanup(func() { rand.Reader = original })
	_, err := NewOperation("/root", "plan", "cli", time.Now())
	if err == nil || !strings.Contains(err.Error(), "create history identifier") {
		t.Fatalf("NewOperation error = %v", err)
	}
}

func TestDefaultDirectoryRejectsRelativeConfigPath(t *testing.T) {
	if runtime.GOOS == "windows" { t.Skip("Windows uses APPDATA") }
	t.Setenv("XDG_CONFIG_HOME", "relative")
	if _, err := DefaultDirectory(); err == nil { t.Fatal("relative config path was accepted") }
}

func TestHistoryOperationDefaultsAndValidation(t *testing.T) {
	directory, err := DefaultDirectory()
	if err != nil || filepath.Base(directory) != "history" {
		t.Fatalf("DefaultDirectory = %q, %v", directory, err)
	}
	now := time.Now().UTC()
	operation, err := NewOperation(t.TempDir(), "plan-1", "cli", now)
	if err != nil || operation.Version != CurrentVersion || operation.PlanID != "plan-1" || operation.Actor != "cli" || !operation.StartedAt.Equal(now) || len(operation.ID) != 32 {
		t.Fatalf("NewOperation = %#v, %v", operation, err)
	}
	if _, err := NewOperation("", "plan", "cli", now); err == nil {
		t.Fatal("NewOperation accepted empty root")
	}
	if _, err := NewOperation("/root", "plan", "", now); err == nil {
		t.Fatal("NewOperation accepted empty actor")
	}
}

func TestStorePrunesOldestHistoryRecords(t *testing.T) {
	directory := t.TempDir()
	store := Store{Directory: directory}
	old := time.Now().Add(-time.Hour)
	for index := 0; index <= MaxRecords; index++ {
		name := recordName(fmt.Sprintf("operation-%04d", index), 1)
		path := filepath.Join(directory, name)
		if err := os.WriteFile(path, []byte("record"), 0o600); err != nil {
			t.Fatal(err)
		}
		if index == 0 {
			if err := os.Chtimes(path, old, old); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := store.prune(); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(directory)
	if err != nil || len(entries) != MaxRecords {
		t.Fatalf("retained records = %d, %v; want %d", len(entries), err, MaxRecords)
	}
	if _, err := os.Stat(filepath.Join(directory, recordName("operation-0000", 1))); !os.IsNotExist(err) {
		t.Fatalf("oldest history record still exists, stat error = %v", err)
	}
}

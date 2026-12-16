// Package history stores private, local cleanup operation records.
package history

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	CurrentVersion = 1
	MaxRecords     = 1000

	StatusRunning     = "running"
	StatusInterrupted = "interrupted"
	StatusComplete    = "complete"
	StatusFailed      = "failed"
	StatusPending     = "pending"
	StatusPrepared    = "prepared"
	StatusQuarantined = "quarantined"
	StatusDeleted     = "deleted"
	StatusSkipped     = "skipped"
	StatusRestored    = "restored"
)

var historyRandomRead = rand.Read

var ErrNotFound = errors.New("cleanup history record not found")

type Operation struct {
	Version   int       `json:"version"`
	ID        string    `json:"id"`
	Sequence  int       `json:"sequence"`
	PlanID    string    `json:"plan_id,omitempty"`
	StartedAt time.Time `json:"started_at"`
	UpdatedAt time.Time `json:"updated_at"`
	Root      string    `json:"root"`
	Actor     string    `json:"actor"`
	Status    string    `json:"status"`
	Error     string    `json:"error,omitempty"`
	Items     []Item    `json:"items"`
}

type Item struct {
	ID             string `json:"id"`
	Path           string `json:"path"`
	RestoredPath   string `json:"restored_path,omitempty"`
	QuarantinePath string `json:"quarantine_path,omitempty"`
	Status         string `json:"status"`
	Bytes          int64  `json:"bytes"`
	Measured       bool   `json:"measured"`
	Error          string `json:"error,omitempty"`
}

type journalTempFile interface {
	Name() string
	Chmod(os.FileMode) error
	Write([]byte) (int, error)
	Sync() error
	Close() error
}

type Store struct{ Directory string }

var defaultJournalTempFactory = func(directory, pattern string) (journalTempFile, error) {
	return os.CreateTemp(directory, pattern)
}
var journalTempFactory = defaultJournalTempFactory

func DefaultDirectory() (string, error) {
	config, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("resolve user configuration directory: %w", err)
	}
	if strings.TrimSpace(config) == "" {
		return "", errors.New("user configuration directory is empty")
	}
	return filepath.Join(config, "reclaimit", "history"), nil
}

func NewOperation(root, planID, actor string, now time.Time) (Operation, error) {
	if strings.TrimSpace(root) == "" {
		return Operation{}, errors.New("history root must not be empty")
	}
	if strings.TrimSpace(actor) == "" {
		return Operation{}, errors.New("history actor must not be empty")
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	id, err := newID()
	if err != nil {
		return Operation{}, fmt.Errorf("create history identifier: %w", err)
	}
	now = now.UTC()
	return Operation{Version: CurrentVersion, ID: id, PlanID: planID, StartedAt: now, UpdatedAt: now, Root: root, Actor: actor, Status: StatusRunning, Items: []Item{}}, nil
}

func (store Store) Save(operation Operation) error {
	if err := validate(operation); err != nil {
		return err
	}
	if err := os.MkdirAll(store.Directory, 0o700); err != nil {
		return fmt.Errorf("create cleanup history directory: %w", err)
	}
	if err := os.Chmod(store.Directory, 0o700); err != nil {
		return fmt.Errorf("secure cleanup history directory: %w", err)
	}
	sequence, err := store.nextSequence(operation.ID)
	if err != nil {
		return err
	}
	operation.Sequence = sequence
	operation.Version = CurrentVersion
	operation.UpdatedAt = time.Now().UTC()
	encoded, err := json.Marshal(operation)
	if err != nil {
		return fmt.Errorf("encode cleanup history: %w", err)
	}
	name := recordName(operation.ID, sequence)
	temp, err := journalTempFactory(store.Directory, ".history-*.tmp")
	if err != nil {
		return fmt.Errorf("create cleanup history record: %w", err)
	}
	tempPath := temp.Name()
	defer func() { _ = os.Remove(tempPath) }()
	if err := temp.Chmod(0o600); err != nil {
		_ = temp.Close()
		return fmt.Errorf("secure cleanup history record: %w", err)
	}
	if _, err := temp.Write(encoded); err != nil {
		_ = temp.Close()
		return fmt.Errorf("write cleanup history record: %w", err)
	}
	if err := temp.Sync(); err != nil {
		_ = temp.Close()
		return fmt.Errorf("sync cleanup history record: %w", err)
	}
	if err := temp.Close(); err != nil {
		return fmt.Errorf("close cleanup history record: %w", err)
	}
	if err := os.Rename(tempPath, filepath.Join(store.Directory, name)); err != nil {
		return fmt.Errorf("publish cleanup history record: %w", err)
	}
	return store.prune()
}

func (store Store) Load(id string) (Operation, error) {
	if !validID(id) {
		return Operation{}, ErrNotFound
	}
	operations, err := store.List()
	if err != nil {
		return Operation{}, err
	}
	for _, operation := range operations {
		if operation.ID == id {
			return operation, nil
		}
	}
	return Operation{}, ErrNotFound
}

func (store Store) List() ([]Operation, error) {
	entries, err := os.ReadDir(store.Directory)
	if errors.Is(err, os.ErrNotExist) {
		return []Operation{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read cleanup history directory: %w", err)
	}
	latest := make(map[string]Operation)
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		id, sequence, ok := parseRecordName(entry.Name())
		if !ok {
			continue
		}
		file, err := os.Open(filepath.Join(store.Directory, entry.Name()))
		if err != nil {
			return nil, fmt.Errorf("open cleanup history record: %w", err)
		}
		var operation Operation
		decodeErr := json.NewDecoder(io.LimitReader(file, 4<<20)).Decode(&operation)
		closeErr := file.Close()
		if decodeErr != nil {
			return nil, fmt.Errorf("decode cleanup history record: %w", decodeErr)
		}
		if closeErr != nil {
			return nil, fmt.Errorf("close cleanup history record: %w", closeErr)
		}
		if err := validate(operation); err != nil {
			return nil, err
		}
		if operation.ID != id || operation.Sequence != sequence {
			return nil, errors.New("cleanup history filename does not match record")
		}
		previous, exists := latest[id]
		if !exists || operation.Sequence > previous.Sequence {
			latest[id] = operation
		}
	}
	operations := make([]Operation, 0, len(latest))
	for _, operation := range latest {
		operations = append(operations, operation)
	}
	sort.Slice(operations, func(i, j int) bool {
		if operations[i].UpdatedAt.Equal(operations[j].UpdatedAt) {
			return operations[i].ID < operations[j].ID
		}
		return operations[i].UpdatedAt.After(operations[j].UpdatedAt)
	})
	return operations, nil
}

func (store Store) nextSequence(id string) (int, error) {
	entries, err := os.ReadDir(store.Directory)
	if err != nil {
		return 0, fmt.Errorf("read cleanup history directory: %w", err)
	}
	maximum := 0
	for _, entry := range entries {
		entryID, sequence, ok := parseRecordName(entry.Name())
		if ok && entryID == id && sequence > maximum {
			maximum = sequence
		}
	}
	return maximum + 1, nil
}

func (store Store) prune() error {
	entries, err := os.ReadDir(store.Directory)
	if err != nil {
		return fmt.Errorf("read cleanup history directory: %w", err)
	}
	type record struct {
		name string
		info os.FileInfo
	}
	records := make([]record, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			return fmt.Errorf("inspect cleanup history record: %w", err)
		}
		records = append(records, record{name: entry.Name(), info: info})
	}
	if len(records) <= MaxRecords {
		return nil
	}
	sort.Slice(records, func(i, j int) bool {
		return records[i].info.ModTime().Before(records[j].info.ModTime())
	})
	for _, old := range records[:len(records)-MaxRecords] {
		if err := os.Remove(filepath.Join(store.Directory, old.name)); err != nil && !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("prune cleanup history record: %w", err)
		}
	}
	return nil
}

func validate(operation Operation) error {
	if operation.Version != 0 && operation.Version != CurrentVersion {
		return fmt.Errorf("unsupported cleanup history version %d", operation.Version)
	}
	if !validID(operation.ID) {
		return errors.New("invalid cleanup history identifier")
	}
	if operation.Root == "" || operation.Actor == "" || operation.Status == "" || operation.StartedAt.IsZero() {
		return errors.New("incomplete cleanup history operation")
	}
	for _, item := range operation.Items {
		if item.ID == "" || item.Path == "" || item.Status == "" || item.Bytes < 0 {
			return errors.New("incomplete cleanup history item")
		}
	}
	return nil
}

func validID(id string) bool {
	if id == "" || len(id) > 80 {
		return false
	}
	for _, char := range id {
		if (char < 'a' || char > 'z') && (char < 'A' || char > 'Z') && (char < '0' || char > '9') && char != '-' {
			return false
		}
	}
	return true
}

func newID() (string, error) {
	var bytes [16]byte
	if _, err := historyRandomRead(bytes[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(bytes[:]), nil
}

func recordName(id string, sequence int) string {
	return id + "-" + fmt.Sprintf("%08d", sequence) + ".json"
}

func parseRecordName(name string) (string, int, bool) {
	if !strings.HasSuffix(name, ".json") {
		return "", 0, false
	}
	base := strings.TrimSuffix(name, ".json")
	separator := strings.LastIndexByte(base, '-')
	if separator < 1 || !validID(base[:separator]) {
		return "", 0, false
	}
	sequence, err := strconv.Atoi(base[separator+1:])
	if err != nil || sequence < 1 {
		return "", 0, false
	}
	return base[:separator], sequence, true
}

package artifacts

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"sync"
)

const defaultMaxEntries int64 = 20_000
const directoryChunk = 64

var ErrTraversalBudgetExceeded = errors.New("classification exceeds the configured entry budget")

type entryBudget struct {
	mu       sync.Mutex
	limit    int64
	used     int64
	exceeded bool
}

func newEntryBudget(limit int64) *entryBudget {
	if limit <= 0 {
		limit = defaultMaxEntries
	}
	return &entryBudget{limit: limit}
}

// readDir counts every discovered entry and reads only bounded chunks. The
// lock makes the global allowance exact even when candidate scans run in parallel.
func (b *entryBudget) readDir(path string) (entries []os.DirEntry, err error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() {
		if closeErr := file.Close(); err == nil {
			err = closeErr
		}
	}()
	for {
		b.mu.Lock()
		remaining := b.limit - b.used
		n := directoryChunk
		if remaining < int64(n) {
			n = int(remaining) + 1
		}
		if n < 1 {
			n = 1
		}
		batch, readErr := file.ReadDir(n)
		if int64(len(batch)) > remaining {
			b.exceeded = true
			b.mu.Unlock()
			return nil, ErrTraversalBudgetExceeded
		}
		b.used += int64(len(batch))
		b.mu.Unlock()
		entries = append(entries, batch...)
		if readErr != nil {
			if errors.Is(readErr, io.EOF) {
				return entries, nil
			}
			return nil, readErr
		}
	}
}

// dirSize walks regular files under dir using the bounded directory reader.
func dirSize(dir string) (int64, error) {
	return dirSizeWithBudget(dir, newEntryBudget(defaultMaxEntries))
}

func dirSizeWithBudget(dir string, budget *entryBudget) (int64, error) {
	var size int64
	dirs := []string{dir}
	for len(dirs) > 0 {
		last := len(dirs) - 1
		current := dirs[last]
		dirs = dirs[:last]
		entries, err := budget.readDir(current)
		if err != nil {
			return size, err
		}
		for _, entry := range entries {
			path := filepath.Join(current, entry.Name())
			info, err := entry.Info()
			if err != nil {
				continue
			}
			if entry.IsDir() {
				dirs = append(dirs, path)
			} else if info.Mode().IsRegular() {
				size += info.Size()
			}
		}
	}
	return size, nil
}

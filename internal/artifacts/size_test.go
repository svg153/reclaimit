package artifacts

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDirSize(t *testing.T) {
	tests := []struct {
		name  string
		files map[string]int // relative path -> content length
		want  int64
	}{
		{
			name:  "sums regular files recursively",
			files: map[string]int{"a.txt": 10, "sub/b.txt": 20, "sub/deep/c.txt": 30},
			want:  60,
		},
		{
			name:  "empty directory",
			files: map[string]int{},
			want:  0,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			for rel, size := range tt.files {
				path := filepath.Join(dir, rel)
				if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
					t.Fatal(err)
				}
				content := make([]byte, size)
				if err := os.WriteFile(path, content, 0o644); err != nil {
					t.Fatal(err)
				}
			}
			got, err := dirSize(dir)
			if err != nil {
				t.Fatalf("dirSize returned error: %v", err)
			}
			if got != tt.want {
				t.Errorf("dirSize = %d, want %d", got, tt.want)
			}
		})
	}
}

func TestDirSizeMissingDirectory(t *testing.T) {
	got, err := dirSize(filepath.Join(t.TempDir(), "missing"))
	if err == nil {
		t.Fatal("expected error for missing directory")
	}
	if got != 0 {
		t.Errorf("dirSize = %d, want 0 on error", got)
	}
}

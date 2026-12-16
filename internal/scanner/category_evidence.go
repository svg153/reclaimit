package scanner

import (
	"os"
	"path/filepath"
)

func hasCategoryEvidence(path, category, root string) bool {
	markers := evidenceMarkers(category)
	if len(markers) == 0 {
		return true
	}
	root = filepath.Clean(root)
	for directory := filepath.Dir(path); ; directory = filepath.Dir(directory) {
		for _, marker := range markers {
			info, err := os.Stat(filepath.Join(directory, marker))
			if err == nil && info.Mode().IsRegular() {
				return true
			}
		}
		if directory == root || filepath.Dir(directory) == directory {
			return false
		}
	}
}

func evidenceMarkers(category string) []string {
	switch category {
	case "rust-target":
		return []string{"Cargo.toml"}
	case "js-build":
		return []string{"package.json", "go.mod", "pyproject.toml", "pom.xml", "build.gradle", "build.gradle.kts", "Makefile", "CMakeLists.txt"}
	default:
		return nil
	}
}

package artifacts

import (
	"os"
	"path/filepath"
	"testing"
)

func TestInventoryVersionsKeepsActiveAndReviewsInactive(t *testing.T) {
	root := t.TempDir()
	versions := filepath.Join(root, "versions")
	for _, name := range []string{"1.0.0", "2.0.0"} {
		if err := os.MkdirAll(filepath.Join(versions, name), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(filepath.Join(versions, "2.0.0"), filepath.Join(root, "current")); err != nil {
		t.Skipf("symlink creation unavailable: %v", err)
	}

	result, err := InventoryVersions(versions, filepath.Join(root, "current"))
	if err != nil {
		t.Fatal(err)
	}
	if result.ActivePath != filepath.Join(versions, "2.0.0") || len(result.Versions) != 2 {
		t.Fatalf("unexpected inventory: %+v", result)
	}
	for _, version := range result.Versions {
		if version.Path == result.ActivePath {
			if !version.Keep || version.ReviewOnly {
				t.Errorf("active version must be kept: %+v", version)
			}
		} else if !version.Keep || !version.ReviewOnly {
			t.Errorf("inactive version must remain review-only and kept: %+v", version)
		}
	}
}

func TestInventoryVersionsFailsClosedForUnknownPointers(t *testing.T) {
	root := t.TempDir()
	versions := filepath.Join(root, "versions")
	if err := os.MkdirAll(filepath.Join(versions, "1.0.0"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(versions, "2.0.0"), 0o700); err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		name string
		link string
	}{
		{name: "missing"},
		{name: "dangling", link: filepath.Join(root, "absent")},
		{name: "ambiguous", link: versions},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			pointer := filepath.Join(root, test.name)
			if test.link != "" {
				if err := os.Symlink(test.link, pointer); err != nil {
					t.Skipf("symlink creation unavailable: %v", err)
				}
			}
			result, err := InventoryVersions(versions, pointer)
			if err != nil {
				t.Fatal(err)
			}
			if result.ActivePath != "" || len(result.Versions) != 2 {
				t.Fatalf("unknown pointer should keep all versions: %+v", result)
			}
			for _, version := range result.Versions {
				if !version.Keep || !version.ReviewOnly {
					t.Errorf("unknown pointer must keep every version for review: %+v", version)
				}
			}
		})
	}
	outsideRoot := t.TempDir()
	outsideVersion := filepath.Join(outsideRoot, "9.0.0")
	if err := os.MkdirAll(outsideVersion, 0o700); err != nil {
		t.Fatal(err)
	}
	pointer := filepath.Join(root, "outside")
	if err := os.Symlink(outsideVersion, pointer); err != nil {
		t.Skipf("symlink creation unavailable: %v", err)
	}
	result, err := InventoryVersions(versions, pointer)
	if err != nil {
		t.Fatal(err)
	}
	if result.ActivePath != "" || len(result.Versions) != 2 {
		t.Fatalf("out-of-root pointer should keep all versions: %+v", result)
	}
}

func TestInventoryVersionsUnsupportedPointerTypeKeepsAll(t *testing.T) {
	root := t.TempDir()
	versions := filepath.Join(root, "versions")
	if err := os.MkdirAll(filepath.Join(versions, "1.0.0"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "current"), []byte("1.0.0"), 0o600); err != nil {
		t.Fatal(err)
	}
	result, err := InventoryVersions(versions, filepath.Join(root, "current"))
	if err != nil {
		t.Fatal(err)
	}
	if result.ActivePath != "" || len(result.Versions) != 1 || !result.Versions[0].Keep || !result.Versions[0].ReviewOnly {
		t.Fatalf("unsupported pointer should fail closed: %+v", result)
	}
}

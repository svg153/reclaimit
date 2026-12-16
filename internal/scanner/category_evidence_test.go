package scanner

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestEvidenceGroupMatchesDeclaredConstraints(t *testing.T) {
	directory := t.TempDir()
	if got := evidenceGroupMatches(directory, nil, nil, nil); got {
		t.Fatal("empty evidence group must not match")
	}
	if got := evidenceGroupMatches(directory, []string{"manifest.json"}, nil, nil); got {
		t.Fatal("missing any marker matched")
	}
	write := func(name string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(directory, name), []byte("{}"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("manifest.json")
	if got := evidenceGroupMatches(directory, []string{"manifest.json", "other.json"}, nil, nil); !got {
		t.Fatal("present any marker did not match")
	}
	if got := evidenceGroupMatches(directory, nil, []string{"manifest.json", "lock.json"}, nil); got {
		t.Fatal("missing all marker matched")
	}
	write("lock.json")
	if got := evidenceGroupMatches(directory, nil, []string{"manifest.json", "lock.json"}, nil); !got {
		t.Fatal("all present markers did not match")
	}
	if got := evidenceGroupMatches(directory, []string{"manifest.json"}, nil, []string{"manifest.json"}); got {
		t.Fatal("prohibited marker did not exclude evidence")
	}
}

func TestEvidenceGroupMatchesParentFileExtensions(t *testing.T) {
	directory := t.TempDir()
	if got := evidenceGroupMatchesWithExtensions(directory, nil, nil, nil, []string{".csproj", ".fsproj"}); got {
		t.Fatal("missing project file extension matched")
	}
	if err := os.WriteFile(filepath.Join(directory, "sample.csproj"), []byte("<Project />"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := evidenceGroupMatchesWithExtensions(directory, nil, nil, nil, []string{".csproj", ".fsproj"}); !got {
		t.Fatal("variable-named project file did not match its allowed extension")
	}
	if got := evidenceGroupMatchesWithExtensions(directory, nil, nil, nil, []string{".vbproj"}); got {
		t.Fatal("unlisted project extension matched")
	}
}

func TestBuiltInEcosystemEvidenceRequiresNarrowProjectMarkers(t *testing.T) {
	cases := []struct {
		name      string
		category  string
		candidate string
		markers   []string
		gitMode   string
		wantKey   string
		want      bool
	}{
		{name: "maven target", category: "maven-target", candidate: "target", markers: []string{"pom.xml"}, wantKey: "maven-target", want: true},
		{name: "rust target keeps existing category", category: "rust-target", candidate: "target", markers: []string{"Cargo.toml"}, wantKey: "rust-target", want: true},
		{name: "generic target", category: "maven-target", candidate: "target", want: false},
		{name: "tracked maven target", category: "maven-target", candidate: "target", markers: []string{"pom.xml"}, gitMode: "tracked", wantKey: "maven-target", want: false},
		{name: "ignored maven target", category: "maven-target", candidate: "target", markers: []string{"pom.xml"}, gitMode: "ignored", wantKey: "maven-target", want: false},
		{name: "unverifiable git state", category: "maven-target", candidate: "target", markers: []string{"pom.xml"}, gitMode: "unverifiable", wantKey: "maven-target", want: false},
		{name: "dotnet project", category: "dotnet-build-output", candidate: "obj", markers: []string{"Example.csproj"}, want: true},
		{name: "generic obj", category: "dotnet-build-output", candidate: "obj", want: false},
		{name: "cmake generated metadata", category: "cmake-generated-metadata", candidate: "CMakeFiles", markers: []string{"CMakeCache.txt"}, want: true},
		{name: "terraform provider cache", category: "terraform-provider-cache", candidate: filepath.Join(".terraform", "providers"), markers: []string{"main.tf", ".terraform.lock.hcl"}, want: true},
		{name: "terraform without source", category: "terraform-provider-cache", candidate: filepath.Join(".terraform", "providers"), markers: []string{".terraform.lock.hcl"}, want: false},
		{name: "terraform modules protected", category: "terraform-provider-cache", candidate: filepath.Join(".terraform", "modules"), markers: []string{"main.tf", ".terraform.lock.hcl"}, want: false},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			root := t.TempDir()
			for _, marker := range test.markers {
				path := filepath.Join(root, marker)
				if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, []byte("fixture"), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			candidate := filepath.Join(root, test.candidate)
			if err := os.MkdirAll(candidate, 0o700); err != nil {
				t.Fatal(err)
			}
			if test.gitMode != "" {
				if test.gitMode == "unverifiable" {
					if err := os.Mkdir(filepath.Join(root, ".git"), 0o700); err != nil {
						t.Fatal(err)
					}
				}
				if test.gitMode == "tracked" || test.gitMode == "ignored" {
					gitFixtureCommand(t, root, "init")
					if test.gitMode == "tracked" {
						if err := os.WriteFile(filepath.Join(candidate, "output.txt"), []byte("generated"), 0o600); err != nil {
							t.Fatal(err)
						}
						gitFixtureCommand(t, root, "config", "user.email", "fixture@example.invalid")
						gitFixtureCommand(t, root, "config", "user.name", "Fixture")
						gitFixtureCommand(t, root, "add", test.candidate)
						gitFixtureCommand(t, root, "commit", "-m", "tracked fixture")
					} else {
						if err := os.WriteFile(filepath.Join(root, ".gitignore"), []byte("/"+test.candidate+"/\n"), 0o600); err != nil {
							t.Fatal(err)
						}
					}
				}
			}
			category, matched := MatchDirectoryWithEvidence(candidate, root, BuiltInRuleCatalog())
			if test.wantKey != "" && (!matched || category.Key != test.wantKey) {
				t.Fatalf("matched category = (%q, %v), want %q", category.Key, matched, test.wantKey)
			}
			got := matched && category.Key == test.category && hasCategoryEvidenceInCatalog(context.Background(), candidate, test.category, root, BuiltInRuleCatalog())
			if got != test.want {
				t.Fatalf("evidence = %v, want %v", got, test.want)
			}
		})
	}
}

func gitFixtureCommand(t *testing.T, directory string, arguments ...string) {
	t.Helper()
	// #nosec G204 -- Test fixture invokes fixed Git subcommands with controlled arguments and a temporary directory.
	command := exec.CommandContext(context.Background(), "git", append([]string{"-C", directory}, arguments...)...)
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("git %v failed: %v\n%s", arguments, err, output)
	}
}

func TestEvidenceIsUntrackedWithoutRepositoryAndWithoutGitConstraint(t *testing.T) {
	root := t.TempDir()
	candidate := filepath.Join(root, "cache")
	if !evidenceIsUntracked(context.Background(), candidate, root, root, RuleEvidence{RequireUntracked: true}) {
		t.Fatal("untracked path outside a Git repository should preserve existing behavior")
	}
	if !evidenceIsUntracked(context.Background(), candidate, root, root, RuleEvidence{}) {
		t.Fatal("evidence without Git constraints should pass")
	}
}

func TestBuiltInCategoryEvidenceHelpers(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "package.json"), []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	if !hasCategoryEvidence(context.Background(), filepath.Join(root, "node_modules"), "node-modules", root) {
		t.Fatal("built-in category evidence should be satisfied")
	}
	if !categoryRequiresEvidence("node-modules") || categoryRequiresEvidence("python-cache") {
		t.Fatal("built-in evidence requirement lookup returned incorrect values")
	}
}

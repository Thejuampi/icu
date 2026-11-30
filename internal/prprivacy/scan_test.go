package prprivacy

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestInScope(t *testing.T) {
	t.Parallel()

	for path, want := range map[string]bool{
		"CHANGELOG.md":                true,
		"docs/zepp-session.md":        true,
		".agents/skills/icu/SKILL.md": true,
		"testdata/zepp/foo.json":      true,
		"tools/mockserver/fixtures/x": true,
		"zepp_series.go":              false,
		"scripts/mutation.sh":         false,
	} {
		if got := InScope(path); got != want {
			t.Errorf("InScope(%q)=%v, want %v", path, got, want)
		}
	}
}

func TestScanFileFlagsRealShapedReadingAndEmail(t *testing.T) {
	t.Parallel()

	leaky := `{
  "timestamp": 1718496000000,
  "bpm": 72
}
contact me@gmail.com
userId=realUser42
`
	findings := ScanFile("testdata/zepp/leak.json", leaky)
	kinds := map[string]bool{}
	for _, f := range findings {
		kinds[f.Kind] = true
	}
	for _, kind := range []string{"email", "id", "health-reading"} {
		if !kinds[kind] {
			t.Fatalf("missing %s finding in %#v", kind, findings)
		}
	}
}

func TestScanFileAllowsSyntheticAndReservedDomains(t *testing.T) {
	t.Parallel()

	ok := `# synthetic fixture
{"timestamp": 1894622400000, "bpm": 72}
email fixture@example.invalid
userId=SYN-USER-1
device_id=mock-device-1
`
	if findings := ScanFile("docs/example.md", ok); len(findings) != 0 {
		t.Fatalf("synthetic / reserved values flagged: %v", findings)
	}

	allowed := "prprivacy:allow\nme@gmail.com\n"
	if findings := ScanFile("docs/note.md", allowed); len(findings) != 0 {
		t.Fatalf("prprivacy:allow should skip the file: %v", findings)
	}
}

func TestScanFileIgnoresOutOfScopePaths(t *testing.T) {
	t.Parallel()

	if findings := ScanFile("zepp_series.go", "me@gmail.com\nuserId=realUser42"); len(findings) != 0 {
		t.Fatalf("out-of-scope file was scanned: %v", findings)
	}
}

func TestScanRepoDiffFindsNewLeakyFile(t *testing.T) {
	t.Parallel()

	repo := t.TempDir()
	run := func(args ...string) {
		t.Helper()
		cmd := exec.CommandContext(t.Context(), "git", args...)
		cmd.Dir = repo
		cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=synthetic", "GIT_AUTHOR_EMAIL=dev@example.invalid",
			"GIT_COMMITTER_NAME=synthetic", "GIT_COMMITTER_EMAIL=dev@example.invalid")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %s", args, out)
		}
	}
	run("init", "-q")
	run("config", "user.email", "dev@example.invalid")
	run("config", "user.name", "synthetic")
	if err := os.MkdirAll(filepath.Join(repo, "docs"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "docs/ok.md"), []byte("synthetic only\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	run("add", "docs/ok.md")
	run("commit", "-q", "-m", "base")

	cmd := exec.CommandContext(t.Context(), "git", "rev-parse", "HEAD")
	cmd.Dir = repo
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	base := strings.TrimSpace(string(out))

	if err := os.WriteFile(filepath.Join(repo, "docs/leak.md"), []byte("email me@gmail.com\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	run("add", "docs/leak.md")
	run("commit", "-q", "-m", "leak")

	findings, err := ScanRepoDiff(repo, base)
	if err != nil {
		t.Fatal(err)
	}
	if len(findings) == 0 {
		t.Fatal("expected the new real email to be flagged")
	}
	found := false
	for _, f := range findings {
		if f.Kind == "email" && strings.Contains(f.Snippet, "me@gmail.com") {
			found = true
		}
	}
	if !found {
		t.Fatalf("findings = %v", findings)
	}
}

func TestChangedFilesRejectsInvalidRef(t *testing.T) {
	t.Parallel()

	_, err := ChangedFiles(t.TempDir(), "--output=/tmp/x")
	if err == nil {
		t.Fatal("expected invalid git ref to be rejected")
	}
	if !strings.Contains(err.Error(), "invalid git ref") {
		t.Fatalf("error = %v", err)
	}
}

func TestRepoRelativeFileRejectsTraversal(t *testing.T) {
	t.Parallel()

	repo := t.TempDir()
	if _, err := repoRelativeFile(repo, "../secret"); err == nil {
		t.Fatal("expected traversal path to be rejected")
	}
	if _, err := repoRelativeFile(repo, "/etc/passwd"); err == nil {
		t.Fatal("expected absolute path to be rejected")
	}
	got, err := repoRelativeFile(repo, "docs/ok.md")
	if err != nil {
		t.Fatal(err)
	}
	if got != filepath.Join(repo, "docs/ok.md") {
		t.Fatalf("got %s", got)
	}
}

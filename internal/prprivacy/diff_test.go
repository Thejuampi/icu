package prprivacy

import (
	"os"
	"strings"
	"testing"
)

// TestPRDiffHasNoRealData scans added or modified docs, skills, CHANGELOG
// and testdata/fixtures versus the PR base. Historical files that this PR
// does not touch (including f050792-era content) are not scanned.
func TestPRDiffHasNoRealData(t *testing.T) {
	repo, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	// The test runs in internal/prprivacy; the git root is two levels up.
	repo = strings.TrimSuffix(repo, "/internal/prprivacy")
	base := os.Getenv("PRIVACY_DIFF_BASE")
	if base == "" {
		base = "origin/master"
	}
	findings, err := ScanRepoDiff(repo, base)
	if err != nil {
		if os.Getenv("CI") == "true" {
			t.Fatalf("privacy diff against %s: %v", base, err)
		}
		t.Skipf("privacy diff against %s: %v", base, err)
	}
	if len(findings) == 0 {
		return
	}
	var lines []string
	for _, f := range findings {
		lines = append(lines, f.String())
	}
	t.Fatalf("new or modified files leak real-looking data:\n%s", strings.Join(lines, "\n"))
}

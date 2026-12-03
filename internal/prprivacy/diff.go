package prprivacy

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"unicode"
)

// ChangedFiles returns added or modified paths in the diff from base to HEAD
// (triple-dot: from the merge base). Deleted files are omitted.
func ChangedFiles(repo, base string) ([]string, error) {
	if base == "" {
		base = "origin/master"
	}
	if err := validateGitRef(base); err != nil {
		return nil, err
	}
	//nolint:gosec // G204: git executable is fixed; the ref is checked by validateGitRef
	cmd := exec.CommandContext(context.Background(), "git", "diff", "--diff-filter=AM", "--name-only", base+"...HEAD")
	cmd.Dir = repo
	out, err := cmd.CombinedOutput()
	if err != nil {
		return nil, fmt.Errorf("git diff %s...HEAD: %s", base, strings.TrimSpace(string(out)))
	}
	var files []string
	for _, line := range strings.Split(string(out), "\n") {
		line = strings.TrimSpace(line)
		if line != "" {
			files = append(files, line)
		}
	}

	return files, nil
}

// ScanRepoDiff scans in-scope added or modified files versus base.
func ScanRepoDiff(repo, base string) ([]Finding, error) {
	files, err := ChangedFiles(repo, base)
	if err != nil {
		return nil, err
	}
	var findings []Finding
	for _, path := range files {
		if !InScope(path) {
			continue
		}
		full, err := repoRelativeFile(repo, path)
		if err != nil {
			return nil, err
		}
		body, err := os.ReadFile(full) //nolint:gosec // G703: path is confined to repo by repoRelativeFile
		if err != nil {
			return nil, fmt.Errorf("read %s: %w", path, err)
		}
		findings = append(findings, ScanFile(path, string(body))...)
	}

	return findings, nil
}

// validateGitRef rejects empty refs, option-like values, and characters that
// are not used in SHAs or remote branch names, so they cannot be passed as
// extra git flags.
func validateGitRef(ref string) error {
	if ref == "" || strings.HasPrefix(ref, "-") {
		return fmt.Errorf("invalid git ref %q", ref)
	}
	for _, r := range ref {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			continue
		}
		switch r {
		case '.', '/', '_', '-', '^', '~':
			continue
		default:
			return fmt.Errorf("invalid git ref %q", ref)
		}
	}

	return nil
}

func repoRelativeFile(repo, path string) (string, error) {
	if path == "" || filepath.IsAbs(path) {
		return "", fmt.Errorf("invalid path %q", path)
	}
	cleaned := filepath.Clean(path)
	if cleaned == ".." || strings.HasPrefix(cleaned, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("invalid path %q", path)
	}
	full := filepath.Join(repo, cleaned)
	rel, err := filepath.Rel(repo, full)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("invalid path %q", path)
	}

	return full, nil
}

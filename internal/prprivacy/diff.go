package prprivacy

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// ChangedFiles returns added or modified paths in the diff from base to HEAD
// (triple-dot: from the merge base). Deleted files are omitted.
func ChangedFiles(repo, base string) ([]string, error) {
	if base == "" {
		base = "origin/master"
	}
	cmd := exec.Command("git", "diff", "--diff-filter=AM", "--name-only", base+"...HEAD")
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
		body, err := os.ReadFile(filepath.Join(repo, path))
		if err != nil {
			return nil, err
		}
		findings = append(findings, ScanFile(path, string(body))...)
	}

	return findings, nil
}

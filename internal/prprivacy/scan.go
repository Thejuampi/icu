// Package prprivacy scans new or modified PR files for real-looking personal
// or health data so historical fixtures (for example f050792) are not
// re-checked, but a newly added real-shaped reading, email, or user id fails
// the gate.
package prprivacy

import (
	"fmt"
	"path/filepath"
	"regexp"
	"strings"
)

// Finding is one suspected leak in a scanned file.
type Finding struct {
	Path    string
	Line    int
	Kind    string
	Snippet string
}

func (f Finding) String() string {
	return fmt.Sprintf("%s:%d: %s: %s", f.Path, f.Line, f.Kind, f.Snippet)
}

// InScope reports whether a repo-relative path is one the PR privacy scan
// covers: docs, agent skills, CHANGELOG, testdata and fixtures.
func InScope(path string) bool {
	path = filepath.ToSlash(path)
	switch {
	case path == "CHANGELOG.md":
		return true
	case strings.HasPrefix(path, "docs/"):
		return true
	case strings.HasPrefix(path, ".agents/"):
		return true
	case strings.HasPrefix(path, "testdata/"):
		return true
	case strings.Contains(path, "/fixtures/"):
		return true
	default:
		return false
	}
}

//nolint:gochecknoglobals // compiled once; allowlists are fixed tables
var (
	emailRE  = regexp.MustCompile(`[A-Za-z0-9._%+\-]+@[A-Za-z0-9.\-]+\.[A-Za-z]{2,}`)
	userIDRE = regexp.MustCompile(`(?i)(?:^|[^A-Za-z])(?:user[_-]?id|device[_-]?id)\s*[=:]\s*["']?([A-Za-z0-9@._:\-]{3,})`)
	longIDRE = regexp.MustCompile(`(^|[^.0-9A-Za-z_-]|[^.0-9A-Za-z_]-)(-?[0-9]{10,})([^0-9A-Za-z_-]|$)`)
	// Real-looking health JSON objects: a timestamp before 2030 plus a
	// heart-rate, sleep, or weight field. Synthetic fixtures use 2030+
	// epoch milliseconds (1893456000000 and later).
	healthRE = regexp.MustCompile(`(?is)"(?:timestamp|startTime|date)"\s*:\s*"?(20[12][0-9][^"{},]*|[0-9]{13})"?[^}]{0,400}"(?:bpm|heartRate|hr|weight|kg|sleep(?:Score|State|Type)?|stage)"\s*:`)
)

// synthEpochMinMs is 2030-01-01 UTC, the floor for synthetic fixture timestamps.
const synthEpochMinMs int64 = 1893456000000

// allowedEmailSuffixes are reserved / documentation domains.
//
//nolint:gochecknoglobals // fixed reserved-domain table
var allowedEmailSuffixes = []string{
	".invalid",
	".example",
	".example.com",
	".example.org",
	".example.net",
	"@example.com",
	"@example.org",
	"@example.net",
	"@example.invalid",
	"@localhost",
}

// allowedIDPrefixes are obviously synthetic identifiers.
//
//nolint:gochecknoglobals // fixed synthetic-id prefix table
var allowedIDPrefixes = []string{
	"syn-",
	"synth-",
	"synthetic",
	"mock-",
	"fixture-",
	"sentinel-",
	"{id}",
	"{redacted}",
	"u1",
	"i0",
	"i1",
}

// ScanFile inspects body of path and returns findings. A line that contains
// the marker "synthetic" is skipped (false-positive escape hatch). A file
// whose first 20 lines contain "prprivacy:allow" is skipped entirely.
func ScanFile(path, body string) []Finding {
	if !InScope(path) {
		return nil
	}
	lines := strings.Split(body, "\n")
	header := 20
	if len(lines) < header {
		header = len(lines)
	}
	for _, line := range lines[:header] {
		if strings.Contains(line, "prprivacy:allow") {
			return nil
		}
	}

	var findings []Finding
	for i, line := range lines {
		if strings.Contains(strings.ToLower(line), "synthetic") {
			continue
		}
		n := i + 1
		for _, email := range emailRE.FindAllString(line, -1) {
			if !allowedEmail(email) {
				findings = append(findings, Finding{Path: path, Line: n, Kind: "email", Snippet: clip(email)})
			}
		}
		for _, m := range userIDRE.FindAllStringSubmatch(line, -1) {
			if len(m) > 1 && !allowedID(m[1]) {
				findings = append(findings, Finding{Path: path, Line: n, Kind: "id", Snippet: clip(m[0])})
			}
		}
		if m := longIDRE.FindStringSubmatch(line); len(m) > 2 && !isSyntheticEpoch(m[2]) {
			findings = append(findings, Finding{Path: path, Line: n, Kind: "long-id", Snippet: clip(m[2])})
		}
	}
	// Health-shape scan over the whole file so the timestamp and the
	// reading may sit on neighbouring lines of pretty-printed JSON.
	if healthRE.MatchString(body) && !strings.Contains(strings.ToLower(body), "synthetic") {
		findings = append(findings, Finding{Path: path, Line: 1, Kind: "health-reading", Snippet: "HR/sleep/weight object with a pre-2030 timestamp"})
	}

	return findings
}

func allowedEmail(email string) bool {
	lower := strings.ToLower(email)
	for _, suf := range allowedEmailSuffixes {
		if strings.HasSuffix(lower, suf) {
			return true
		}
	}

	return false
}

func allowedID(value string) bool {
	lower := strings.ToLower(strings.Trim(value, `"'`))
	for _, p := range allowedIDPrefixes {
		if lower == p || strings.HasPrefix(lower, p) {
			return true
		}
	}

	return false
}

func isSyntheticEpoch(digits string) bool {
	var n int64
	for _, c := range digits {
		if c == '-' {
			continue
		}
		if c < '0' || c > '9' {
			return false
		}
		n = n*10 + int64(c-'0')
		if n >= synthEpochMinMs {
			return true
		}
	}

	return false
}

const snippetClipLen = 80

func clip(s string) string {
	s = strings.TrimSpace(s)
	if len(s) > snippetClipLen {
		return s[:snippetClipLen] + "…"
	}

	return s
}

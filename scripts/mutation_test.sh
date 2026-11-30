#!/usr/bin/env bash
# Tests for scripts/mutation.sh file selection, skip/canary behaviour, and
# gate invariants. Does not install mutago or run package tests.
# Run: bash scripts/mutation_test.sh
set -uo pipefail
dir="$(cd "$(dirname "$0")" && pwd)"
repo="$(cd "$dir/.." && pwd)"
sh="$dir/mutation.sh"
tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT
fails=0
ok() { echo "ok   $1"; }
fail() { echo "FAIL $1"; fails=1; }

expect_prefix() {
  local want="$1" line="$2"
  if [ "${line#"$want"}" != "$line" ]; then
    ok "classify $line"
  else
    fail "expected prefix '$want', got $line"
  fi
}

expect_exit() {
  local name="$1" want="$2"
  shift 2
  "$@" >"$tmp/out" 2>"$tmp/err"
  local got=$?
  if [ "$got" -ne "$want" ]; then
    fail "$name: exit $got, want $want"
    cat "$tmp/out" "$tmp/err"
  else
    ok "$name"
  fi
}

# High-risk at module root
while IFS= read -r line; do
  expect_prefix "YES " "$line"
done < <(bash "$sh" --classify auth.go config_store.go zepp.go zepp_series.go zepp_web_auth.go zepp_redact.go zepp_hrv.go zepp_client.go zepp_auth.go zepp_urls.go)

# Exclusions: tests, subpackages, mockserver, unrelated root files.
# Gate files are not high-risk Go (is_high_risk=NO) but a *diff* that
# contains only those files must not SKIP — see --plan tests below.
while IFS= read -r line; do
  expect_prefix "NO  " "$line"
done < <(bash "$sh" --classify \
  zepp_series_test.go \
  zepp_client_internal_test.go \
  tools/mockserver/zepp.go \
  cmd/icu/zepp.go \
  ./tools/mockserver/zepp.go \
  output.go \
  urls.go \
  README.md \
  .github/workflows/ci.yml \
  scripts/mutation.sh \
  scripts/mutago.yml \
  scripts/mutago-baseline.json)

# --list with MUTATION_FILES that are not high-risk → SKIP
# (files= bypass; gate paths listed here are not a git diff of those files)
out="$(cd "$repo" && MUTATION_FILES='README.md scripts/mutation.sh .github/workflows/ci.yml zepp_series_test.go tools/mockserver/zepp.go' bash "$sh" --list)"
if echo "$out" | grep -q '^SKIP'; then
  ok "list skip on non-high-risk MUTATION_FILES"
else
  fail "list skip on non-high-risk MUTATION_FILES: $out"
fi

# --list with a high-risk file keeps only that file
out="$(cd "$repo" && MUTATION_FILES='README.md zepp_series.go tools/mockserver/zepp.go zepp_series_test.go' bash "$sh" --list)"
if [ "$out" = "zepp_series.go" ]; then
  ok "list filters MUTATION_FILES to high-risk only"
else
  fail "list filter: [$out]"
fi

# Diff against HEAD is empty → SKIP
out="$(cd "$repo" && env -u MUTATION_FILES MUTATION_BASE=HEAD bash "$sh" --list)"
if echo "$out" | grep -q '^SKIP'; then
  ok "list skip on empty HEAD...HEAD diff"
else
  fail "empty diff skip: $out"
fi

# --- M1: gate-file diffs must not SKIP; they plan a canary on zepp_series.go ---
plan_action() {
  local args=() f
  for f in "$@"; do
    args+=(--diff-file "$f")
  done
  bash "$sh" --plan "${args[@]}"
}

out="$(plan_action README.md CHANGELOG.md)"
if echo "$out" | grep -q '^ACTION=SKIP'; then
  ok "plan skip on docs-only diff"
else
  fail "plan docs-only should SKIP: $out"
fi

for gate in scripts/mutago-baseline.json scripts/mutago.yml scripts/mutation.sh; do
  out="$(plan_action "$gate")"
  if echo "$out" | grep -q '^ACTION=CANARY' && echo "$out" | grep -q 'FILES=.*zepp_series.go'; then
    ok "plan canary on $gate-only diff"
  else
    fail "plan $gate-only should CANARY zepp_series.go: $out"
  fi
  # Same decision via --list: must not print SKIP
  list_out="$(bash "$sh" --list --diff-file "$gate")"
  if echo "$list_out" | grep -q '^SKIP'; then
    fail "list $gate-only previously would SKIP: $list_out"
  elif [ "$list_out" = "zepp_series.go" ]; then
    ok "list canary files for $gate-only diff"
  else
    fail "list $gate-only files: [$list_out]"
  fi
done

# ci.yml: compare current file to MUTATION_BASE (this branch added the
# mutation job versus origin/master). Also test job-ci-only vs mutation-job edits.
out="$(cd "$repo" && MUTATION_BASE=origin/master bash "$sh" --plan --diff-file .github/workflows/ci.yml)"
if echo "$out" | grep -q '^ACTION=CANARY' && echo "$out" | grep -q 'FILES=.*zepp_series.go'; then
  ok "plan canary when ci.yml mutation job differs from origin/master"
else
  fail "plan ci.yml vs origin/master should CANARY: $out"
fi

cp "$repo/.github/workflows/ci.yml" "$tmp/ci-orig.yml"
python3 - "$tmp" "$repo/.github/workflows/ci.yml" << 'PY'
from pathlib import Path
import sys
tmp, src = sys.argv[1], sys.argv[2]
t = Path(src).read_text()
Path(tmp, "ci-only.yml").write_text(t.replace("gofmt needed:", "gofmt required:", 1))
Path(tmp, "ci-mut.yml").write_text(t.replace("timeout-minutes: 15", "timeout-minutes: 14", 1))
PY
if bash "$sh" --workflow-affected "$tmp/ci-orig.yml" "$tmp/ci-only.yml" >"$tmp/out" 2>"$tmp/err"; then
  fail "ci-job-only yaml should be UNCHANGED: $(cat "$tmp/out")"
else
  if grep -q '^UNCHANGED$' "$tmp/out"; then
    ok "ci-job-only yaml is not a mutation-gate change"
  else
    fail "ci-job-only: $(cat "$tmp/out" "$tmp/err")"
  fi
fi
if bash "$sh" --workflow-affected "$tmp/ci-orig.yml" "$tmp/ci-mut.yml" >"$tmp/out" 2>"$tmp/err"; then
  if grep -q '^AFFECTED$' "$tmp/out"; then
    ok "mutation job timeout change is a mutation-gate change"
  else
    fail "mutation job change: $(cat "$tmp/out")"
  fi
else
  fail "mutation job timeout change should be AFFECTED: $(cat "$tmp/out" "$tmp/err")"
fi

out="$(plan_action zepp_client.go)"
if echo "$out" | grep -q '^ACTION=RUN' && echo "$out" | grep -q 'FILES=zepp_client.go'; then
  ok "plan RUN on high-risk Go-only diff (no forced canary)"
else
  fail "plan zepp_client.go: $out"
fi

# --- Invariants on the committed gate ---
expect_exit "invariants pass on committed files" 0 bash "$sh" --check-invariants

# Adding zepp_series.go:353 / expression/errorf-wrap to the baseline must fail.
python3 - "$tmp" "$dir/mutago-baseline.json" << 'PY'
import json, pathlib, sys
tmp, src = pathlib.Path(sys.argv[1]), pathlib.Path(sys.argv[2])
data = json.loads(src.read_text())
data["mutants"].append({
    "id": "deadbeefdeadbeefdeadbeefdeadbeef",
    "file": "zepp_series.go",
    "mutator": "expression/errorf-wrap",
    "line": 353,
})
(tmp / "baseline-353.json").write_text(json.dumps(data, indent=2) + "\n")
grew = json.loads(src.read_text())
grew["mutants"].append({
    "id": "cafecafecafecafecafecafecafecafe",
    "file": "zepp_series.go",
    "mutator": "expression/errorf-wrap",
    "line": 999,
})
(tmp / "baseline-grew.json").write_text(json.dumps(grew, indent=2) + "\n")
shrink = json.loads(src.read_text())
shrink["mutants"] = shrink["mutants"][:-1]
(tmp / "baseline-shrink.json").write_text(json.dumps(shrink, indent=2) + "\n")
PY
expect_exit "invariants fail if baseline contains canary 353" 1 \
  bash "$sh" --check-invariants --baseline "$tmp/baseline-353.json"
if grep -q 'zepp_series.go:353 (expression/errorf-wrap)' "$tmp/err"; then
  ok "353 failure names the canary mutant"
else
  fail "353 failure message: $(cat "$tmp/err")"
fi

# Removing --fail-on-escaped from the mutago invocation (not from comments) must fail.
python3 - "$tmp" "$sh" << 'PY'
from pathlib import Path
import sys
tmp, src = Path(sys.argv[1]), Path(sys.argv[2])
out = []
for line in src.read_text().splitlines(True):
    stripped = line.lstrip()
    if stripped.startswith("--fail-on-escaped"):
        continue
    out.append(line)
(tmp / "no-flag.sh").write_text("".join(out))
out = []
for line in src.read_text().splitlines(True):
    stripped = line.lstrip()
    if stripped.startswith("--fail-on-escaped"):
        out.append("# " + line)
    else:
        out.append(line)
(tmp / "commented-flag.sh").write_text("".join(out))
PY
expect_exit "invariants fail if --fail-on-escaped is removed" 1 \
  bash "$sh" --check-invariants --script "$tmp/no-flag.sh"
expect_exit "invariants fail if --fail-on-escaped is only in a comment" 1 \
  bash "$sh" --check-invariants --script "$tmp/commented-flag.sh"

printf '%s\n' 'enable_mutators:' '  - expression/errorf-wrap' '  - arithmetic/base' >"$tmp/bad.yml"
expect_exit "invariants fail if enable_mutators is not exactly [expression/errorf-wrap]" 1 \
  bash "$sh" --check-invariants --config "$tmp/bad.yml"
printf '%s\n' 'enable_mutators:' '  - expression/errorf-wrap' 'disable_mutators:' '  - expression/errorf-wrap' >"$tmp/disable.yml"
expect_exit "invariants fail if disable_mutators drops the allowlist" 1 \
  bash "$sh" --check-invariants --config "$tmp/disable.yml"

# Baseline growth without accompanying high-risk Go must fail; with Go, or a
# shrink, must pass. No file at MUTATION_BASE is an initial baseline (ok).
expect_exit "baseline growth without high-risk Go fails" 1 \
  bash "$sh" --check-baseline-growth \
    --baseline-base "$dir/mutago-baseline.json" \
    --baseline-head "$tmp/baseline-grew.json" \
    --diff-file scripts/mutago-baseline.json
expect_exit "baseline growth with high-risk Go is allowed" 0 \
  bash "$sh" --check-baseline-growth \
    --baseline-base "$dir/mutago-baseline.json" \
    --baseline-head "$tmp/baseline-grew.json" \
    --diff-file scripts/mutago-baseline.json \
    --diff-file zepp_series.go
expect_exit "baseline shrink without Go is not growth" 0 \
  bash "$sh" --check-baseline-growth \
    --baseline-base "$dir/mutago-baseline.json" \
    --baseline-head "$tmp/baseline-shrink.json" \
    --diff-file scripts/mutago-baseline.json
expect_exit "initial baseline (no file at base) is not flagged as growth" 0 \
  bash "$sh" --check-baseline-growth \
    --baseline-base "$tmp/missing-baseline.json" \
    --baseline-head "$dir/mutago-baseline.json"

exit "$fails"

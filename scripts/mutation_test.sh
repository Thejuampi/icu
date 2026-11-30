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

# ci.yml vs origin/master: CANARY only when the mutation job or another
# mutation-gate region actually changes. Job `ci`-only edits (and an
# identical file) must SKIP. After #64 merged, master already has the
# mutation job, so a leftover "always CANARY" check would fail every PR.
if git -C "$repo" show origin/master:.github/workflows/ci.yml >"$tmp/ci-master.yml"; then
  if bash "$sh" --workflow-affected "$tmp/ci-master.yml" "$repo/.github/workflows/ci.yml" >"$tmp/wf-out" 2>"$tmp/wf-err"; then
    out="$(cd "$repo" && MUTATION_BASE=origin/master bash "$sh" --plan --diff-file .github/workflows/ci.yml)"
    if echo "$out" | grep -q '^ACTION=CANARY' && echo "$out" | grep -q 'FILES=.*zepp_series.go'; then
      ok "plan canary when ci.yml mutation job differs from origin/master"
    else
      fail "plan ci.yml vs origin/master should CANARY: $out"
    fi
  else
    out="$(cd "$repo" && MUTATION_BASE=origin/master bash "$sh" --plan --diff-file .github/workflows/ci.yml)"
    if echo "$out" | grep -q '^ACTION=SKIP'; then
      ok "plan skip when ci.yml mutation job is unchanged vs origin/master"
    else
      fail "plan ci.yml vs origin/master should SKIP (job ci-only or identical): $out ($(cat "$tmp/wf-out" "$tmp/wf-err"))"
    fi
  fi
else
  fail "could not read origin/master:.github/workflows/ci.yml"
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

# M2: a workflow-level env: MUTAGO_* override (or a new defaults: block)
# must be AFFECTED, not UNCHANGED.
python3 - "$tmp" "$repo/.github/workflows/ci.yml" << 'M2YAML'
from pathlib import Path
import sys
tmp, src = Path(sys.argv[1]), Path(sys.argv[2])
t = src.read_text()
needle = '  COVERAGE_FLOOR: "90.0"\n'
if needle not in t:
    raise SystemExit("COVERAGE_FLOOR not found in ci.yml")
(tmp / "ci-workflow-env.yml").write_text(
    t.replace(
        needle,
        needle + "  MUTAGO_VERSION: v0.0.1\n  MUTAGO_MODULE: example.com/not-mutago\n",
        1,
    )
)
idx = t.find("\njobs:")
if idx < 0:
    raise SystemExit("jobs: not found in ci.yml")
(tmp / "ci-workflow-defaults.yml").write_text(
    t[:idx] + "\ndefaults:\n  run:\n    shell: bash\n" + t[idx:]
)
M2YAML
if bash "$sh" --workflow-affected "$tmp/ci-orig.yml" "$tmp/ci-workflow-env.yml" >"$tmp/out" 2>"$tmp/err"; then
  if grep -q '^AFFECTED$' "$tmp/out"; then
    ok "workflow env MUTAGO_* override is a mutation-gate change"
  else
    fail "workflow env override: $(cat "$tmp/out")"
  fi
else
  fail "workflow env MUTAGO_* override should be AFFECTED: $(cat "$tmp/out" "$tmp/err")"
fi
if bash "$sh" --workflow-affected "$tmp/ci-orig.yml" "$tmp/ci-workflow-defaults.yml" >"$tmp/out" 2>"$tmp/err"; then
  if grep -q '^AFFECTED$' "$tmp/out"; then
    ok "workflow defaults: change is a mutation-gate change"
  else
    fail "workflow defaults change: $(cat "$tmp/out")"
  fi
else
  fail "workflow defaults: change should be AFFECTED: $(cat "$tmp/out" "$tmp/err")"
fi

# The mutation testing step must pin MUTAGO_MODULE and MUTAGO_VERSION so
# a workflow env: value cannot win.
python3 - "$repo/.github/workflows/ci.yml" << 'M2STEP'
from pathlib import Path
import sys
text = Path(sys.argv[1]).read_text().splitlines()
want_mod = "github.com/quality-gates/mutago/v2/cmd/mutago"
want_ver = "v2.10.45"
step = "Mutation testing (high-risk diff)"
start = None
for i, line in enumerate(text):
    if line.strip() == "- name: " + step:
        start = i
        break
if start is None:
    raise SystemExit("FAIL: missing step: " + step)
end = len(text)
for j in range(start + 1, len(text)):
    s = text[j]
    if s.startswith("      - ") or (s and s[0] not in " \t" and not s.lstrip().startswith("#")):
        end = j
        break
mod = ver = None
for line in text[start:end]:
    stripped = line.strip()
    if stripped.startswith("#"):
        continue
    if stripped.startswith("MUTAGO_MODULE:"):
        mod = stripped.split(":", 1)[1].strip()
    if stripped.startswith("MUTAGO_VERSION:"):
        ver = stripped.split(":", 1)[1].strip()
if mod != want_mod or ver != want_ver:
    raise SystemExit(
        "FAIL: mutation testing step pins MUTAGO_MODULE=%r MUTAGO_VERSION=%r, want %r and %r"
        % (mod, ver, want_mod, want_ver)
    )
M2STEP
if [ $? -eq 0 ]; then
  ok "mutation testing step pins MUTAGO_MODULE and MUTAGO_VERSION"
else
  fail "mutation testing step does not pin mutago module/version"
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

# Wrong MUTAGO_* defaults in the committed script must fail, even if the
# runtime env still has the pins (the file is what CI will run).
python3 - "$tmp" "$sh" << 'M2PIN'
from pathlib import Path
import sys
tmp, src = Path(sys.argv[1]), Path(sys.argv[2])
text = src.read_text()
(tmp / "bad-version.sh").write_text(
    text.replace(
        'MUTAGO_VERSION="${MUTAGO_VERSION:-v2.10.45}"',
        'MUTAGO_VERSION="${MUTAGO_VERSION:-v0.0.1}"',
        1,
    )
)
(tmp / "bad-module.sh").write_text(
    text.replace(
        'MUTAGO_MODULE="${MUTAGO_MODULE:-github.com/quality-gates/mutago/v2/cmd/mutago}"',
        'MUTAGO_MODULE="${MUTAGO_MODULE:-example.com/not-mutago}"',
        1,
    )
)
M2PIN
expect_exit "invariants fail if default MUTAGO_VERSION is not v2.10.45" 1 \
  bash "$sh" --check-invariants --script "$tmp/bad-version.sh"
if grep -q 'MUTAGO_VERSION must be exactly v2.10.45' "$tmp/err"; then
  ok "version-pin failure names v2.10.45"
else
  fail "version-pin failure message: $(cat "$tmp/err")"
fi
expect_exit "invariants fail if default MUTAGO_MODULE is not the pinned module" 1 \
  bash "$sh" --check-invariants --script "$tmp/bad-module.sh"
# Runtime env must not satisfy the pin check on its own.
expect_exit "invariants still pass when runtime MUTAGO_* env is poisoned" 0 \
  env MUTAGO_MODULE=example.com/not-mutago MUTAGO_VERSION=v0.0.1 \
  bash "$sh" --check-invariants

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

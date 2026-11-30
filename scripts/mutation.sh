#!/usr/bin/env bash
# Mutation testing for high-risk auth/zepp files in a diff.
#
# Same path for local `make mutation` and the GitHub Actions `mutation` job.
# Mutates only module-root auth.go, config_store.go, zepp.go and zepp_*.go
# (not *_test.go, not cmd/icu, not tools/mockserver).
#
# Env:
#   MUTATION_BASE   Git ref/SHA to diff against (default: origin/master).
#                   On pull_request, CI sets this to the PR base SHA.
#   MUTATION_FILES  Optional space-separated file list that bypasses the diff
#                   (used by workflow_dispatch to re-verify a known mutant).
#   MUTAGO_VERSION  Override the pinned mutago version (default below).
#   MUTAGO_SKIP_INSTALL=1  Use mutago from PATH (local spike / tests).
#
# Skip (visible SKIP notice, exit 0) only when the diff touches neither
# high-risk Go nor gate files. Gate files are:
#   scripts/mutago-baseline.json
#   scripts/mutago.yml
#   scripts/mutation.sh
#   .github/workflows/ci.yml — only if the mutation job itself, or the
#   workflow `on:` / `concurrency` / `permissions` / `env:` / `defaults:`
#   that affect that job, changed versus MUTATION_BASE. A change only to
#   job `ci` does not count as a gate change. The mutation job step that
#   runs this script pins MUTAGO_MODULE and MUTAGO_VERSION so a workflow
#   `env:` override cannot swap the tool; changing those pins is a job
#   body change and triggers the canary.
#
# If a gate file changes, the job does not SKIP: it runs mutago on the
# high-risk files in the diff, or at least zepp_series.go (the canary),
# with the committed config, and fails unless the mutago log contains
# exactly this line:
#   KILLED zepp_series.go:353 (expression/errorf-wrap)
#
# Invariants, always checked on the committed files CI actually uses
# (so a PR that would otherwise look skippable still fails if it empties
# the gate):
#   - scripts/mutation.sh must pass --fail-on-escaped as a mutago argument
#     (a comment mentioning the flag is not enough).
#   - scripts/mutago.yml enable_mutators must be exactly
#     [expression/errorf-wrap], and disable_mutators must be empty/absent.
#   - scripts/mutago-baseline.json must exist and must not contain the
#     canary mutant (file=zepp_series.go, line=353,
#     mutator=expression/errorf-wrap).
#   - the script's MUTAGO_MODULE / MUTAGO_VERSION defaults must be exactly
#     github.com/quality-gates/mutago/v2/cmd/mutago and v2.10.45 (not the
#     runtime env, which a workflow env: block could override).
#
# Baseline growth: the HEAD baseline "grew" if it has more mutant entries
# than the baseline at MUTATION_BASE, or if it adds any (file, line,
# mutator) record not present at MUTATION_BASE. Growth is allowed only
# when the same diff also changes high-risk Go (module-root auth.go,
# config_store.go, zepp.go, or zepp_*.go excluding *_test.go). If
# MUTATION_BASE has no baseline file, HEAD is the initial set: growth is
# not flagged, but the canary mutant is still forbidden.
set -euo pipefail

MUTAGO_MODULE="${MUTAGO_MODULE:-github.com/quality-gates/mutago/v2/cmd/mutago}"
MUTAGO_VERSION="${MUTAGO_VERSION:-v2.10.45}"
# Release commit of v2.10.45 (pin the tag; this SHA is informational):
# 3100f72d2c81cdbfb9f5b2a950fea82f1f11210b

CANARY_FILE="zepp_series.go"
CANARY_LINE=353
CANARY_MUTATOR="expression/errorf-wrap"
CANARY_KILLED="KILLED zepp_series.go:353 (expression/errorf-wrap)"

script_dir="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
repo_root="$(cd "$script_dir/.." && pwd)"
config_path="${MUTATION_CONFIG:-$script_dir/mutago.yml}"
baseline_path="${MUTATION_BASELINE:-$script_dir/mutago-baseline.json}"
checked_script_path="${MUTATION_SCRIPT:-$script_dir/mutation.sh}"

# High-risk files are only at the module root (no path separator).
is_high_risk() {
  local f="${1#./}"
  case "$f" in
    */*) return 1 ;;
    auth.go|config_store.go|zepp.go) return 0 ;;
    zepp_*.go)
      case "$f" in
        *_test.go) return 1 ;;
        *) return 0 ;;
      esac
      ;;
    *) return 1 ;;
  esac
}

is_exact_gate_file() {
  local f="${1#./}"
  case "$f" in
    scripts/mutago-baseline.json|scripts/mutago.yml|scripts/mutation.sh) return 0 ;;
    *) return 1 ;;
  esac
}

select_high_risk() {
  local f
  for f in "$@"; do
    [ -n "$f" ] || continue
    f="${f#./}"
    if is_high_risk "$f"; then
      printf '%s\n' "$f"
    fi
  done | sort -u
}

normalize_repo_path() {
  local f="${1#./}"
  printf '%s\n' "$f"
}

resolve_base() {
  if [ -n "${MUTATION_BASE:-}" ]; then
    printf '%s\n' "$MUTATION_BASE"
    return
  fi
  printf '%s\n' "origin/master"
}

ensure_ref() {
  local ref="$1"
  if git -C "$repo_root" rev-parse --verify --quiet "${ref}^{commit}" >/dev/null; then
    return 0
  fi
  git -C "$repo_root" fetch --no-tags origin "$ref" >/dev/null 2>&1 || \
    git -C "$repo_root" fetch --no-tags origin >/dev/null 2>&1 || true
  git -C "$repo_root" rev-parse --verify --quiet "${ref}^{commit}" >/dev/null
}

announce_skip() {
  local reason="$1"
  echo "SKIP: $reason"
  if [ -n "${GITHUB_ACTIONS:-}" ]; then
    echo "::notice title=mutation skip::$reason"
    if [ -n "${GITHUB_STEP_SUMMARY:-}" ]; then
      {
        echo "## Mutation testing"
        echo
        echo "SKIP: $reason"
      } >>"$GITHUB_STEP_SUMMARY"
    fi
  fi
}

# Returns 0 if ci.yml changes affect the mutation job (the job body, or
# workflow-level on:/concurrency/permissions/env:/defaults:). Job `ci`-only
# edits return 1.
mutation_workflow_affected() {
  local base_text="$1" head_text="$2"
  MUTATION_BASE_YAML="$base_text" MUTATION_HEAD_YAML="$head_text" python3 - << 'PY'
import os, sys

def top_block(text, key):
    lines = text.splitlines(keepends=True)
    start = None
    prefix = key + ":"
    for i, line in enumerate(lines):
        stripped = line.split("#", 1)[0].rstrip()
        if stripped == prefix or stripped.startswith(prefix + " "):
            start = i
            break
    if start is None:
        return ""
    end = len(lines)
    for j in range(start + 1, len(lines)):
        if not lines[j]:
            continue
        if lines[j][0] not in " \t\n" and not lines[j].lstrip().startswith("#"):
            end = j
            break
    return "".join(lines[start:end])

def job_block(text, job):
    lines = text.splitlines(keepends=True)
    in_jobs = False
    start = None
    for i, line in enumerate(lines):
        stripped = line.split("#", 1)[0].rstrip()
        if stripped == "jobs:":
            in_jobs = True
            continue
        if not in_jobs:
            continue
        # A new top-level key ends jobs.
        if line and line[0] not in " \t\n" and not line.lstrip().startswith("#"):
            break
        if line.startswith("  ") and not line.startswith("   "):
            name = stripped.strip().rstrip(":")
            if name == job and stripped.endswith(":"):
                start = i
                break
    if start is None:
        return ""
    end = len(lines)
    for j in range(start + 1, len(lines)):
        line = lines[j]
        if line and line[0] not in " \t\n" and not line.lstrip().startswith("#"):
            end = j
            break
        # Next job at the same indent (2 spaces), ignoring blank lines
        # and 2-space comments that may sit between jobs.
        if line.startswith("  ") and not line.startswith("   "):
            probe = line.strip()
            if probe and not probe.startswith("#") and probe.endswith(":"):
                end = j
                break
    return "".join(lines[start:end])

def gate_view(text):
    return (
        top_block(text, "on"),
        top_block(text, "concurrency"),
        top_block(text, "permissions"),
        top_block(text, "env"),
        top_block(text, "defaults"),
        job_block(text, "mutation"),
    )

base = os.environ.get("MUTATION_BASE_YAML", "")
head = os.environ.get("MUTATION_HEAD_YAML", "")
sys.exit(0 if gate_view(base) != gate_view(head) else 1)
PY
}

has_fail_on_escaped() {
  local file="$1"
  [ -f "$file" ] || return 1
  # A comment is not enough: the flag must appear as a mutago argument
  # on a non-comment line.
  # Require the flag as a mutago argument token (the first token on its
  # line, or a word on a line that starts with mutago). Mentions inside
  # comments, strings, or awk patterns do not count.
  awk '
    /^[[:space:]]*#/ { next }
    {
      line = $0
      sub(/#.*/, "", line)
      if (line ~ /^[[:space:]]*--fail-on-escaped([[:space:]]|\\|$)/) found = 1
      if (line ~ /^[[:space:]]*mutago([[:space:]]|\\|$)/ && line ~ /(^|[[:space:]])--fail-on-escaped([[:space:]]|\\|$)/) found = 1
    }
    END { exit found ? 0 : 1 }
  ' "$file"
}

check_enable_mutators() {
  local file="$1"
  MUTATION_CONFIG_CHECK="$file" python3 - << 'PY'
import os, re, sys

path = os.environ["MUTATION_CONFIG_CHECK"]
try:
    text = open(path, encoding="utf-8").read()
except OSError as exc:
    print(f"FAIL: cannot read {path}: {exc}", file=sys.stderr)
    sys.exit(1)

def strip_comment(line):
    in_s = in_d = False
    out = []
    i = 0
    while i < len(line):
        ch = line[i]
        if ch == "'" and not in_d:
            in_s = not in_s
        elif ch == '"' and not in_s:
            in_d = not in_d
        elif ch == "#" and not in_s and not in_d:
            break
        out.append(ch)
        i += 1
    return "".join(out).rstrip()

def parse_flow_list(value):
    value = value.strip()
    if not (value.startswith("[") and value.endswith("]")):
        raise ValueError(f"not a flow list: {value!r}")
    inner = value[1:-1].strip()
    if not inner:
        return []
    items = []
    for part in inner.split(","):
        part = part.strip().strip("'\"")
        if part:
            items.append(part)
    return items

enable = None
disable = []
current = None
for raw in text.splitlines():
    line = strip_comment(raw)
    if not line.strip():
        continue
    indent = len(line) - len(line.lstrip(" "))
    stripped = line.strip()
    if indent == 0 and ":" in stripped:
        key, _, rest = stripped.partition(":")
        key = key.strip()
        rest = rest.strip()
        current = None
        if key == "enable_mutators":
            if rest:
                enable = parse_flow_list(rest)
                current = None
            else:
                enable = []
                current = "enable"
        elif key == "disable_mutators":
            if rest:
                disable = parse_flow_list(rest)
                current = None
            else:
                disable = []
                current = "disable"
        else:
            current = None
        continue
    if current in ("enable", "disable") and stripped.startswith("- "):
        item = stripped[2:].strip().strip("'\"")
        if current == "enable":
            enable.append(item)
        else:
            disable.append(item)
        continue
    if current is not None and indent == 0:
        current = None

if enable is None:
    print(f"FAIL: {path} does not define enable_mutators", file=sys.stderr)
    sys.exit(1)
if enable != ["expression/errorf-wrap"]:
    print(f"FAIL: {path} enable_mutators must be exactly [expression/errorf-wrap], got {enable}", file=sys.stderr)
    sys.exit(1)
if disable:
    print(f"FAIL: {path} disable_mutators must be empty, got {disable}", file=sys.stderr)
    sys.exit(1)
sys.exit(0)
PY
}

baseline_contains_canary() {
  local file="$1"
  MUTATION_BASELINE_CHECK="$file" python3 - << 'PY'
import json, os, sys

path = os.environ["MUTATION_BASELINE_CHECK"]
try:
    data = json.load(open(path, encoding="utf-8"))
except (OSError, json.JSONDecodeError) as exc:
    print(f"FAIL: cannot parse baseline {path}: {exc}", file=sys.stderr)
    sys.exit(2)

for m in data.get("mutants") or []:
    if (
        m.get("file") == "zepp_series.go"
        and int(m.get("line", -1)) == 353
        and m.get("mutator") == "expression/errorf-wrap"
    ):
        sys.exit(0)
sys.exit(1)
PY
}

# Exit 0 if HEAD grew versus BASE without an accompanying high-risk Go change
# in DIFF_FILES (newline-separated). Exit 1 if growth is allowed or absent.
# Exit 2 on parse errors. If BASE_FILE is missing/empty, this is the initial
# baseline and growth is not flagged (exit 1).
baseline_grew_without_go() {
  local base_file="$1" head_file="$2" diff_files="$3"
  MUTATION_BASELINE_BASE="$base_file" MUTATION_BASELINE_HEAD="$head_file" \
    MUTATION_DIFF_FILES="$diff_files" python3 - << 'PY'
import json, os, sys

def load(path):
    if not path or not os.path.isfile(path):
        return None
    return json.load(open(path, encoding="utf-8"))

def records(data):
    out = []
    for m in (data or {}).get("mutants") or []:
        out.append((m.get("file"), int(m.get("line", -1)), m.get("mutator")))
    return out

base_path = os.environ.get("MUTATION_BASELINE_BASE", "")
head_path = os.environ.get("MUTATION_BASELINE_HEAD", "")
try:
    base = load(base_path)
    head = load(head_path)
except (OSError, json.JSONDecodeError, TypeError, ValueError) as exc:
    print(f"FAIL: cannot parse baseline for growth check: {exc}", file=sys.stderr)
    sys.exit(2)

if base is None:
    # Initial baseline at HEAD; 353 is rejected separately.
    sys.exit(1)
if head is None:
    sys.exit(1)

base_recs = records(base)
head_recs = records(head)
base_set = set(base_recs)
added = [r for r in head_recs if r not in base_set]
grew = len(head_recs) > len(base_recs) or bool(added)
if not grew:
    sys.exit(1)

diff = os.environ.get("MUTATION_DIFF_FILES", "")
has_go = False
for raw in diff.splitlines():
    f = raw[2:] if raw.startswith("./") else raw
    if f in ("auth.go", "config_store.go", "zepp.go"):
        has_go = True
        break
    if f.startswith("zepp_") and f.endswith(".go") and not f.endswith("_test.go") and "/" not in f:
        has_go = True
        break

if has_go:
    sys.exit(1)

print(
    "FAIL: scripts/mutago-baseline.json grew without an accompanying "
    "high-risk Go change (new or additional file:line:mutator records, or "
    "a higher entry count, versus MUTATION_BASE).",
    file=sys.stderr,
)
if added:
    print("new records: " + ", ".join(f"{f}:{ln}:{mu}" for f, ln, mu in added[:20]), file=sys.stderr)
sys.exit(0)
PY
}

# The defaults in the committed script (not the runtime env, which a
# workflow env: block could override) must be exactly these pins.
has_pinned_mutago_defaults() {
  local file="$1"
  [ -f "$file" ] || return 1
  MUTATION_SCRIPT_CHECK="$file" python3 - << 'PINCHK'
import os, sys

want_mod = 'MUTAGO_MODULE="${MUTAGO_MODULE:-github.com/quality-gates/mutago/v2/cmd/mutago}"'
want_ver = 'MUTAGO_VERSION="${MUTAGO_VERSION:-v2.10.45}"'
path = os.environ["MUTATION_SCRIPT_CHECK"]
found_mod = found_ver = False
try:
    lines = open(path, encoding="utf-8").read().splitlines()
except OSError as exc:
    print(f"FAIL: cannot read {path}: {exc}", file=sys.stderr)
    sys.exit(1)
for raw in lines:
    stripped = raw.strip()
    if stripped.startswith("#"):
        continue
    if stripped == want_mod:
        found_mod = True
    if stripped == want_ver:
        found_ver = True
if not found_mod:
    print(
        "FAIL: "
        + path
        + " default MUTAGO_MODULE must be exactly "
        + "github.com/quality-gates/mutago/v2/cmd/mutago",
        file=sys.stderr,
    )
    sys.exit(1)
if not found_ver:
    print(
        "FAIL: "
        + path
        + " default MUTAGO_VERSION must be exactly v2.10.45",
        file=sys.stderr,
    )
    sys.exit(1)
sys.exit(0)
PINCHK
}

check_invariants() {
  local script="$1" config="$2" baseline="$3"
  if [ ! -f "$script" ]; then
    echo "FAIL: mutation script is missing: $script" >&2
    return 1
  fi
  if ! has_fail_on_escaped "$script"; then
    echo "FAIL: $script is missing --fail-on-escaped as a mutago argument" >&2
    return 1
  fi
  if ! has_pinned_mutago_defaults "$script"; then
    return 1
  fi
  if [ ! -f "$config" ]; then
    echo "FAIL: mutago config is missing: $config" >&2
    return 1
  fi
  if ! check_enable_mutators "$config"; then
    return 1
  fi
  if [ ! -f "$baseline" ]; then
    echo "FAIL: mutation baseline is missing: $baseline" >&2
    return 1
  fi
  if baseline_contains_canary "$baseline"; then
    echo "FAIL: $baseline contains the canary mutant zepp_series.go:353 (expression/errorf-wrap)" >&2
    return 1
  fi
  return 0
}

install_mutago() {
  if [ "${MUTAGO_SKIP_INSTALL:-}" = "1" ]; then
    command -v mutago >/dev/null || {
      echo "mutago not on PATH and MUTAGO_SKIP_INSTALL=1" >&2
      return 1
    }
    return 0
  fi
  echo "Installing $MUTAGO_MODULE@$MUTAGO_VERSION"
  go install "${MUTAGO_MODULE}@${MUTAGO_VERSION}"
  local bin
  bin="$(command -v mutago)"
  local got
  got="$(go version -m "$bin" | awk '$1 == "mod" && $2 ~ /mutago/ { print $3; exit }')"
  if [ "$got" != "$MUTAGO_VERSION" ]; then
    echo "mutago version mismatch: got ${got:-unknown}, want $MUTAGO_VERSION ($bin)" >&2
    return 1
  fi
}

# Strip ANSI so a local TTY run still matches the exact KILLED line.
strip_ansi() {
  sed $'s/\033\\[[0-9;]*[[:alpha:]]//g'
}

run_mutago() {
  local need_canary="$1"
  shift
  local files=("$@")
  echo "High-risk files in scope: ${files[*]}"
  echo "Tool: $MUTAGO_MODULE@$MUTAGO_VERSION (expression/errorf-wrap only)"
  echo "Baseline: $baseline_path"
  if [ "$need_canary" = 1 ]; then
    echo "Canary required: exact line \`$CANARY_KILLED\`"
  fi
  install_mutago
  # --fail-on-escaped: exit 4 on any NEW survivor (baseline holds pre-existing
  # errorf-wrap escapes whose tests do not assert Unwrap). The known #60 M1
  # mutant at zepp_series.go wrapZeppTransport (%w → %v) is not in the baseline
  # and must stay KILLED.
  # --ignore-msi-with-no-mutations: a high-risk file with no %w sites is exit 0.
  # --exec-timeout=60: package tests are well under 10s locally; leave margin on CI.
  local log rc
  log="$(mktemp)"
  set +e
  mutago \
    --config "$config_path" \
    --baseline "$baseline_path" \
    --fail-on-escaped \
    --ignore-msi-with-no-mutations \
    --output-statuses=ke \
    --test-flags=-count=1 \
    --exec-timeout=60 \
    "${files[@]}" >"$log" 2>&1
  rc=$?
  set -e
  cat "$log"
  if [ "$need_canary" = 1 ]; then
    if ! strip_ansi <"$log" | grep -Fxq "$CANARY_KILLED"; then
      echo "FAIL: canary not confirmed; mutago log must contain the exact line: $CANARY_KILLED" >&2
      rm -f "$log"
      return 1
    fi
    echo "Canary confirmed: $CANARY_KILLED"
  fi
  rm -f "$log"
  return "$rc"
}

# --- subcommands used by tests ---
if [ "${1:-}" = "--classify" ]; then
  shift
  for f in "$@"; do
    if is_high_risk "$f"; then
      echo "YES $f"
    else
      echo "NO  $f"
    fi
  done
  exit 0
fi

if [ "${1:-}" = "--check-invariants" ]; then
  shift
  while [ $# -gt 0 ]; do
    case "$1" in
      --script) checked_script_path="$2"; shift 2 ;;
      --config) config_path="$2"; shift 2 ;;
      --baseline) baseline_path="$2"; shift 2 ;;
      *) echo "unknown argument: $1" >&2; exit 2 ;;
    esac
  done
  check_invariants "$checked_script_path" "$config_path" "$baseline_path"
  exit $?
fi

if [ "${1:-}" = "--check-baseline-growth" ]; then
  shift
  growth_base=""
  growth_head=""
  growth_diff=""
  while [ $# -gt 0 ]; do
    case "$1" in
      --baseline-base) growth_base="$2"; shift 2 ;;
      --baseline-head) growth_head="$2"; shift 2 ;;
      --diff-file)
        growth_diff="${growth_diff:+$growth_diff$'\n'}$(normalize_repo_path "$2")"
        shift 2
        ;;
      *) echo "unknown argument: $1" >&2; exit 2 ;;
    esac
  done
  if [ -z "$growth_base" ] || [ -z "$growth_head" ]; then
    echo "usage: mutation.sh --check-baseline-growth --baseline-base FILE --baseline-head FILE [--diff-file PATH ...]" >&2
    exit 2
  fi
  if baseline_grew_without_go "$growth_base" "$growth_head" "$growth_diff"; then
    exit 1
  fi
  exit 0
fi

if [ "${1:-}" = "--workflow-affected" ]; then
  shift
  if [ $# -ne 2 ]; then
    echo "usage: mutation.sh --workflow-affected BASE.yml HEAD.yml" >&2
    exit 2
  fi
  if mutation_workflow_affected "$(cat "$1")" "$(cat "$2")"; then
    echo "AFFECTED"
    exit 0
  fi
  echo "UNCHANGED"
  exit 1
fi


cd "$repo_root"

# --plan / --list / main share diff collection.
diff_override=()
plan_mode=0
list_mode=0
if [ "${1:-}" = "--plan" ]; then
  plan_mode=1
  shift
  while [ $# -gt 0 ]; do
    case "$1" in
      --diff-file) diff_override+=("$(normalize_repo_path "$2")"); shift 2 ;;
      *) echo "unknown argument: $1" >&2; exit 2 ;;
    esac
  done
elif [ "${1:-}" = "--list" ]; then
  list_mode=1
  shift
  while [ $# -gt 0 ]; do
    case "$1" in
      --diff-file) diff_override+=("$(normalize_repo_path "$2")"); shift 2 ;;
      *) echo "unknown argument: $1" >&2; exit 2 ;;
    esac
  done
fi


selected=()
need_canary=0
source_desc=""
diff_files=()
base=""
using_files_bypass=0

if [ "${#diff_override[@]}" -gt 0 ]; then
  diff_files=("${diff_override[@]}")
  source_desc="diff-file ${diff_files[*]}"
elif [ -n "${MUTATION_FILES:-}" ]; then
  using_files_bypass=1
  # shellcheck disable=SC2086
  while IFS= read -r f; do
    [ -n "$f" ] && selected+=("$f")
  done < <(select_high_risk $MUTATION_FILES)
  source_desc="MUTATION_FILES=${MUTATION_FILES}"
else
  base="$(resolve_base)"
  if ! ensure_ref "$base"; then
    echo "Cannot resolve MUTATION_BASE='$base' as a git commit" >&2
    exit 1
  fi
  # Include deletions (D) so removing a gate file is visible to the planner.
  mapfile -t diff_files < <(git diff --name-only --diff-filter=ACMRD "${base}...HEAD")
  source_desc="diff ${base}...HEAD"
fi

# Always check committed invariants (cheap). Tests can point MUTATION_* at
# temp copies when attacking the gate without a full mutago run.
if [ "$plan_mode" = 1 ] || [ "$list_mode" = 1 ] || [ "$using_files_bypass" = 1 ] || [ -z "${MUTATION_FILES:-}" ]; then
  if [ "$plan_mode" = 1 ] && [ "${MUTATION_PLAN_SKIP_INVARIANTS:-}" = "1" ]; then
    :
  else
    # For attack tests, --check-invariants is used on temp files.
    # --plan/--list/main check the paths configured above.
    if [ "$plan_mode" != 1 ] && [ "$list_mode" != 1 ]; then
      check_invariants "$checked_script_path" "$config_path" "$baseline_path"
    fi
  fi
fi

# Baseline growth versus MUTATION_BASE (git), when we have a base ref.
# --plan with --diff-file can opt in via --check-baseline-growth in tests.
if [ "$using_files_bypass" = 0 ] && [ "${#diff_override[@]}" -eq 0 ] && [ -n "${base:-}" ]; then
  base_baseline=""
  tmp_base_bl=""
  if git -C "$repo_root" cat-file -e "${base}:scripts/mutago-baseline.json" 2>/dev/null; then
    tmp_base_bl="$(mktemp)"
    git -C "$repo_root" show "${base}:scripts/mutago-baseline.json" >"$tmp_base_bl"
    base_baseline="$tmp_base_bl"
  fi
  if [ "$plan_mode" != 1 ] && [ "$list_mode" != 1 ]; then
    if [ -n "$base_baseline" ] || [ -f "$baseline_path" ]; then
      if baseline_grew_without_go "${base_baseline:-}" "$baseline_path" "$(printf '%s\n' "${diff_files[@]+"${diff_files[@]}"}")"; then
        [ -n "$tmp_base_bl" ] && rm -f "$tmp_base_bl"
        exit 1
      fi
    fi
  fi
  [ -n "$tmp_base_bl" ] && rm -f "$tmp_base_bl"
fi

if [ "$using_files_bypass" = 0 ]; then
  while IFS= read -r f; do
    [ -n "$f" ] && selected+=("$f")
  done < <(select_high_risk "${diff_files[@]+"${diff_files[@]}"}")

  for f in "${diff_files[@]+"${diff_files[@]}"}"; do
    if is_exact_gate_file "$f"; then
      need_canary=1
    fi
  done

  workflow=".github/workflows/ci.yml"
  workflow_in_diff=0
  for f in "${diff_files[@]+"${diff_files[@]}"}"; do
    if [ "$f" = "$workflow" ]; then
      workflow_in_diff=1
      break
    fi
  done
  if [ "$workflow_in_diff" = 1 ]; then
    base_yaml=""
    head_yaml=""
    compare_base="${base:-}"
    if [ -z "$compare_base" ]; then
      compare_base="$(resolve_base)"
      ensure_ref "$compare_base" || compare_base=""
    fi
    if [ -n "$compare_base" ] && git -C "$repo_root" cat-file -e "${compare_base}:${workflow}" 2>/dev/null; then
      base_yaml="$(git -C "$repo_root" show "${compare_base}:${workflow}")"
    fi
    if [ -f "$repo_root/$workflow" ]; then
      head_yaml="$(cat "$repo_root/$workflow")"
    fi
    if mutation_workflow_affected "$base_yaml" "$head_yaml"; then
      need_canary=1
    fi
  fi

  if [ "$need_canary" = 1 ]; then
    has_canary=0
    for f in "${selected[@]+"${selected[@]}"}"; do
      if [ "$f" = "$CANARY_FILE" ]; then
        has_canary=1
        break
      fi
    done
    if [ "$has_canary" = 0 ]; then
      selected+=("$CANARY_FILE")
    fi
  fi
fi

if [ "$plan_mode" = 1 ]; then
  if [ "${#selected[@]}" -eq 0 ] && [ "$need_canary" = 0 ]; then
    echo "ACTION=SKIP"
    echo "SOURCE=$source_desc"
    echo "SKIP ($source_desc): no high-risk Go files and no mutation gate changes"
    exit 0
  fi
  if [ "$need_canary" = 1 ]; then
    echo "ACTION=CANARY"
  else
    echo "ACTION=RUN"
  fi
  echo "SOURCE=$source_desc"
  echo "FILES=${selected[*]}"
  exit 0
fi

if [ "$list_mode" = 1 ]; then
  if [ "${#selected[@]}" -eq 0 ] && [ "$need_canary" = 0 ]; then
    echo "SKIP ($source_desc): no high-risk Go files and no mutation gate changes"
    exit 0
  fi
  printf '%s\n' "${selected[@]}"
  exit 0
fi

# Main run: invariants already applied for the non-plan path above, except
# we skipped them inside plan/list. Re-run for the real job if we skipped
# earlier — we did run them when plan_mode!=1 && list_mode!=1.
if [ "${#selected[@]}" -eq 0 ] && [ "$need_canary" = 0 ]; then
  announce_skip "No high-risk Go files and no mutation gate changes in the diff ($source_desc); skipping mutation testing."
  exit 0
fi

run_mutago "$need_canary" "${selected[@]}"

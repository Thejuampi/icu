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
# If the selected set contains no high-risk files, prints a visible SKIP
# notice and exits 0 (not a false-green mutation run, and not a failure).
set -euo pipefail

MUTAGO_MODULE="${MUTAGO_MODULE:-github.com/quality-gates/mutago/v2/cmd/mutago}"
MUTAGO_VERSION="${MUTAGO_VERSION:-v2.10.45}"
# Release commit of v2.10.45 (pin the tag; this SHA is informational):
# 3100f72d2c81cdbfb9f5b2a950fea82f1f11210b

script_dir="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
repo_root="$(cd "$script_dir/.." && pwd)"
config_path="$script_dir/mutago.yml"
baseline_path="$script_dir/mutago-baseline.json"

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

run_mutago() {
  local files=("$@")
  echo "High-risk files in scope: ${files[*]}"
  echo "Tool: $MUTAGO_MODULE@$MUTAGO_VERSION (expression/errorf-wrap only)"
  echo "Baseline: $baseline_path"
  install_mutago
  # --fail-on-escaped: exit 4 on any NEW survivor (baseline holds pre-existing
  # errorf-wrap escapes whose tests do not assert Unwrap). The known #60 M1
  # mutant at zepp_series.go wrapZeppTransport (%w → %v) is not in the baseline
  # and must stay KILLED.
  # --ignore-msi-with-no-mutations: a high-risk file with no %w sites is exit 0.
  # --exec-timeout=60: package tests are well under 10s locally; leave margin on CI.
  mutago \
    --config "$config_path" \
    --baseline "$baseline_path" \
    --fail-on-escaped \
    --ignore-msi-with-no-mutations \
    --output-statuses=ke \
    --test-flags=-count=1 \
    --exec-timeout=60 \
    "${files[@]}"
}

# --- subcommands used by tests ---
if [ "${1:-}" = "--classify" ]; then
  shift
  status=0
  for f in "$@"; do
    if is_high_risk "$f"; then
      echo "YES $f"
    else
      echo "NO  $f"
    fi
  done
  exit 0
fi

cd "$repo_root"

selected=()
if [ -n "${MUTATION_FILES:-}" ]; then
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
  mapfile -t diff_files < <(git diff --name-only --diff-filter=ACMR "${base}...HEAD")
  while IFS= read -r f; do
    [ -n "$f" ] && selected+=("$f")
  done < <(select_high_risk "${diff_files[@]+"${diff_files[@]}"}")
  source_desc="diff ${base}...HEAD"
fi

if [ "${1:-}" = "--list" ]; then
  if [ "${#selected[@]}" -eq 0 ]; then
    echo "SKIP ($source_desc): no high-risk Go files"
    exit 0
  fi
  printf '%s\n' "${selected[@]}"
  exit 0
fi

if [ "${#selected[@]}" -eq 0 ]; then
  announce_skip "No high-risk Go files in the diff ($source_desc); skipping mutation testing."
  exit 0
fi

run_mutago "${selected[@]}"

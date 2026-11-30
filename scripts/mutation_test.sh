#!/usr/bin/env bash
# Tests for scripts/mutation.sh file selection and skip behaviour.
# Does not install mutago or run package tests.
# Run: bash scripts/mutation_test.sh
set -uo pipefail
dir="$(cd "$(dirname "$0")" && pwd)"
repo="$(cd "$dir/.." && pwd)"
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

# High-risk at module root
while IFS= read -r line; do
  expect_prefix "YES " "$line"
done < <(bash "$dir/mutation.sh" --classify auth.go config_store.go zepp.go zepp_series.go zepp_web_auth.go zepp_redact.go zepp_hrv.go zepp_client.go zepp_auth.go zepp_urls.go)

# Exclusions: tests, subpackages, mockserver, unrelated root files
while IFS= read -r line; do
  expect_prefix "NO  " "$line"
done < <(bash "$dir/mutation.sh" --classify \
  zepp_series_test.go \
  zepp_client_internal_test.go \
  tools/mockserver/zepp.go \
  cmd/icu/zepp.go \
  ./tools/mockserver/zepp.go \
  output.go \
  urls.go \
  README.md \
  .github/workflows/ci.yml \
  scripts/mutation.sh)

# --list with MUTATION_FILES that are not high-risk → SKIP
out="$(cd "$repo" && MUTATION_FILES='README.md scripts/mutation.sh .github/workflows/ci.yml zepp_series_test.go tools/mockserver/zepp.go' bash "$dir/mutation.sh" --list)"
if echo "$out" | grep -q '^SKIP'; then
  ok "list skip on non-high-risk MUTATION_FILES"
else
  fail "list skip on non-high-risk MUTATION_FILES: $out"
fi

# --list with a high-risk file keeps only that file
out="$(cd "$repo" && MUTATION_FILES='README.md zepp_series.go tools/mockserver/zepp.go zepp_series_test.go' bash "$dir/mutation.sh" --list)"
if [ "$out" = "zepp_series.go" ]; then
  ok "list filters MUTATION_FILES to high-risk only"
else
  fail "list filter: [$out]"
fi

# Diff against HEAD is empty → SKIP
out="$(cd "$repo" && env -u MUTATION_FILES MUTATION_BASE=HEAD bash "$dir/mutation.sh" --list)"
if echo "$out" | grep -q '^SKIP'; then
  ok "list skip on empty HEAD...HEAD diff"
else
  fail "empty diff skip: $out"
fi

exit "$fails"

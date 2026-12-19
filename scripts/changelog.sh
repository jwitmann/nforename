#!/usr/bin/env bash
# Changelog generator for nforename.
# Commit-subject driven, bash-native, offline.
#
# Usage:
#   ./scripts/changelog.sh <prev-ref> <version> [date]
#     Prepend a CHANGELOG.md section for <version> covering <prev-ref>..HEAD.
#     Empty <prev-ref> covers full history (first release).
#     Release commits ("Release v*") are excluded.
#   ./scripts/changelog.sh --backfill
#     Rewrite CHANGELOG.md from scratch for every v* tag, newest first.
set -euo pipefail

cd "$(dirname "$0")/.."

REPO_URL="${NFORENAME_REPO_URL:-https://github.com/jwitmann/nforename}"

section_for() {
  local prev="$1" range_end="$2" version="$3" date="$4"
  local feats="" fixes="" perf="" refactor="" docs="" other=""

  local range="$range_end"
  if [ -n "$prev" ]; then range="${prev}..${range_end}"; fi

  while IFS= read -r line; do
    local hash="${line%% *}"
    local subject="${line#* }"
    subject="${subject%%\\n*}"
    case "$subject" in
      Release\ v*) continue ;;
    esac
    local type="${subject%%:*}"
    local rest="${subject#*: }"
    [ "$rest" = "$subject" ] && rest="$subject"
    local entry="- ${rest} ([\`${hash:0:7}\`](${REPO_URL}/commit/${hash}))"
    case "$type" in
      feat) feats+="${entry}"$'\n' ;;
      fix) fixes+="${entry}"$'\n' ;;
      perf) perf+="${entry}"$'\n' ;;
      refactor) refactor+="${entry}"$'\n' ;;
      docs) docs+="${entry}"$'\n' ;;
      *) other+="${entry}"$'\n' ;;
    esac
  done < <(git log --reverse --format='%H %s' "$range")

  {
    echo "## [${version}] - ${date}"
    echo ""
    if [ -n "$feats" ]; then echo "### Features"; echo ""; printf '%s' "$feats"; echo ""; fi
    if [ -n "$fixes" ]; then echo "### Fixes"; echo ""; printf '%s' "$fixes"; echo ""; fi
    if [ -n "$perf" ]; then echo "### Performance"; echo ""; printf '%s' "$perf"; echo ""; fi
    if [ -n "$refactor" ]; then echo "### Refactoring"; echo ""; printf '%s' "$refactor"; echo ""; fi
    if [ -n "$docs" ]; then echo "### Documentation"; echo ""; printf '%s' "$docs"; echo ""; fi
    if [ -n "$other" ]; then echo "### Other"; echo ""; printf '%s' "$other"; echo ""; fi
  }
}

write_header() {
  {
    echo "# Changelog"
    echo ""
    echo "<!-- markdownlint-disable MD024 --><!-- repeated bucket headings -->"
    echo ""
    echo "Generated from commit subjects (\`scripts/changelog.sh\`)."
    echo "Single source: each tag's section is also used as the GitHub release notes."
    echo ""
  }
}

normalize() {
  awk 'BEGIN{blanks=0} /^$/{blanks++; if (blanks<=1) print; next} {blanks=0; print}' "$1" > "$1.tmp"
  printf '%s\n' "$(cat "$1.tmp")" > "$1"
  rm -f "$1.tmp"
}

if [ "${1:-}" = "--backfill" ]; then
  mapfile -t tags < <(git tag --sort=-v:refname | grep -E '^v[0-9]' || true)
  {
    write_header
    for idx in "${!tags[@]}"; do
      tag="${tags[idx]}"
      prev=""
      if [ "$idx" -lt $((${#tags[@]} - 1)) ]; then
        prev="${tags[idx+1]}"
      fi
      section_for "$prev" "$tag" "$tag" "$(git log -1 --format=%cs "$tag")"
    done
  } > CHANGELOG.md
  normalize CHANGELOG.md
  echo "Backfilled CHANGELOG.md (${#tags[@]} versions)."
  exit 0
fi

if [ $# -lt 2 ]; then
  echo "Usage: $0 <prev-ref> <version> [date] (empty prev-ref = full history)" >&2
  exit 1
fi

tmp="$(mktemp)"
section_for "$1" "HEAD" "v$2" "${3:-$(date +%F)}" > "$tmp"
{
  write_header
  cat "$tmp"
  if [ -f CHANGELOG.md ]; then
    awk '/^## \[/{on=1} on' CHANGELOG.md || true
  fi
} > CHANGELOG.md.new
normalize CHANGELOG.md.new
mv CHANGELOG.md.new CHANGELOG.md
rm -f "$tmp"
echo "Prepended v$2 section to CHANGELOG.md."

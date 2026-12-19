#!/usr/bin/env bash
# Release script for nforename.
# VERSION is the version source of truth and is embedded in the binary by
# Makefile ldflags. This script is for releases after the initial v0.1.0 tag.
#
# Usage:
#   ./scripts/release.sh [patch|minor|major]
#
# What it does:
#   1. Runs the full validation matrix and build.
#   2. Bumps VERSION.
#   3. Prepends this release's section to CHANGELOG.md.
#   4. Commits the release and creates an annotated git tag.
#   5. Prints the push command (does NOT push automatically).
set -euo pipefail

BUMP="${1:-patch}"

if [[ "$BUMP" != "patch" && "$BUMP" != "minor" && "$BUMP" != "major" ]]; then
  echo "Usage: $0 [patch|minor|major]" >&2
  exit 1
fi

cd "$(dirname "$0")/.."

if [ -n "$(git status --porcelain)" ]; then
  echo "Working tree dirty — commit or stash unrelated changes, then re-run." >&2
  exit 1
fi

current="$(tr -d '[:space:]' < VERSION)"
IFS=. read -r major minor patch <<< "$current"
if ! [[ "${major:-}" =~ ^[0-9]+$ && "${minor:-}" =~ ^[0-9]+$ && "${patch:-}" =~ ^[0-9]+$ ]]; then
  echo "VERSION must be MAJOR.MINOR.PATCH, got: $current" >&2
  exit 1
fi
PREV_TAG=$(git describe --tags --abbrev=0 2>/dev/null || true)
if [ -n "$PREV_TAG" ] && [ "$PREV_TAG" != "v${current}" ]; then
  echo "VERSION (${current}) does not match latest release tag (${PREV_TAG}); reconcile before releasing." >&2
  exit 1
fi

case "$BUMP" in
  major) major=$((major + 1)); minor=0; patch=0 ;;
  minor) minor=$((minor + 1)); patch=0 ;;
  patch) patch=$((patch + 1)) ;;
esac
NEW_VERSION="${major}.${minor}.${patch}"
TAG="v${NEW_VERSION}"

echo "==> Running validation..."
make check
make test
make lint-md

echo ""
echo "==> Bumping VERSION to ${NEW_VERSION}..."
printf '%s\n' "$NEW_VERSION" > VERSION

echo ""
echo "==> Generating changelog..."
./scripts/changelog.sh "$PREV_TAG" "$NEW_VERSION"

echo ""
echo "==> Building release version..."
make build

echo ""
echo "==> Committing and tagging..."
git add VERSION CHANGELOG.md
git commit -m "Release ${TAG}"
git tag -a "$TAG" -m "Release ${TAG}"

echo ""
echo "==> Done! Current version: ${NEW_VERSION}"
echo ""
echo "To publish, push the commit and tag (publishing itself is your action):"
echo "  git push origin main \"${TAG}\""
echo ""
echo "Pushing the tag triggers the GitHub release workflow, which builds"
echo "release binaries and cuts the release notes from this version's"
echo "CHANGELOG section."

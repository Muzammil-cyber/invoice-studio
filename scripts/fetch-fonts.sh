#!/usr/bin/env sh
# Downloads the fonts listed in fonts/fonts.lock into fonts/ (or $FONTS_DEST) and
# verifies each file's SHA-256. Files already present with the right checksum are kept.
# Used by local development, CI and the Docker build. Usage: scripts/fetch-fonts.sh
set -eu

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
LOCK="$ROOT/fonts/fonts.lock"
DEST="${FONTS_DEST:-$ROOT/fonts}"

sha256() {
  if command -v sha256sum >/dev/null 2>&1; then sha256sum "$1" | cut -d' ' -f1
  else shasum -a 256 "$1" | cut -d' ' -f1; fi
}

mkdir -p "$DEST"
TMP="$(mktemp -d)"
trap 'rm -rf "$TMP"' EXIT

fetched=0 kept=0
while read -r sha name url; do
  case "$sha" in '' | \#*) continue ;; esac
  case "$name" in */* | .*) echo "invalid file name in fonts.lock: $name" >&2; exit 1 ;; esac
  if [ -f "$DEST/$name" ] && [ "$(sha256 "$DEST/$name")" = "$sha" ]; then
    kept=$((kept + 1))
    continue
  fi
  curl -fsSL --retry 3 "$url" -o "$TMP/$name"
  actual="$(sha256 "$TMP/$name")"
  if [ "$actual" != "$sha" ]; then
    echo "checksum mismatch for $name: got $actual, want $sha ($url)" >&2
    exit 1
  fi
  mv "$TMP/$name" "$DEST/$name"
  fetched=$((fetched + 1))
done < "$LOCK"

echo "fonts: $fetched downloaded, $kept already present ($DEST)"

#!/usr/bin/env sh
# Downloads the pinned Typst binary into ./.tools/bin and verifies its checksum.
# Used by local development and by the Docker build. Usage: scripts/fetch-typst.sh [target-triple]
set -eu

TYPST_VERSION="0.15.1"
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
DEST="${TYPST_DEST:-$ROOT/.tools/bin}"

if [ -n "${1:-}" ]; then
  TARGET="$1"
else
  case "$(uname -s)-$(uname -m)" in
    Darwin-arm64) TARGET="aarch64-apple-darwin" ;;
    Darwin-x86_64) TARGET="x86_64-apple-darwin" ;;
    Linux-aarch64 | Linux-arm64) TARGET="aarch64-unknown-linux-musl" ;;
    Linux-x86_64) TARGET="x86_64-unknown-linux-musl" ;;
    *) echo "unsupported platform: $(uname -s)-$(uname -m)" >&2; exit 1 ;;
  esac
fi

case "$TARGET" in
  aarch64-apple-darwin) SHA="48f62ed034aa3a7978309579ac6ca00045e2ef0da73114e8af27cfd8e74dc05a" ;;
  x86_64-apple-darwin) SHA="7f9fdd9584866245de9a79e0add8f9236fae6f40a8a45e2c4771ccc14db4e0fa" ;;
  aarch64-unknown-linux-musl) SHA="5aa8d74a3d906e60ea12a66ac2f37f8eef1b14cbad7182a745e393a10c23dcee" ;;
  x86_64-unknown-linux-musl) SHA="a6d077d0a95eed5a2eba715b2dae06be954f624ccbf85758a03f389ded33118c" ;;
  *) echo "no pinned checksum for $TARGET" >&2; exit 1 ;;
esac

if [ -x "$DEST/typst" ] && "$DEST/typst" --version 2>/dev/null | grep -q "$TYPST_VERSION"; then
  echo "typst $TYPST_VERSION already installed at $DEST/typst"
  exit 0
fi

TMP="$(mktemp -d)"
trap 'rm -rf "$TMP"' EXIT
ARCHIVE="typst-$TARGET.tar.xz"
URL="https://github.com/typst/typst/releases/download/v$TYPST_VERSION/$ARCHIVE"

echo "downloading $URL"
curl -fsSL "$URL" -o "$TMP/$ARCHIVE"

if command -v sha256sum >/dev/null 2>&1; then
  ACTUAL="$(sha256sum "$TMP/$ARCHIVE" | cut -d' ' -f1)"
else
  ACTUAL="$(shasum -a 256 "$TMP/$ARCHIVE" | cut -d' ' -f1)"
fi
if [ "$ACTUAL" != "$SHA" ]; then
  echo "checksum mismatch for $ARCHIVE: got $ACTUAL, want $SHA" >&2
  exit 1
fi

tar -xJf "$TMP/$ARCHIVE" -C "$TMP"
mkdir -p "$DEST"
mv "$TMP/typst-$TARGET/typst" "$DEST/typst"
chmod +x "$DEST/typst"
"$DEST/typst" --version

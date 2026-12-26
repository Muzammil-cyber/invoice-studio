#!/usr/bin/env sh
# Renders a built-in template with a fixture, for template development.
# Usage: scripts/render-dev.sh <template> <fixture> [pdf|png|svg]
#   e.g. scripts/render-dev.sh grid long png   -> .out/grid-long-{p}.png
set -eu
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
TPL="$1"; FIX="$2"; FMT="${3:-pdf}"
TYPST_ROOT="$ROOT/apps/api/internal/render/typst"
JOB="jobs/dev-$TPL-$FIX"
mkdir -p "$TYPST_ROOT/$JOB" "$ROOT/.out"
cp "$ROOT/apps/api/internal/design/templates/$TPL.json" "$TYPST_ROOT/$JOB/design.json"
cp "$ROOT/apps/api/internal/document/samples/$FIX.json" "$TYPST_ROOT/$JOB/data.json"
cp "$ROOT"/apps/api/internal/document/samples/*.png "$TYPST_ROOT/$JOB/" 2>/dev/null || true
OUT="$ROOT/.out/$TPL-$FIX.$FMT"
[ "$FMT" = "pdf" ] || OUT="$ROOT/.out/$TPL-$FIX-{p}.$FMT"
"$ROOT/.tools/bin/typst" compile --root "$TYPST_ROOT" --input "job=$JOB" \
  --ignore-system-fonts --ignore-embedded-fonts --font-path "$ROOT/fonts" \
  ${PPI:+--ppi "$PPI"} "$TYPST_ROOT/main.typ" "$OUT"
echo "$OUT"

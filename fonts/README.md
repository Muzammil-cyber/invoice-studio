# Fonts

The fonts invoice designs can use. They are **not stored in git**: `fonts.lock` lists each
file with a pinned download URL and its SHA-256, and `scripts/fetch-fonts.sh` (run by
`make setup`, or `make fonts`) downloads anything missing and verifies it.

All fonts are under the SIL Open Font License 1.1; each family's licence is downloaded next
to its files (`<Family>-OFL.txt`).

The renderer uses only these fonts (`--ignore-system-fonts`), so a document looks the same
on every machine. Pinned URLs mean everyone gets byte-identical files, so layouts never
shift because a font was updated upstream.

## Adding a family

1. Pick static TTF files (Regular, Bold and italics if available) and the family's OFL
   licence, from a URL pinned to a commit or release (for Google Fonts, a
   `raw.githubusercontent.com/google/fonts/<commit>/...` link).
2. Add one line per file to `fonts.lock`: `<sha256>  <file name>  <url>`
   (`shasum -a 256 <file>` gives the checksum).
3. Add the family name to `BundledFonts` in `apps/api/internal/design/registry.go`.
   A test checks that every listed family has a font file and a licence in `fonts.lock`.

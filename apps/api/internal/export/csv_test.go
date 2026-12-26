package export

import (
	"strings"
	"testing"
)

func TestSafeCell(t *testing.T) {
	cases := map[string]string{
		"=SUM(A1:A9)":          "'=SUM(A1:A9)",
		"+1 555":               "'+1 555",
		"-2+3":                 "'-2+3",
		"@cmd":                 "'@cmd",
		"\tTabbed":             "'\tTabbed",
		"\rReturn":             "'\rReturn",
		"Example Studio":       "Example Studio",
		"":                     "",
		"muzammil@example.com": "muzammil@example.com",
	}
	for in, want := range cases {
		if got := SafeCell(in); got != want {
			t.Errorf("SafeCell(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestCSVWriterProtectsOnlyTextColumns(t *testing.T) {
	var b strings.Builder
	w, err := NewCSVWriter(&b, []CSVColumn{{Name: "name", Text: true}, {Name: "amount"}})
	if err != nil {
		t.Fatal(err)
	}
	if err := w.Write([]string{"=HYPERLINK(\"http://x\")", "-12.50"}); err != nil {
		t.Fatal(err)
	}
	if err := w.Flush(); err != nil {
		t.Fatal(err)
	}
	want := "name,amount\n\"'=HYPERLINK(\"\"http://x\"\")\",-12.50\n"
	if b.String() != want {
		t.Fatalf("got %q", b.String())
	}
}

func TestSafeName(t *testing.T) {
	cases := map[string]string{
		"logo.png":         "logo.png",
		"../../etc/passwd": "passwd",
		"a\\b\\c.pdf":      "c.pdf",
		"..":               "file",
		"bad\x00name:.txt": "bad_name_.txt",
	}
	for in, want := range cases {
		if got := safeName(in); got != want {
			t.Errorf("safeName(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestRegistryHasNoDuplicatesOrExcludedTables(t *testing.T) {
	seen := map[string]bool{}
	for _, e := range Registry {
		if seen[e.Table] {
			t.Errorf("%s registered twice", e.Table)
		}
		seen[e.Table] = true
		if _, ok := IsExcluded(e.Table); ok {
			t.Errorf("%s is both exported and excluded", e.Table)
		}
	}
}

// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package work

import (
	"slices"
	"testing"

	"colonyhall/internal/platform/ids"
)

// The Documentation rules section's path patterns (9.5): code spans that
// look like paths; folders, globs (whole path or file name) and files.
func TestDocPatterns(t *testing.T) {
	body := "- `docs/`: the guides\n- `README.md` and `docs/**/*.md`\n- `*.adoc`\n- run `make` (not a path), `../etc/` and `/abs/` are ignored\n- `docs/` again"
	got := DocPatterns(body)
	if want := []string{"docs/", "README.md", "docs/**/*.md", "*.adoc"}; !slices.Equal(got, want) {
		t.Fatalf("patterns: %q, want %q", got, want)
	}
	for file, want := range map[string]bool{
		"docs/guide.md": true, "docs/a/b/c.png": true, "README.md": true, "./README.md": true,
		"guide/x.adoc": true, "readme.md": false, "src/README.md": false, "docsx/a.md": false,
		"backend/quiz/save.go": false, "docs/../main.go": false, "": false,
	} {
		if DocPath(got, file) != want {
			t.Errorf("DocPath(%q) = %v, want %v", file, !want, want)
		}
	}
	if out := OutsideDocs(got, []string{"docs/x.md", "main.go", "README.md"}); !slices.Equal(out, []string{"main.go"}) {
		t.Fatalf("outside: %v", out)
	}
	if DocPath(DocPatterns("`docs/**`"), "docs/a/b.md") != true {
		t.Fatal("docs/** is the folder")
	}
}

func TestDocPathDoubleStarFolder(t *testing.T) {
	cases := []struct {
		pattern string
		file    string
		want    bool
	}{
		{"backend/internal/**", "backend/internal/a.go", true},
		{"backend/internal/**", "backend/internal/api/admin.go", true},
		{"backend/internal/**", "backend/internalx/a.go", false},
		{"backend/internal/**", "backend/internal", false},
		{"backend/internal/**", "frontend/src/a.ts", false},
		{"frontend/**", "frontend/src/pages/A.tsx", true},
		{"docs/", "docs/a/b.md", true},
		{"/**", "a/b.go", false},
	}
	for _, c := range cases {
		if got := DocPath([]string{c.pattern}, c.file); got != c.want {
			t.Errorf("DocPath(%q, %q) = %v, want %v", c.pattern, c.file, got, c.want)
		}
	}
}

// With a documenter every code item is documented by a documentation item
// depending on it, directly or through other items; without one there is
// no documentation item.
func TestCheckDocs(t *testing.T) {
	gen := &ids.Sequential{}
	a := Item{ID: gen.New(), Number: 1, Kind: ItemCode}
	b := Item{ID: gen.New(), Number: 2, Kind: ItemCode, DependsOn: []ids.ID{a.ID}}
	c := Item{ID: gen.New(), Number: 3, Kind: ItemCode}
	d1 := Item{ID: gen.New(), Number: 4, Kind: ItemDocs, DependsOn: []ids.ID{b.ID}} // b, and a through b
	codes := func(ps []Problem) []int {
		var out []int
		for _, p := range ps {
			out = append(out, p.Item)
		}
		return out
	}
	if got := codes(CheckDocs([]Item{a, b, c, d1}, true)); !slices.Equal(got, []int{3}) {
		t.Fatalf("uncovered: %v, want [3]", got)
	}
	d2 := Item{ID: gen.New(), Number: 5, Kind: ItemDocs, DependsOn: []ids.ID{c.ID, d1.ID}}
	if got := CheckDocs([]Item{a, b, c, d1, d2}, true); len(got) != 0 {
		t.Fatalf("a final item covers the rest: %v", got)
	}
	cancelled := c
	cancelled.State = StateCancelled
	if got := CheckDocs([]Item{a, b, cancelled, d1}, true); len(got) != 0 {
		t.Fatalf("a cancelled item needs no documentation: %v", got)
	}
	if got := CheckDocs([]Item{a, b, d1}, false); len(got) != 1 || got[0].Code != CodeDocsNoDocumenter {
		t.Fatalf("a documentation item without a documenter: %v", got)
	}
	if got := CheckDocs([]Item{a, b}, false); len(got) != 0 {
		t.Fatalf("no documenter, no documentation: %v", got)
	}
}

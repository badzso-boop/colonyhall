// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package planfile

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

func seqIDs() func() string {
	n := 0
	return func() string {
		n++
		return fmt.Sprintf("00000000-0000-7000-8000-%012d", n)
	}
}

func codes(ps []Problem) []string {
	out := []string{}
	for _, p := range ps {
		out = append(out, p.Code)
	}
	return out
}

// add inserts a block after the last block of chapter n.
func add(d Doc, n int, b Block) Doc {
	at := len(d.Blocks)
	for i, x := range d.Blocks {
		if x.Kind == KindChapter && x.Chapter > n {
			at = i
			break
		}
	}
	d.Blocks = slices.Insert(slices.Clone(d.Blocks), at, b)
	out, _ := Parse(Render(d))
	return out
}

func TestTemplateRoundTrip(t *testing.T) {
	d := New("P-3", "Quiz results", seqIDs(), nil)
	text := Render(d)
	if !strings.HasPrefix(text, "# P-3: Quiz results\n\n<!-- §id=00000000-0000-7000-8000-000000000001 kind=chapter n=1 -->\n## 1. Cél és háttér\n") {
		t.Fatalf("template:\n%s", text)
	}
	got, probs := Parse(text)
	if len(probs) != 0 || len(got.Blocks) != len(Template) || got.Header != d.Header {
		t.Fatalf("parse back: %v %+v", probs, got)
	}
	if Render(got) != text {
		t.Fatal("render is not stable")
	}
	for n := 1; n <= ReadyMaxChapter; n++ {
		if !got.Empty(n) {
			t.Fatalf("chapter %d of the template is not empty", n)
		}
	}
}

func TestParseNumbersAndFind(t *testing.T) {
	ids := seqIDs()
	d := New("P-1", "x", ids, nil)
	d = add(d, 3, Block{ID: ids(), Kind: KindRequirement, Ref: "K1", Text: "**K1.** The system saves the result."})
	d = add(d, 3, Block{ID: ids(), Kind: KindRequirement, Ref: "K2", Text: "**K2.** The system lists results."})
	d = add(d, 6, Block{ID: ids(), Kind: KindAcceptance, Ref: "E1", Text: "- requirement: K1"})
	b, ok := d.Find("§3.2")
	if !ok || b.Ref != "K2" || b.Chapter != 3 {
		t.Fatalf("§3.2: %+v %v", b, ok)
	}
	if b, ok := d.Find("E1"); !ok || b.Number != "6.1" {
		t.Fatalf("E1: %+v", b)
	}
	if d.Empty(3) || !d.Empty(4) {
		t.Fatal("chapter 3 has blocks, chapter 4 has none")
	}
}

func TestParseFindsStructuralProblems(t *testing.T) {
	ids := seqIDs()
	good := Render(New("P-1", "x", ids, nil))
	for name, tc := range map[string]struct {
		text string
		want string
	}{
		"bad id":           {strings.Replace(good, "00000000-0000-7000-8000-000000000004", "nope", 1), CodeBadID},
		"duplicate id":     {strings.Replace(good, "00000000-0000-7000-8000-000000000004", "00000000-0000-7000-8000-000000000003", 1), CodeDuplicateID},
		"unknown kind":     {good + "\n<!-- §id=00000000-0000-7000-8000-000000000099 kind=poem -->\nx\n", CodeBadKind},
		"missing chapter":  {strings.Split(good, "<!-- §id=00000000-0000-7000-8000-000000000011")[0], CodeMissingChap},
		"requirement ref":  {good + "\n<!-- §id=00000000-0000-7000-8000-000000000099 kind=requirement ref=E1 -->\nx\n", CodeBadRef},
		"block before":     {"# P-1: x\n\n<!-- §id=00000000-0000-7000-8000-000000000099 kind=paragraph -->\nx\n\n" + strings.TrimPrefix(good, "# P-1: x\n\n"), CodeOutsideChap},
		"unknown attr":     {strings.Replace(good, "kind=chapter n=1", "kind=chapter n=1 colour=red", 1), CodeSyntax},
		"extra chapter at": {good + "\n<!-- §id=00000000-0000-7000-8000-000000000099 kind=chapter n=11a -->\n## Extra\n", CodeBadChapter},
		"superseded by ?":  {good + "\n<!-- §id=00000000-0000-7000-8000-000000000099 kind=note superseded_by=00000000-0000-7000-8000-000000000777 -->\nx\n", CodeBadMark},
	} {
		_, probs := Parse(tc.text)
		if !slices.Contains(codes(probs), tc.want) {
			t.Errorf("%s: want %s, got %v", name, tc.want, probs)
		}
	}
	// An extra chapter before chapter 9 is fine; a comment in a code fence is text.
	extra := strings.Replace(good, "<!-- §id=00000000-0000-7000-8000-000000000009 kind=chapter n=9 -->",
		"<!-- §id=00000000-0000-7000-8000-000000000099 kind=chapter n=8a -->\n## 8a. Migration plan\n\n<!-- §id=00000000-0000-7000-8000-000000000098 kind=code -->\n```\n<!-- §id=x kind=y -->\n```\n\n<!-- §id=00000000-0000-7000-8000-000000000009 kind=chapter n=9 -->", 1)
	d, probs := Parse(extra)
	if len(probs) != 0 {
		t.Fatalf("extra chapter: %v", probs)
	}
	if b, _ := d.Find("00000000-0000-7000-8000-000000000098"); b.Number != "8a.1" || b.Chapter != 8 || !strings.Contains(b.Text, "kind=y") {
		t.Fatalf("block in the extra chapter: %+v", b)
	}
}

func TestCheckAppendOnly(t *testing.T) {
	ids := seqIDs()
	base := New("P-1", "x", ids, nil)
	k1 := ids()
	base = add(base, 3, Block{ID: k1, Kind: KindRequirement, Ref: "K1", Text: "**K1.** The system saves the result."})
	p1 := ids()
	base = add(base, 4, Block{ID: p1, Kind: KindParagraph, Text: "Use a results table."})

	edit := func(f func(d *Doc)) Doc {
		d := Doc{Header: base.Header, Blocks: slices.Clone(base.Blocks)}
		f(&d)
		out, _ := Parse(Render(d))
		return out
	}
	at := func(d *Doc, id string) *Block {
		for i := range d.Blocks {
			if d.Blocks[i].ID == id {
				return &d.Blocks[i]
			}
		}
		t.Fatalf("no block %s", id)
		return nil
	}
	newP := ids()
	approval := ids()
	for name, tc := range map[string]struct {
		next  Doc
		rules Rules
		want  []string
	}{
		"unchanged":       {base, Rules{}, nil},
		"new block":       {add(base, 4, Block{ID: newP, Kind: KindParagraph, Text: "More."}), Rules{}, nil},
		"appended text":   {edit(func(d *Doc) { at(d, p1).Text += " With an index." }), Rules{}, nil},
		"changed text":    {edit(func(d *Doc) { at(d, p1).Text = "Use a view." }), Rules{}, []string{CodeChanged}},
		"removed":         {edit(func(d *Doc) { d.Blocks = slices.DeleteFunc(d.Blocks, func(b Block) bool { return b.ID == p1 }) }), Rules{}, []string{CodeRemoved}},
		"changed ref":     {edit(func(d *Doc) { at(d, k1).Ref = "K7" }), Rules{}, []string{CodeChanged}},
		"chapter retitle": {edit(func(d *Doc) { d.Blocks[0].Text += "!" }), Rules{}, []string{CodeChanged}},
		"reordered": {edit(func(d *Doc) {
			i, j := slices.IndexFunc(d.Blocks, func(b Block) bool { return b.ID == k1 }), slices.IndexFunc(d.Blocks, func(b Block) bool { return b.ID == p1 })
			d.Blocks[i], d.Blocks[j] = d.Blocks[j], d.Blocks[i]
		}), Rules{}, []string{CodeReordered, CodeReordered, CodeChanged, CodeChanged}},
		"delete in CI": {edit(func(d *Doc) { at(d, p1).Deleted = approval }), Rules{}, nil},
		"delete not approved": {edit(func(d *Doc) { at(d, p1).Deleted = approval }),
			Rules{Approved: map[string][]string{approval: {k1}}}, []string{CodeBadDelete}},
		"delete approved": {edit(func(d *Doc) { at(d, p1).Deleted = approval }),
			Rules{Approved: map[string][]string{approval: {p1}}}, nil},
		"frozen new block in 4":  {add(base, 4, Block{ID: newP, Kind: KindParagraph, Text: "More."}), Rules{Frozen: true}, []string{CodeFrozen}},
		"frozen new block in 10": {add(base, 10, Block{ID: newP, Kind: KindParagraph, Text: "Later."}), Rules{Frozen: true}, nil},
		"frozen supersede without approval": {
			add(edit(func(d *Doc) { at(d, p1).SupersededBy = newP }), 4, Block{ID: newP, Kind: KindParagraph, Text: "Use a view."}),
			Rules{Frozen: true}, []string{CodeNeedsApproval, CodeFrozen}},
		"frozen supersede approved": {
			add(edit(func(d *Doc) { b := at(d, p1); b.SupersededBy, b.Approval = newP, approval }), 4, Block{ID: newP, Kind: KindParagraph, Text: "Use a view."}),
			Rules{Frozen: true, Approvals: map[string]bool{approval: true}}, nil},
		"draft supersede": {
			add(edit(func(d *Doc) { at(d, p1).SupersededBy = newP }), 4, Block{ID: newP, Kind: KindParagraph, Text: "Use a view."}),
			Rules{}, nil},
	} {
		got := codes(Check(base, tc.next, tc.rules))
		slices.Sort(got)
		want := slices.Clone(tc.want)
		slices.Sort(want)
		if !slices.Equal(got, want) && (len(got) != 0 || len(want) != 0) {
			t.Errorf("%s: got %v, want %v", name, got, want)
		}
	}
	// A mark, once set, stays.
	deleted := edit(func(d *Doc) { at(d, p1).Deleted = approval })
	if got := codes(Check(deleted, base, Rules{})); !slices.Equal(got, []string{CodeMarkRemoved}) {
		t.Fatalf("undeleting: %v", got)
	}
}

func FuzzParse(f *testing.F) {
	f.Add(Render(New("P-1", "x", seqIDs(), nil)))
	f.Add("<!-- §id=1 kind=chapter n=1 -->\n```\n<!-- §\n")
	f.Fuzz(func(t *testing.T, s string) {
		d, _ := Parse(s)
		again, _ := Parse(Render(d))
		if len(again.Blocks) != len(d.Blocks) {
			t.Fatalf("render/parse changed the block count: %d -> %d", len(d.Blocks), len(again.Blocks))
		}
		_ = Check(d, again, Rules{})
	})
}

// A template's chapter titles come from chapterTitle (the workspace's
// language); the chapters themselves stay the same.
func TestNewWithChapterTitles(t *testing.T) {
	en := map[int]string{1: "Goal and background", 11: "Acceptance record"}
	d := New("P-1", "x", seqIDs(), func(n int) string { return en[n] })
	text := Render(d)
	for _, want := range []string{"## 1. Goal and background", "## 2. " + Template[1].Title, "## 11. Acceptance record"} {
		if !strings.Contains(text, want) {
			t.Fatalf("missing %q:\n%s", want, text)
		}
	}
	if _, probs := Parse(text); len(probs) > 0 {
		t.Fatalf("problems: %+v", probs)
	}
}

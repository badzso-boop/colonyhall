// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

// Package planfile reads and checks a Focus plan file (docs/27 5.1-5.5, F1a):
// a Markdown file in the project's repository, docs/plans/pNN-<slug>.md, in
// which every block starts with an HTML comment that carries its stable id
// and kind:
//
//	<!-- §id=0193b7c2-8f3e-7a51-9d2c-3f4e5a6b7c8d kind=requirement ref=K1 -->
//	**K1.** The system saves the result when the student finishes the quiz.
//
// A block lasts until the next block comment. Chapter blocks (kind=chapter,
// n=<number>) start the chapters of the template (5.2); the other blocks
// belong to the chapter before them. Check compares two versions of a file
// and lists what the append-only rule (5.3) does not allow. The package uses
// only the standard library: the server, the colony CLI and CI share it.
package planfile

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Block kinds.
const (
	KindChapter     = "chapter"
	KindHeading     = "heading"
	KindParagraph   = "paragraph"
	KindList        = "list"
	KindTable       = "table"
	KindCode        = "code"
	KindRequirement = "requirement"
	KindAcceptance  = "acceptance"
	KindNote        = "note"
)

// Kinds lists every block kind.
var Kinds = []string{KindChapter, KindHeading, KindParagraph, KindList, KindTable, KindCode, KindRequirement, KindAcceptance, KindNote}

// Limits (5.3).
const (
	MaxBlockText = 20000
	MaxBlocks    = 2000
)

// Chapter is one chapter of the template (5.2).
type Chapter struct {
	N     int
	Title string // Hungarian title; a new plan gets the workspace language's (New, systext.PlanChapter)
}

// Template is the fixed chapter list; a plan may add its own chapters before
// chapter 9, but none of these may be missing.
var Template = []Chapter{
	{1, "Cél és háttér"},
	{2, "Projekt(ek) és érintett részek"},
	{3, "Követelmények"},
	{4, "Megoldás"},
	{5, "Nem cél"},
	{6, "Elfogadási feltételek"},
	{7, "Kockázatok és nyitott pontok"},
	{8, "Bontási javaslat"},
	{9, "Kérdések és válaszok"},
	{10, "Kiegészítések"},
	{11, "Átvételi jegyzőkönyv"},
}

// Chapter numbers with a special role.
const (
	ChapterQuestions  = 9  // grows automatically (7.4)
	ChapterAdditions  = 10 // additions after Ready
	ChapterAcceptance = 11 // acceptance record
	// ReadyMinChapter..ReadyMaxChapter must not be empty for Ready (4.1).
	ReadyMaxChapter = 6
)

// Block is one block of a plan file.
type Block struct {
	ID           string
	Kind         string
	Chapter      int    // the template number of the chapter; for an extra chapter the number of the template chapter before it
	ChapterKey   string // n= of the chapter block the block belongs to ("4", or "8a" for an extra chapter)
	Ref          string // K1, E3 for requirements and acceptance criteria
	SupersededBy string // the id of the block that replaces this one
	Deleted      string // the id of the approved delete request
	Approval     string // the id of the approval that allowed a supersede after Ready
	Text         string // the Markdown after the comment, trailing blank lines trimmed
	Line         int    // 1-based line of the block comment
	Number       string // display number, e.g. "4.2"; chapters have "4"
}

// Live reports whether the block is neither deleted nor superseded.
func (b Block) Live() bool { return b.Deleted == "" && b.SupersededBy == "" }

// Doc is a parsed plan file.
type Doc struct {
	Header string // text before the first block (the title line)
	Blocks []Block
}

// Problem is one structural error or one append-only violation.
type Problem struct {
	Block string `json:"block,omitempty"`
	Line  int    `json:"line,omitempty"`
	Code  string `json:"code"`
	Text  string `json:"text"`
}

func (p Problem) String() string {
	loc := ""
	if p.Line > 0 {
		loc = fmt.Sprintf("line %d: ", p.Line)
	}
	if p.Block != "" {
		loc += "block " + p.Block + ": "
	}
	return loc + p.Text
}

// Problem codes.
const (
	CodeSyntax        = "syntax"
	CodeBadID         = "bad_id"
	CodeDuplicateID   = "duplicate_id"
	CodeBadKind       = "bad_kind"
	CodeBadChapter    = "bad_chapter"
	CodeMissingChap   = "missing_chapter"
	CodeOutsideChap   = "outside_chapter"
	CodeTooLong       = "too_long"
	CodeTooMany       = "too_many_blocks"
	CodeBadRef        = "bad_ref"
	CodeBadMark       = "bad_mark"
	CodeRemoved       = "removed"
	CodeChanged       = "changed"
	CodeReordered     = "reordered"
	CodeMarkRemoved   = "mark_removed"
	CodeBadDelete     = "bad_delete"
	CodeFrozen        = "frozen"
	CodeNeedsApproval = "needs_approval"
)

var (
	commentRe = regexp.MustCompile(`^<!--\s*§(.*?)\s*-->\s*$`)
	attrRe    = regexp.MustCompile(`^([a-z_]+)=(\S+)$`)
	idRe      = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
	chapKeyRe = regexp.MustCompile(`^([1-9][0-9]?)([a-z]?)$`)
	refRe     = map[string]*regexp.Regexp{
		KindRequirement: regexp.MustCompile(`^K[1-9][0-9]{0,3}$`),
		KindAcceptance:  regexp.MustCompile(`^E[1-9][0-9]{0,3}$`),
	}
)

// Parse splits a plan file into blocks and checks its structure. It returns
// the blocks it could read even when there are problems.
func Parse(content string) (Doc, []Problem) {
	var doc Doc
	var probs []Problem
	content = strings.ReplaceAll(content, "\r\n", "\n")
	lines := strings.Split(content, "\n")
	var cur *Block
	var body []string
	flush := func() {
		if cur == nil {
			doc.Header = strings.TrimRight(strings.Join(body, "\n"), "\n ")
		} else {
			cur.Text = strings.Trim(strings.Join(body, "\n"), "\n")
			cur.Text = strings.TrimRight(cur.Text, " \t\n")
			doc.Blocks = append(doc.Blocks, *cur)
		}
		body = nil
	}
	inFence := false
	for i, line := range lines {
		if strings.HasPrefix(strings.TrimSpace(line), "```") {
			inFence = !inFence
		}
		m := commentRe.FindStringSubmatch(strings.TrimSpace(line))
		if m == nil || inFence {
			body = append(body, line)
			continue
		}
		flush()
		b, ps := parseComment("§"+m[1], i+1)
		probs = append(probs, ps...)
		cur = &b
	}
	flush()
	probs = append(probs, number(&doc)...)
	return doc, probs
}

func parseComment(s string, line int) (Block, []Problem) {
	b := Block{Line: line}
	var probs []Problem
	bad := func(code, text string) { probs = append(probs, Problem{Line: line, Code: code, Text: text}) }
	for _, f := range strings.Fields(s) {
		f = strings.TrimPrefix(f, "§")
		m := attrRe.FindStringSubmatch(f)
		if m == nil {
			bad(CodeSyntax, fmt.Sprintf("cannot read %q in the block comment", f))
			continue
		}
		switch m[1] {
		case "id":
			b.ID = m[2]
		case "kind":
			b.Kind = m[2]
		case "n":
			b.ChapterKey = m[2]
		case "ref":
			b.Ref = m[2]
		case "superseded_by":
			b.SupersededBy = m[2]
		case "deleted":
			b.Deleted = m[2]
		case "approval":
			b.Approval = m[2]
		default:
			bad(CodeSyntax, fmt.Sprintf("unknown attribute %q", m[1]))
		}
	}
	if !idRe.MatchString(b.ID) {
		bad(CodeBadID, "the block id must be a lowercase UUID (id=…)")
	}
	if !slices.Contains(Kinds, b.Kind) {
		bad(CodeBadKind, fmt.Sprintf("unknown block kind %q", b.Kind))
	}
	for _, v := range []struct{ name, val string }{{"superseded_by", b.SupersededBy}, {"deleted", b.Deleted}, {"approval", b.Approval}} {
		if v.val != "" && !idRe.MatchString(v.val) {
			bad(CodeBadMark, v.name+" must be a lowercase UUID")
		}
	}
	if re, ok := refRe[b.Kind]; ok {
		if !re.MatchString(b.Ref) {
			bad(CodeBadRef, fmt.Sprintf("a %s block needs ref=%s<number>", b.Kind, map[string]string{KindRequirement: "K", KindAcceptance: "E"}[b.Kind]))
		}
	} else if b.Ref != "" {
		bad(CodeBadRef, "only requirement and acceptance blocks have a ref")
	}
	if b.Kind == KindChapter {
		if !chapKeyRe.MatchString(b.ChapterKey) {
			bad(CodeBadChapter, "a chapter block needs n=<number> (template) or n=<number><letter> (an extra chapter)")
		}
	} else if b.ChapterKey != "" {
		bad(CodeBadChapter, "only chapter blocks have n=")
	}
	return b, probs
}

// number assigns chapters and display numbers and checks the chapter order.
func number(doc *Doc) []Problem {
	var probs []Problem
	seen := map[string]int{}
	refs := map[string]string{}
	chapter, key, idx := 0, "", 0
	nextTemplate := 1
	if len(doc.Blocks) > MaxBlocks {
		probs = append(probs, Problem{Code: CodeTooMany, Text: fmt.Sprintf("a plan has at most %d blocks", MaxBlocks)})
	}
	for i := range doc.Blocks {
		b := &doc.Blocks[i]
		if b.ID != "" {
			if prev, dup := seen[b.ID]; dup {
				probs = append(probs, Problem{Block: b.ID, Line: b.Line, Code: CodeDuplicateID, Text: fmt.Sprintf("the id is already used on line %d", prev)})
			}
			seen[b.ID] = b.Line
		}
		if len([]rune(b.Text)) > MaxBlockText {
			probs = append(probs, Problem{Block: b.ID, Line: b.Line, Code: CodeTooLong, Text: fmt.Sprintf("a block has at most %d characters", MaxBlockText)})
		}
		if b.Ref != "" {
			if other, dup := refs[b.Ref]; dup && b.Live() {
				probs = append(probs, Problem{Block: b.ID, Line: b.Line, Code: CodeBadRef, Text: b.Ref + " is already used by block " + other})
			} else if b.Live() {
				refs[b.Ref] = b.ID
			}
		}
		if b.Kind == KindChapter {
			m := chapKeyRe.FindStringSubmatch(b.ChapterKey)
			if m != nil {
				n, _ := strconv.Atoi(m[1])
				switch {
				case m[2] == "" && n == nextTemplate:
					nextTemplate++
					chapter = n
				case m[2] == "" && n <= len(Template):
					probs = append(probs, Problem{Block: b.ID, Line: b.Line, Code: CodeBadChapter, Text: fmt.Sprintf("chapter %d is out of order (expected chapter %d)", n, nextTemplate)})
					chapter = n
				case m[2] == "":
					probs = append(probs, Problem{Block: b.ID, Line: b.Line, Code: CodeBadChapter, Text: fmt.Sprintf("the template has %d chapters; an extra chapter is n=<number><letter>", len(Template))})
				case n != chapter || n >= ChapterQuestions:
					probs = append(probs, Problem{Block: b.ID, Line: b.Line, Code: CodeBadChapter, Text: fmt.Sprintf("an extra chapter %s must follow chapter %d and come before chapter %d", b.ChapterKey, n, ChapterQuestions)})
				}
			}
			key, idx = b.ChapterKey, 0
			b.Chapter, b.Number = chapter, key
			continue
		}
		if key == "" {
			probs = append(probs, Problem{Block: b.ID, Line: b.Line, Code: CodeOutsideChap, Text: "a block must come after a chapter block"})
		}
		idx++
		b.Chapter, b.ChapterKey, b.Number = chapter, key, key+"."+strconv.Itoa(idx)
	}
	for _, c := range Template[nextTemplate-1:] {
		probs = append(probs, Problem{Code: CodeMissingChap, Text: fmt.Sprintf("chapter %d is missing", c.N)})
	}
	for i := range doc.Blocks {
		b := doc.Blocks[i]
		if b.SupersededBy != "" {
			if _, ok := seen[b.SupersededBy]; !ok || b.SupersededBy == b.ID {
				probs = append(probs, Problem{Block: b.ID, Line: b.Line, Code: CodeBadMark, Text: "superseded_by must name another block of the plan"})
			}
		}
	}
	return probs
}

// Rules are the server-side facts Check needs. The CI check runs without
// them: it cannot know the approvals and the plan state.
type Rules struct {
	// Frozen: the plan is Ready (5.5): new blocks only in chapters 9-11,
	// a supersede in chapters 1-8 needs an approval.
	Frozen bool
	// Approved, when not nil, maps an approved delete request id to the
	// block ids it covers; a deleted= mark must name one of them. When nil
	// (CI) any well-formed id is accepted.
	Approved map[string][]string
	// Approvals, when not nil, lists the approved supersede ids; an
	// approval= mark must name one of them. When nil any id is accepted.
	Approvals map[string]bool
}

// Check lists what changed from prev to next against the append-only rule
// (5.3-5.5): every earlier block is still there, in the same order, with the
// same kind, ref and chapter, its text unchanged or only extended at the end;
// marks are only added, never removed; a delete needs an approved request.
// next's own structural problems are not repeated here; call Parse for them.
func Check(prev, next Doc, r Rules) []Problem {
	var probs []Problem
	at := map[string]int{}
	for i, b := range next.Blocks {
		at[b.ID] = i
	}
	last := -1
	for _, p := range prev.Blocks {
		i, ok := at[p.ID]
		if !ok {
			probs = append(probs, Problem{Block: p.ID, Code: CodeRemoved, Text: fmt.Sprintf("block %s (§%s) was removed; ask for a delete instead", p.ID, p.Number)})
			continue
		}
		n := next.Blocks[i]
		bad := func(code, text string) {
			probs = append(probs, Problem{Block: p.ID, Line: n.Line, Code: code, Text: text})
		}
		if i < last {
			bad(CodeReordered, "blocks must stay in their order")
		}
		last = max(last, i)
		if n.Kind != p.Kind || n.Ref != p.Ref || n.ChapterKey != p.ChapterKey {
			bad(CodeChanged, "the kind, ref or chapter of a block cannot change")
		}
		switch {
		case n.Text == p.Text:
		case p.Kind != KindChapter && strings.HasPrefix(n.Text, p.Text):
		default:
			bad(CodeChanged, "the text of a block can only be extended at its end; supersede it with a new block instead")
		}
		for _, m := range []struct{ name, before, after string }{
			{"superseded_by", p.SupersededBy, n.SupersededBy},
			{"deleted", p.Deleted, n.Deleted},
			{"approval", p.Approval, n.Approval},
		} {
			if m.before != "" && m.after != m.before {
				bad(CodeMarkRemoved, m.name+" cannot be removed or changed")
			}
		}
		if p.Deleted == "" && n.Deleted != "" && r.Approved != nil && !slices.Contains(r.Approved[n.Deleted], n.ID) {
			bad(CodeBadDelete, "deleted= must name an approved delete request that lists this block")
		}
		if p.SupersededBy == "" && n.SupersededBy != "" && r.Frozen && n.Chapter < ChapterQuestions {
			switch {
			case n.Approval == "":
				bad(CodeNeedsApproval, "after Ready a block of chapters 1-8 can be superseded only with an approval (approval=…)")
			case r.Approvals != nil && !r.Approvals[n.Approval]:
				bad(CodeNeedsApproval, "approval= must name an approved supersede")
			}
		}
	}
	if r.Frozen {
		old := map[string]bool{}
		for _, p := range prev.Blocks {
			old[p.ID] = true
		}
		replaced := map[string]bool{}
		for _, b := range next.Blocks {
			if b.SupersededBy != "" && b.Approval != "" {
				replaced[b.SupersededBy] = true
			}
		}
		for _, b := range next.Blocks {
			if !old[b.ID] && b.Chapter < ChapterQuestions && !replaced[b.ID] {
				probs = append(probs, Problem{Block: b.ID, Line: b.Line, Code: CodeFrozen, Text: fmt.Sprintf("after Ready new blocks go only to chapters %d-%d", ChapterQuestions, ChapterAcceptance)})
			}
		}
	}
	return probs
}

// Empty reports whether chapter n has no live block (Ready needs chapters
// 1-6 filled, 4.1).
func (d Doc) Empty(n int) bool {
	for _, b := range d.Blocks {
		if b.Chapter == n && b.Kind != KindChapter && b.Live() && strings.TrimSpace(b.Text) != "" {
			return false
		}
	}
	return true
}

// Find returns the block with the given id or display number ("4.2", "§4.2").
func (d Doc) Find(ref string) (Block, bool) {
	ref = strings.TrimPrefix(strings.TrimSpace(ref), "§")
	for _, b := range d.Blocks {
		if b.ID == ref || b.Number == ref || (b.Ref != "" && b.Ref == ref && b.Live()) {
			return b, true
		}
	}
	return Block{}, false
}

// Comment renders the block comment of b.
func Comment(b Block) string {
	var sb strings.Builder
	sb.WriteString("<!-- §id=" + b.ID + " kind=" + b.Kind)
	for _, a := range []struct{ k, v string }{{"n", b.ChapterKey}, {"ref", b.Ref}, {"superseded_by", b.SupersededBy}, {"deleted", b.Deleted}, {"approval", b.Approval}} {
		if a.v != "" && (a.k != "n" || b.Kind == KindChapter) {
			sb.WriteString(" " + a.k + "=" + a.v)
		}
	}
	sb.WriteString(" -->")
	return sb.String()
}

// Render writes the document back as a plan file; Parse(Render(d)) gives the
// same blocks, and the same document always gives the same bytes.
func Render(d Doc) string {
	var sb strings.Builder
	if d.Header != "" {
		sb.WriteString(d.Header + "\n\n")
	}
	for i, b := range d.Blocks {
		if i > 0 {
			sb.WriteString("\n")
		}
		sb.WriteString(Comment(b) + "\n")
		if b.Text != "" {
			sb.WriteString(b.Text + "\n")
		}
	}
	return sb.String()
}

// New returns the template of a new plan: the title line and the eleven
// chapter blocks, with ids from newID. chapterTitle gives a chapter's title
// in the workspace's language (a chapter is identified by its n= number, so
// its title is free text); nil or "" keeps the Hungarian Template title.
func New(number, title string, newID func() string, chapterTitle func(n int) string) Doc {
	d := Doc{Header: "# " + number + ": " + strings.TrimSpace(title)}
	for _, c := range Template {
		n := strconv.Itoa(c.N)
		t := c.Title
		if chapterTitle != nil {
			if s := chapterTitle(c.N); s != "" {
				t = s
			}
		}
		d.Blocks = append(d.Blocks, Block{ID: newID(), Kind: KindChapter, ChapterKey: n, Chapter: c.N, Number: n, Text: "## " + n + ". " + t})
	}
	return d
}

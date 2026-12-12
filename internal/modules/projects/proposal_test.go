// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package projects

import (
	"errors"
	"strings"
	"testing"
)

func keys(secs []Section) string {
	out := make([]string, len(secs))
	for i, s := range secs {
		out[i] = s.Key
	}
	return strings.Join(out, ",")
}

func TestProposalApply(t *testing.T) {
	cur := []Section{{Key: "naming", Title: "Naming", Body: "a"}, {Key: "custom", Title: "Custom", Body: "b"}, {Key: "git", Title: "Git", Body: "c"}}
	cases := []struct {
		name string
		p    Proposal
		want string
	}{
		{"replace in place", Proposal{Key: "custom", Title: "Custom", Body: "new"}, "naming,custom,git"},
		{"remove", Proposal{Key: "naming", Remove: true}, "custom,git"},
		{"a recommended section before the next recommended one", Proposal{Key: "testing", Title: "T", Body: "x"}, "naming,custom,testing,git"},
		{"the first recommended section first", Proposal{Key: "architecture", Title: "A", Body: "x"}, "architecture,naming,custom,git"},
		{"the last recommended section at the end", Proposal{Key: "documentation", Title: "D", Body: "x"}, "naming,custom,git,documentation"},
		{"a custom section at the end", Proposal{Key: "zeta", Title: "Z", Body: "x"}, "naming,custom,git,zeta"},
	}
	for _, c := range cases {
		got := c.p.Apply(cur)
		if keys(got) != c.want {
			t.Errorf("%s: %s, want %s", c.name, keys(got), c.want)
		}
	}
	if keys(cur) != "naming,custom,git" || cur[1].Body != "b" {
		t.Fatalf("Apply changed its input: %+v", cur)
	}
}

func TestProposalMatchesBase(t *testing.T) {
	cur := []Section{{Key: "git", Title: "Git", Body: "c"}}
	if !(Proposal{Key: "git", BaseTitle: "Git", BaseBody: "c"}).matchesBase(cur) {
		t.Error("an unchanged section must match")
	}
	if (Proposal{Key: "git", BaseTitle: "Git", BaseBody: "old"}).matchesBase(cur) {
		t.Error("a changed body must not match")
	}
	if (Proposal{Key: "git"}).matchesBase(cur) {
		t.Error("a new section that appeared meanwhile must not match")
	}
	if !(Proposal{Key: "naming"}).matchesBase(cur) {
		t.Error("a still missing section must match")
	}
	if (Proposal{Key: "naming", BaseTitle: "Naming", BaseBody: "x"}).matchesBase(cur) {
		t.Error("a section removed meanwhile must not match")
	}
}

func TestCleanProposal(t *testing.T) {
	in, err := cleanProposal(ProposalInput{Key: " testing ", Body: "x \n", Sources: []string{" CLAUDE.md", "CLAUDE.md"}})
	if err != nil || in.Key != "testing" || in.Body != "x" || in.Kind != ProposalEdit || len(in.Sources) != 1 {
		t.Fatalf("cleanProposal: %+v %v", in, err)
	}
	if in, err = cleanProposal(ProposalInput{Key: "git", Title: "t", Body: "b", Remove: true}); err != nil || in.Title != "" || in.Body != "" {
		t.Fatalf("a removal drops the text: %+v %v", in, err)
	}
	for name, bad := range map[string]ProposalInput{
		"bad key":      {Key: "Bad", Body: "x"},
		"empty body":   {Key: "git", Body: "  "},
		"bad kind":     {Key: "git", Body: "x", Kind: "other"},
		"long summary": {Key: "git", Body: "x", Summary: strings.Repeat("s", MaxSummary+1)},
		"empty source": {Key: "git", Body: "x", Sources: []string{" "}},
	} {
		if _, err := cleanProposal(bad); !errors.Is(err, ErrProposalBad) {
			t.Errorf("%s: %v, want ErrProposalBad", name, err)
		}
	}
}

func TestAcceptedNote(t *testing.T) {
	if got := acceptedNote(Proposal{Key: "git", Summary: "why"}, ""); got != "Proposal: why" {
		t.Errorf("summary note: %q", got)
	}
	if got := acceptedNote(Proposal{Key: "git"}, ""); got != "Proposal: git" {
		t.Errorf("key note: %q", got)
	}
	if got := acceptedNote(Proposal{Key: "git", Summary: "why"}, " mine "); got != "mine" {
		t.Errorf("own note: %q", got)
	}
	if got := acceptedNote(Proposal{Summary: strings.Repeat("é", MaxSummary)}, ""); len([]rune(got)) != MaxNote {
		t.Errorf("a long note is cut to %d runes: %d", MaxNote, len([]rune(got)))
	}
}

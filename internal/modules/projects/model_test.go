// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package projects

import (
	"errors"
	"strings"
	"testing"
)

func TestSelectSections(t *testing.T) {
	v := RulesVersion{Sections: []Section{
		{Key: "migrations", Title: "Database migrations", Body: "a"},
		{Key: "testing", Title: "Writing tests", Body: "b"},
		{Key: "git", Title: "Git", Body: "c"},
	}}
	if got := v.Select(nil); len(got) != 3 {
		t.Fatalf("no keys: all sections, got %d", len(got))
	}
	got := v.Select([]string{" GIT ", "writing tests"})
	if len(got) != 2 || got[0].Key != "testing" || got[1].Key != "git" {
		t.Fatalf("by key or title, in document order: %+v", got)
	}
	if got := v.Select([]string{"nope"}); len(got) != 0 {
		t.Fatalf("an unknown key: %+v", got)
	}
}

func TestCleanSections(t *testing.T) {
	ok := []Section{{Key: "migrations", Title: " Migrations ", Body: "goose\n\n"}, {Key: "empty", Title: "Empty"}}
	got, err := cleanSections(ok)
	if err != nil || got[0].Title != "Migrations" || got[0].Body != "goose" {
		t.Fatalf("trimmed: %+v %v", got, err)
	}
	for name, tc := range map[string]struct {
		in   []Section
		want error
	}{
		"no body":       {[]Section{{Key: "a", Title: "A", Body: "  "}}, ErrRulesEmpty},
		"bad key":       {[]Section{{Key: "Bad Key", Title: "A", Body: "x"}}, ErrSectionInvalid},
		"no title":      {[]Section{{Key: "a", Body: "x"}}, ErrSectionInvalid},
		"duplicate key": {[]Section{{Key: "a", Title: "A", Body: "x"}, {Key: "a", Title: "B", Body: "y"}}, ErrSectionDuplicate},
		"too long":      {[]Section{{Key: "a", Title: "A", Body: strings.Repeat("x", MaxSectionBody+1)}}, ErrSectionInvalid},
	} {
		if _, err := cleanSections(tc.in); !errors.Is(err, tc.want) {
			t.Errorf("%s: %v, want %v", name, err, tc.want)
		}
	}
}

func TestValidName(t *testing.T) {
	for name, want := range map[string]bool{"quiz-app": true, "a": true, "0x": true, "-a": false, "Quiz": false, "a_b": false, "": false,
		strings.Repeat("a", 63): true, strings.Repeat("a", 64): false} {
		if ValidName(name) != want {
			t.Errorf("ValidName(%q) = %v", name, !want)
		}
	}
}

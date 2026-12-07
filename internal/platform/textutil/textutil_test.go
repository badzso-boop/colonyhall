// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package textutil

import "testing"

func TestClip(t *testing.T) {
	for _, tc := range []struct {
		s    string
		n    int
		want string
	}{
		{"", 3, ""},
		{"abc", 3, "abc"},
		{"abcd", 3, "abc…"},
		{"árvíztűrő", 4, "árví…"}, // runes, not bytes
		{"ab", 0, "…"},
	} {
		if got := Clip(tc.s, tc.n); got != tc.want {
			t.Errorf("Clip(%q, %d) = %q, want %q", tc.s, tc.n, got, tc.want)
		}
	}
}

func TestFit(t *testing.T) {
	for _, tc := range []struct {
		s    string
		n    int
		want string
	}{
		{"abc", 3, "abc"},
		{"abcd", 3, "ab…"},
		{"árvíztűrő", 4, "árv…"},
		{"ab", 1, "…"},
		{"ab", 0, "…"},
	} {
		if got := Fit(tc.s, tc.n); got != tc.want {
			t.Errorf("Fit(%q, %d) = %q, want %q", tc.s, tc.n, got, tc.want)
		}
	}
}

func TestClipWithoutTail(t *testing.T) {
	if got := ClipWith("abcd", 2, ClipOptions{}); got != "ab" {
		t.Errorf("ClipWith(abcd, 2) = %q, want ab", got)
	}
	if got := ClipWith("ab", -1, ClipOptions{}); got != "" {
		t.Errorf("ClipWith(ab, -1) = %q, want empty", got)
	}
}

func TestOneLine(t *testing.T) {
	if got := OneLine("  a\n\tb  c "); got != "a b c" {
		t.Errorf("OneLine = %q", got)
	}
}

func TestEmptyAsNull(t *testing.T) {
	if EmptyAsNull("") != nil {
		t.Error("EmptyAsNull(\"\") is not nil")
	}
	if p := EmptyAsNull("x"); p == nil || *p != "x" {
		t.Error("EmptyAsNull(x) lost the value")
	}
}

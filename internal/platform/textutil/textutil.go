// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

// Package textutil holds small text helpers shared by the modules and the
// guard. A helper that more than one package needs lives here once instead
// of being copied (internal/RULES.md, BE-08).
package textutil

import (
	"strings"
	"unicode/utf8"
)

// ClipOptions tells ClipWith what to do when it cuts.
type ClipOptions struct {
	// Tail is appended when s was cut (for example "…"); empty cuts silently.
	Tail string
	// Fit counts the tail toward n, so the result never exceeds n runes.
	// Without it the result is n runes plus the tail.
	Fit bool
}

// ClipWith shortens s to n runes when it is longer, counting runes, not
// bytes. A string of at most n runes comes back unchanged.
func ClipWith(s string, n int, o ClipOptions) string {
	if n < 0 {
		n = 0
	}
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	keep := n
	if o.Fit {
		keep = max(n-utf8.RuneCountInString(o.Tail), 0)
	}
	return string([]rune(s)[:keep]) + o.Tail
}

// Clip keeps the first n runes of s and adds an ellipsis when it cut
// anything; a string of at most n runes comes back unchanged.
func Clip(s string, n int) string { return ClipWith(s, n, ClipOptions{Tail: "…"}) }

// Truncate keeps the first n runes of s without marking the cut.
func Truncate(s string, n int) string { return ClipWith(s, n, ClipOptions{}) }

// Fit is Clip with the ellipsis counted in n: the result is at most n runes.
func Fit(s string, n int) string { return ClipWith(s, n, ClipOptions{Tail: "…", Fit: true}) }

// OneLine collapses every run of whitespace (newlines included) into one
// space and trims the ends.
func OneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

// EmptyAsNull returns nil for the empty string and a pointer to s
// otherwise: the form of a nullable text column (like ids.NilAsNull).
func EmptyAsNull(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

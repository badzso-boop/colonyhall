// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package guard

import "testing"

func TestLanguage(t *testing.T) {
	var nilLang *Language
	if got := nilLang.Get(); got != "hu" {
		t.Fatalf("nil language: %q", got)
	}
	l := &Language{}
	if got := l.Get(); got != "hu" {
		t.Fatalf("unset language: %q", got)
	}
	l.Set("en")
	if got := l.Get(); got != "en" {
		t.Fatalf("set en: %q", got)
	}
	l.Set("") // an older server sends none
	if got := l.Get(); got != "hu" {
		t.Fatalf("older server: %q", got)
	}
}

// The adapters' fixed step labels follow the workspace language; other
// labels (tool calls, file paths) pass through.
func TestLocalizeStep(t *testing.T) {
	for _, tc := range []struct{ lang, in, want string }{
		{"en", labelThinking, "Thinking…"},
		{"en", labelAnswering, "Answering…"},
		{"hu", labelAnswering, "Válaszol…"},
		{"en", "Read main.go", "Read main.go"},
	} {
		if got := localizeStep(tc.lang, Step{Kind: StepKindAnswer, Label: tc.in}).Label; got != tc.want {
			t.Errorf("localizeStep(%s, %q) = %q, want %q", tc.lang, tc.in, got, tc.want)
		}
	}
}

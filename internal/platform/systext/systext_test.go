// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package systext

import (
	"strings"
	"testing"
	"time"
)

// Every key has a text in every language, with the same format verbs.
func TestCatalogComplete(t *testing.T) {
	for key, hu := range catalog[HU] {
		for _, lang := range Languages {
			text, ok := catalog[lang][key]
			if !ok || text == "" {
				t.Errorf("%s: no %s text", key, lang)
				continue
			}
			if verbs(text) != verbs(hu) {
				t.Errorf("%s: %s verbs %q differ from hu %q", key, lang, verbs(text), verbs(hu))
			}
		}
	}
	if len(catalog[EN]) != len(catalog[HU]) {
		t.Errorf("en has %d texts, hu %d", len(catalog[EN]), len(catalog[HU]))
	}
}

func verbs(s string) string {
	var b strings.Builder
	for i := 0; i < len(s)-1; i++ {
		if s[i] == '%' {
			b.WriteByte(s[i+1])
			i++
		}
	}
	return b.String()
}

func TestT(t *testing.T) {
	if got := T(EN, MembersAdded, "norbi", "@tom, @pete"); got != "➕ @norbi added @tom, @pete" {
		t.Errorf("en: %q", got)
	}
	if got := T(HU, MembersAdded, "norbi", "@tom"); got != "➕ @norbi hozzáadta: @tom" {
		t.Errorf("hu: %q", got)
	}
	// Unknown or empty language: the default (Hungarian, the existing behaviour).
	if got := T("", DelegationExpired); got != "lejárt" {
		t.Errorf("empty: %q", got)
	}
	if got := T("de", DelegationExpired); got != "lejárt" {
		t.Errorf("unknown: %q", got)
	}
	if got := Weekday(EN, time.Friday); got != "on Friday" {
		t.Errorf("weekday: %q", got)
	}
}

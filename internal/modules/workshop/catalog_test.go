// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package workshop

import (
	"net/url"
	"testing"
)

func TestCatalogValid(t *testing.T) {
	entries := Catalog()
	if len(entries) < 5 {
		t.Fatalf("expected at least 5 catalog entries, got %d", len(entries))
	}
	seen := map[string]bool{}
	for _, e := range entries {
		if !ValidSlug(e.ID) {
			t.Errorf("catalog entry %q: invalid slug id", e.ID)
		}
		if seen[e.ID] {
			t.Errorf("duplicate catalog id %q", e.ID)
		}
		seen[e.ID] = true
		if e.Title == "" || e.DescriptionKey == "" {
			t.Errorf("catalog entry %q: missing title or description_key", e.ID)
		}
		if err := checkBaseURL(e.URL); err != nil {
			t.Errorf("catalog entry %q: invalid URL %q: %v", e.ID, e.URL, err)
		}
		u, err := url.Parse(e.URL)
		if err != nil || u.Scheme != "https" || u.Host == "" {
			t.Errorf("catalog entry %q: URL must be https with host, got %q", e.ID, e.URL)
		}
		if !validAuth(e.Auth) {
			t.Errorf("catalog entry %q: invalid auth %q", e.ID, e.Auth)
		}
		du, err := url.Parse(e.DocsURL)
		if err != nil || du.Scheme != "https" || du.Host == "" {
			t.Errorf("catalog entry %q: invalid docs URL %q", e.ID, e.DocsURL)
		}
	}
}

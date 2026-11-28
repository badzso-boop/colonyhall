// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package mcptools

import (
	"testing"
)

func TestIsTextMime(t *testing.T) {
	tests := []struct {
		mime string
		want bool
	}{
		{"text/plain", true},
		{"text/markdown", true},
		{"text/csv", true},
		{"application/json", true},
		{"application/xml", true},
		{"application/yaml", true},
		{"application/octet-stream", false},
		{"image/png", false},
		{"image/jpeg", false},
		{"application/pdf", false},
	}

	for _, tt := range tests {
		if got := isTextMime(tt.mime); got != tt.want {
			t.Errorf("isTextMime(%q) = %v, want %v", tt.mime, got, tt.want)
		}
	}
}

func TestViewableImageMime(t *testing.T) {
	tests := []struct {
		mime   string
		want   string
		wantOK bool
	}{
		{"image/png", "image/png", true},
		{"image/jpeg", "image/jpeg", true},
		{"image/gif", "image/gif", true},
		{"image/webp", "image/webp", true},
		{"IMAGE/PNG", "image/png", true},
		{" image/jpeg; q=1", "image/jpeg", true},
		{"image/svg+xml", "", false},
		{"image/bmp", "", false},
		{"image/x-icon", "", false},
		{"image/tiff", "", false},
		{"image/heic", "", false},
		{"text/plain", "", false},
		{"application/pdf", "", false},
	}

	for _, tt := range tests {
		got, ok := viewableImageMime(tt.mime)
		if got != tt.want || ok != tt.wantOK {
			t.Errorf("viewableImageMime(%q) = (%q, %v), want (%q, %v)", tt.mime, got, ok, tt.want, tt.wantOK)
		}
	}
}

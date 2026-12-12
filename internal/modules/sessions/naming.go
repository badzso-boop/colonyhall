// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package sessions

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

// DefaultVerbs are the built-in allowed leading verbs for session names (§19.3).
var DefaultVerbs = []string{
	"plan", "add", "fix", "refactor", "test", "review",
	"deploy", "investigate", "docs", "chore", "migrate", "remove",
}

var (
	segmentRe = regexp.MustCompile(`^[a-z0-9]+$`)
	digitsRe  = regexp.MustCompile(`^[0-9]+$`)
)

// HardGenericWords are always rejected anywhere in a session name.
var hardGenericWords = map[string]bool{
	"stuff":  true,
	"misc":   true,
	"things": true,
}

// SoftGenericWords are rejected when they are the only object words.
var softGenericWords = map[string]bool{
	"stuff":   true,
	"misc":    true,
	"things":  true,
	"task":    true,
	"work":    true,
	"update":  true,
	"changes": true,
}

// ValidateName validates a user- or agent-supplied session name against §19.3.
// extraVerbs comes from agentrules; projectSlugs can list known project slugs to
// catch "<verb>-<project>" with nothing else.
func ValidateName(name string, extraVerbs, projectSlugs []string) error {
	trimmed := strings.TrimSpace(name)
	if trimmed != name || trimmed == "" {
		return &ValidationError{
			Code:        "invalid_name",
			Err:         ErrInvalidName,
			Message:     "session name must be lowercase kebab-case without spaces",
			Suggestions: SuggestValidNames(trimmed, extraVerbs),
		}
	}
	if utf8.RuneCountInString(name) > MaxNameLen {
		return &ValidationError{
			Code:        "invalid_name",
			Err:         ErrInvalidName,
			Message:     fmt.Sprintf("session name must be at most %d characters", MaxNameLen),
			Suggestions: SuggestValidNames(name, extraVerbs),
		}
	}

	parts := strings.Split(name, "-")
	if len(parts) < 3 || len(parts) > 8 {
		return &ValidationError{
			Code:        "invalid_name",
			Err:         ErrInvalidName,
			Message:     "session name must have 3 to 8 hyphen-separated words (<verb>-<object>[-<context>])",
			Suggestions: SuggestValidNames(name, extraVerbs),
		}
	}

	allowedVerbs := make(map[string]bool, len(DefaultVerbs)+len(extraVerbs))
	for _, v := range DefaultVerbs {
		allowedVerbs[v] = true
	}
	for _, v := range extraVerbs {
		v = strings.ToLower(strings.TrimSpace(v))
		if v != "" && segmentRe.MatchString(v) {
			allowedVerbs[v] = true
		}
	}

	if !allowedVerbs[parts[0]] {
		return &ValidationError{
			Code:        "invalid_name",
			Err:         ErrInvalidName,
			Message:     fmt.Sprintf("session name must start with an allowed verb (%s)", strings.Join(DefaultVerbs, ", ")),
			Suggestions: SuggestValidNames(name, extraVerbs),
		}
	}

	for _, seg := range parts {
		if !segmentRe.MatchString(seg) {
			return &ValidationError{
				Code:        "invalid_name",
				Err:         ErrInvalidName,
				Message:     "session name segments must contain only lowercase ASCII letters and digits",
				Suggestions: SuggestValidNames(name, extraVerbs),
			}
		}
	}

	// Deny list rule 1: trailing pure number (e.g. auth-fix-3, task-2).
	if digitsRe.MatchString(parts[len(parts)-1]) {
		return &ValidationError{
			Code:        "invalid_name",
			Err:         ErrInvalidName,
			Message:     "session name must not end with a bare number",
			Suggestions: SuggestValidNames(name, extraVerbs),
		}
	}

	// Deny list rule 2: generic objects.
	obj := parts[1:]
	allSoftGeneric := true
	for _, seg := range obj {
		if hardGenericWords[seg] {
			return &ValidationError{
				Code:        "invalid_name",
				Err:         ErrInvalidName,
				Message:     fmt.Sprintf("session name must not use generic placeholder word %q", seg),
				Suggestions: SuggestValidNames(name, extraVerbs),
			}
		}
		if !softGenericWords[seg] {
			allSoftGeneric = false
		}
	}
	if allSoftGeneric {
		return &ValidationError{
			Code:        "invalid_name",
			Err:         ErrInvalidName,
			Message:     "session name object is too generic; name the concrete component or feature",
			Suggestions: SuggestValidNames(name, extraVerbs),
		}
	}

	// Deny list rule 3: repeated words.
	seen := make(map[string]bool, len(parts))
	for _, seg := range parts {
		if seen[seg] {
			return &ValidationError{
				Code:        "invalid_name",
				Err:         ErrInvalidName,
				Message:     fmt.Sprintf("session name repeats word %q", seg),
				Suggestions: SuggestValidNames(name, extraVerbs),
			}
		}
		seen[seg] = true
	}

	// Deny list rule 4: nothing besides a project name.
	objJoined := strings.Join(obj, "-")
	for _, p := range projectSlugs {
		if p != "" && strings.EqualFold(objJoined, p) {
			return &ValidationError{
				Code:        "invalid_name",
				Err:         ErrInvalidName,
				Message:     "session name must describe what changes, not just the project name",
				Suggestions: SuggestValidNames(name, extraVerbs),
			}
		}
	}

	return nil
}

// SuggestValidNames produces 3 valid candidate session names based on raw input.
func SuggestValidNames(raw string, extraVerbs []string) []string {
	cleaned := strings.ToLower(strings.TrimSpace(raw))
	cleaned = strings.NewReplacer("_", "-", " ", "-", "/", "-", ".", "-").Replace(cleaned)
	var words []string
	for _, w := range strings.Split(cleaned, "-") {
		var b strings.Builder
		for _, r := range w {
			if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
				b.WriteRune(r)
			}
		}
		seg := b.String()
		if len(seg) > 16 {
			seg = seg[:16]
		}
		if seg != "" && !hardGenericWords[seg] && !slices.Contains(words, seg) {
			words = append(words, seg)
		}
	}

	// Drop trailing digits from words.
	for len(words) > 0 && digitsRe.MatchString(words[len(words)-1]) {
		words = words[:len(words)-1]
	}

	verb := "fix"
	if len(words) > 0 && (slices.Contains(DefaultVerbs, words[0]) || slices.Contains(extraVerbs, words[0])) {
		verb = words[0]
		words = words[1:]
	}
	// Strip remaining generic-only words if concrete ones exist, or fall back.
	var concrete []string
	for _, w := range words {
		if !softGenericWords[w] {
			concrete = append(concrete, w)
		}
	}
	if len(concrete) == 0 {
		concrete = []string{"session", "workflow"}
	} else if len(concrete) == 1 {
		concrete = append(concrete, "flow")
	}
	if len(concrete) > 6 {
		concrete = concrete[:6]
	}

	base := verb + "-" + strings.Join(concrete, "-")
	cands := []string{
		clipName(base),
		clipName(base + "-api"),
		clipName("add-" + strings.Join(concrete, "-") + "-flow"),
	}
	if verb != "fix" {
		cands[2] = clipName("fix-" + strings.Join(concrete, "-"))
	}
	// Deduplicate while preserving 3 distinct entries.
	out := make([]string, 0, 3)
	for _, c := range cands {
		if !slices.Contains(out, c) {
			out = append(out, c)
		}
	}
	for _, suffix := range []string{"-backend", "-ui", "-core"} {
		if len(out) >= 3 {
			break
		}
		alt := clipName(base + suffix)
		if !slices.Contains(out, alt) {
			out = append(out, alt)
		}
	}
	return out
}

// SuggestUniqueNames returns distinguishing alternatives when name is taken (§19.3).
// Never appends "-2".
func SuggestUniqueNames(name string, workRef string, isTaken func(string) bool) []string {
	suffixes := []string{"staging", "api", "core", "v2", "fix", "web"}
	if workRef != "" {
		refSlug := strings.ToLower(strings.NewReplacer("/", "-", "#", "", " ", "-").Replace(workRef))
		suffixes = append([]string{refSlug}, suffixes...)
	}
	var out []string
	for _, s := range suffixes {
		if s == "" || digitsRe.MatchString(s) {
			continue
		}
		cand := clipName(name + "-" + s)
		if len(strings.Split(cand, "-")) > 8 {
			// Replace last segment if already at 8 segments.
			parts := strings.Split(name, "-")
			parts[len(parts)-1] = s
			cand = clipName(strings.Join(parts, "-"))
		}
		if cand != name && !slices.Contains(out, cand) && (isTaken == nil || !isTaken(cand)) {
			out = append(out, cand)
			if len(out) == 3 {
				break
			}
		}
	}
	return out
}

func clipName(s string) string {
	for len(s) > MaxNameLen {
		idx := strings.LastIndex(s, "-")
		if idx <= 0 {
			return s[:MaxNameLen]
		}
		s = s[:idx]
	}
	return s
}

// UntitledName generates a temporary name "untitled-YYYY-MM-DD" (or with a short suffix on collision).
func UntitledName(now time.Time, shortID string, isTaken func(string) bool) string {
	base := "untitled-" + now.UTC().Format("2006-01-02")
	if isTaken == nil || !isTaken(base) {
		return base
	}
	if shortID != "" {
		cand := base + "-" + shortID
		if isTaken == nil || !isTaken(cand) {
			return cand
		}
	}
	return base + "-" + now.UTC().Format("150405")
}

// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

// Package sliceutil holds small generic slice helpers shared by the modules.
package sliceutil

import "slices"

// Unique returns the values of in without duplicates, in their first-seen
// order, leaving out every value listed in drop (for example ids.Nil). The
// result is a new, never nil slice; in is not modified.
func Unique[T comparable](in []T, drop ...T) []T {
	seen := make(map[T]bool, len(in))
	out := make([]T, 0, len(in))
	for _, v := range in {
		if seen[v] || slices.Contains(drop, v) {
			continue
		}
		seen[v] = true
		out = append(out, v)
	}
	return out
}

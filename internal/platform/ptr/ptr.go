// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

// Package ptr holds the small pointer conversions the adapters share: the
// sqlc and OpenAPI types carry optional values as pointers.
package ptr

// To returns a pointer to v.
func To[T any](v T) *T { return &v }

// Value returns *p, or the zero value when p is nil.
func Value[T any](p *T) T {
	if p == nil {
		var zero T
		return zero
	}
	return *p
}

// Int32 converts an optional int to int32; nil stays nil. The callers store
// small numbers (counts, exit codes, versions).
func Int32(p *int) *int32 {
	if p == nil {
		return nil
	}
	v := int32(*p) //nolint:gosec // small numbers, see the doc comment
	return &v
}

// Int converts an optional int32 to int; nil stays nil.
func Int(p *int32) *int {
	if p == nil {
		return nil
	}
	v := int(*p)
	return &v
}

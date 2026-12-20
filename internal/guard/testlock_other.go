//go:build !unix && !windows

// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package guard

// lockFile is a no-op where flock is missing; the guard runs on Linux.
func lockFile(string) (func(), error) { return func() {}, nil }

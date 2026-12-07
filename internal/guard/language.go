// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package guard

import (
	"sync"

	"colonyhall/internal/platform/systext"
)

// Language holds the workspace's language for the texts the guard writes
// into the chat (timeout and terminal notes, step labels). The host loop
// sets it from /host/config; nil or unset is the default (Hungarian).
type Language struct {
	mu   sync.Mutex
	lang string
}

// Set stores the language the server sent ("" from older servers).
func (l *Language) Set(lang string) {
	if l == nil {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.lang = systext.Normalize(lang)
}

// Get returns the language, the default when unset.
func (l *Language) Get() string {
	if l == nil {
		return systext.Default
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	return systext.Normalize(l.lang)
}

// The step labels the client adapters write (in the default language);
// localizeStep translates them on the way to the server.
var (
	labelThinking  = systext.T(systext.Default, systext.StepThinking)
	labelAnswering = systext.T(systext.Default, systext.StepAnswering)
)

// localizeStep translates the adapters' fixed step labels into lang.
func localizeStep(lang string, s Step) Step {
	switch s.Label {
	case labelThinking:
		s.Label = systext.T(lang, systext.StepThinking)
	case labelAnswering:
		s.Label = systext.T(lang, systext.StepAnswering)
	}
	return s
}

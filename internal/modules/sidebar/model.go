// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

// Package sidebar manages personal sidebar sections and custom channel ordering for humans.
package sidebar

import (
	"errors"
	"time"

	"colonyhall/internal/platform/ids"
)

// Section is a custom group in a user's sidebar.
type Section struct {
	ID          ids.ID     `json:"id"`
	WorkspaceID ids.ID     `json:"workspace_id"`
	OwnerID     ids.ID     `json:"owner_id"`
	Name        string     `json:"name"`
	Position    int        `json:"position"`
	Collapsed   bool       `json:"collapsed"`
	CreatedAt   time.Time  `json:"created_at"`
	UpdatedAt   time.Time  `json:"updated_at"`
	DeletedAt   *time.Time `json:"deleted_at,omitempty"`
	Items       []Item     `json:"items"`
}

// Item is a channel or DM placed inside a section.
type Item struct {
	SectionID ids.ID `json:"section_id"`
	ChannelID ids.ID `json:"channel_id"`
	Position  int    `json:"position"`
}

// Landing view choices (§15.3).
const (
	ViewChannels = "channels"
	ViewFocus    = "focus"
)

// Preferences is how a person set up their sidebar, the same on every device.
type Preferences struct {
	// HiddenPages are the client's page identifiers the person switched off.
	HiddenPages  []string
	FocusEnabled bool
	DefaultView  string
	UpdatedAt    time.Time
}

// Limits of the preferences.
const (
	MaxHiddenPages = 64
	MaxPageIDLen   = 40
)

// Errors.
var (
	ErrForbidden          = errors.New("forbidden: sidebar sections are for human users only")
	ErrSectionNotFound    = errors.New("sidebar section not found")
	ErrInvalidName        = errors.New("section name must be 1-40 characters")
	ErrInvalidPages       = errors.New("hidden pages: at most 64 identifiers of 1-40 letters, digits, '-' or '_'")
	ErrInvalidDefaultView = errors.New("default_view must be channels or focus")
)

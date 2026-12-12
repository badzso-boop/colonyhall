// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package work

import (
	"context"
	"errors"
	"testing"

	"colonyhall/internal/modules/identity"
	"colonyhall/internal/modules/plans"
	"colonyhall/internal/platform/db"
)

// staleStore answers every state change as if another one got there first.
type staleStore struct{ Store }

func (staleStore) MoveItem(context.Context, *Item, string) error { return db.ErrConflict }

// A state change read before its transaction must not overwrite a
// concurrent one (a cancel racing an integration, two reviewers): the
// store's compare-and-set refuses it, and the caller gets ErrState.
func TestMovedRefusesAStaleState(t *testing.T) {
	s := &Service{Store: staleStore{}}
	_, err := s.moved(context.Background(), identity.Actor{}, plans.Plan{}, Item{State: StateFix}, StateReview, "", nil)
	if !errors.Is(err, ErrState) {
		t.Fatalf("moved over a stale state: %v, want ErrState", err)
	}
}

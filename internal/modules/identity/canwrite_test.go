// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package identity

import (
	"errors"
	"testing"
	"time"
)

func TestCanWrite(t *testing.T) {
	now := time.Now()
	human := Actor{Kind: KindHuman, State: StateActive}
	agent := Actor{Kind: KindAgent, State: StateActive}
	for _, c := range []struct {
		name          string
		a             Actor
		write, person error
	}{
		{"active person", human, nil, nil},
		{"active agent", agent, nil, ErrHumansOnly},
		{"halted", Actor{Kind: KindHuman, State: StateActive, Halted: true}, ErrHalted, ErrHalted},
		{"paused", Actor{Kind: KindAgent, State: StatePaused}, ErrHalted, ErrHalted},
		{"stopped", Actor{Kind: KindHuman, State: StateStopped}, ErrHalted, ErrHalted},
		{"archived", Actor{Kind: KindAgent, State: StateActive, ArchivedAt: &now}, ErrHalted, ErrHalted},
	} {
		if err := c.a.CanWrite(); !errors.Is(err, c.write) {
			t.Errorf("%s: CanWrite = %v, want %v", c.name, err, c.write)
		}
		if err := c.a.CanWriteAsHuman(); !errors.Is(err, c.person) {
			t.Errorf("%s: CanWriteAsHuman = %v, want %v", c.name, err, c.person)
		}
	}
}

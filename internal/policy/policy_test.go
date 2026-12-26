// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package policy

import "testing"

func TestChannelRules(t *testing.T) {
	admin := Subject{IsAdmin: true}
	human := Subject{}
	agent := Subject{IsAgent: true}
	none := Membership{}
	reader := Membership{IsMember: true}
	writer := Membership{IsMember: true, CanWrite: true}

	cases := []struct {
		name string
		got  bool
		want bool
	}{
		{"admin reads without membership", CanReadChannel(admin, none), true},
		{"non-member cannot read", CanReadChannel(human, none), false},
		{"member reads", CanReadChannel(agent, reader), true},
		{"admin writes without membership", CanWriteChannel(admin, none), true},
		{"read-only member cannot write", CanWriteChannel(agent, reader), false},
		{"writer writes", CanWriteChannel(agent, writer), true},
		{"human creates channel", CanCreateChannel(human), true},
		{"agent cannot create channel", CanCreateChannel(agent), false},
		{"only admin manages members", CanManageMembers(human), false},
		{"an owner observes their agent's DM", CanObserveAgentDM(human, []bool{true, true}, []bool{false, true}), true},
		{"no agent of theirs, no observing", CanObserveAgentDM(human, []bool{true, true}, []bool{false, false}), false},
		{"a person in the DM keeps it closed", CanObserveAgentDM(human, []bool{true, false}, []bool{true, false}), false},
		{"an agent's own notes are no conversation", CanObserveAgentDM(human, []bool{true}, []bool{true}), false},
		{"an agent never observes", CanObserveAgentDM(agent, []bool{true, true}, []bool{true, true}), false},
		{"halted agent cannot write", CanWriteChannel(Subject{IsAgent: true, Halted: true}, writer), false},
		{"halted admin cannot write", CanWriteChannel(Subject{IsAdmin: true, Halted: true}, writer), false},
		{"halted human cannot create channel", CanCreateChannel(Subject{Halted: true}), false},
		{"halted admin cannot manage members", CanManageMembers(Subject{IsAdmin: true, Halted: true}), false},
	}
	for _, c := range cases {
		if c.got != c.want {
			t.Errorf("%s: got %v, want %v", c.name, c.got, c.want)
		}
	}
}

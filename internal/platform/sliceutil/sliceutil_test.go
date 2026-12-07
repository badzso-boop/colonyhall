// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package sliceutil

import (
	"reflect"
	"testing"
)

func TestUnique(t *testing.T) {
	in := []string{"b", "a", "b", "", "c", "a"}
	if got := Unique(in); !reflect.DeepEqual(got, []string{"b", "a", "", "c"}) {
		t.Errorf("Unique = %v", got)
	}
	if got := Unique(in, ""); !reflect.DeepEqual(got, []string{"b", "a", "c"}) {
		t.Errorf("Unique(drop \"\") = %v", got)
	}
	if got := Unique[int](nil); got == nil || len(got) != 0 {
		t.Errorf("Unique(nil) = %#v, want an empty slice", got)
	}
	if in[0] != "b" || len(in) != 6 {
		t.Error("Unique modified its input")
	}
}

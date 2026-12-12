// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package ptr

import "testing"

func TestPtr(t *testing.T) {
	if Value[string](nil) != "" || Value(To("x")) != "x" || Value[int64](nil) != 0 {
		t.Fatal("Value")
	}
	if Int32(nil) != nil || *Int32(To(7)) != 7 {
		t.Fatal("Int32")
	}
	if Int(nil) != nil || *Int(To(int32(-3))) != -3 {
		t.Fatal("Int")
	}
}

// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package mcpx

import (
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestText(t *testing.T) {
	r := Text("hello")
	if len(r.Content) != 1 || r.IsError {
		t.Fatalf("Text = %+v, want one non-error block", r)
	}
	if tc, ok := r.Content[0].(*mcp.TextContent); !ok || tc.Text != "hello" {
		t.Fatalf("Text content = %+v", r.Content[0])
	}
}

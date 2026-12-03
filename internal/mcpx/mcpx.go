// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

// Package mcpx holds the helpers every module's mcptools package shares,
// as internal/httpx does for the httpapi packages.
package mcpx

import "github.com/modelcontextprotocol/go-sdk/mcp"

// Text is a tool result with one text block.
func Text(s string) *mcp.CallToolResult {
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: s}}}
}

// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package workshop

// CatalogEntry describes a well-known remote MCP server offered in the
// Workshop's setup wizard (#105). URLs and auth types match each vendor's
// current remote MCP documentation.
type CatalogEntry struct {
	ID             string
	Title          string
	DescriptionKey string
	URL            string
	Auth           string
	DefaultScopes  string
	DocsURL        string
}

var builtinCatalog = []CatalogEntry{
	{
		ID:             "github",
		Title:          "GitHub",
		DescriptionKey: "catalog.entries.github",
		URL:            "https://api.githubcopilot.com/mcp/",
		Auth:           AuthOAuth,
		DocsURL:        "https://github.com/github/github-mcp-server",
	},
	{
		ID:             "linear",
		Title:          "Linear",
		DescriptionKey: "catalog.entries.linear",
		URL:            "https://mcp.linear.app/mcp",
		Auth:           AuthOAuth,
		DocsURL:        "https://linear.app/docs/mcp",
	},
	{
		ID:             "notion",
		Title:          "Notion",
		DescriptionKey: "catalog.entries.notion",
		URL:            "https://mcp.notion.com/mcp",
		Auth:           AuthOAuth,
		DocsURL:        "https://developers.notion.com/docs/mcp",
	},
	{
		ID:             "sentry",
		Title:          "Sentry",
		DescriptionKey: "catalog.entries.sentry",
		URL:            "https://mcp.sentry.dev/mcp",
		Auth:           AuthOAuth,
		DocsURL:        "https://docs.sentry.io/product/sentry-mcp/",
	},
	{
		ID:             "atlassian",
		Title:          "Atlassian",
		DescriptionKey: "catalog.entries.atlassian",
		URL:            "https://mcp.atlassian.com/v2/mcp",
		Auth:           AuthOAuth,
		DocsURL:        "https://support.atlassian.com/atlassian-rovo-mcp-server/docs/getting-started-with-the-atlassian-remote-mcp-server/",
	},
	{
		ID:             "context7",
		Title:          "Context7",
		DescriptionKey: "catalog.entries.context7",
		URL:            "https://mcp.context7.com/mcp",
		Auth:           AuthBearer,
		DocsURL:        "https://context7.com/docs",
	},
}

// Catalog returns a copy of the built-in remote MCP server catalog.
func Catalog() []CatalogEntry {
	out := make([]CatalogEntry, len(builtinCatalog))
	copy(out, builtinCatalog)
	return out
}

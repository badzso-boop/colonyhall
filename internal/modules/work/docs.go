// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package work

import (
	"context"
	"errors"
	"fmt"
	"path"
	"regexp"
	"strings"

	"colonyhall/internal/modules/identity"
	"colonyhall/internal/modules/plans"
	"colonyhall/internal/modules/projects"
)

// The documenter (docs/27 9.5): documentation items go to the plan's
// documenter, depend on the code items they document, skip the test step
// and may only change the paths the project's "Documentation" rules
// section lists. The server checks the paths twice: the files the
// documenter declares at work_submit, and the pull request's files before
// the integration merges it.

// DocsSectionKeys find the project rules section that lists the
// documentation paths.
var DocsSectionKeys = []string{"documentation", "Documentation", "Dokumentáció"}

// docSpan is an inline code span of the Documentation section: `docs/`,
// `README.md`, `docs/**/*.md`.
var docSpan = regexp.MustCompile("`([^`\\s]{1,200})`")

// DocPatterns reads the path patterns of a Documentation rules section:
// every inline code span that looks like a path. A pattern ending in "/"
// (or "/**") is a folder with everything in it; one with * ? [ is a glob
// matched against the whole path and, without a slash, against the file
// name; anything else is one file.
func DocPatterns(body string) []string {
	var out []string
	for _, m := range docSpan.FindAllStringSubmatch(body, -1) {
		p := strings.TrimPrefix(strings.TrimSpace(m[1]), "./")
		if p == "" || strings.HasPrefix(p, "/") || strings.Contains(p, "..") || strings.HasPrefix(p, "-") {
			continue
		}
		if !strings.ContainsAny(p, "/.*") { // a word, not a path (`make`, `none`)
			continue
		}
		p = strings.TrimSuffix(p, "**")
		if p == "" {
			continue
		}
		dup := false
		for _, o := range out {
			dup = dup || o == p
		}
		if !dup {
			out = append(out, p)
		}
	}
	return out
}

// DocPath reports whether file matches one of the path patterns: a trailing
// "/" or "/**" matches everything below that folder, a pattern with * ? [ is
// a glob (matched against the whole path, the file name when it has no slash,
// or any depth below "**/"), and anything else is an exact file path.
func DocPath(patterns []string, file string) bool {
	file = strings.TrimPrefix(strings.TrimSpace(file), "./")
	if file == "" || strings.Contains(file, "..") {
		return false
	}
	for _, p := range patterns {
		if dir, ok := strings.CutSuffix(p, "/**"); ok && dir != "" && !strings.ContainsAny(dir, "*?[") {
			p = dir + "/"
		}
		switch {
		case strings.HasSuffix(p, "/"):
			if strings.HasPrefix(file, p) {
				return true
			}
		case strings.ContainsAny(p, "*?["):
			if ok, _ := path.Match(p, file); ok {
				return true
			}
			if !strings.Contains(p, "/") {
				if ok, _ := path.Match(p, path.Base(file)); ok {
					return true
				}
			}
			// docs/**/*.md: any depth below the folder before the **.
			if i := strings.Index(p, "**/"); i >= 0 && strings.HasPrefix(file, p[:i]) {
				if ok, _ := path.Match(p[i+3:], path.Base(file)); ok {
					return true
				}
			}
		default:
			if file == p {
				return true
			}
		}
	}
	return false
}

// OutsideDocs returns the files that are not documentation paths.
func OutsideDocs(patterns, files []string) []string {
	var out []string
	for _, f := range files {
		if !DocPath(patterns, f) {
			out = append(out, f)
		}
	}
	return out
}

// docsRules returns the project's Documentation section and its patterns
// (both empty when the project has none).
func (s *Service) docsRules(ctx context.Context, by identity.Actor, p plans.Plan, it Item) (projects.Section, []string, error) {
	pid := it.ProjectID
	if pid == nil {
		pid = p.ProjectID
	}
	if pid == nil || s.Projects == nil {
		return projects.Section{}, nil, nil
	}
	v, err := s.Projects.Rules(ctx, by, *pid, 0, nil)
	if errors.Is(err, projects.ErrVersionNotFound) {
		return projects.Section{}, nil, nil
	}
	if err != nil {
		return projects.Section{}, nil, err
	}
	secs := v.Select(DocsSectionKeys)
	if len(secs) == 0 {
		return projects.Section{}, nil, nil
	}
	return secs[0], DocPatterns(secs[0].Body), nil
}

// docsPathsError names the files outside the documentation paths.
func docsPathsError(outside []string, patterns []string) error {
	if len(patterns) == 0 {
		return fmt.Errorf("%w: the project has no Documentation rules section with path patterns", ErrDocsPaths)
	}
	if len(outside) > 10 {
		outside = append(outside[:10], "…")
	}
	return fmt.Errorf("%w (%s): %s", ErrDocsPaths, strings.Join(patterns, ", "), strings.Join(outside, ", "))
}

// docsFrame adds what the documenter needs to a documentation item's task
// frame: the integrated items it documents with their summaries and
// documentation impact lines, and the project's Documentation rules.
func (s *Service) docsFrame(ctx context.Context, by identity.Actor, p plans.Plan, it Item, sb *strings.Builder) error {
	items, err := s.Store.ListItems(ctx, it.WorkspaceID, p.ID)
	if err != nil {
		return err
	}
	byID := map[string]Item{}
	for _, x := range items {
		byID[x.ID.String()] = x
	}
	if len(it.DependsOn) > 0 {
		sb.WriteString("\n## Integrated work to document\n")
		for _, d := range it.DependsOn {
			x, ok := byID[d.String()]
			if !ok || x.State == StateCancelled {
				continue
			}
			fmt.Fprintf(sb, "### %s %s [%s]\n", Ref(p.Number, x.Number), x.Title, x.State)
			if x.PRURL != "" {
				fmt.Fprintf(sb, "Pull request (its diff is the change): %s\n", x.PRURL)
			}
			if x.DocImpact != "" {
				fmt.Fprintf(sb, "Documentation impact: %s\n", x.DocImpact)
			}
			if x.Summary != "" {
				fmt.Fprintf(sb, "Summary: %s\n", x.Summary)
			}
		}
	}
	sec, patterns, err := s.docsRules(ctx, by, p, it)
	if err != nil {
		return err
	}
	if sec.Body != "" {
		fmt.Fprintf(sb, "\n## %s (the only paths you may change: %s)\n%s\n", sec.Title, strings.Join(patterns, ", "), sec.Body)
	} else {
		sb.WriteString("\nThe project has no Documentation rules section: ask the orchestrator before you change anything.\n")
	}
	sb.WriteString("\nChange documentation only, never code, tests, configuration or the plan. Where the code deviates from the plan, " +
		"do not fix the plan: list it in work_submit's deviations.\n")
	return nil
}

// reportDeviations tells the orchestrator where the code deviates from the
// plan (9.5): it asks a human for a chapter 10 addition when needed. The
// documenter never writes to the plan.
func (s *Service) reportDeviations(ctx context.Context, by identity.Actor, p plans.Plan, r Run, it Item, devs []string) error {
	orch, err := s.Actors.ActorByID(ctx, r.OrchestratorID)
	if err != nil {
		return err
	}
	var sb strings.Builder
	fmt.Fprintf(&sb, "@%s the documenter of %s found where the code deviates from the plan:\n", orch.Handle, Ref(p.Number, it.Number))
	for _, d := range devs {
		fmt.Fprintf(&sb, "- %s\n", d)
	}
	sb.WriteString("Decide whether the plan needs a chapter 10 addition, and ask a human for it if so (the plan is only extended by a human or the architect).")
	return s.post(ctx, r, p, s.thread(p, it), by.ID, orch.ID, sb.String())
}

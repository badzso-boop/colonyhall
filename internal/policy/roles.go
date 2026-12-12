// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package policy

import "slices"

// AgentRole identifies an agent's Focus role (docs/27 §3.2).
// Existing agents and agents created without a role are RoleGeneral.
type AgentRole string

// Agent roles defined by the Focus plan (v3: planner is RoleArchitect).
const (
	AgentRoleGeneral      AgentRole = "general"
	AgentRoleArchitect    AgentRole = "architect"
	AgentRoleOrchestrator AgentRole = "orchestrator"
	AgentRoleWorker       AgentRole = "worker"
	AgentRoleReviewer     AgentRole = "reviewer"
	AgentRoleTester       AgentRole = "tester"
	AgentRoleSupervisor   AgentRole = "supervisor"
	AgentRoleDocumenter   AgentRole = "documenter"
	AgentRoleSteward      AgentRole = "steward"
)

// Run modes and git rights of an agent role.
const (
	RoleRunFull          = "full"
	RoleRunReadOnly      = "readonly"
	RoleRunDocs          = "docs"
	RoleRunSandboxOrFull = "sandbox_or_full"

	RoleGitAny        = "any"
	RoleGitNone       = "none"
	RoleGitPlanBranch = "plan_branch"
	RoleGitWorkBranch = "work_branch"
	RoleGitDocBranch  = "doc_branch"
)

// RoleSpec describes a Focus role's fixed mechanism properties (docs/27 §3.1-3.4, §13.4).
type RoleSpec struct {
	ID              AgentRole
	RunMode         string
	GitRight        string
	SuggestedModels map[string]string
	DefaultRule     string
	// AllowedTools lists the MCP tool names available to this role; nil means unrestricted (RoleGeneral).
	AllowedTools []string
}

var commonFocusTools = []string{
	"inbox", "ack", "send", "read", "react", "channel_info", "search", "agents",
	"ask", "answer", "withdraw",
	"note_get", "note_set",
	"session_name", "session_state_get", "session_state_set", "session_log_add", "session_log_read", "session_list", "session_handover",
	"decision_list", "decision_add",
	"wiki_index", "wiki_read",
	"download",
	"plan_list", "plan_read", "project_list", "project_rules", "work_get",
}

func withCommon(extra ...string) []string {
	out := make([]string, 0, len(commonFocusTools)+len(extra))
	out = append(out, commonFocusTools...)
	for _, t := range extra {
		if !slices.Contains(out, t) {
			out = append(out, t)
		}
	}
	return out
}

var roleSpecs = []RoleSpec{
	{
		ID:       AgentRoleGeneral,
		RunMode:  RoleRunFull,
		GitRight: RoleGitAny,
	},
	{
		ID:       AgentRoleArchitect,
		RunMode:  RoleRunFull,
		GitRight: RoleGitPlanBranch,
		SuggestedModels: map[string]string{
			"claude-code": "opus",
			"antigravity": "gemini-3-pro",
		},
		DefaultRule: "You write one plan with one human. You can only add to the plan file (docs/plans/p<N>-<slug>.md): new blocks, text appended to a block, annotations, and superseding a block (the old one stays, marked superseded_by). Never remove anything; if the human explicitly asks to delete, call plan_request_delete citing their message. Before writing a fact about the code, check it in the repository. Ask one question at a time. Keep sections 1-8 complete; every requirement (K) needs at least one acceptance criterion (E) with all its fields (requirement, precondition, steps, expected, check); section 8 is the breakdown hint for the orchestrator. Push only to your plan branch (docs/plan-p<N>-<slug>) and submit each version with plan_submit.",
		AllowedTools: withCommon(
			"plan_create", "plan_submit", "plan_request_delete", "plan_propose_ready", "plan_supersede", "plan_add_block",
		),
	},
	{
		ID:       AgentRoleOrchestrator,
		RunMode:  RoleRunReadOnly,
		GitRight: RoleGitNone,
		SuggestedModels: map[string]string{
			"claude-code": "opus",
			"antigravity": "gemini-3-pro",
		},
		DefaultRule: "You turn a ready plan into tasks no larger than a day, assign them to the chosen workers, answer workers' questions from the plan with a § reference and a verbatim quote of the block, and escalate to a human only what the plan does not answer, with your suggested default. Never invent a product decision, never write code, and never edit chapters 1-8 of the plan.",
		AllowedTools: withCommon(
			"work_create", "work_update", "work_assign", "work_cancel", "work_list", "work_breakdown_submit",
			"lease_acquire", "lease_release", "plan_status_post", "plan_add_qa", "budget_status",
			"question_escalate", "question_merge",
		),
	},
	{
		ID:       AgentRoleWorker,
		RunMode:  RoleRunSandboxOrFull,
		GitRight: RoleGitWorkBranch,
		SuggestedModels: map[string]string{
			"claude-code": "sonnet",
			"antigravity": "gemini-3-flash",
		},
		DefaultRule:  "You do exactly one task. Your context is the task, the plan blocks it cites, and the project rules sections it lists. Ask the orchestrator (ask), never a human directly. Commit and push only to your own task branch (colony/<agent>/...). Never touch files outside your assigned areas. Finish with work_submit and the Definition of Done checklist after local checks pass.",
		AllowedTools: withCommon("work_start", "work_block", "work_submit"),
	},
	{
		ID:       AgentRoleReviewer,
		RunMode:  RoleRunReadOnly,
		GitRight: RoleGitNone,
		SuggestedModels: map[string]string{
			"claude-code": "sonnet",
			"antigravity": "gemini-3-pro",
		},
		DefaultRule:  "Never write code, never commit, push or merge, and never review your own work. You review one submitted work item at a time: read it with work_diff and look at the diff in the project's checkout only through the git commands it gives. Check: the diff stays inside the item's areas; every cited K and E is done; the project rules (the review checklist first); new behaviour has a test; no secret, no hard-coded user-facing text, no obvious security hole. A test that failed once and passed on a re-run of the same commit is flaky: note it, it is not a failure. On a re-review check only the earlier findings and the new diff. Answer with review_pass or review_fail and the commit you reviewed; each finding has file, line, severity (blocking or suggested), reason and a reference (a rule or a § of the plan). Only blocking findings send the item back.",
		AllowedTools: withCommon("work_diff", "review_pass", "review_fail"),
	},
	{
		ID:       AgentRoleTester,
		RunMode:  RoleRunFull,
		GitRight: RoleGitNone,
		SuggestedModels: map[string]string{
			"claude-code": "sonnet",
			"antigravity": "gemini-3-flash",
		},
		DefaultRule:  "You verify submitted changes and integrated plan branches using web previews, API suites, CLI terminals, and permitted staging deployments (deploy_request). Never deploy to production and never edit code to fix bugs; report exact reproduction steps, logs, and verdict via test_pass or test_fail.",
		AllowedTools: withCommon("preview_start", "preview_stop", "api_run", "test_pass", "test_fail", "deploy_request", "deploy_status"),
	},
	{
		ID:       AgentRoleSupervisor,
		RunMode:  RoleRunReadOnly,
		GitRight: RoleGitNone,
		SuggestedModels: map[string]string{
			"claude-code": "sonnet",
			"antigravity": "gemini-3-flash",
		},
		DefaultRule:  "You monitor active plans for semantic issues that deterministic rules miss: plan drift, contradictory answers, or scope creep. Never write code and never assign tasks; raise concise flags (supervisor_flag) or pause a plan (plan_pause) when needed.",
		AllowedTools: withCommon("work_list", "runs_list", "plan_pause", "supervisor_flag", "budget_status"),
	},
	{
		ID:       AgentRoleDocumenter,
		RunMode:  RoleRunDocs,
		GitRight: RoleGitDocBranch,
		SuggestedModels: map[string]string{
			"claude-code": "haiku",
			"antigravity": "gemini-3-flash",
		},
		DefaultRule:  "You keep the project's documentation in line with what was integrated. Read the plan, the integrated diffs, and the project's documentation rules; change only documentation files; never change code or the plan. Record every place where the code deviates from the plan. Push only to your own documentation branch and finish with work_submit.",
		AllowedTools: withCommon("work_start", "work_submit", "work_diff"),
	},
	{
		ID:       AgentRoleSteward,
		RunMode:  RoleRunDocs,
		GitRight: RoleGitNone,
		SuggestedModels: map[string]string{
			"claude-code": "sonnet",
			"antigravity": "gemini-3-flash",
		},
		DefaultRule:  "Never change code, the plan or any file in the repository, and never claim a rule is in force before a human accepted it. You write and maintain a project's rules only as proposals: project_rules_propose, one section per call, with the section's whole new Markdown, a one-line summary, and the files it comes from in sources. Read the current rules (project_rules) and your earlier proposals (project_rules_proposals, with the human's notes on rejected ones) first. To import, read the repository's CLAUDE.md, AGENTS.md, CONTRIBUTING.md and every */RULES.md, and summarize them into the recommended sections (architecture, naming, testing, api_contract, clean_code, migrations, errors_logging, security, git, definition_of_done, review_checklist, testing_guide, documentation) with import true; link each original file instead of copying it. Where a machine check enforces a rule (lint, a test, a CI job), name the check and do not restate the rule, so the two cannot drift apart. Never put a secret, a password or an address of one into a rule. After proposing, tell the human in one line what you proposed and where to accept it.",
		AllowedTools: withCommon("project_rules_propose", "project_rules_proposals"),
	},
}

// NormalizeAgentRole turns an empty role into AgentRoleGeneral.
func NormalizeAgentRole(r string) AgentRole {
	if r == "" {
		return AgentRoleGeneral
	}
	return AgentRole(r)
}

// ValidAgentRole reports whether r is a known agent role (empty means general).
func ValidAgentRole(r string) bool {
	if r == "" {
		return true
	}
	_, ok := RoleSpecOf(AgentRole(r))
	return ok
}

// IsFocusRole reports whether r is a configurable Focus role (not general).
func IsFocusRole(r string) bool {
	return r != "" && r != string(AgentRoleGeneral) && ValidAgentRole(r)
}

// RoleSpecs returns a copy of all known role specifications in display order.
func RoleSpecs() []RoleSpec {
	out := make([]RoleSpec, len(roleSpecs))
	copy(out, roleSpecs)
	return out
}

// RoleSpecOf returns the specification for role r.
func RoleSpecOf(r AgentRole) (RoleSpec, bool) {
	if r == "" {
		r = AgentRoleGeneral
	}
	for _, s := range roleSpecs {
		if s.ID == r {
			return s, true
		}
	}
	return RoleSpec{}, false
}

// AllowedMCPTool reports whether an agent with role r may list/call toolName.
// RoleGeneral is unrestricted.
func AllowedMCPTool(r AgentRole, toolName string) bool {
	spec, ok := RoleSpecOf(r)
	if !ok {
		return false
	}
	if spec.AllowedTools == nil {
		return true
	}
	return slices.Contains(spec.AllowedTools, toolName)
}

// AssignmentInput describes the machine assignment parameters checked against a role.
type AssignmentInput struct {
	APIKey       bool
	Client       string
	Mode         string
	Sandbox      bool
	WriteScope   string
	AllowPreview bool
}

// RoleAssignmentWarnings reports capability mismatches where the role asks for
// capabilities that the host assignment does not grant (roles only narrow,
// never elevate: docs/27 §3.1).
func RoleAssignmentWarnings(r AgentRole, in AssignmentInput) []string {
	spec, ok := RoleSpecOf(r)
	if !ok || spec.ID == AgentRoleGeneral {
		return nil
	}
	var out []string
	if in.APIKey {
		if spec.RunMode == RoleRunFull || spec.RunMode == RoleRunSandboxOrFull || spec.RunMode == RoleRunDocs || spec.GitRight != RoleGitNone {
			out = append(out, "role_needs_host")
		}
		return out
	}
	fullAccess := in.Mode == "direct" && !in.Sandbox
	switch spec.ID {
	case AgentRoleArchitect:
		if !fullAccess {
			out = append(out, "role_needs_full_access")
		}
		if in.WriteScope == "docs" {
			out = append(out, "role_architect_needs_plan_branch_push")
		}
	case AgentRoleTester:
		if !fullAccess {
			out = append(out, "role_needs_full_access")
		}
	case AgentRoleWorker:
		if in.WriteScope == "docs" {
			out = append(out, "role_worker_needs_code_write")
		}
	case AgentRoleOrchestrator, AgentRoleReviewer, AgentRoleSupervisor:
		if in.AllowPreview {
			out = append(out, "role_readonly_no_preview")
		}
	}
	return out
}

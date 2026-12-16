// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

// Package work is the Focus plan's work items (docs/27 4.2, 7.1-7.3, 8):
// a human's "Mehet" names a plan's orchestrator and workers, the
// orchestrator breaks the plan into items no larger than a day, the server
// checks the breakdown, schedules the items to the workers and keeps every
// state change.
package work

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"colonyhall/internal/platform/ids"
)

// Work item states (4.2).
const (
	StateNew         = "new"
	StateAssigned    = "assigned"
	StateInProgress  = "in_progress"
	StateBlocked     = "blocked"
	StateReview      = "review"
	StateFix         = "fix"
	StateTest        = "test"
	StateIntegration = "integration"
	StateIntegrated  = "integrated"
	StateCancelled   = "cancelled"
)

// States lists every state in the order of the flow.
var States = []string{StateNew, StateAssigned, StateInProgress, StateBlocked, StateReview, StateFix,
	StateTest, StateIntegration, StateIntegrated, StateCancelled}

// Item kinds (9.5): a documentation item goes to the plan's documenter,
// has no test step and may only touch the project's documentation paths.
const (
	ItemCode = "code"
	ItemDocs = "docs"
)

// Sizes (7.1): S is at most 2 hours, M at most a day; L must be split.
const (
	SizeS = "S"
	SizeM = "M"
)

// Breakdown states of a plan's run.
const (
	BreakdownOpen     = "open"
	BreakdownProposed = "proposed"
	BreakdownApproved = "approved"
)

// Event kinds of a work item's log.
const (
	KindCreated      = "created"
	KindUpdated      = "updated"
	KindState        = "state"
	KindIntervention = "intervention"
)

// Parameters (4.3). Per plan settings come later; these are the defaults.
const (
	MaxFixRounds   = 3   // after this many "fix" rounds the orchestrator decides
	HumanFixRounds = 6   // after this many a human must look at it
	BudgetWarnPct  = 80  // the plan's run budget notice
	BudgetPausePct = 100 // the plan pauses

	DefaultTimezone           = "Europe/Budapest"
	DefaultDailyShareCap      = 20.0
	DefaultFiveHourStartLimit = 80
	DefaultWeeklyReserve      = 90
)

// Budget wait reasons on a ready new work item (7.7).
const (
	WaitNone     = ""
	WaitFiveHour = "five_hour_wait"
	WaitDaily    = "daily"
	WaitWeekend  = "weekend"
	WaitReserve  = "reserve"
)

// Human budget override kinds (7.7).
const (
	OverrideTodayExtra     = "today_extra"
	OverrideUnlimitedToday = "unlimited_today"
	OverrideWeeklySplit    = "weekly_split"
	OverrideAllowWeekend   = "allow_weekend"
	OverrideSuspend        = "suspend"
	OverrideDismissToday   = "dismiss_today"
)

// Supervisor budget alert kinds (7.7).
const (
	AlertMidweekOver60       = "midweek_weekly_over_60"
	AlertConsecutiveCap3Days = "consecutive_cap_3_days"
)

// Supervisor parameters (4.3, 11): the defaults; a workspace changes them in
// its Focus settings (SupervisorSettings).
const (
	StallAfterS      = 3 * time.Hour    // an S item that has not moved for this long is stalled
	StallAfterM      = 24 * time.Hour   // an M item likewise
	FailedRunsSignal = 2                // this many failed runs in a row of an item's assignee
	ChatterLimit     = 20               // this many agent messages in one item's thread ...
	ChatterWindow    = 10 * time.Minute // ... within this window
	SupervisorDigest = time.Hour        // at most one combined notice to a human per plan and window
	QuestionTimeout  = 15 * time.Minute // a plan question goes to humans after this (7.4/6)
	OfflineReassign  = 10 * time.Minute // a worker's guard offline this long: its unstarted item goes to another (4.3, 7.2)
	UnfinishedNudges = 2                // at most this many unfinished_run wake-ups per item; then the stall signal
)

// OfflineReassignOff turns the offline reassignment off (SupervisorSettings).
const OfflineReassignOff time.Duration = -1

// Signal kinds (11).
const (
	SignalStall        = "stall"
	SignalFailedRuns   = "failed_runs"
	SignalRulesChanged = "rules_changed"
	SignalMissingStep  = "missing_step"
	SignalScope        = "scope"
	SignalChatter      = "chatter"
	SignalBudget       = "budget"
	SignalPaused       = "paused"
	SignalFlag         = "flag"
	SignalOffline      = "worker_offline"
	SignalUnfinished   = "unfinished_run"
	SignalIntegration  = "integration_blocked"
)

// Signal targets: who has to act on it.
const (
	TargetOrchestrator = "orchestrator"
	TargetHuman        = "human"
	TargetReviewer     = "reviewer"
	TargetWorker       = "worker" // the item's assignee itself (unfinished_run)
)

// Signal is one finding of the supervisor (11): the server's rule-based
// ones and the supervisor agent's flags. Never changed; one per DedupeKey
// and plan.
type Signal struct {
	ID          ids.ID
	WorkspaceID ids.ID
	PlanID      ids.ID
	ItemID      *ids.ID
	Kind        string
	DedupeKey   string
	Target      string
	Note        string
	ActorID     ids.ID
	CreatedAt   time.Time
}

// Limits.
const (
	MaxTitle        = 200
	MaxDescription  = 8000
	MaxList         = 30
	MaxRefs         = 50
	MaxNote         = 4000
	MaxSummary      = 8000
	MaxFindings     = 100
	MaxChecklist    = 50
	MaxWorkers      = 20
	MaxItemsPerPlan = 200
	MaxPattern      = 200
	MaxDocImpact    = 2000
	MaxFiles        = 500
	MaxDeviations   = 50
	MaxTestSteps    = 100
	MaxStepText     = 2000
	MaxTestFiles    = 50
)

// Errors.
var (
	ErrNotFound          = errors.New("work item not found")
	ErrRunNotFound       = errors.New("the plan has no \"Mehet\" yet")
	ErrForbidden         = errors.New("not allowed")
	ErrInvalid           = errors.New("invalid work item")
	ErrState             = errors.New("the work item is not in a state that allows this")
	ErrPlanState         = errors.New("the plan is not in a state that allows this")
	ErrRunInvalid        = errors.New("\"Mehet\" needs an orchestrator agent, 1-20 worker agents, a parallelism of 1-20 and a positive budget")
	ErrNotInChannel      = errors.New("an agent of the plan cannot read the plan's channel: add it to the channel first")
	ErrRunExists         = errors.New("the plan already has a \"Mehet\"")
	ErrNotAssignee       = errors.New("only the item's assignee may do this")
	ErrWorkerInvalid     = errors.New("the worker must be one of the plan's workers")
	ErrTestRun           = errors.New("work_submit needs a passed local test run (ci_quick) of the item, after it was assigned")
	ErrChecklist         = errors.New("the checklist needs every Definition of Done point as ok or n.a. with a reason")
	ErrBreakdownProblems = errors.New("the breakdown does not pass the checks")
	ErrBreakdownState    = errors.New("the breakdown is not waiting for this")
	ErrStaleCommit       = errors.New("the item has a newer commit than the one you reviewed: call work_diff again")
	ErrNotReviewer       = errors.New("the item went to another reviewer")
	ErrNotTester         = errors.New("the item or the plan went to another tester")
	ErrNoDocumenter      = errors.New("the plan has no documenter: a documentation item needs one in \"Mehet\"")
	ErrDocImpact         = errors.New("work_submit needs a documentation impact line (doc_impact): what changed for users, the API or operations, or \"none\"")
	ErrDocsPaths         = errors.New("a documentation item may only change the paths of the project's Documentation rules")
	ErrTestersInvalid    = errors.New("testers: at most 20 agents with the tester (or general) role, each listed once and with no other role in the plan")
)

// Run is a plan's "Mehet" (4.1, 7.3).
type Run struct {
	PlanID         ids.ID
	WorkspaceID    ids.ID
	OrchestratorID ids.ID
	WorkerIDs      []ids.ID
	ReviewerIDs    []ids.ID // none: a human reviews (9.1)
	TesterIDs      []ids.ID // none: a human tests (10.1)
	DocumenterID   *ids.ID  // the plan's documenter (9.5); nil: none
	SupervisorID   *ids.ID  // the plan's supervisor agent (11); nil: the server's rules only
	DigestAt       *time.Time
	FinalPRNumber  int // the plan's final pull request to the default branch (9.2); 0: none yet
	// FinalPRs are the final pull requests of every project the plan changed
	// (17/5), the main project's first (FinalPRNumber/URL); empty for a run
	// from before them, which has FinalPRNumber only.
	FinalPRs            []FinalPR
	FinalPRURL          string
	Parallelism         int
	BudgetRuns          *int
	RunsUsed            int
	BudgetWarned        bool
	TargetEnvironment   string
	ApproveBreakdown    bool
	BreakdownState      string
	BreakdownNote       string
	ApprovedBy          ids.ID // the human who said "Mehet"
	BreakdownProposedAt *time.Time
	BreakdownApprovedBy *ids.ID
	BreakdownApprovedAt *time.Time
	AcceptedAt          *time.Time // the human's acceptance (10.4); the plan closes once the final PR is merged
	AcceptedBy          *ids.ID
	ClosedAt            *time.Time // the plan closed; the loop stops watching the run
	APIBranch           string     // the API panel's open edit branch (10.2); empty: none
	APIPRNumber         int        // its pull request to the plan branch; 0: none open
	APIPRURL            string
	APIPRReported       string // the head whose failed checks were reported
	CreatedAt           time.Time
	UpdatedAt           time.Time

	// Version counts the run's writes (optimistic lock), as Item.Version.
	Version int64
}

// HasWorker reports whether id is one of the plan's workers.
func (r Run) HasWorker(id ids.ID) bool { return slices.Contains(r.WorkerIDs, id) }

// HasReviewer reports whether id is one of the plan's reviewers.
func (r Run) HasReviewer(id ids.ID) bool { return slices.Contains(r.ReviewerIDs, id) }

// HasTester reports whether id is one of the plan's testers.
func (r Run) HasTester(id ids.ID) bool { return slices.Contains(r.TesterIDs, id) }

// IsSupervisor reports whether id is the plan's supervisor agent.
func (r Run) IsSupervisor(id ids.ID) bool { return r.SupervisorID != nil && *r.SupervisorID == id }

// IsDocumenter reports whether id is the plan's documenter.
func (r Run) IsDocumenter(id ids.ID) bool { return r.DocumenterID != nil && *r.DocumenterID == id }

// Participant reports whether id is the orchestrator, a worker, a reviewer,
// a tester, the documenter or the supervisor.
func (r Run) Participant(id ids.ID) bool {
	return id == r.OrchestratorID || r.HasWorker(id) || r.HasReviewer(id) || r.HasTester(id) || r.IsDocumenter(id) ||
		r.IsSupervisor(id)
}

// Item is a work item.
type Item struct {
	ID               ids.ID
	WorkspaceID      ids.ID
	PlanID           ids.ID
	Number           int
	Title            string
	Description      string
	Kind             string // ItemCode or ItemDocs (9.5)
	ProjectID        *ids.ID
	AssigneeID       *ids.ID
	State            string
	Size             string
	Wave             int
	SkipTest         bool
	TestKind         string
	Environment      string
	Refs             []string
	Areas            []string
	RuleSections     []string
	DependsOn        []ids.ID
	RulesVersion     *int
	Branch           string
	PRURL            string
	CommitSHA        string
	ReviewerID       *ids.ID // the reviewer the item went to; a re-review goes to the same one
	ReviewCommit     string  // the commit of the last review (9.1): a pass is bound to it
	TesterID         *ids.ID // the tester the item went to (10.1); a re-test goes to the same one
	PRNumber         int     // the pull request to the plan branch (9.2); 0: none yet
	DocImpact        string  // the worker's documentation impact line (9.5)
	Rounds           int
	FailedRuns       int    // failed runs in a row of the assignee in the item's thread (11)
	SessionName      string // the coder's session name in the item's thread (19.3); "" when none could be made
	OpenQuestions    int
	HumanTouch       bool
	BlockedReason    string
	Summary          string
	Checklist        []CheckItem
	Findings         []Finding
	TestRunID        *ids.ID
	ThreadRootID     *ids.ID
	CreatedBy        ids.ID
	CreatedAt        time.Time
	UpdatedAt        time.Time
	AssignedAt       *time.Time
	StartedAt        *time.Time
	BudgetWaitReason string
	BudgetWaitUntil  *time.Time

	// Version counts the item's writes (optimistic lock): a write applies
	// only to the version its caller read, and the store bumps it.
	Version int64
}

// Ref is the item's display number: P-12/3.
func Ref(planNumber, number int) string { return fmt.Sprintf("P-%d/%d", planNumber, number) }

// Done reports whether the item needs nothing more.
func (it Item) Done() bool { return it.State == StateIntegrated || it.State == StateCancelled }

// Busy: the assignee works on it now (it counts toward the parallelism).
func (it Item) Busy() bool {
	return it.State == StateAssigned || it.State == StateInProgress || it.State == StateBlocked || it.State == StateFix
}

// WatchedState reports whether the supervisor watches an item in this state
// for stalls and rule changes (11): someone is expected to move it.
func WatchedState(state string) bool {
	switch state {
	case StateAssigned, StateInProgress, StateFix, StateReview, StateTest:
		return true
	}
	return false
}

// Pauses reports whether the signal paused its plan (the supervisor's
// plan_pause, a missing step, the run budget used up).
func (sg Signal) Pauses() bool {
	return sg.Kind == SignalPaused || sg.Kind == SignalMissingStep ||
		(sg.Kind == SignalBudget && strings.HasPrefix(sg.DedupeKey, fmt.Sprintf("budget:%d:", BudgetPausePct)))
}

// HoldsAreas: the item's areas are taken from assignment until it is integrated.
func (it Item) HoldsAreas() bool { return it.State != StateNew && !it.Done() }

// CheckItem is a Definition of Done point in work_submit (8).
type CheckItem struct {
	Item   string `json:"item"`
	Status string `json:"status"` // ok | n.a.
	Note   string `json:"note,omitempty"`
}

// Finding is a review or test objection (9.1). Only blocking ones send the
// item back; suggestions go into the PR description.
type Finding struct {
	File     string `json:"file,omitempty"`
	Line     int    `json:"line,omitempty"`
	Severity string `json:"severity"` // blocking | suggested
	Reason   string `json:"reason"`
	Ref      string `json:"ref,omitempty"`
}

// TestStep is one step of a tester's report (10.1): what was tried, for
// which acceptance point, what was expected and what happened.
type TestStep struct {
	Ref      string `json:"ref,omitempty"` // an E point of the plan (E3), or empty
	Action   string `json:"action"`
	Expected string `json:"expected,omitempty"`
	Actual   string `json:"actual,omitempty"`
	OK       bool   `json:"ok"`
}

// TestReport is a tester's report on an item, or on the whole plan branch
// (WorkItemID nil: the integration test, 4.1). Never changed: a re-test is
// a new report.
type TestReport struct {
	ID          ids.ID
	WorkspaceID ids.ID
	PlanID      ids.ID
	WorkItemID  *ids.ID
	TesterID    ids.ID
	Pass        bool
	Commit      string
	Environment string
	Note        string
	Steps       []TestStep
	FileIDs     []ids.ID
	CreatedAt   time.Time
}

// AcceptancePoint is one E point of a human's acceptance (10.4): whether it
// works, and the human's note ("the button overflows on a phone").
type AcceptancePoint struct {
	Ref  string `json:"ref"`
	OK   bool   `json:"ok"`
	Note string `json:"note,omitempty"`
}

// Acceptance is a human's acceptance decision on a plan: accepted, or sent
// back with the points that failed. Never changed: a second acceptance after
// a send-back is a new one.
type Acceptance struct {
	ID          ids.ID
	WorkspaceID ids.ID
	PlanID      ids.ID
	DecidedBy   ids.ID
	Accept      bool
	Note        string
	Points      []AcceptancePoint
	CreatedAt   time.Time
}

// Failed counts the points the human sent back.
func (a Acceptance) Failed() int {
	n := 0
	for _, p := range a.Points {
		if !p.OK {
			n++
		}
	}
	return n
}

// Event is one entry of a work item's log; never changed.
type Event struct {
	ID          ids.ID
	WorkspaceID ids.ID
	ItemID      ids.ID
	Kind        string
	FromState   string
	ToState     string
	ActorID     ids.ID
	Note        string
	Details     map[string]any
	CreatedAt   time.Time
}

// transitions are the moves of 4.2; who may make them the service decides.
var transitions = map[string][]string{
	StateNew:         {StateAssigned, StateCancelled},
	StateAssigned:    {StateInProgress, StateNew, StateCancelled},
	StateInProgress:  {StateBlocked, StateReview, StateNew, StateCancelled},
	StateBlocked:     {StateInProgress, StateNew, StateCancelled},
	StateReview:      {StateTest, StateIntegration, StateFix, StateCancelled},
	StateFix:         {StateInProgress, StateNew, StateCancelled},
	StateTest:        {StateIntegration, StateFix, StateCancelled},
	StateIntegration: {StateIntegrated, StateFix, StateCancelled},
}

// CanMove reports whether 4.2 allows from -> to.
func CanMove(from, to string) bool { return slices.Contains(transitions[from], to) }

// ValidSize reports whether s is S or M.
func ValidSize(s string) bool { return s == SizeS || s == SizeM }

// NormalizePattern cleans an area pattern: no leading "./" or "/", no
// "..", forward slashes, at most MaxPattern characters.
func NormalizePattern(p string) (string, bool) {
	p = strings.TrimSpace(strings.ReplaceAll(p, "\\", "/"))
	p = strings.TrimPrefix(strings.TrimPrefix(p, "./"), "/")
	if p == "" || len(p) > MaxPattern || strings.Contains(p, "..") {
		return "", false
	}
	return p, true
}

// prefix is the literal part of a pattern before its first wildcard, cut
// back to a whole path segment: "backend/src/quiz/**" -> "backend/src/quiz/",
// "web/src/*.ts" -> "web/src/", "migrations/" -> "migrations/".
func prefix(p string) string {
	if i := strings.IndexAny(p, "*?["); i >= 0 {
		p = p[:i]
		if j := strings.LastIndex(p, "/"); j >= 0 {
			return p[:j+1]
		}
		return ""
	}
	return p
}

// patternsOverlap is conservative: two patterns overlap when the literal
// prefix of one is a path prefix of the other's (a file and a folder that
// holds it, or two wildcards in the same folder).
func patternsOverlap(a, b string) bool {
	pa, pb := prefix(a), prefix(b)
	if pa == "" || pb == "" {
		return true
	}
	under := func(x, dir string) bool {
		return x == dir || strings.HasPrefix(x, strings.TrimSuffix(dir, "/")+"/")
	}
	return under(pa, pb) || under(pb, pa)
}

// AreasOverlap reports whether any pattern of a overlaps any of b. An item
// with no areas overlaps nothing.
func AreasOverlap(a, b []string) bool {
	for _, x := range a {
		for _, y := range b {
			if patternsOverlap(x, y) {
				return true
			}
		}
	}
	return false
}

// TaskBranch names a worker's branch for an item (8, 9.3):
// colony/<agent>/p12-3-<slug>.
func TaskBranch(handle string, planNumber, number int, title string) string {
	slug := slugify(title, 40)
	b := fmt.Sprintf("colony/%s/p%d-%d", handle, planNumber, number)
	if slug != "" {
		b += "-" + slug
	}
	return b
}

func slugify(s string, max int) string {
	var sb strings.Builder
	dash := false
	for _, r := range strings.ToLower(s) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			sb.WriteRune(r)
			dash = false
		case sb.Len() > 0 && !dash:
			sb.WriteByte('-')
			dash = true
		}
		if sb.Len() >= max {
			break
		}
	}
	return strings.Trim(sb.String(), "-")
}

// WorkspaceBudget holds workspace-level budget pacing defaults (4.3, 7.7).
type WorkspaceBudget struct {
	WorkspaceID        ids.ID
	Timezone           string
	DailyShareCap      float64
	FiveHourStartLimit int
	WeeklyReserve      int
	// Supervisor holds the supervisor's thresholds (13.13) and the
	// orchestrator's answer timeout (13.15).
	Supervisor SupervisorSettings
	UpdatedBy  *ids.ID
	UpdatedAt  time.Time
}

// SupervisorSettings are a workspace's supervisor thresholds (4.3, 11); the
// zero value of a field means the default.
type SupervisorSettings struct {
	StallAfterS     time.Duration // an S item that has not moved for this long is stalled
	StallAfterM     time.Duration // an M item likewise
	FailedRuns      int           // this many failed runs in a row of an item's assignee
	ChatterLimit    int           // more agent messages than this in one item's thread ...
	ChatterWindow   time.Duration // ... within this window
	QuestionTimeout time.Duration // a plan question goes to humans when the orchestrator did not answer
	// OfflineReassign: a worker's guard offline this long hands its
	// unstarted item to another worker (4.3 worker_offline_reassign, 7.2);
	// OfflineReassignOff: never.
	OfflineReassign time.Duration
}

// DefaultSupervisor are the defaults (4.3, 11, 7.4/6).
func DefaultSupervisor() SupervisorSettings {
	return SupervisorSettings{StallAfterS: StallAfterS, StallAfterM: StallAfterM, FailedRuns: FailedRunsSignal,
		ChatterLimit: ChatterLimit, ChatterWindow: ChatterWindow, QuestionTimeout: QuestionTimeout, OfflineReassign: OfflineReassign}
}

// orDefault fills the zero fields with the defaults.
func (s SupervisorSettings) orDefault() SupervisorSettings {
	d := DefaultSupervisor()
	s.StallAfterS = cmp.Or(s.StallAfterS, d.StallAfterS)
	s.StallAfterM = cmp.Or(s.StallAfterM, d.StallAfterM)
	s.FailedRuns = cmp.Or(s.FailedRuns, d.FailedRuns)
	s.ChatterLimit = cmp.Or(s.ChatterLimit, d.ChatterLimit)
	s.ChatterWindow = cmp.Or(s.ChatterWindow, d.ChatterWindow)
	s.QuestionTimeout = cmp.Or(s.QuestionTimeout, d.QuestionTimeout)
	s.OfflineReassign = cmp.Or(s.OfflineReassign, d.OfflineReassign)
	return s
}

// DefaultWorkspaceBudget returns the §4.3 / §7.7 workspace budget defaults.
func DefaultWorkspaceBudget(wsID ids.ID, now time.Time) WorkspaceBudget {
	return WorkspaceBudget{
		WorkspaceID:        wsID,
		Timezone:           DefaultTimezone,
		DailyShareCap:      DefaultDailyShareCap,
		FiveHourStartLimit: DefaultFiveHourStartLimit,
		WeeklyReserve:      DefaultWeeklyReserve,
		Supervisor:         DefaultSupervisor(),
		UpdatedAt:          now,
	}
}

// AccountBudget tracks one CLI subscription account's 5h/weekly quotas and daily snapshot (7.7).
type AccountBudget struct {
	ID                  ids.ID
	WorkspaceID         ids.ID
	AccountKey          string
	Client              string
	Label               string
	HostID              *ids.ID
	FiveHourPct         float64
	FiveHourResetsAt    *time.Time
	SevenDayPct         float64
	SevenDayResetsAt    *time.Time
	WarnPct             int
	ReservePct          int
	Paused              bool
	SnapshotDay         string
	SnapshotSevenDayPct float64
	DailyAllowancePct   float64
	DailyUsedPct        float64
	DailyOverrunPct     float64
	ConsecutiveCapDays  int
	LastCapDay          string
	MidweekSignalDay    string
	CapStreakSignalDay  string
	UpdatedAt           time.Time
}

// AgentAccount maps an agent explicitly to a shared subscription account key.
type AgentAccount struct {
	AgentID     ids.ID
	WorkspaceID ids.ID
	AccountKey  string
	UpdatedBy   *ids.ID
	UpdatedAt   time.Time
}

// BudgetOverride records an append-only human override on budget pacing (7.7).
type BudgetOverride struct {
	ID           ids.ID
	WorkspaceID  ids.ID
	PlanID       *ids.ID
	AccountKey   string
	Kind         string
	Day          string
	ExtraPct     float64
	DayShares    map[string]float64
	AllowWeekend bool
	Until        *time.Time
	Reason       string
	CreatedBy    ids.ID
	CreatedAt    time.Time
}

// BudgetDaily stores daily spend, overrun, waited tasks and override metrics (7.7, 15.1).
type BudgetDaily struct {
	ID            ids.ID
	WorkspaceID   ids.ID
	Day           string
	AccountKey    string
	PlanKey       ids.ID
	PlanID        *ids.ID
	UsedPct       float64
	OverrunPct    float64
	WaitedItems   int
	OverrideCount int
	UpdatedAt     time.Time
}

// BudgetAlert describes one supervisor-facing budget anomaly (7.7).
type BudgetAlert struct {
	Kind       string
	AccountKey string
	Message    string
	Day        string
}

// BudgetAccountView is the live pacing view of an account for UI and MCP.
type BudgetAccountView struct {
	AccountBudget
	AgentIDs          []ids.ID
	DailyAllowancePct float64
	DailyRemainingPct float64
	Status            string // ok | five_hour_wait | daily_exhausted | weekend | reserve_paused
	WaitUntil         *time.Time
}

// PlanCostEstimate summarizes expected run count and weekly quota cost per §7.8.
type PlanCostEstimate struct {
	PlanID             ids.ID
	SItems             int
	MItems             int
	EstimatedRunsMin   int
	EstimatedRunsMax   int
	EstimatedWeeklyPct float64
	SItemPct           float64
	MItemPct           float64
}

// BudgetWaitingItem is a ready item currently held by the budget gate.
type BudgetWaitingItem struct {
	ID         ids.ID
	PlanID     ids.ID
	PlanRef    string
	Ref        string
	Title      string
	Size       string
	WaitReason string
	WaitUntil  *time.Time
}

// BudgetOverview bundles everything needed by GET /focus/budget and MCP budget_status.
type BudgetOverview struct {
	Settings     WorkspaceBudget
	Accounts     []BudgetAccountView
	Overrides    []BudgetOverride
	DailyMetrics []BudgetDaily
	Alerts       []BudgetAlert
	WaitingItems []BudgetWaitingItem
	PlanEstimate *PlanCostEstimate
}

// ErrInvalidBaseline rejects invalid A/B baseline input.
var ErrInvalidBaseline = errors.New("invalid baseline entry")

// ABBaseline stores an append-only §15.2 channel baseline benchmark for A/B comparison.
type ABBaseline struct {
	ID            ids.ID
	WorkspaceID   ids.ID
	Title         string
	Size          string // S | M | L
	ThreadRootID  *ids.ID
	HumanMessages int
	HumanCards    int
	Interruptions int
	RunsCount     int
	LeadSeconds   int64
	RepairPRs14d  int
	CostUSD       float64
	Note          string
	CreatedBy     ids.ID
	CreatedAt     time.Time
}

// CreateABBaselineInput is the admin request to record a §15.2 channel baseline.
type CreateABBaselineInput struct {
	Title         string
	Size          string
	ThreadRootID  *ids.ID
	HumanMessages int
	HumanCards    int
	Interruptions int
	RunsCount     int
	LeadSeconds   int64
	RepairPRs14d  int
	CostUSD       float64
	Note          string
}

// PlanMetric holds computed §15.1 / §16.0 metrics for a Focus plan.
type PlanMetric struct {
	PlanID                    ids.ID
	PlanRef                   string
	PlanTitle                 string
	PlanState                 string
	StartedAt                 time.Time
	CompletedAt               *time.Time
	Completed                 bool
	LeadTimeSeconds           int64
	TotalItems                int
	IntegratedItems           int
	SItems                    int
	MItems                    int
	HumanMessages             int
	HumanMessagesPerTask      float64
	HumanCardsTotal           int
	HumanCardsNonF2           int
	HumanCardsPerTask         float64
	PushNotifications         int
	QuestionsTotal            int
	QuestionsAnsweredFromPlan int
	QuestionsEscalated        int
	QuestionsBadCount         int
	QuestionsPlanPct          float64
	QuestionsCorrectPct       *float64
	ReviewSendbacks           int
	TestSendbacks             int
	AcceptanceSendbacks       int
	FirstTryAcceptPct         *float64
	RunsUsed                  int
	RunsPerTask               float64
	EstimatedRunsMin          int
	EstimatedRunsMax          int
	RunsByRole                map[string]int
	InputTokens               int64
	OutputTokens              int64
	CostUSD                   float64
	WeeklyPctUsed             float64
	WeeklyPctByAccount        map[string]float64
	RepairPRs14d              int
}

// CohortSummary aggregates metrics for the Focus vs. Channels A/B cohorts (§15.3).
type CohortSummary struct {
	SampleCount             int
	CompletedCount          int
	AvgHumanMessagesPerTask float64
	AvgHumanCards           float64
	AvgLeadTimeSeconds      int64
	AvgRunsPerTask          float64
	AvgCostUSD              float64
	FirstTryAcceptPct       *float64
	TotalRepairPRs14d       int
}

// ChannelBaselineThread summarizes one live non-Focus channel feature thread for A/B comparison.
type ChannelBaselineThread struct {
	ThreadRootID  ids.ID
	ChannelID     ids.ID
	ChannelName   string
	Title         string
	HumanMessages int
	Interruptions int
	RunsCount     int
	LeadSeconds   int64
	CostUSD       float64
	StartedAt     time.Time
	LastRunAt     time.Time
}

// ABComparison holds the §15.2 / §15.3 Focus vs. Channels comparison.
type ABComparison struct {
	Focus          CohortSummary
	Channels       CohortSummary
	Baselines      []ABBaseline
	ChannelThreads []ChannelBaselineThread
}

// SessionMetrics holds §19.13 session quality telemetry.
type SessionMetrics struct {
	TotalSessions                 int
	ActiveSessions                int
	StaleSessions                 int
	StaleEventsTotal              int
	StaleRatioPct                 float64
	UntitledSessions              int
	UntitledPct                   float64
	AvgStartContextWithSession    int64
	AvgStartContextWithoutSession int64
	SamplesWithSession            int
	SamplesWithoutSession         int
	BlockedToAnswerAvgSeconds     int64
	BlockedToAnswerMedianSeconds  int64
	BlockedAnswerSamples          int
}

// GateSummary evaluates the §16.0 decision gate thresholds.
type GateSummary struct {
	CompletedPlans         int
	MinPlansRequired       int
	MaxNonF2CardsPerPlan   int
	MaxCardsAllowed        int
	QuestionsCorrectPct    *float64
	MinCorrectPct          int
	MaxRunsToEstimateRatio float64
	MaxRatioAllowed        float64
	GateReady              bool
}

// MetricsOverview bundles §15.1–§15.3, §16.0 and §19.13 measurements.
type MetricsOverview struct {
	Plans       []PlanMetric
	AB          ABComparison
	Sessions    SessionMetrics
	Gate        GateSummary
	GeneratedAt time.Time
}

// FinalPR is one project's final pull request (17/5): from the plan branch
// to the repository's default branch, merged by a human.
type FinalPR struct {
	ProjectID ids.ID `json:"project_id"`
	RepoURL   string `json:"repo_url"`
	Base      string `json:"base"`
	Number    int    `json:"number"` // 0: not open yet (the provider failed); the loop tries again
	URL       string `json:"url"`
	Merged    bool   `json:"merged,omitempty"` // seen merged by the loop (its card goes)
}

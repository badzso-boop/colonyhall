// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

// Package httpapi serves the work REST endpoints (/api/v1/work and the
// plan's "Mehet" and breakdown decision).
package httpapi

import (
	"errors"
	"net/http"

	"colonyhall/internal/apispec"
	"colonyhall/internal/httpx"
	"colonyhall/internal/modules/identity"
	"colonyhall/internal/modules/plans"
	"colonyhall/internal/modules/work"
	"colonyhall/internal/platform/ids"
	"colonyhall/internal/platform/ptr"
	"colonyhall/internal/platform/textutil"
)

func init() {
	httpx.RegisterStatus(http.StatusNotFound, work.ErrNotFound, work.ErrRunNotFound)
	httpx.RegisterForbidden(work.ErrForbidden, work.ErrNotAssignee, work.ErrNotReviewer, work.ErrNotTester, work.ErrNotSupervisor)
	httpx.RegisterStatus(http.StatusConflict, work.ErrState, work.ErrPlanState, work.ErrRunExists, work.ErrBreakdownState,
		work.ErrStaleCommit)
	httpx.RegisterValidation(work.ErrInvalid, work.ErrRunInvalid, work.ErrNotInChannel, work.ErrWorkerInvalid, work.ErrTestRun, work.ErrChecklist,
		work.ErrBreakdownProblems, work.ErrNoDocumenter, work.ErrDocImpact, work.ErrDocsPaths, work.ErrInvalidBaseline, work.ErrTestersInvalid)
}

// Register mounts the work endpoints on mux (only with the Focus switch on).
func Register(mux *http.ServeMux, svc *work.Service, auth identity.RequestAuthenticator) {
	wrap := func(h http.HandlerFunc) http.Handler { return httpx.RequireAuth(auth, h) }
	withID := func(name string, h func(w http.ResponseWriter, r *http.Request, id ids.ID)) http.Handler {
		return wrap(func(w http.ResponseWriter, r *http.Request) {
			if id, ok := httpx.PathID(w, r, name); ok {
				h(w, r, id)
			}
		})
	}

	mux.Handle("POST /api/v1/plans/{planId}/go", withID("planId", func(w http.ResponseWriter, r *http.Request, id ids.ID) {
		var in apispec.FocusGoRequest
		if err := httpx.Decode(r, &in); err != nil {
			httpx.Error(w, r, err)
			return
		}
		gi := work.GoInput{OrchestratorID: in.OrchestratorId, WorkerIDs: in.WorkerIds, BudgetRuns: in.BudgetRuns, ApproveBreakdown: true}
		gi.ReviewerIDs, gi.TesterIDs = ptr.Value(in.ReviewerIds), ptr.Value(in.TesterIds)
		gi.DocumenterID = in.DocumenterId
		gi.SupervisorID = in.SupervisorId
		if in.Parallelism != nil {
			gi.Parallelism = *in.Parallelism
		}
		if in.TargetEnvironment != nil {
			gi.TargetEnvironment = *in.TargetEnvironment
		}
		if in.ApproveBreakdown != nil {
			gi.ApproveBreakdown = *in.ApproveBreakdown
		}
		run, err := svc.Go(r.Context(), httpx.Actor(r), id, gi)
		if err != nil {
			httpx.Error(w, r, err)
			return
		}
		httpx.JSON(w, http.StatusCreated, ToRun(run))
	}))

	mux.Handle("GET /api/v1/plans/{planId}/run", withID("planId", func(w http.ResponseWriter, r *http.Request, id ids.ID) {
		run, err := svc.GetRun(r.Context(), httpx.Actor(r), id)
		if err != nil {
			httpx.Error(w, r, err)
			return
		}
		httpx.JSON(w, http.StatusOK, ToRun(run))
	}))

	mux.Handle("PUT /api/v1/plans/{planId}/run/testers", withID("planId", func(w http.ResponseWriter, r *http.Request, id ids.ID) {
		var in apispec.FocusRunTesters
		if err := httpx.Decode(r, &in); err != nil {
			httpx.Error(w, r, err)
			return
		}
		run, err := svc.SetTesters(r.Context(), httpx.Actor(r), id, in.TesterIds)
		if err != nil {
			httpx.Error(w, r, err)
			return
		}
		httpx.JSON(w, http.StatusOK, ToRun(run))
	}))

	mux.Handle("POST /api/v1/plans/{planId}/breakdown/decision", withID("planId", func(w http.ResponseWriter, r *http.Request, id ids.ID) {
		var in apispec.FocusBreakdownDecision
		if err := httpx.Decode(r, &in); err != nil {
			httpx.Error(w, r, err)
			return
		}
		if !in.Decision.Valid() {
			httpx.Error(w, r, &httpx.BadRequest{Detail: "decision must be approve or changes"})
			return
		}
		note := ""
		if in.Note != nil {
			note = *in.Note
		}
		run, err := svc.DecideBreakdown(r.Context(), httpx.Actor(r), id, in.Decision == apispec.FocusBreakdownDecisionDecisionApprove, note)
		if err != nil {
			httpx.Error(w, r, err)
			return
		}
		httpx.JSON(w, http.StatusOK, ToRun(run))
	}))

	mux.Handle("POST /api/v1/plans/{planId}/branch-sync", withID("planId", func(w http.ResponseWriter, r *http.Request, id ids.ID) {
		var in apispec.FocusPlanBranchSyncRequest
		if err := httpx.Decode(r, &in); err != nil {
			httpx.Error(w, r, err)
			return
		}
		var files []string
		if in.ConflictFiles != nil {
			files = *in.ConflictFiles
		}
		res, err := svc.ReportBranchSync(r.Context(), httpx.Actor(r), id, work.BranchSyncInput{
			Status: string(in.Status), BaseBranch: ptr.Value(in.BaseBranch), ConflictFiles: files, Note: ptr.Value(in.Note),
		})
		if err != nil {
			httpx.Error(w, r, err)
			return
		}
		httpx.JSON(w, http.StatusOK, apispec.FocusPlanBranchSyncResult{
			PlanId: res.PlanID, PlanBranch: res.PlanBranch,
			Status: apispec.FocusPlanBranchSyncResultStatus(res.Status), OrchestratorNotified: res.OrchestratorNotified,
		})
	}))

	mux.Handle("GET /api/v1/work/context", wrap(func(w http.ResponseWriter, r *http.Request) {
		threadID, err := ids.Parse(r.URL.Query().Get("thread_root_id"))
		if err != nil {
			httpx.Error(w, r, &httpx.BadRequest{Detail: "thread_root_id must be a thread id"})
			return
		}
		ctxOut, err := svc.ContextByThread(r.Context(), httpx.Actor(r), threadID)
		if err != nil {
			httpx.Error(w, r, err)
			return
		}
		res := apispec.FocusWorkContext{
			WorkItemId: ctxOut.Item.ID, Ref: work.Ref(ctxOut.Plan.Number, ctxOut.Item.Number),
			State: apispec.FocusWorkItemState(ctxOut.Item.State), Branch: ctxOut.Item.Branch,
			PlanId: ctxOut.Plan.ID, PlanRef: ctxOut.Plan.Ref(), PlanBranch: ctxOut.Plan.PlanBranch,
		}
		pid := ctxOut.Item.ProjectID
		if pid == nil {
			pid = ctxOut.Plan.ProjectID
		}
		res.ProjectId = pid
		if ctxOut.DefaultBranch != "" {
			db := ctxOut.DefaultBranch
			res.DefaultBranch = &db
		}
		// Only the assignee works on the task branch; the guard of another
		// agent of the item (reviewer, tester) checks out its commit.
		mine := ctxOut.Item.AssigneeID != nil && *ctxOut.Item.AssigneeID == httpx.Actor(r).ID
		res.AssignedToCaller = &mine
		if ctxOut.Item.CommitSHA != "" {
			sha := ctxOut.Item.CommitSHA
			res.CommitSha = &sha
		}
		httpx.JSON(w, http.StatusOK, res)
	}))

	mux.Handle("POST /api/v1/work", wrap(func(w http.ResponseWriter, r *http.Request) {
		var in apispec.FocusCreateWorkItem
		if err := httpx.Decode(r, &in); err != nil {
			httpx.Error(w, r, err)
			return
		}
		by := httpx.Actor(r)
		if by.Kind != identity.KindHuman {
			httpx.Error(w, r, work.ErrForbidden)
			return
		}
		ii := work.ItemInput{Title: in.Title, Description: ptr.Value(in.Description), Project: ptr.Value(in.Project), Size: string(in.Size),
			TestKind: ptr.Value(in.TestKind), Environment: ptr.Value(in.Environment), SessionName: ptr.Value(in.SessionName)}
		for _, l := range []struct {
			dst *[]string
			src *[]string
		}{{&ii.Refs, in.Refs}, {&ii.Areas, in.Areas}, {&ii.RuleSections, in.RuleSections}, {&ii.DependsOn, in.DependsOn}} {
			if l.src != nil {
				*l.dst = *l.src
			}
		}
		if in.SkipTest != nil {
			ii.SkipTest = *in.SkipTest
		}
		if in.Kind != nil {
			ii.Kind = string(*in.Kind)
		}
		c, err := svc.Create(r.Context(), by, in.PlanId.String(), ii)
		if err != nil {
			httpx.Error(w, r, err)
			return
		}
		_, p, err := svc.Get(r.Context(), by, c.Item.ID)
		if err != nil {
			httpx.Error(w, r, err)
			return
		}
		httpx.JSON(w, http.StatusCreated, ToItem(p, c.Item))
	}))

	mux.Handle("GET /api/v1/work", wrap(func(w http.ResponseWriter, r *http.Request) {
		planID, err := ids.Parse(r.URL.Query().Get("plan_id"))
		if err != nil {
			httpx.Error(w, r, &httpx.BadRequest{Detail: "plan_id must be a plan id"})
			return
		}
		by := httpx.Actor(r)
		items, p, err := svc.List(r.Context(), by, planID)
		if err != nil {
			httpx.Error(w, r, err)
			return
		}
		out := apispec.FocusWorkItemList{Items: make([]apispec.FocusWorkItem, len(items))}
		for i, it := range items {
			out.Items[i] = ToItem(p, it)
		}
		if run, err := svc.GetRun(r.Context(), by, planID); err == nil {
			ar := ToRun(run)
			out.Run = &ar
		} else if !errors.Is(err, work.ErrRunNotFound) {
			httpx.Error(w, r, err)
			return
		}
		httpx.JSON(w, http.StatusOK, out)
	}))

	item := func(path string, h func(r *http.Request, by identity.Actor, id ids.ID) (work.Item, error)) {
		mux.Handle(path, withID("workItemId", func(w http.ResponseWriter, r *http.Request, id ids.ID) {
			by := httpx.Actor(r)
			it, err := h(r, by, id)
			if err != nil {
				httpx.Error(w, r, err)
				return
			}
			_, p, err := svc.Get(r.Context(), by, it.ID)
			if err != nil {
				httpx.Error(w, r, err)
				return
			}
			httpx.JSON(w, http.StatusOK, ToItem(p, it))
		}))
	}

	item("GET /api/v1/work/{workItemId}", func(r *http.Request, by identity.Actor, id ids.ID) (work.Item, error) {
		it, _, err := svc.Get(r.Context(), by, id)
		return it, err
	})

	mux.Handle("GET /api/v1/work/{workItemId}/events", withID("workItemId", func(w http.ResponseWriter, r *http.Request, id ids.ID) {
		evs, err := svc.Log(r.Context(), httpx.Actor(r), id)
		if err != nil {
			httpx.Error(w, r, err)
			return
		}
		out := apispec.FocusWorkItemEventList{Events: make([]apispec.FocusWorkItemEvent, len(evs))}
		for i, e := range evs {
			out.Events[i] = apispec.FocusWorkItemEvent{Id: e.ID, Kind: apispec.FocusWorkItemEventKind(e.Kind), FromState: e.FromState,
				ToState: e.ToState, ActorId: e.ActorID, Note: e.Note, Details: e.Details, CreatedAt: e.CreatedAt}
		}
		httpx.JSON(w, http.StatusOK, out)
	}))

	item("POST /api/v1/work/{workItemId}/assign", func(r *http.Request, by identity.Actor, id ids.ID) (work.Item, error) {
		var in apispec.FocusWorkAssign
		if err := httpx.Decode(r, &in); err != nil {
			return work.Item{}, err
		}
		if by.Kind != identity.KindHuman {
			return work.Item{}, work.ErrForbidden
		}
		return svc.Assign(r.Context(), by, id.String(), ids.Nil, in.WorkerId)
	})

	verdict := func(f func(ctx *http.Request, by identity.Actor, id ids.ID, v work.Verdict) (work.Item, error)) func(r *http.Request, by identity.Actor, id ids.ID) (work.Item, error) {
		return func(r *http.Request, by identity.Actor, id ids.ID) (work.Item, error) {
			var in apispec.FocusWorkVerdict
			if err := httpx.Decode(r, &in); err != nil {
				return work.Item{}, err
			}
			v := work.Verdict{Pass: in.Pass, Commit: ptr.Value(in.Commit)}
			if in.Note != nil {
				v.Note = *in.Note
			}
			v.Steps, v.Environment, v.FileIDs = fromSteps(ptr.Value(in.Steps)), ptr.Value(in.Environment), ptr.Value(in.FileIds)
			if in.Findings != nil {
				for _, f := range *in.Findings {
					v.Findings = append(v.Findings, work.Finding{File: ptr.Value(f.File), Line: ptr.Value(f.Line),
						Severity: string(f.Severity), Reason: f.Reason, Ref: ptr.Value(f.Ref)})
				}
			}
			return f(r, by, id, v)
		}
	}
	item("POST /api/v1/work/{workItemId}/review", verdict(func(r *http.Request, by identity.Actor, id ids.ID, v work.Verdict) (work.Item, error) {
		return svc.Review(r.Context(), by, id, v)
	}))
	item("POST /api/v1/work/{workItemId}/test", verdict(func(r *http.Request, by identity.Actor, id ids.ID, v work.Verdict) (work.Item, error) {
		return svc.Test(r.Context(), by, id, v)
	}))

	item("POST /api/v1/work/{workItemId}/integrated", func(r *http.Request, by identity.Actor, id ids.ID) (work.Item, error) {
		var in apispec.FocusWorkIntegrated
		if r.ContentLength != 0 {
			if err := httpx.Decode(r, &in); err != nil {
				return work.Item{}, err
			}
		}
		return svc.Integrated(r.Context(), by, id, ptr.Value(in.PrUrl))
	})

	mux.Handle("POST /api/v1/work/{workItemId}/cancel", wrap(func(w http.ResponseWriter, r *http.Request) {
		id, ok := httpx.PathID(w, r, "workItemId")
		if !ok {
			return
		}
		var in apispec.FocusWorkCancel
		if r.ContentLength != 0 {
			if err := httpx.Decode(r, &in); err != nil {
				httpx.Error(w, r, err)
				return
			}
		}
		by := httpx.Actor(r)
		if by.Kind != identity.KindHuman {
			httpx.Error(w, r, work.ErrForbidden)
			return
		}
		it, err := svc.Cancel(r.Context(), by, id.String(), ids.Nil, ptr.Value(in.Reason))
		if err != nil {
			httpx.Error(w, r, err)
			return
		}
		_, p, err := svc.Get(r.Context(), by, it.ID)
		if err != nil {
			httpx.Error(w, r, err)
			return
		}
		httpx.JSON(w, http.StatusOK, ToItem(p, it))
	}))

	registerBudgetRoutes(mux, svc, wrap)
	registerTestRoutes(mux, svc, wrap)
	registerAcceptanceRoutes(mux, svc, wrap)
	registerAPIPanelRoutes(mux, svc, wrap)
	registerMetricsRoutes(mux, svc, wrap)
}

// ToRun converts a plan's "Mehet".
func ToRun(r work.Run) apispec.FocusPlanRun {
	reviewers, testers := r.ReviewerIDs, r.TesterIDs
	if reviewers == nil {
		reviewers = []ids.ID{}
	}
	if testers == nil {
		testers = []ids.ID{}
	}
	return apispec.FocusPlanRun{PlanId: r.PlanID, OrchestratorId: r.OrchestratorID, WorkerIds: r.WorkerIDs, ReviewerIds: reviewers, TesterIds: testers,
		Parallelism: r.Parallelism,
		BudgetRuns:  r.BudgetRuns, RunsUsed: r.RunsUsed, TargetEnvironment: r.TargetEnvironment, ApproveBreakdown: r.ApproveBreakdown,
		BreakdownState: apispec.FocusPlanRunBreakdownState(r.BreakdownState), BreakdownNote: r.BreakdownNote, ApprovedBy: r.ApprovedBy,
		BreakdownProposedAt: r.BreakdownProposedAt, BreakdownApprovedBy: r.BreakdownApprovedBy, BreakdownApprovedAt: r.BreakdownApprovedAt,
		FinalPrUrl: textutil.EmptyAsNull(r.FinalPRURL), FinalPrs: toFinalPRs(r.FinalPRs), DocumenterId: r.DocumenterID, SupervisorId: r.SupervisorID,
		AcceptedAt: r.AcceptedAt, AcceptedBy: r.AcceptedBy, ClosedAt: r.ClosedAt, ApiPrUrl: textutil.EmptyAsNull(r.APIPRURL),
		CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt}
}

// ToItem converts a work item.
func ToItem(p plans.Plan, it work.Item) apispec.FocusWorkItem {
	out := apispec.FocusWorkItem{Id: it.ID, PlanId: it.PlanID, Ref: work.Ref(p.Number, it.Number), Number: it.Number, Title: it.Title,
		Description: it.Description, ProjectId: it.ProjectID, AssigneeId: it.AssigneeID, State: apispec.FocusWorkItemState(it.State),
		Size: apispec.FocusWorkItemSize(it.Size), Wave: it.Wave, SkipTest: it.SkipTest, TestKind: it.TestKind, Environment: it.Environment,
		Refs: it.Refs, Areas: it.Areas, RuleSections: it.RuleSections, DependsOn: it.DependsOn, RulesVersion: it.RulesVersion,
		Branch: it.Branch, PrUrl: it.PRURL, CommitSha: it.CommitSHA, ReviewerId: it.ReviewerID, TesterId: it.TesterID, ReviewCommit: it.ReviewCommit, Rounds: it.Rounds, OpenQuestions: it.OpenQuestions,
		HumanTouch: it.HumanTouch, BlockedReason: it.BlockedReason, Summary: it.Summary, TestRunId: it.TestRunID,
		ThreadRootId: it.ThreadRootID, CreatedBy: it.CreatedBy, CreatedAt: it.CreatedAt, UpdatedAt: it.UpdatedAt,
		AssignedAt: it.AssignedAt, StartedAt: it.StartedAt, BudgetWaitUntil: it.BudgetWaitUntil,
		Checklist: make([]apispec.FocusWorkCheckItem, len(it.Checklist)), Findings: make([]apispec.FocusWorkFinding, len(it.Findings))}
	if it.BudgetWaitReason != "" {
		wr := apispec.FocusWorkItemBudgetWaitReason(it.BudgetWaitReason)
		out.BudgetWaitReason = &wr
	}
	if it.Kind == work.ItemDocs {
		k := apispec.FocusWorkItemKind(it.Kind)
		out.Kind = &k
	}
	out.DocImpact = textutil.EmptyAsNull(it.DocImpact)
	out.SessionName = textutil.EmptyAsNull(it.SessionName)
	if it.PRNumber > 0 {
		n := it.PRNumber
		out.PrNumber = &n
	}
	for i, c := range it.Checklist {
		out.Checklist[i] = apispec.FocusWorkCheckItem{Item: c.Item, Status: apispec.FocusWorkCheckItemStatus(c.Status), Note: textutil.EmptyAsNull(c.Note)}
	}
	for i, f := range it.Findings {
		af := apispec.FocusWorkFinding{File: textutil.EmptyAsNull(f.File), Severity: apispec.FocusWorkFindingSeverity(f.Severity), Reason: f.Reason, Ref: textutil.EmptyAsNull(f.Ref)}
		if f.Line > 0 {
			n := f.Line
			af.Line = &n
		}
		out.Findings[i] = af
	}
	for _, l := range []*[]string{&out.Refs, &out.Areas, &out.RuleSections} {
		if *l == nil {
			*l = []string{}
		}
	}
	if out.DependsOn == nil {
		out.DependsOn = []ids.ID{}
	}
	return out
}

func toFinalPRs(fs []work.FinalPR) []apispec.FocusFinalPR {
	out := make([]apispec.FocusFinalPR, len(fs))
	for i, f := range fs {
		out[i] = apispec.FocusFinalPR{RepoUrl: f.RepoURL, Number: f.Number, Url: f.URL, Merged: ptr.To(f.Merged)}
		if f.ProjectID != ids.Nil {
			out[i].ProjectId = ptr.To(f.ProjectID)
		}
	}
	return out
}

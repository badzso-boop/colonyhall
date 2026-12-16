// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

// Package httpapi serves the plans REST endpoints (/api/v1/plans).
package httpapi

import (
	"context"
	"net/http"
	"strconv"

	"colonyhall/internal/apispec"
	"colonyhall/internal/httpx"
	"colonyhall/internal/modules/identity"
	"colonyhall/internal/modules/plans"
	"colonyhall/internal/planfile"
	"colonyhall/internal/platform/ids"
	"colonyhall/internal/platform/textutil"
)

func init() {
	httpx.RegisterStatus(http.StatusNotFound, plans.ErrNotFound, plans.ErrRevisionNotFound, plans.ErrRequestNotFound)
	httpx.RegisterForbidden(plans.ErrForbidden)
	httpx.RegisterStatus(http.StatusConflict, plans.ErrState, plans.ErrNotReady, plans.ErrDecided, plans.ErrNoValidRevision)
	httpx.RegisterValidation(plans.ErrTitleInvalid, plans.ErrChannelNotFound, plans.ErrThreadInvalid, plans.ErrProjectNotFound,
		plans.ErrArchitectInvalid, plans.ErrContentInvalid, plans.ErrDeleteInvalid, plans.ErrDeleteMessage, plans.ErrDecision)
}

// Register mounts the plans endpoints on mux (only with the Focus switch
// on: the server decides).
func Register(mux *http.ServeMux, svc *plans.Service, auth identity.RequestAuthenticator) {
	wrap := func(h http.HandlerFunc) http.Handler { return httpx.RequireAuth(auth, h) }

	mux.Handle("GET /api/v1/plans", wrap(func(w http.ResponseWriter, r *http.Request) {
		state := r.URL.Query().Get("state")
		switch state {
		case "", plans.StateDraft, plans.StateReady, plans.StateBreakdown, plans.StateInProgress, plans.StatePaused, plans.StateCancelled:
		default:
			httpx.Error(w, r, &httpx.BadRequest{Detail: "unknown state"})
			return
		}
		list, err := svc.List(r.Context(), httpx.Actor(r), state)
		if err != nil {
			httpx.Error(w, r, err)
			return
		}
		out := apispec.FocusPlanList{Plans: make([]apispec.FocusPlan, len(list))}
		for i, p := range list {
			out.Plans[i] = toPlan(p)
		}
		httpx.JSON(w, http.StatusOK, out)
	}))

	mux.Handle("POST /api/v1/plans", wrap(func(w http.ResponseWriter, r *http.Request) {
		var in apispec.FocusCreatePlanRequest
		if err := httpx.Decode(r, &in); err != nil {
			httpx.Error(w, r, err)
			return
		}
		ci := plans.CreateInput{Title: in.Title, ChannelID: in.ChannelId, ArchitectID: in.ArchitectId}
		if in.ProjectId != nil {
			ci.Project = in.ProjectId.String()
		}
		if in.ThreadRootId != nil {
			ci.ThreadRootID = *in.ThreadRootId
		}
		c, err := svc.Create(r.Context(), httpx.Actor(r), ci)
		if err != nil {
			httpx.Error(w, r, err)
			return
		}
		httpx.JSON(w, http.StatusCreated, apispec.FocusPlanCreated{Plan: toPlan(c.Plan), File: c.File})
	}))

	withPlan := func(h func(w http.ResponseWriter, r *http.Request, id ids.ID)) http.Handler {
		return wrap(func(w http.ResponseWriter, r *http.Request) {
			if id, ok := httpx.PathID(w, r, "planId"); ok {
				h(w, r, id)
			}
		})
	}

	mux.Handle("GET /api/v1/plans/{planId}", withPlan(func(w http.ResponseWriter, r *http.Request, id ids.ID) {
		out, err := detail(r.Context(), svc, httpx.Actor(r), id)
		if err != nil {
			httpx.Error(w, r, err)
			return
		}
		httpx.JSON(w, http.StatusOK, out)
	}))

	mux.Handle("GET /api/v1/plans/{planId}/document", withPlan(func(w http.ResponseWriter, r *http.Request, id ids.ID) {
		by := httpx.Actor(r)
		q := r.URL.Query().Get("since")
		var (
			d       plans.Doc
			changes []plans.Change
			err     error
		)
		if q != "" {
			since, perr := strconv.Atoi(q)
			if perr != nil || since < 0 {
				httpx.Error(w, r, &httpx.BadRequest{Detail: "since must be a revision number"})
				return
			}
			d, changes, err = svc.ChangesSince(r.Context(), by, id, since)
		} else {
			d, err = svc.Read(r.Context(), by, id)
		}
		if err != nil {
			httpx.Error(w, r, err)
			return
		}
		out := apispec.FocusPlanDocument{Plan: toPlan(d.Plan), Revision: toRevision(d.Revision, false), Header: d.Doc.Header,
			Blocks: make([]apispec.FocusPlanBlock, len(d.Doc.Blocks))}
		for i, b := range d.Doc.Blocks {
			out.Blocks[i] = toBlock(b)
		}
		if q != "" {
			cs := make([]apispec.FocusPlanChange, len(changes))
			for i, c := range changes {
				cs[i] = apispec.FocusPlanChange{Kind: apispec.FocusPlanChangeKind(c.Kind), Block: toBlock(c.Block), Before: textutil.EmptyAsNull(c.Before)}
			}
			out.Changes = &cs
		}
		httpx.JSON(w, http.StatusOK, out)
	}))

	mux.Handle("GET /api/v1/plans/{planId}/revisions", withPlan(func(w http.ResponseWriter, r *http.Request, id ids.ID) {
		list, err := svc.Revisions(r.Context(), httpx.Actor(r), id)
		if err != nil {
			httpx.Error(w, r, err)
			return
		}
		out := apispec.FocusPlanRevisionList{Revisions: make([]apispec.FocusPlanRevision, len(list))}
		for i, rev := range list {
			out.Revisions[i] = toRevision(rev, false)
		}
		httpx.JSON(w, http.StatusOK, out)
	}))

	mux.Handle("POST /api/v1/plans/{planId}/revisions", withPlan(func(w http.ResponseWriter, r *http.Request, id ids.ID) {
		var in apispec.FocusSubmitPlanRevisionRequest
		if err := httpx.Decode(r, &in); err != nil {
			httpx.Error(w, r, err)
			return
		}
		commit := ""
		if in.Commit != nil {
			commit = *in.Commit
		}
		res, err := svc.Submit(r.Context(), httpx.Actor(r), id, commit, in.Content)
		if err != nil {
			httpx.Error(w, r, err)
			return
		}
		httpx.JSON(w, http.StatusOK, apispec.FocusSubmitPlanRevisionResult{Revision: toRevision(res.Revision, false), Duplicate: res.Duplicate})
	}))

	mux.Handle("GET /api/v1/plans/{planId}/revisions/{revision}", withPlan(func(w http.ResponseWriter, r *http.Request, id ids.ID) {
		n, err := strconv.Atoi(r.PathValue("revision"))
		if err != nil || n < 1 {
			httpx.Error(w, r, &httpx.BadRequest{Detail: "revision must be a positive integer"})
			return
		}
		rev, err := svc.Revision(r.Context(), httpx.Actor(r), id, n)
		if err != nil {
			httpx.Error(w, r, err)
			return
		}
		httpx.JSON(w, http.StatusOK, toRevision(rev, true))
	}))

	mux.Handle("GET /api/v1/plans/{planId}/delete-requests", withPlan(func(w http.ResponseWriter, r *http.Request, id ids.ID) {
		list, err := svc.DeleteRequests(r.Context(), httpx.Actor(r), id)
		if err != nil {
			httpx.Error(w, r, err)
			return
		}
		out := apispec.FocusPlanDeleteRequestList{DeleteRequests: make([]apispec.FocusPlanDeleteRequest, len(list))}
		for i, q := range list {
			out.DeleteRequests[i] = toRequest(q)
		}
		httpx.JSON(w, http.StatusOK, out)
	}))

	mux.Handle("POST /api/v1/plans/{planId}/delete-requests", withPlan(func(w http.ResponseWriter, r *http.Request, id ids.ID) {
		var in apispec.FocusCreatePlanDeleteRequest
		if err := httpx.Decode(r, &in); err != nil {
			httpx.Error(w, r, err)
			return
		}
		q, err := svc.RequestDelete(r.Context(), httpx.Actor(r), id, plans.DeleteInput{BlockIDs: in.Blocks, Reason: in.Reason, MessageID: in.MessageId})
		if err != nil {
			httpx.Error(w, r, err)
			return
		}
		httpx.JSON(w, http.StatusCreated, toRequest(q))
	}))

	mux.Handle("POST /api/v1/plans/{planId}/delete-requests/{deleteRequestId}/decision", withPlan(func(w http.ResponseWriter, r *http.Request, id ids.ID) {
		rid, ok := httpx.PathID(w, r, "deleteRequestId")
		if !ok {
			return
		}
		var in apispec.FocusDecidePlanDeleteRequest
		if err := httpx.Decode(r, &in); err != nil {
			httpx.Error(w, r, err)
			return
		}
		q, err := svc.DecideDelete(r.Context(), httpx.Actor(r), id, rid, string(in.Decision))
		if err != nil {
			httpx.Error(w, r, err)
			return
		}
		httpx.JSON(w, http.StatusOK, toRequest(q))
	}))

	mux.Handle("PUT /api/v1/plans/{planId}/project", withPlan(func(w http.ResponseWriter, r *http.Request, id ids.ID) {
		var in apispec.FocusSetPlanProject
		if err := httpx.Decode(r, &in); err != nil {
			httpx.Error(w, r, err)
			return
		}
		p, err := svc.SetProject(r.Context(), httpx.Actor(r), id, in.ProjectId.String())
		if err != nil {
			httpx.Error(w, r, err)
			return
		}
		httpx.JSON(w, http.StatusOK, toPlan(p))
	}))

	actions := map[string]func(ctx context.Context, by identity.Actor, id ids.ID) (plans.Plan, error){
		"propose-ready": svc.ProposeReady,
		"ready":         svc.Ready,
		"pause":         svc.Pause,
		"resume":        svc.Resume,
		"cancel":        svc.Cancel,
		"draft":         svc.BackToDraft,
	}
	for name, act := range actions {
		mux.Handle("POST /api/v1/plans/{planId}/"+name, withPlan(func(w http.ResponseWriter, r *http.Request, id ids.ID) {
			p, err := act(r.Context(), httpx.Actor(r), id) // a NotReady names its reasons in the detail
			if err != nil {
				httpx.Error(w, r, err)
				return
			}
			httpx.JSON(w, http.StatusOK, toPlan(p))
		}))
	}
}

func detail(ctx context.Context, svc *plans.Service, by identity.Actor, id ids.ID) (apispec.FocusPlanDetail, error) {
	p, err := svc.Get(ctx, by, id)
	if err != nil {
		return apispec.FocusPlanDetail{}, err
	}
	out := apispec.FocusPlanDetail{Plan: toPlan(p), NotReady: []string{}}
	revs, err := svc.Revisions(ctx, by, id)
	if err != nil {
		return out, err
	}
	for _, rev := range revs {
		if out.LastRevision == nil {
			v := toRevision(rev, false)
			out.LastRevision = &v
		}
		if rev.Valid {
			v := toRevision(rev, false)
			out.ValidRevision = &v
			break
		}
	}
	if p.State == plans.StateDraft {
		if out.NotReady, err = svc.Readiness(ctx, p); err != nil {
			return out, err
		}
		if out.NotReady == nil {
			out.NotReady = []string{}
		}
	}
	reqs, err := svc.DeleteRequests(ctx, by, id)
	for _, q := range reqs {
		if q.State == plans.RequestPending {
			out.PendingDeleteRequests++
		}
	}
	return out, err
}

func toPlan(p plans.Plan) apispec.FocusPlan {
	out := apispec.FocusPlan{Id: p.ID, Number: p.Number, Ref: p.Ref(), Title: p.Title, Slug: p.Slug, State: apispec.FocusPlanState(p.State),
		ProjectId: p.ProjectID, ArchitectId: p.ArchitectID, ChannelId: p.ChannelID, ThreadRootId: p.ThreadRootID, FilePath: p.FilePath,
		PlanBranch: p.PlanBranch, CreatedBy: p.CreatedBy, CreatedAt: p.CreatedAt, UpdatedAt: p.UpdatedAt, ReadyProposedAt: p.ReadyProposedAt,
		ReadyAt: p.ReadyAt, ReadyBy: p.ReadyBy}
	if p.PausedFrom != "" {
		pf := apispec.FocusPlanPausedFrom(p.PausedFrom)
		out.PausedFrom = &pf
	}
	return out
}

func toRevision(r plans.Revision, content bool) apispec.FocusPlanRevision {
	out := apispec.FocusPlanRevision{Revision: r.Revision, CommitSha: r.CommitSHA, Valid: r.Valid, SubmittedBy: r.SubmittedBy,
		CreatedAt: r.CreatedAt, Problems: make([]apispec.FocusPlanProblem, len(r.Problems))}
	for i, p := range r.Problems {
		out.Problems[i] = toProblem(p)
	}
	if content {
		out.Content = &r.Content
	}
	return out
}

func toProblem(p planfile.Problem) apispec.FocusPlanProblem {
	out := apispec.FocusPlanProblem{Block: textutil.EmptyAsNull(p.Block), Code: p.Code, Text: p.Text}
	if p.Line > 0 {
		out.Line = &p.Line
	}
	return out
}

func toBlock(b planfile.Block) apispec.FocusPlanBlock {
	return apispec.FocusPlanBlock{Id: b.ID, Kind: apispec.FocusPlanBlockKind(b.Kind), Number: b.Number, Chapter: b.Chapter, Ref: textutil.EmptyAsNull(b.Ref),
		SupersededBy: textutil.EmptyAsNull(b.SupersededBy), Deleted: textutil.EmptyAsNull(b.Deleted), Approval: textutil.EmptyAsNull(b.Approval), Text: b.Text}
}

func toRequest(q plans.DeleteRequest) apispec.FocusPlanDeleteRequest {
	return apispec.FocusPlanDeleteRequest{Id: q.ID, PlanId: q.PlanID, BlockIds: q.BlockIDs, Reason: q.Reason, RequestMessageId: q.RequestMessageID,
		RequestedBy: q.RequestedBy, State: apispec.FocusPlanDeleteRequestState(q.State), DecidedBy: q.DecidedBy, DecidedAt: q.DecidedAt,
		CreatedAt: q.CreatedAt}
}

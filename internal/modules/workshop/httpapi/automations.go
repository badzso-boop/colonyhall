// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package httpapi

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"

	"colonyhall/internal/apispec"
	"colonyhall/internal/httpx"
	"colonyhall/internal/modules/schedule"
	"colonyhall/internal/modules/workshop"
	"colonyhall/internal/platform/ids"
)

func init() {
	httpx.RegisterForbidden(workshop.ErrAutoRunToolAdminOnly)
	httpx.RegisterValidation(workshop.ErrBadAutomationTitle, workshop.ErrBadAutomationTrigger,
		workshop.ErrBadAutomationAction, workshop.ErrBadAutomationOutput)
	httpx.RegisterStatus(http.StatusConflict, workshop.ErrAutoNotEditable, workshop.ErrAutoNotActive,
		workshop.ErrAutoNotPaused, workshop.ErrAutoOneOffExpired, workshop.ErrAutoCannotRun)
}

func parseAutoAt(s, zone string) (*time.Time, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil, nil
	}
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return &t, nil
	}
	if zone == "" {
		zone = schedule.DefaultTimezone
	}
	loc, err := time.LoadLocation(zone)
	if err != nil {
		return nil, schedule.ErrBadZone
	}
	for _, layout := range []string{"2006-01-02 15:04", "2006-01-02T15:04", "2006.01.02 15:04", "2006.01.02. 15:04"} {
		if t, err := time.ParseInLocation(layout, s, loc); err == nil {
			return &t, nil
		}
	}
	return nil, schedule.ErrBadTime
}

func decodeAutomationRequest(req apispec.AutomationRequest) (workshop.AutomationInput, error) {
	zone := httpx.Deref(req.Trigger.Timezone, "")
	at, err := parseAutoAt(httpx.Deref(req.Trigger.At, ""), zone)
	if err != nil {
		return workshop.AutomationInput{}, err
	}
	tr := workshop.AutomationTrigger{
		Kind:     string(req.Trigger.Kind),
		Cron:     httpx.Deref(req.Trigger.Cron, ""),
		Timezone: zone,
		At:       at,
	}
	if req.Trigger.CatchUp != nil {
		tr.CatchUp = string(*req.Trigger.CatchUp)
	}
	if req.Trigger.Message != nil {
		tr.Message = &workshop.AutomationMessageTrigger{
			ChannelID: req.Trigger.Message.ChannelId,
			Contains:  httpx.Deref(req.Trigger.Message.Contains, ""),
		}
	}
	ac := workshop.AutomationAction{
		Kind:          string(req.Action.Kind),
		Body:          httpx.Deref(req.Action.Body, ""),
		Agent:         httpx.Deref(req.Action.Agent, ""),
		Prompt:        httpx.Deref(req.Action.Prompt, ""),
		ConnectorSlug: httpx.Deref(req.Action.ConnectorSlug, ""),
		Tool:          httpx.Deref(req.Action.Tool, ""),
	}
	if req.Action.Input != nil {
		raw, err := json.Marshal(*req.Action.Input)
		if err != nil {
			return workshop.AutomationInput{}, workshop.ErrBadAutomationAction
		}
		ac.Input = raw
	}
	out := workshop.AutomationOutput{
		ChannelID:    req.Output.ChannelId,
		ThreadRootID: httpx.Deref(req.Output.ThreadRootId, ids.Nil),
	}
	return workshop.AutomationInput{Title: req.Title, Trigger: tr, Action: ac, Output: out}, nil
}

func automationToAPI(v workshop.AutomationView) apispec.Automation {
	tr := apispec.AutomationTrigger{Kind: apispec.AutomationTriggerKind(v.Trigger.Kind)}
	if v.Trigger.Cron != "" {
		tr.Cron = httpx.Ptr(v.Trigger.Cron)
	}
	if v.Trigger.Timezone != "" {
		tr.Timezone = httpx.Ptr(v.Trigger.Timezone)
	}
	if v.Trigger.CatchUp != "" {
		cu := apispec.AutomationTriggerCatchUp(v.Trigger.CatchUp)
		tr.CatchUp = &cu
	}
	if v.Trigger.At != nil {
		tr.At = httpx.Ptr(v.Trigger.At.Format(time.RFC3339))
	}
	if v.Trigger.Message != nil {
		m := &apispec.AutomationMessageTrigger{ChannelId: v.Trigger.Message.ChannelID}
		if v.Trigger.Message.Contains != "" {
			m.Contains = httpx.Ptr(v.Trigger.Message.Contains)
		}
		tr.Message = m
	}

	ac := apispec.AutomationAction{Kind: apispec.AutomationActionKind(v.Action.Kind)}
	if v.Action.Body != "" {
		ac.Body = httpx.Ptr(v.Action.Body)
	}
	if v.Action.Agent != "" {
		ac.Agent = httpx.Ptr(v.Action.Agent)
	}
	if v.Action.Prompt != "" {
		ac.Prompt = httpx.Ptr(v.Action.Prompt)
	}
	if v.Action.ConnectorSlug != "" {
		ac.ConnectorSlug = httpx.Ptr(v.Action.ConnectorSlug)
	}
	if v.Action.Tool != "" {
		ac.Tool = httpx.Ptr(v.Action.Tool)
	}
	if len(v.Action.Input) > 0 {
		var m map[string]any
		if json.Unmarshal(v.Action.Input, &m) == nil {
			ac.Input = &m
		}
	}

	out := apispec.AutomationOutput{ChannelId: v.Output.ChannelID}
	if v.Output.ThreadRootID != ids.Nil {
		out.ThreadRootId = &v.Output.ThreadRootID
	}

	res := apispec.Automation{
		Id:         v.ID,
		CreatedBy:  v.CreatedBy,
		Title:      v.Title,
		State:      apispec.AutomationState(v.State),
		Trigger:    tr,
		Action:     ac,
		Output:     out,
		NextRunAt:  v.NextRunAt,
		LastRunAt:  v.LastRunAt,
		LastError:  v.LastError,
		RunCount:   v.RunCount,
		HasWebhook: v.HasWebhook,
		CreatedAt:  v.CreatedAt,
		UpdatedAt:  v.UpdatedAt,
	}
	if v.DraftedBy != ids.Nil {
		res.DraftedBy = &v.DraftedBy
	}
	if v.LastMessageID != ids.Nil {
		res.LastMessageId = &v.LastMessageID
	}
	if v.WebhookPath != "" {
		res.WebhookPath = httpx.Ptr(v.WebhookPath)
	}
	return res
}

func automationRunToAPI(r workshop.RoutineRun) apispec.ScheduleRun {
	dueAt := r.CreatedAt
	if r.DueAt != nil {
		dueAt = *r.DueAt
	}
	startedAt := r.CreatedAt
	if r.StartedAt != nil {
		startedAt = *r.StartedAt
	}
	late := r.Skipped || (r.DueAt != nil && startedAt.Sub(*r.DueAt) > 2*time.Minute)
	out := apispec.ScheduleRun{
		Id:         r.ID,
		DueAt:      dueAt,
		StartedAt:  startedAt,
		FinishedAt: r.FinishedAt,
		State:      apispec.ScheduleRunState(r.State),
		Late:       late,
		Manual:     r.Manual,
		Error:      r.Error,
	}
	if r.MessageID != ids.Nil {
		out.MessageId = &r.MessageID
	}
	return out
}

func registerAutomations(mux *http.ServeMux, svc *workshop.Service, wrap func(http.HandlerFunc) http.Handler) {
	mux.Handle("GET /api/v1/automations", wrap(func(w http.ResponseWriter, r *http.Request) {
		list, err := svc.ListAutomations(r.Context(), httpx.Actor(r))
		if err != nil {
			httpx.Error(w, r, err)
			return
		}
		out := apispec.AutomationList{Automations: make([]apispec.Automation, 0, len(list))}
		for _, v := range list {
			out.Automations = append(out.Automations, automationToAPI(v))
		}
		httpx.JSON(w, http.StatusOK, out)
	}))

	mux.Handle("POST /api/v1/automations", wrap(func(w http.ResponseWriter, r *http.Request) {
		var req apispec.AutomationRequest
		if err := httpx.Decode(r, &req); err != nil {
			httpx.Error(w, r, err)
			return
		}
		in, err := decodeAutomationRequest(req)
		if err != nil {
			httpx.Error(w, r, err)
			return
		}
		v, err := svc.CreateAutomation(r.Context(), httpx.Actor(r), in)
		if err != nil {
			httpx.Error(w, r, err)
			return
		}
		httpx.JSON(w, http.StatusCreated, automationToAPI(v))
	}))

	mux.Handle("GET /api/v1/automations/{automationId}", wrap(func(w http.ResponseWriter, r *http.Request) {
		id, ok := httpx.PathID(w, r, "automationId")
		if !ok {
			return
		}
		v, err := svc.GetAutomation(r.Context(), httpx.Actor(r), id)
		if err != nil {
			httpx.Error(w, r, err)
			return
		}
		httpx.JSON(w, http.StatusOK, automationToAPI(v))
	}))

	mux.Handle("PATCH /api/v1/automations/{automationId}", wrap(func(w http.ResponseWriter, r *http.Request) {
		id, ok := httpx.PathID(w, r, "automationId")
		if !ok {
			return
		}
		var req apispec.AutomationRequest
		if err := httpx.Decode(r, &req); err != nil {
			httpx.Error(w, r, err)
			return
		}
		in, err := decodeAutomationRequest(req)
		if err != nil {
			httpx.Error(w, r, err)
			return
		}
		v, err := svc.UpdateAutomation(r.Context(), httpx.Actor(r), id, in)
		if err != nil {
			httpx.Error(w, r, err)
			return
		}
		httpx.JSON(w, http.StatusOK, automationToAPI(v))
	}))

	mux.Handle("DELETE /api/v1/automations/{automationId}", wrap(func(w http.ResponseWriter, r *http.Request) {
		id, ok := httpx.PathID(w, r, "automationId")
		if !ok {
			return
		}
		if err := svc.DeleteAutomation(r.Context(), httpx.Actor(r), id); err != nil {
			httpx.Error(w, r, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))

	mux.Handle("POST /api/v1/automations/{automationId}/pause", wrap(func(w http.ResponseWriter, r *http.Request) {
		id, ok := httpx.PathID(w, r, "automationId")
		if !ok {
			return
		}
		v, err := svc.PauseAutomation(r.Context(), httpx.Actor(r), id)
		if err != nil {
			httpx.Error(w, r, err)
			return
		}
		httpx.JSON(w, http.StatusOK, automationToAPI(v))
	}))

	mux.Handle("POST /api/v1/automations/{automationId}/resume", wrap(func(w http.ResponseWriter, r *http.Request) {
		id, ok := httpx.PathID(w, r, "automationId")
		if !ok {
			return
		}
		v, err := svc.ResumeAutomation(r.Context(), httpx.Actor(r), id)
		if err != nil {
			httpx.Error(w, r, err)
			return
		}
		httpx.JSON(w, http.StatusOK, automationToAPI(v))
	}))

	mux.Handle("POST /api/v1/automations/{automationId}/run-now", wrap(func(w http.ResponseWriter, r *http.Request) {
		id, ok := httpx.PathID(w, r, "automationId")
		if !ok {
			return
		}
		v, err := svc.RunAutomationNow(r.Context(), httpx.Actor(r), id)
		if err != nil {
			httpx.Error(w, r, err)
			return
		}
		httpx.JSON(w, http.StatusOK, automationToAPI(v))
	}))

	mux.Handle("POST /api/v1/automations/{automationId}/webhook", wrap(func(w http.ResponseWriter, r *http.Request) {
		id, ok := httpx.PathID(w, r, "automationId")
		if !ok {
			return
		}
		path, err := svc.RotateAutomationWebhook(r.Context(), httpx.Actor(r), id)
		if err != nil {
			httpx.Error(w, r, err)
			return
		}
		httpx.JSON(w, http.StatusOK, apispec.RoutineWebhook{Path: path})
	}))

	mux.Handle("GET /api/v1/automations/{automationId}/runs", wrap(func(w http.ResponseWriter, r *http.Request) {
		id, ok := httpx.PathID(w, r, "automationId")
		if !ok {
			return
		}
		limit := schedule.DefaultRunLimit
		if raw := r.URL.Query().Get("limit"); raw != "" {
			n, err := strconv.Atoi(raw)
			if err != nil || n < 1 {
				httpx.Error(w, r, &httpx.BadRequest{Detail: "limit must be a positive integer"})
				return
			}
			limit = n
		}
		runs, err := svc.ListAutomationRuns(r.Context(), httpx.Actor(r), id, limit)
		if err != nil {
			httpx.Error(w, r, err)
			return
		}
		out := apispec.ScheduleRunList{Runs: make([]apispec.ScheduleRun, 0, len(runs))}
		for _, run := range runs {
			out.Runs = append(out.Runs, automationRunToAPI(run))
		}
		httpx.JSON(w, http.StatusOK, out)
	}))
}

// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package work

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"colonyhall/internal/eventlog"
	"colonyhall/internal/modules/identity"
	"colonyhall/internal/modules/plans"
	"colonyhall/internal/modules/sessions"
	"colonyhall/internal/platform/db"
	"colonyhall/internal/platform/ids"
)

// ItemInput is the orchestrator's description of an item (7.1).
type ItemInput struct {
	Title        string
	Description  string
	Project      string // name or id; "" uses the plan's project
	Size         string
	Refs         []string
	Areas        []string
	RuleSections []string
	DependsOn    []string // item numbers ("3", "P-12/3") or ids
	SkipTest     bool
	TestKind     string
	Environment  string
	// Kind is ItemCode (default) or ItemDocs; it is set on create only.
	Kind string
	// SessionName is the coder's session name in the item's thread (19.3);
	// "" derives one from the title.
	SessionName string
}

// Created is a new item with its display reference.
type Created struct {
	Item Item
	Ref  string
}

var itemRefRe = regexp.MustCompile(`^(?i)(?:p-?(\d+)/)?(\d{1,4})$`)

// FindItem returns an item by id or by "P-12/3"; a bare number needs the plan.
func (s *Service) FindItem(ctx context.Context, by identity.Actor, ref string, planID ids.ID) (Item, plans.Plan, error) {
	ref = strings.TrimSpace(ref)
	if id, err := ids.Parse(ref); err == nil {
		return s.Get(ctx, by, id)
	}
	m := itemRefRe.FindStringSubmatch(ref)
	if m == nil {
		return Item{}, plans.Plan{}, ErrNotFound
	}
	var p plans.Plan
	var err error
	switch {
	case m[1] != "":
		p, err = s.Plans.Find(ctx, by, m[1])
	case planID != ids.Nil:
		p, err = s.Plans.Get(ctx, by, planID)
	default:
		return Item{}, plans.Plan{}, ErrNotFound
	}
	if err != nil {
		return Item{}, plans.Plan{}, ErrNotFound
	}
	n, _ := strconv.Atoi(m[2])
	it, err := s.Store.GetItemByNumber(ctx, by.WorkspaceID, p.ID, n)
	if errors.Is(err, db.ErrNotFound) {
		return Item{}, plans.Plan{}, ErrNotFound
	}
	return it, p, err
}

// Get returns an item of the caller's workspace and its plan.
func (s *Service) Get(ctx context.Context, by identity.Actor, id ids.ID) (Item, plans.Plan, error) {
	it, err := s.Store.GetItem(ctx, by.WorkspaceID, id)
	if errors.Is(err, db.ErrNotFound) {
		return Item{}, plans.Plan{}, ErrNotFound
	}
	if err != nil {
		return Item{}, plans.Plan{}, err
	}
	p, err := s.Plans.Get(ctx, by, it.PlanID)
	return it, p, err
}

// List returns a plan's items by number.
func (s *Service) List(ctx context.Context, by identity.Actor, planID ids.ID) ([]Item, plans.Plan, error) {
	p, err := s.Plans.Get(ctx, by, planID)
	if err != nil {
		return nil, plans.Plan{}, err
	}
	list, err := s.Store.ListItems(ctx, by.WorkspaceID, p.ID)
	return list, p, err
}

// Mine lists the caller's items that are not done.
func (s *Service) Mine(ctx context.Context, by identity.Actor) ([]Item, error) {
	return s.Store.ItemsOf(ctx, by.WorkspaceID, by.ID)
}

// Log returns an item's events, oldest first.
func (s *Service) Log(ctx context.Context, by identity.Actor, id ids.ID) ([]Event, error) {
	if _, _, err := s.Get(ctx, by, id); err != nil {
		return nil, err
	}
	return s.Store.ListEvents(ctx, by.WorkspaceID, id)
}

func cleanList(in []string, max int, norm func(string) (string, bool)) ([]string, bool) {
	out := []string{}
	for _, x := range in {
		x = strings.TrimSpace(x)
		if x == "" {
			continue
		}
		if norm != nil {
			var ok bool
			if x, ok = norm(x); !ok {
				return nil, false
			}
		} else if len(x) > MaxPattern {
			return nil, false
		}
		if !slices.Contains(out, x) {
			out = append(out, x)
		}
	}
	return out, len(out) <= max
}

// apply validates in and writes it onto it (a new item or a patch of a new one).
func (s *Service) apply(ctx context.Context, by identity.Actor, p plans.Plan, it *Item, in ItemInput) error {
	in.Title, in.Description = strings.TrimSpace(in.Title), strings.TrimSpace(in.Description)
	if in.Title == "" || len([]rune(in.Title)) > MaxTitle || len(in.Description) > MaxDescription || !ValidSize(in.Size) ||
		len(in.TestKind) > 50 || len(in.Environment) > 100 {
		return ErrInvalid
	}
	refs, ok1 := cleanList(in.Refs, MaxRefs, nil)
	areas, ok2 := cleanList(in.Areas, MaxList, NormalizePattern)
	rules, ok3 := cleanList(in.RuleSections, MaxList, nil)
	if !ok1 || !ok2 || !ok3 {
		return ErrInvalid
	}
	var deps []ids.ID
	for _, d := range in.DependsOn {
		if strings.TrimSpace(d) == "" {
			continue
		}
		dep, dp, err := s.FindItem(ctx, by, d, p.ID)
		if err != nil || dp.ID != p.ID || dep.ID == it.ID {
			return fmt.Errorf("%w: dependency %q is not another item of %s", ErrInvalid, d, p.Ref())
		}
		if !slices.Contains(deps, dep.ID) {
			deps = append(deps, dep.ID)
		}
	}
	if len(deps) > MaxList {
		return ErrInvalid
	}
	it.ProjectID = p.ProjectID
	if in.Project != "" {
		pr, err := s.Projects.Resolve(ctx, by, in.Project)
		if err != nil {
			return fmt.Errorf("%w: project %q not found", ErrInvalid, in.Project)
		}
		it.ProjectID = &pr.ID
	}
	name, err := s.itemSessionName(ctx, by.WorkspaceID, *it, in)
	if err != nil {
		return err
	}
	it.Title, it.Description, it.Size, it.SessionName = in.Title, in.Description, in.Size, name
	it.Refs, it.Areas, it.RuleSections, it.DependsOn = refs, areas, rules, deps
	it.SkipTest, it.TestKind, it.Environment = in.SkipTest, strings.TrimSpace(in.TestKind), strings.TrimSpace(in.Environment)
	if it.Kind == ItemDocs { // documentation only: no test step (9.5); review is never skipped
		it.SkipTest, it.TestKind = true, ""
	}
	return nil
}

// breakdownChanged: a change to the items after the breakdown was proposed
// takes the proposal back; a human approves the new one.
func (s *Service) breakdownChanged(ctx context.Context, r *Run) error {
	if r.BreakdownState != BreakdownProposed {
		return nil
	}
	r.BreakdownState, r.BreakdownProposedAt, r.UpdatedAt = BreakdownOpen, nil, s.Clock.Now()
	return s.Store.UpdateRun(ctx, r)
}

// Create adds an item to a plan in breakdown or in progress.
func (s *Service) Create(ctx context.Context, by identity.Actor, planRef string, in ItemInput) (Created, error) {
	p, err := s.Plans.Find(ctx, by, planRef)
	if err != nil {
		return Created{}, err
	}
	r, err := s.GetRun(ctx, by, p.ID)
	if err != nil {
		return Created{}, err
	}
	if err := orchestrates(by, r); err != nil {
		return Created{}, err
	}
	if !p.Running() {
		return Created{}, ErrPlanState
	}
	now := s.Clock.Now()
	kind := strings.ToLower(strings.TrimSpace(in.Kind))
	switch kind {
	case "", ItemCode:
		kind = ItemCode
	case ItemDocs:
		if r.DocumenterID == nil {
			return Created{}, ErrNoDocumenter
		}
	default:
		return Created{}, ErrInvalid
	}
	it := Item{ID: s.IDs.New(), WorkspaceID: by.WorkspaceID, PlanID: p.ID, State: StateNew, Wave: 1, Kind: kind,
		CreatedBy: by.ID, CreatedAt: now, UpdatedAt: now}
	if err := s.apply(ctx, by, p, &it, in); err != nil {
		return Created{}, err
	}
	err = s.inTx(ctx, func(ctx context.Context) ([]eventlog.Event, error) {
		existing, err := s.Store.ListItems(ctx, by.WorkspaceID, p.ID)
		if err != nil {
			return nil, err
		}
		if len(existing) >= MaxItemsPerPlan {
			return nil, ErrInvalid
		}
		if it.Number, err = s.Store.NextNumber(ctx, by.WorkspaceID, p.ID); err != nil {
			return nil, err
		}
		waves, _ := Waves(append(existing, it))
		if w := waves[it.ID]; w > 0 {
			it.Wave = w
		}
		if err := s.Store.InsertItem(ctx, it); err != nil {
			return nil, err
		}
		if err := s.log(ctx, by, it, KindCreated, "", StateNew, "", nil); err != nil {
			return nil, err
		}
		if err := s.breakdownChanged(ctx, &r); err != nil {
			return nil, err
		}
		ev, err := s.itemEvent(by, EventCreated, p, it, "")
		if err != nil {
			return nil, err
		}
		evs := []eventlog.Event{ev}
		if p.State == plans.StateInProgress {
			more, err := s.schedule(ctx, p, r, by)
			if err != nil {
				return nil, err
			}
			evs = append(evs, more...)
		}
		return evs, nil
	})
	return Created{Item: it, Ref: Ref(p.Number, it.Number)}, err
}

// Update changes an item that is not assigned yet.
func (s *Service) Update(ctx context.Context, by identity.Actor, itemRef string, planID ids.ID, in ItemInput) (Item, error) {
	it, p, err := s.FindItem(ctx, by, itemRef, planID)
	if err != nil {
		return Item{}, err
	}
	r, err := s.GetRun(ctx, by, p.ID)
	if err != nil {
		return Item{}, err
	}
	if err := orchestrates(by, r); err != nil {
		return Item{}, err
	}
	if it.State != StateNew {
		return Item{}, ErrState
	}
	if err := s.apply(ctx, by, p, &it, in); err != nil {
		return Item{}, err
	}
	err = s.inTx(ctx, func(ctx context.Context) ([]eventlog.Event, error) {
		list, err := s.Store.ListItems(ctx, by.WorkspaceID, p.ID)
		if err != nil {
			return nil, err
		}
		for i := range list {
			if list[i].ID == it.ID {
				list[i] = it
			}
		}
		waves, _ := Waves(list)
		if w := waves[it.ID]; w > 0 {
			it.Wave = w
		}
		it.UpdatedAt = s.Clock.Now()
		if err := s.Store.UpdateItem(ctx, &it); err != nil {
			return nil, err
		}
		if err := s.log(ctx, by, it, KindUpdated, "", "", "", nil); err != nil {
			return nil, err
		}
		if err := s.breakdownChanged(ctx, &r); err != nil {
			return nil, err
		}
		ev, err := s.itemEvent(by, EventUpdated, p, it, "")
		return []eventlog.Event{ev}, err
	})
	return it, err
}

// itemSessionName is the item's session name (19.3): the orchestrator's,
// checked; else the one it has while its title stays; else one made from
// the title ("" when none can be made).
func (s *Service) itemSessionName(ctx context.Context, workspaceID ids.ID, it Item, in ItemInput) (string, error) {
	name := strings.TrimSpace(in.SessionName)
	if s.SessionNames == nil {
		return name, nil
	}
	if name == "" && it.SessionName != "" && it.Title == in.Title {
		return it.SessionName, nil
	}
	if name == "" {
		// The title names the work; the verb is the kind of work, "add"
		// unless the title starts with one (19.3).
		raw := in.Title
		if first, _, _ := strings.Cut(strings.ToLower(raw), " "); it.Kind == ItemDocs {
			raw = "docs " + raw
		} else if !slices.Contains(sessions.DefaultVerbs, first) {
			raw = "add " + raw
		}
		return s.SessionNames.SuggestName(ctx, workspaceID, raw), nil
	}
	if err := s.SessionNames.CheckName(ctx, workspaceID, name); err != nil {
		return "", fmt.Errorf("%w: session_name: %w", ErrInvalid, err)
	}
	return name, nil
}

// ThreadSessionName is the session name an agent's new session in a thread
// inherits (19.3): the item's, for its assignee in the item's thread; ref
// is a context word from the item's reference (p12-task3), to tell two
// sessions of one name apart.
func (s *Service) ThreadSessionName(ctx context.Context, workspaceID, threadRootID, agentID ids.ID) (name, ref string) {
	it, err := s.Store.GetItemByThread(ctx, workspaceID, threadRootID)
	if err != nil || it.SessionName == "" || it.AssigneeID == nil || *it.AssigneeID != agentID {
		return "", ""
	}
	by, err := s.Actors.ActorByID(ctx, agentID)
	if err != nil {
		return it.SessionName, ""
	}
	p, err := s.Plans.Get(ctx, by, it.PlanID)
	if err != nil {
		return it.SessionName, ""
	}
	return it.SessionName, fmt.Sprintf("p%d-task%d", p.Number, it.Number)
}

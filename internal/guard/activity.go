// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package guard

import (
	"context"
	"sync"
	"time"
)

type activityEntry struct {
	channelID     string
	threadRootID  string
	refs          int
	stopHeartbeat chan struct{}
}

func (a *Agent) activityTarget(it Item) (string, string) {
	if r := it.Route(); r != nil && r.ChannelID != "" {
		return r.ChannelID, r.ThreadRootID
	}
	chID := it.ChannelID
	thID := it.ThreadRootID
	if it.DM && thID == "" {
		thID = ThreadRoot(it)
	}
	return chID, thID
}

func (a *Agent) startActivity(channelID, threadRootID string) func() {
	key := channelID + ":" + threadRootID
	a.activityMu.Lock()
	if a.activeActivity == nil {
		a.activeActivity = make(map[string]*activityEntry)
	}
	entry, exists := a.activeActivity[key]
	if !exists {
		entry = &activityEntry{
			channelID:     channelID,
			threadRootID:  threadRootID,
			refs:          1,
			stopHeartbeat: make(chan struct{}),
		}
		a.activeActivity[key] = entry
		a.activityMu.Unlock()

		actCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		if err := a.Client.SetActivity(actCtx, channelID, threadRootID, "working"); err != nil {
			a.Log.Warn("guard: activity report failed", "state", "working", "err", err)
		}
		cancel()

		go func(e *activityEntry) {
			ticker := time.NewTicker(20 * time.Second)
			defer ticker.Stop()
			for {
				select {
				case <-e.stopHeartbeat:
					return
				case <-ticker.C:
					hCtx, hCancel := context.WithTimeout(context.Background(), 5*time.Second)
					if err := a.Client.SetActivity(hCtx, e.channelID, e.threadRootID, "working"); err != nil {
						a.Log.Warn("guard: activity report failed", "state", "working", "err", err)
					}
					hCancel()
				}
			}
		}(entry)
	} else {
		entry.refs++
		a.activityMu.Unlock()
	}

	var once sync.Once
	return func() {
		once.Do(func() {
			a.activityMu.Lock()
			entry.refs--
			if entry.refs <= 0 {
				delete(a.activeActivity, key)
				close(entry.stopHeartbeat)
				a.activityMu.Unlock()

				actCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				if err := a.Client.SetActivity(actCtx, channelID, threadRootID, "idle"); err != nil {
					a.Log.Warn("guard: activity report failed", "state", "idle", "err", err)
				}
				cancel()
			} else {
				a.activityMu.Unlock()
			}
		})
	}
}

func (a *Agent) withActivity(ctx context.Context, channelID, threadRootID string, run func() error) error {
	stop := a.startActivity(channelID, threadRootID)
	defer stop()
	return run()
}

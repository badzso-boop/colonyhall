// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package schedule

// Event types (audit log; admins see them live).
const (
	EventCreated  = "schedule.created"
	EventUpdated  = "schedule.updated"
	EventPaused   = "schedule.paused"
	EventResumed  = "schedule.resumed"
	EventRunNow   = "schedule.run_now"
	EventCanceled = "schedule.canceled"
	EventFired    = "schedule.fired"
	EventFailing  = "schedule.failing"
)

// Event is the payload of schedule events.
type Event struct {
	ScheduleID string `json:"schedule_id"`
	ChannelID  string `json:"channel_id,omitempty"`
	Cron       string `json:"cron,omitempty"`
	NextRunAt  string `json:"next_run_at,omitempty"`
	MessageID  string `json:"message_id,omitempty"`
	Late       bool   `json:"late,omitempty"`
	Error      string `json:"error,omitempty"`
}

// FailingEvent is emitted once when a schedule hits FailureNotifyThreshold
// consecutive failures; the activity module turns it into an item for CreatedBy.
type FailingEvent struct {
	ScheduleID          string `json:"schedule_id"`
	CreatedBy           string `json:"created_by"`
	ChannelID           string `json:"channel_id,omitempty"`
	ConsecutiveFailures int    `json:"consecutive_failures"`
	Error               string `json:"error,omitempty"`
}

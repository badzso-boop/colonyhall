// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package guard

import (
	"context"
	"strings"
	"unicode/utf8"

	"colonyhall/internal/platform/filelinks"
	"colonyhall/internal/platform/textutil"
)

// reportError keeps an error's details out of the chat: they go to the
// server (humans only) and the guard's log; the thread gets a short note
// with a reference the web page turns into a "details" button.
func (a *Agent) reportError(ctx context.Context, it Item, summary, detail, clientID string) (string, error) {
	if a.Log != nil {
		a.Log.Error("guard: run error", "agent", a.logName(), "summary", summary, "detail", detail)
	}
	thread := it.ThreadRootID
	if thread == "" && !it.DM {
		thread = it.ItemID
		if thread == "" {
			thread = it.ID
		}
	}
	msg := "⚠️ I ran into an error."
	id, err := a.Client.ReportError(ctx, it.ChannelID, thread, summary, detail)
	if err == nil && id != "" {
		msg += " [error:" + id + "]"
	} else if err != nil && a.Log != nil {
		a.Log.Warn("guard: could not store the error details", "err", err)
	}
	return id, a.reply(ctx, it, msg, clientID)
}

// reply answers in the item's thread (top level in a DM without a thread).
func (a *Agent) reply(ctx context.Context, it Item, text, clientID string) error {
	_, err := a.replyWithID(ctx, it, text, clientID)
	return err
}

func (a *Agent) replyWithID(ctx context.Context, it Item, text, clientID string) (string, error) {
	thread := it.ThreadRootID
	if thread == "" && !it.DM {
		thread = it.ItemID
		if thread == "" {
			thread = it.ID
		}
	}
	text = strings.TrimSpace(text)
	fullLinks := filelinks.FileLinks(text)
	clipped := textutil.Fit(text, MaxReplyLen)
	msgID, err := a.Client.SendAnswer(ctx, it.ChannelID, thread, clipped, clientID, false, it.AnswersMessageID)
	if err := halted(err); err != nil {
		return "", err
	}
	a.sendLostLinks(ctx, it, thread, fullLinks, clipped, clientID)
	return msgID, nil
}

// MaxLongReply bounds a direct-mode answer (a report someone asked for).
const MaxLongReply = 8000

// replyLong answers in the thread like reply, but a text longer than the
// usual limit is sent as an elaborate message instead of being cut. Used
// for direct-mode answers: a human asked, and a report may be long.
func (a *Agent) replyLong(ctx context.Context, it Item, text, clientID string) error {
	_, err := a.replyLongWithID(ctx, it, text, clientID)
	return err
}

func (a *Agent) replyLongWithID(ctx context.Context, it Item, text, clientID string) (string, error) {
	text = strings.TrimSpace(text)
	if utf8.RuneCountInString(text) <= MaxReplyLen {
		return a.replyWithID(ctx, it, text, clientID)
	}
	thread := it.ThreadRootID
	if thread == "" && !it.DM {
		thread = it.ItemID
		if thread == "" {
			thread = it.ID
		}
	}
	fullLinks := filelinks.FileLinks(text)
	clipped := textutil.Fit(text, MaxLongReply)
	msgID, err := a.Client.SendAnswer(ctx, it.ChannelID, thread, clipped, clientID, true, it.AnswersMessageID)
	if err := halted(err); err != nil {
		return "", err
	}
	a.sendLostLinks(ctx, it, thread, fullLinks, clipped, clientID)
	return msgID, nil
}

func (a *Agent) sendLostLinks(ctx context.Context, it Item, thread string, fullLinks []string, clipped, clientID string) {
	if len(fullLinks) == 0 {
		return
	}
	clippedLinks := filelinks.FileLinks(clipped)
	clippedSet := make(map[string]bool, len(clippedLinks))
	for _, l := range clippedLinks {
		clippedSet[l] = true
	}
	var lost []string
	for _, l := range fullLinks {
		if !clippedSet[l] {
			lost = append(lost, l)
		}
	}
	if len(lost) == 0 {
		return
	}
	body := "📎\n" + strings.Join(lost, "\n")
	filesClientID := clientID + "-files"
	var err error
	if utf8.RuneCountInString(body) <= MaxReplyLen {
		err = a.Client.Send(ctx, it.ChannelID, thread, body, filesClientID)
	} else {
		_, err = a.Client.SendLong(ctx, it.ChannelID, thread, body, filesClientID, true)
	}
	if err != nil && a.Log != nil {
		agentName := a.logName()
		a.Log.Warn("guard: follow-up file links failed", "err", err, "agent", agentName, "channel", it.ChannelID)
	}
}

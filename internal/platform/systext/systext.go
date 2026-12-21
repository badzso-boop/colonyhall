// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

// Package systext holds the texts the server and the guard write into the
// chat themselves (system notes, approval questions, status notes), in the
// workspace's language. A message is stored with its text, so the language
// is the workspace's at the time it was written; the PWA translates its own
// interface separately.
package systext

import (
	"fmt"
	"time"
)

// The languages a workspace can choose; Default when unset or unknown.
const (
	HU      = "hu"
	EN      = "en"
	Default = HU
)

// Languages lists the supported languages.
var Languages = []string{HU, EN}

// Valid reports whether lang is a supported language.
func Valid(lang string) bool { return lang == HU || lang == EN }

// Normalize returns lang if it is supported, else Default.
func Normalize(lang string) string {
	if Valid(lang) {
		return lang
	}
	return Default
}

// Key names one text of the catalog.
type Key string

// The texts. The comments give the format arguments in order.
const (
	MembersAdded       Key = "members.added"          // by handle, added list ("@a, @b")
	MemberRemoved      Key = "members.removed"        // by handle, target handle
	MemberLeft         Key = "members.left"           // handle
	MemberReadOnly     Key = "members.readOnly"       // target handle
	MemberCanWrite     Key = "members.canWrite"       // target handle
	ChannelRenamed     Key = "channel.renamed"        // by handle, old name, new name
	ChannelDescription Key = "channel.description"    // by handle
	ChannelArchived    Key = "channel.archived"       // by handle
	ChannelUnarchived  Key = "channel.unarchived"     // by handle
	ChannelLocked      Key = "channel.locked"         // by handle
	ChannelUnlocked    Key = "channel.unlocked"       // by handle
	RetractNote        Key = "run.retracted"          // -
	QuotaFiveHour      Key = "quota.fiveHour"         // percent, reset time
	QuotaSevenDay      Key = "quota.sevenDay"         // percent, weekday (Weekday), reset time
	QuotaGeneric       Key = "quota.generic"          // percent, reset time
	MachineBusy        Key = "quota.machineBusy"      // -
	AgyQuota           Key = "quota.agy"              // model, reset time
	AgyQuotaRetry      Key = "quota.agyRetry"         // model, reset time
	DelegationAsk      Key = "delegation.ask"         // from handle, to handle, task text
	DelegationAdmin    Key = "delegation.adminOnly"   // -
	ApproveOption      Key = "delegation.approve"     // - (an answer option; delegation.IsApproveAnswer must know it)
	DenyOption         Key = "delegation.deny"        // - (an answer option)
	DelegationDenied   Key = "delegation.denied"      // answerer handle
	DelegationExpired  Key = "delegation.expired"     // -
	ByGrant            Key = "delegation.byGrant"     // -
	CompactionAuto     Key = "compaction.auto"        // messages, tokens in, summary tokens
	CompactionManual   Key = "compaction.manual"      // requester handle, messages, tokens in, summary tokens
	StorageFull        Key = "storage.full"           // used, quota
	StorageWarn        Key = "storage.warn"           // percent, used, quota
	TimeoutIdleMin     Key = "timeout.idleMin"        // minutes
	TimeoutIdleSec     Key = "timeout.idleSec"        // seconds
	TimeoutMaxHour     Key = "timeout.maxHour"        // hours
	TimeoutMaxMin      Key = "timeout.maxMin"         // minutes
	TimeoutMaxSec      Key = "timeout.maxSec"         // seconds
	TerminalKilled     Key = "terminal.killed"        // name
	TerminalDone       Key = "terminal.done"          // name, duration
	TerminalFailedExit Key = "terminal.failedExit"    // name, exit code, duration
	TerminalFailed     Key = "terminal.failed"        // name, duration
	SentForApproval    Key = "direct.sentForApproval" // approver handle ("@norbi")
	StepThinking       Key = "step.thinking"          // -
	StepAnswering      Key = "step.answering"         // -
	PlanGo             Key = "plan.go"                // - (the human's go-ahead for a Focus plan, as the PWA's button says)
)

var catalog = map[string]map[Key]string{
	HU: {
		MembersAdded:       "➕ @%s hozzáadta: %s",
		MemberRemoved:      "👋 @%s eltávolította: @%s",
		MemberLeft:         "👋 @%s kilépett a csatornából",
		MemberReadOnly:     "🔒 @%s mostantól csak olvashatja a csatornát",
		MemberCanWrite:     "✏️ @%s mostantól írhatja a csatornát",
		ChannelRenamed:     "✏️ @%s átnevezte: #%s → #%s",
		ChannelDescription: "📝 @%s frissítette a csatorna leírását",
		ChannelArchived:    "🗄 @%s archiválta a csatornát",
		ChannelUnarchived:  "🗄 @%s visszaállította a csatornát",
		ChannelLocked:      "🔒 @%s zárolta a csatornát az agentek elől",
		ChannelUnlocked:    "🔓 @%s feloldotta a csatorna zárolását",
		RetractNote:        "⏹ Leállítottam: az üzenetet visszavonták.",
		QuotaFiveHour:      "⏸ A Claude 5 órás kerete %d%%-on, %s-kor folytatom.",
		QuotaSevenDay:      "⏸ A Claude heti kerete %d%%-on, %s %s-kor folytatom.",
		QuotaGeneric:       "⏸ A Claude kerete %d%%-on, %s-kor folytatom.",
		MachineBusy:        "⏳ sorban állok, a gép most foglalt",
		AgyQuota:           "⏸ Az Antigravity kerete (%s) elfogyott, %s-kor folytatom.",
		AgyQuotaRetry:      "⏸ Az Antigravity kerete (%s) elfogyott, %s-kor újrapróbálom.",
		DelegationAsk:      "@%s feladatot adna @%s-nak: »%s« Jóváhagyod?",
		DelegationAdmin:    "csak admin hagyhatja jóvá",
		ApproveOption:      "Jóváhagyom",
		DenyOption:         "Elutasítom",
		DelegationDenied:   "@%s elutasította",
		DelegationExpired:  "lejárt",
		ByGrant:            "az engedély alapján",
		CompactionAuto:     "🗜 Automatikus tömörítés — %d üzenet, ~%d token → ~%d tokenes kivonat",
		CompactionManual:   "🗜 Tömörítés (kérte: @%s) — %d üzenet, ~%d token → ~%d tokenes kivonat",
		StorageFull: "⛔ A munkaterület tárhelye megtelt: %s / %s foglalt. Új fájlt nem lehet feltölteni, " +
			"és az őrök nem ébresztik az agenteket, amíg nincs hely. Üzenetet továbbra is lehet írni. " +
			"Mindenki a saját fájljait törölheti a „Fájljaim” oldalon; a keretet a Rendszerállapot oldalon emelheted.",
		StorageWarn: "⚠️ A munkaterület tárhelye elérte a %d%%-ot: %s / %s foglalt. " +
			"Ha megtelik, a feltöltés hibát ad, és az agentek szünetelnek. " +
			"Mindenki a saját fájljait törölheti a „Fájljaim” oldalon; a keretet a Rendszerállapot oldalon emelheted.",
		TimeoutIdleMin:     "⏱ Leállítottam: %d perce nem jött semmi a klienstől.",
		TimeoutIdleSec:     "⏱ Leállítottam: %d másodperce nem jött semmi a klienstől.",
		TimeoutMaxHour:     "⏱ Leállítottam: elérte a(z) %d órás korlátot.",
		TimeoutMaxMin:      "⏱ Leállítottam: elérte a(z) %d perces korlátot.",
		TimeoutMaxSec:      "⏱ Leállítottam: elérte a(z) %d másodperces korlátot.",
		TerminalKilled:     "⛔ %s leállítva",
		TerminalDone:       "⚙️ %s kész · exit 0 · %s",
		TerminalFailedExit: "⚠️ %s hibával állt le · exit %d · %s",
		TerminalFailed:     "⚠️ %s hibával állt le · %s",
		SentForApproval:    "Ezt a feladatot jóváhagyásra küldtem (%s).",
		StepThinking:       "Gondolkodik…",
		StepAnswering:      "Válaszol…",
		PlanGo:             "Mehet",
	},
	EN: {
		MembersAdded:       "➕ @%s added %s",
		MemberRemoved:      "👋 @%s removed @%s",
		MemberLeft:         "👋 @%s left the channel",
		MemberReadOnly:     "🔒 @%s can now only read the channel",
		MemberCanWrite:     "✏️ @%s can now write in the channel",
		ChannelRenamed:     "✏️ @%s renamed the channel: #%s → #%s",
		ChannelDescription: "📝 @%s updated the channel description",
		ChannelArchived:    "🗄 @%s archived the channel",
		ChannelUnarchived:  "🗄 @%s restored the channel",
		ChannelLocked:      "🔒 @%s locked the channel for agents",
		ChannelUnlocked:    "🔓 @%s unlocked the channel",
		RetractNote:        "⏹ Stopped: the message was retracted.",
		QuotaFiveHour:      "⏸ Claude's 5-hour limit is at %d%%, I'll continue at %s.",
		QuotaSevenDay:      "⏸ Claude's weekly limit is at %d%%, I'll continue %s at %s.",
		QuotaGeneric:       "⏸ Claude's limit is at %d%%, I'll continue at %s.",
		MachineBusy:        "⏳ queued, the machine is busy right now",
		AgyQuota:           "⏸ The Antigravity quota (%s) ran out, I'll continue at %s.",
		AgyQuotaRetry:      "⏸ The Antigravity quota (%s) ran out, I'll retry at %s.",
		DelegationAsk:      "@%s would give @%s a task: “%s” Approve?",
		DelegationAdmin:    "only an admin can approve this",
		ApproveOption:      "Approve",
		DenyOption:         "Deny",
		DelegationDenied:   "@%s rejected it",
		DelegationExpired:  "expired",
		ByGrant:            "approved by the grant",
		CompactionAuto:     "🗜 Automatic compaction — %d messages, ~%d tokens → ~%d-token summary",
		CompactionManual:   "🗜 Compaction (requested by @%s) — %d messages, ~%d tokens → ~%d-token summary",
		StorageFull: "⛔ The workspace storage is full: %s / %s used. New files cannot be uploaded, " +
			"and the guards do not wake agents until there is room. Messages can still be sent. " +
			"Everyone can delete their own files on the “My files” page; the quota can be raised on the System status page.",
		StorageWarn: "⚠️ The workspace storage reached %d%%: %s / %s used. " +
			"When it is full, uploads fail and agents pause. " +
			"Everyone can delete their own files on the “My files” page; the quota can be raised on the System status page.",
		TimeoutIdleMin:     "⏱ Stopped: nothing came from the client for %d minutes.",
		TimeoutIdleSec:     "⏱ Stopped: nothing came from the client for %d seconds.",
		TimeoutMaxHour:     "⏱ Stopped: the run reached its %d-hour limit.",
		TimeoutMaxMin:      "⏱ Stopped: the run reached its %d-minute limit.",
		TimeoutMaxSec:      "⏱ Stopped: the run reached its %d-second limit.",
		TerminalKilled:     "⛔ %s stopped",
		TerminalDone:       "⚙️ %s done · exit 0 · %s",
		TerminalFailedExit: "⚠️ %s failed · exit %d · %s",
		TerminalFailed:     "⚠️ %s failed · %s",
		SentForApproval:    "I sent this task for approval (%s).",
		StepThinking:       "Thinking…",
		StepAnswering:      "Answering…",
		PlanGo:             "Go",
	},
}

// planChapters are the titles of a Focus plan's fixed chapters 1-11
// (planfile.Template, whose own titles are the Hungarian ones), by language.
// A chapter is identified by its n= number, so its title is free text.
var planChapters = map[string][]string{
	HU: {"Cél és háttér", "Projekt(ek) és érintett részek", "Követelmények", "Megoldás", "Nem cél",
		"Elfogadási feltételek", "Kockázatok és nyitott pontok", "Bontási javaslat", "Kérdések és válaszok",
		"Kiegészítések", "Átvételi jegyzőkönyv"},
	EN: {"Goal and background", "Project(s) and affected parts", "Requirements", "Solution", "Out of scope",
		"Acceptance criteria", "Risks and open points", "Breakdown proposal", "Questions and answers",
		"Additions", "Acceptance record"},
}

// PlanChapter is the title of a plan's fixed chapter n (1-11) in lang;
// "" for another n.
func PlanChapter(lang string, n int) string {
	titles := planChapters[Normalize(lang)]
	if n < 1 || n > len(titles) {
		return ""
	}
	return titles[n-1]
}

// T returns the text for key in lang (Default for an unknown language),
// formatted with args.
func T(lang string, key Key, args ...any) string {
	format, ok := catalog[Normalize(lang)][key]
	if !ok {
		format = catalog[Default][key]
	}
	if len(args) == 0 {
		return format
	}
	return fmt.Sprintf(format, args...)
}

var weekdays = map[string]map[time.Weekday]string{
	HU: {
		time.Monday: "hétfőn", time.Tuesday: "kedden", time.Wednesday: "szerdán", time.Thursday: "csütörtökön",
		time.Friday: "pénteken", time.Saturday: "szombaton", time.Sunday: "vasárnap",
	},
	EN: {
		time.Monday: "on Monday", time.Tuesday: "on Tuesday", time.Wednesday: "on Wednesday", time.Thursday: "on Thursday",
		time.Friday: "on Friday", time.Saturday: "on Saturday", time.Sunday: "on Sunday",
	},
}

// Weekday names a day as "on <day>" in lang (for QuotaSevenDay).
func Weekday(lang string, d time.Weekday) string {
	return weekdays[Normalize(lang)][d]
}

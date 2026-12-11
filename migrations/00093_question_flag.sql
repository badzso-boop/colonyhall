-- +goose Up
-- The Focus plan, part 7 (docs/27-fokusz-agent-hierarchia-terv.md 7.4/8):
-- a human marks an orchestrator's answer from the plan as wrong in the
-- daily digest. The mark sends the task back to the orchestrator and feeds
-- the "orchestrator accuracy" metric of the 16.0 gate. Behind
-- COLONY_FEATURE_FOCUS; only columns are added. The change itself is in
-- the event log (question.flagged).
ALTER TABLE question ADD COLUMN flagged_by uuid REFERENCES actor(id);
ALTER TABLE question ADD COLUMN flagged_at timestamptz;
ALTER TABLE question ADD COLUMN flag_note text NOT NULL DEFAULT '' CHECK (length(flag_note) <= 2000);

-- +goose Down
ALTER TABLE question DROP COLUMN IF EXISTS flag_note;
ALTER TABLE question DROP COLUMN IF EXISTS flagged_at;
ALTER TABLE question DROP COLUMN IF EXISTS flagged_by;

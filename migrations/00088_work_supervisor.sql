-- +goose Up
-- The Focus plan, part 14 (docs/27-fokusz-agent-hierarchia-terv.md 11, 14,
-- F5): the supervisor. The server computes the rule-based signals (stalled
-- item, failed runs in a row, rules changed under a running item, missing
-- review or test, files outside the item's areas); the "Mehet" may name a
-- supervisor agent that pauses a plan or flags a concern. Every signal is
-- kept (append-only); a human gets at most one combined notice an hour.
-- Behind COLONY_FEATURE_FOCUS.

ALTER TABLE work_plan_run ADD COLUMN supervisor_id uuid;
ALTER TABLE work_plan_run ADD CONSTRAINT work_plan_run_supervisor_ws_fkey
    FOREIGN KEY (supervisor_id, workspace_id) REFERENCES actor (id, workspace_id);
-- The last combined notice to the human: the signals after it are pending.
ALTER TABLE work_plan_run ADD COLUMN digest_at timestamptz;

ALTER TABLE work_item ADD COLUMN failed_runs int NOT NULL DEFAULT 0 CHECK (failed_runs >= 0);

CREATE TABLE work_signal (
    id           uuid PRIMARY KEY,
    workspace_id uuid NOT NULL,
    plan_id      uuid NOT NULL,
    item_id      uuid,
    kind         text NOT NULL CHECK (kind IN ('stall', 'failed_runs', 'rules_changed', 'missing_step', 'scope', 'chatter',
                                               'budget', 'paused', 'flag')),
    -- dedupe_key keeps one signal per occurrence (e.g. one stall per item and move).
    dedupe_key   text NOT NULL CHECK (length(dedupe_key) BETWEEN 1 AND 200),
    target       text NOT NULL CHECK (target IN ('orchestrator', 'human', 'reviewer')),
    note         text NOT NULL CHECK (length(note) BETWEEN 1 AND 4000),
    actor_id     uuid NOT NULL,
    created_at   timestamptz NOT NULL,
    CONSTRAINT work_signal_plan_ws_fkey FOREIGN KEY (plan_id, workspace_id) REFERENCES focus_plan (id, workspace_id),
    CONSTRAINT work_signal_item_ws_fkey FOREIGN KEY (item_id, workspace_id) REFERENCES work_item (id, workspace_id),
    CONSTRAINT work_signal_actor_ws_fkey FOREIGN KEY (actor_id, workspace_id) REFERENCES actor (id, workspace_id),
    CONSTRAINT work_signal_dedupe UNIQUE (workspace_id, plan_id, dedupe_key)
);
CREATE INDEX work_signal_plan_idx ON work_signal (workspace_id, plan_id, created_at, id);
CREATE INDEX work_signal_human_idx ON work_signal (created_at) WHERE target = 'human';
CREATE TRIGGER work_signal_append_only BEFORE UPDATE OR DELETE ON work_signal
    FOR EACH ROW EXECUTE FUNCTION colony_append_only();

ALTER TABLE work_signal ENABLE ROW LEVEL SECURITY;
ALTER TABLE work_signal FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant ON work_signal USING (workspace_id = colony_ws() OR colony_system())
    WITH CHECK (workspace_id = colony_ws() OR colony_system());

-- +goose Down
DROP TABLE IF EXISTS work_signal;
ALTER TABLE work_item DROP COLUMN IF EXISTS failed_runs;
ALTER TABLE work_plan_run DROP COLUMN IF EXISTS digest_at;
ALTER TABLE work_plan_run DROP CONSTRAINT IF EXISTS work_plan_run_supervisor_ws_fkey;
ALTER TABLE work_plan_run DROP COLUMN IF EXISTS supervisor_id;

-- +goose Up
-- Focus part 16: per-user default view preference (channels vs focus, §15.3),
-- start-of-run session context telemetry (§19.13), and append-only A/B baseline
-- benchmarks (§15.2, §15.3).

ALTER TABLE sidebar_preference
    ADD COLUMN default_view text NOT NULL DEFAULT 'channels' CHECK (default_view IN ('channels', 'focus'));

ALTER TABLE agent_run
    ADD COLUMN has_session_block boolean NOT NULL DEFAULT false,
    ADD COLUMN start_context_tokens bigint NOT NULL DEFAULT 0;

CREATE TABLE work_ab_baseline (
    id              uuid PRIMARY KEY,
    workspace_id    uuid NOT NULL REFERENCES workspace(id) ON DELETE CASCADE,
    title           text NOT NULL,
    size            text NOT NULL DEFAULT 'M' CHECK (size IN ('S', 'M', 'L')),
    thread_root_id  uuid,
    human_messages  int NOT NULL DEFAULT 0,
    human_cards     int NOT NULL DEFAULT 0,
    interruptions   int NOT NULL DEFAULT 0,
    runs_count      int NOT NULL DEFAULT 0,
    lead_seconds    bigint NOT NULL DEFAULT 0,
    repair_prs_14d  int NOT NULL DEFAULT 0,
    cost_usd        double precision NOT NULL DEFAULT 0,
    note            text NOT NULL DEFAULT '',
    created_by      uuid NOT NULL REFERENCES actor(id),
    created_at      timestamptz NOT NULL
);

CREATE INDEX work_ab_baseline_ws_idx ON work_ab_baseline (workspace_id, created_at DESC);

CREATE TRIGGER work_ab_baseline_append_only BEFORE UPDATE OR DELETE ON work_ab_baseline
    FOR EACH ROW EXECUTE FUNCTION colony_append_only();

ALTER TABLE work_ab_baseline ENABLE ROW LEVEL SECURITY;
ALTER TABLE work_ab_baseline FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant ON work_ab_baseline
    USING (workspace_id = colony_ws() OR colony_system())
    WITH CHECK (workspace_id = colony_ws() OR colony_system());

-- +goose Down
DROP TRIGGER IF EXISTS work_ab_baseline_append_only ON work_ab_baseline;
DROP TABLE IF EXISTS work_ab_baseline;
ALTER TABLE agent_run
    DROP COLUMN IF EXISTS start_context_tokens,
    DROP COLUMN IF EXISTS has_session_block;
ALTER TABLE sidebar_preference
    DROP COLUMN IF EXISTS default_view;

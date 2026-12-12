-- +goose Up
-- The Focus plan, part 18 (docs/27-fokusz-agent-hierarchia-terv.md 7.7, 7.8,
-- 12.4 item 8, F2): budget pacing by 5-hour and weekly subscription limits,
-- self-balancing daily share capped at 20%, per-run consumption tracking,
-- human overrides and waiting states. Behind COLONY_FEATURE_FOCUS; additive only.

ALTER TABLE agent_run ADD COLUMN account_key text;
ALTER TABLE agent_run ADD COLUMN weekly_delta_pct double precision
    CHECK (weekly_delta_pct IS NULL OR (weekly_delta_pct >= 0 AND weekly_delta_pct <= 100));

ALTER TABLE work_item ADD COLUMN budget_wait_reason text NOT NULL DEFAULT ''
    CHECK (budget_wait_reason IN ('', 'five_hour_wait', 'daily', 'weekend', 'reserve'));
ALTER TABLE work_item ADD COLUMN budget_wait_until timestamptz;

CREATE TABLE work_workspace_budget (
    workspace_id          uuid PRIMARY KEY REFERENCES workspace(id),
    timezone              text NOT NULL DEFAULT 'Europe/Budapest' CHECK (length(timezone) BETWEEN 1 AND 80),
    daily_share_cap       double precision NOT NULL DEFAULT 20 CHECK (daily_share_cap > 0 AND daily_share_cap <= 100),
    five_hour_start_limit int NOT NULL DEFAULT 80 CHECK (five_hour_start_limit BETWEEN 1 AND 100),
    weekly_reserve        int NOT NULL DEFAULT 90 CHECK (weekly_reserve BETWEEN 1 AND 100),
    updated_by            uuid,
    updated_at            timestamptz NOT NULL
);

CREATE TABLE work_account_budget (
    id                      uuid PRIMARY KEY,
    workspace_id            uuid NOT NULL REFERENCES workspace(id),
    account_key             text NOT NULL CHECK (length(account_key) BETWEEN 1 AND 120),
    client                  text NOT NULL CHECK (length(client) BETWEEN 1 AND 40),
    label                   text NOT NULL DEFAULT '' CHECK (length(label) <= 120),
    host_id                 uuid,
    five_hour_pct           double precision NOT NULL DEFAULT 0 CHECK (five_hour_pct >= 0 AND five_hour_pct <= 100),
    five_hour_resets_at     timestamptz,
    seven_day_pct           double precision NOT NULL DEFAULT 0 CHECK (seven_day_pct >= 0 AND seven_day_pct <= 100),
    seven_day_resets_at     timestamptz,
    warn_pct                int NOT NULL DEFAULT 80 CHECK (warn_pct BETWEEN 1 AND 100),
    reserve_pct             int NOT NULL DEFAULT 90 CHECK (reserve_pct BETWEEN 1 AND 100),
    paused                  boolean NOT NULL DEFAULT false,
    snapshot_day            text NOT NULL DEFAULT '' CHECK (length(snapshot_day) <= 10),
    snapshot_seven_day_pct  double precision NOT NULL DEFAULT 0 CHECK (snapshot_seven_day_pct >= 0 AND snapshot_seven_day_pct <= 100),
    daily_allowance_pct     double precision NOT NULL DEFAULT 0 CHECK (daily_allowance_pct >= 0 AND daily_allowance_pct <= 100),
    daily_used_pct          double precision NOT NULL DEFAULT 0 CHECK (daily_used_pct >= 0),
    daily_overrun_pct       double precision NOT NULL DEFAULT 0 CHECK (daily_overrun_pct >= 0),
    consecutive_cap_days    int NOT NULL DEFAULT 0 CHECK (consecutive_cap_days >= 0),
    last_cap_day            text NOT NULL DEFAULT '' CHECK (length(last_cap_day) <= 10),
    midweek_signal_day      text NOT NULL DEFAULT '' CHECK (length(midweek_signal_day) <= 10),
    cap_streak_signal_day   text NOT NULL DEFAULT '' CHECK (length(cap_streak_signal_day) <= 10),
    updated_at              timestamptz NOT NULL,
    CONSTRAINT work_account_budget_ws_key UNIQUE (workspace_id, account_key)
);
CREATE INDEX work_account_budget_ws_idx ON work_account_budget (workspace_id);

CREATE TABLE work_agent_account (
    agent_id     uuid PRIMARY KEY,
    workspace_id uuid NOT NULL REFERENCES workspace(id),
    account_key  text NOT NULL CHECK (length(account_key) BETWEEN 1 AND 120),
    updated_by   uuid,
    updated_at   timestamptz NOT NULL,
    CONSTRAINT work_agent_account_agent_ws_fkey FOREIGN KEY (agent_id, workspace_id) REFERENCES actor (id, workspace_id)
);
CREATE INDEX work_agent_account_ws_idx ON work_agent_account (workspace_id, account_key);

CREATE TABLE work_budget_override (
    id            uuid PRIMARY KEY,
    workspace_id  uuid NOT NULL REFERENCES workspace(id),
    plan_id       uuid,
    account_key   text NOT NULL DEFAULT '' CHECK (length(account_key) <= 120),
    kind          text NOT NULL CHECK (kind IN ('today_extra', 'unlimited_today', 'weekly_split', 'allow_weekend', 'suspend', 'dismiss_today')),
    day           text NOT NULL DEFAULT '' CHECK (length(day) <= 10),
    extra_pct     double precision NOT NULL DEFAULT 0 CHECK (extra_pct >= 0 AND extra_pct <= 100),
    day_shares    jsonb NOT NULL DEFAULT '{}',
    allow_weekend boolean NOT NULL DEFAULT false,
    until         timestamptz,
    reason        text NOT NULL DEFAULT '' CHECK (length(reason) <= 500),
    created_by    uuid NOT NULL,
    created_at    timestamptz NOT NULL,
    CONSTRAINT work_budget_override_plan_ws_fkey FOREIGN KEY (plan_id, workspace_id) REFERENCES focus_plan (id, workspace_id),
    CONSTRAINT work_budget_override_actor_ws_fkey FOREIGN KEY (created_by, workspace_id) REFERENCES actor (id, workspace_id)
);
CREATE INDEX work_budget_override_ws_idx ON work_budget_override (workspace_id, created_at DESC);
CREATE TRIGGER work_budget_override_append_only BEFORE UPDATE OR DELETE ON work_budget_override
    FOR EACH ROW EXECUTE FUNCTION colony_append_only();

CREATE TABLE work_budget_daily (
    id             uuid PRIMARY KEY,
    workspace_id   uuid NOT NULL REFERENCES workspace(id),
    day            text NOT NULL CHECK (length(day) BETWEEN 1 AND 10),
    account_key    text NOT NULL CHECK (length(account_key) BETWEEN 1 AND 120),
    plan_key       uuid NOT NULL DEFAULT '00000000-0000-0000-0000-000000000000',
    plan_id        uuid,
    used_pct       double precision NOT NULL DEFAULT 0 CHECK (used_pct >= 0),
    overrun_pct    double precision NOT NULL DEFAULT 0 CHECK (overrun_pct >= 0),
    waited_items   int NOT NULL DEFAULT 0 CHECK (waited_items >= 0),
    override_count int NOT NULL DEFAULT 0 CHECK (override_count >= 0),
    updated_at     timestamptz NOT NULL,
    CONSTRAINT work_budget_daily_ws_key UNIQUE (workspace_id, day, account_key, plan_key),
    CONSTRAINT work_budget_daily_plan_ws_fkey FOREIGN KEY (plan_id, workspace_id) REFERENCES focus_plan (id, workspace_id)
);
CREATE INDEX work_budget_daily_ws_day_idx ON work_budget_daily (workspace_id, day DESC);

ALTER TABLE work_workspace_budget ENABLE ROW LEVEL SECURITY;
ALTER TABLE work_workspace_budget FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant ON work_workspace_budget USING (workspace_id = colony_ws() OR colony_system())
    WITH CHECK (workspace_id = colony_ws() OR colony_system());

ALTER TABLE work_account_budget ENABLE ROW LEVEL SECURITY;
ALTER TABLE work_account_budget FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant ON work_account_budget USING (workspace_id = colony_ws() OR colony_system())
    WITH CHECK (workspace_id = colony_ws() OR colony_system());

ALTER TABLE work_agent_account ENABLE ROW LEVEL SECURITY;
ALTER TABLE work_agent_account FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant ON work_agent_account USING (workspace_id = colony_ws() OR colony_system())
    WITH CHECK (workspace_id = colony_ws() OR colony_system());

ALTER TABLE work_budget_override ENABLE ROW LEVEL SECURITY;
ALTER TABLE work_budget_override FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant ON work_budget_override USING (workspace_id = colony_ws() OR colony_system())
    WITH CHECK (workspace_id = colony_ws() OR colony_system());

ALTER TABLE work_budget_daily ENABLE ROW LEVEL SECURITY;
ALTER TABLE work_budget_daily FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant ON work_budget_daily USING (workspace_id = colony_ws() OR colony_system())
    WITH CHECK (workspace_id = colony_ws() OR colony_system());

-- +goose Down
DROP TABLE IF EXISTS work_budget_daily;
DROP TRIGGER IF EXISTS work_budget_override_append_only ON work_budget_override;
DROP TABLE IF EXISTS work_budget_override;
DROP TABLE IF EXISTS work_agent_account;
DROP TABLE IF EXISTS work_account_budget;
DROP TABLE IF EXISTS work_workspace_budget;
ALTER TABLE work_item DROP COLUMN IF EXISTS budget_wait_until;
ALTER TABLE work_item DROP COLUMN IF EXISTS budget_wait_reason;
ALTER TABLE agent_run DROP COLUMN IF EXISTS weekly_delta_pct;
ALTER TABLE agent_run DROP COLUMN IF EXISTS account_key;

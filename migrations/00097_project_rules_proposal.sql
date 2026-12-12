-- +goose Up
-- Focus part 15: the rules steward's proposals (docs/27 6.2, 13.2). A
-- proposal changes one section of a project's rules against the version it
-- was written for; a human accepts it (a new rules version) or rejects it.
-- Only the decision columns ever change: status, decided_by, decided_at,
-- decision_note and accepted_version.

CREATE TABLE project_rules_proposal (
    id               uuid PRIMARY KEY,
    workspace_id     uuid NOT NULL,
    project_id       uuid NOT NULL,
    base_version     int NOT NULL CHECK (base_version >= 0),
    section_key      text NOT NULL CHECK (section_key ~ '^[a-z][a-z0-9_]{0,62}$'),
    title            text NOT NULL DEFAULT '' CHECK (length(title) <= 200),
    body             text NOT NULL DEFAULT '' CHECK (length(body) <= 20000),
    remove           boolean NOT NULL DEFAULT false,
    base_title       text NOT NULL DEFAULT '',
    base_body        text NOT NULL DEFAULT '',
    summary          text NOT NULL DEFAULT '' CHECK (length(summary) <= 300),
    sources          text[] NOT NULL DEFAULT '{}',
    kind             text NOT NULL CHECK (kind IN ('edit', 'import')),
    status           text NOT NULL DEFAULT 'open' CHECK (status IN ('open', 'accepted', 'rejected', 'superseded')),
    author_id        uuid NOT NULL,
    created_at       timestamptz NOT NULL,
    decided_by       uuid,
    decided_at       timestamptz,
    decision_note    text NOT NULL DEFAULT '' CHECK (length(decision_note) <= 300),
    accepted_version int NOT NULL DEFAULT 0 CHECK (accepted_version >= 0),
    CONSTRAINT project_rules_proposal_project_ws_fkey FOREIGN KEY (project_id, workspace_id) REFERENCES project (id, workspace_id),
    CONSTRAINT project_rules_proposal_author_ws_fkey FOREIGN KEY (author_id, workspace_id) REFERENCES actor (id, workspace_id),
    CONSTRAINT project_rules_proposal_decider_ws_fkey FOREIGN KEY (decided_by, workspace_id) REFERENCES actor (id, workspace_id)
);
CREATE INDEX project_rules_proposal_project_idx ON project_rules_proposal (project_id, created_at DESC);
CREATE INDEX project_rules_proposal_open_idx ON project_rules_proposal (project_id, section_key) WHERE status = 'open';

ALTER TABLE project_rules_proposal ENABLE ROW LEVEL SECURITY;
ALTER TABLE project_rules_proposal FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant ON project_rules_proposal USING (workspace_id = colony_ws() OR colony_system())
    WITH CHECK (workspace_id = colony_ws() OR colony_system());

-- +goose Down
DROP TABLE IF EXISTS project_rules_proposal;

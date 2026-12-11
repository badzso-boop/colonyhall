-- +goose Up
-- The Focus plan, part 7 (docs/27-fokusz-agent-hierarchia-terv.md 7.4):
-- a worker's question inside a running plan goes to the plan's
-- orchestrator instead of a human; the orchestrator answers from the plan
-- with block references and verbatim quotes, escalates to a human, or
-- merges it into an earlier question. Behind COLONY_FEATURE_FOCUS; only
-- columns are added.

-- The plan (and work item) the question belongs to; NULL outside a plan.
ALTER TABLE question ADD COLUMN plan_id uuid;
ALTER TABLE question ADD COLUMN work_item_id uuid;
-- routed: the asker addressed humans, the server sent it to the orchestrator.
ALTER TABLE question ADD COLUMN routed boolean NOT NULL DEFAULT false;
-- refs: [{"block": "<uuid>", "number": "4.2", "quote": "..."}] of an
-- answer from the plan; from_plan is true when the server checked them.
ALTER TABLE question ADD COLUMN refs jsonb NOT NULL DEFAULT '[]'::jsonb;
ALTER TABLE question ADD COLUMN from_plan boolean NOT NULL DEFAULT false;
-- escalation_note: the orchestrator's short summary for the human, or the
-- reason of a timeout escalation.
ALTER TABLE question ADD COLUMN escalation_note text NOT NULL DEFAULT '' CHECK (length(escalation_note) <= 4000);
-- merged_into: a question asked twice; the answer of the target reaches
-- both askers (state 'merged').
ALTER TABLE question ADD COLUMN merged_into uuid REFERENCES question(id);
ALTER TABLE question ADD COLUMN merged_at timestamptz;

CREATE INDEX question_plan_idx ON question (plan_id, created_at) WHERE plan_id IS NOT NULL;
CREATE INDEX question_merged_into_idx ON question (merged_into) WHERE merged_into IS NOT NULL;

-- +goose Down
DROP INDEX IF EXISTS question_merged_into_idx;
DROP INDEX IF EXISTS question_plan_idx;
ALTER TABLE question DROP COLUMN IF EXISTS merged_at;
ALTER TABLE question DROP COLUMN IF EXISTS merged_into;
ALTER TABLE question DROP COLUMN IF EXISTS escalation_note;
ALTER TABLE question DROP COLUMN IF EXISTS from_plan;
ALTER TABLE question DROP COLUMN IF EXISTS refs;
ALTER TABLE question DROP COLUMN IF EXISTS routed;
ALTER TABLE question DROP COLUMN IF EXISTS work_item_id;
ALTER TABLE question DROP COLUMN IF EXISTS plan_id;

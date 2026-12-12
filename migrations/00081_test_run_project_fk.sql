-- +goose Up
-- A test run's project becomes a foreign key now that the project table
-- exists (Focus parts 1 and 10, docs/27 §10.5). The key includes the
-- workspace, so a run can never point at another workspace's project.
-- Runs naming a project that does not exist keep their row and lose the
-- dangling id; test_run is append-only, so its trigger is paused for the
-- clean-up (migrations/RULES.md DB-05).
SET LOCAL colony.system = 'on';
ALTER TABLE test_run DISABLE TRIGGER test_run_append_only;
UPDATE test_run t SET project_id = NULL
WHERE project_id IS NOT NULL
  AND NOT EXISTS (SELECT 1 FROM project p WHERE p.id = t.project_id AND p.workspace_id = t.workspace_id);
ALTER TABLE test_run ENABLE TRIGGER test_run_append_only;
ALTER TABLE test_run ADD CONSTRAINT test_run_project_fk
    FOREIGN KEY (project_id, workspace_id) REFERENCES project (id, workspace_id);

-- +goose Down
ALTER TABLE test_run DROP CONSTRAINT IF EXISTS test_run_project_fk;

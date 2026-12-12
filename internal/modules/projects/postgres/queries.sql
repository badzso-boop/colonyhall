-- name: InsertProject :exec
INSERT INTO project (id, workspace_id, name, description, types, commands, test_commands, channel_id, created_by, created_at, updated_at, merge_style)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12);

-- name: UpdateProject :execrows
UPDATE project SET description = $3, types = $4, commands = $5, test_commands = $6, channel_id = $7, updated_at = $8, merge_style = $9
WHERE workspace_id = $1 AND id = $2;

-- name: ArchiveProject :execrows
UPDATE project SET archived_at = $3, updated_at = $3
WHERE workspace_id = $1 AND id = $2;

-- name: GetProject :one
SELECT * FROM project WHERE workspace_id = $1 AND id = $2;

-- name: GetProjectByName :one
SELECT * FROM project WHERE workspace_id = $1 AND name = $2;

-- name: ListProjects :many
SELECT * FROM project
WHERE workspace_id = $1 AND (sqlc.arg(with_archived)::boolean OR archived_at IS NULL)
ORDER BY name;

-- name: DeleteProjectRepos :exec
DELETE FROM project_repo WHERE workspace_id = $1 AND project_id = $2;

-- name: InsertProjectRepo :exec
INSERT INTO project_repo (id, workspace_id, project_id, url, default_branch, provider, position)
VALUES ($1, $2, $3, $4, $5, $6, $7);

-- name: ListProjectRepos :many
SELECT * FROM project_repo WHERE workspace_id = $1 AND project_id = ANY(sqlc.arg(project_ids)::uuid[])
ORDER BY project_id, position;

-- name: InsertRulesVersion :exec
INSERT INTO project_rules_version (id, workspace_id, project_id, version, sections, note, author_id, created_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8);

-- name: LatestRulesVersion :one
SELECT * FROM project_rules_version WHERE workspace_id = $1 AND project_id = $2
ORDER BY version DESC LIMIT 1;

-- name: GetRulesVersion :one
SELECT * FROM project_rules_version WHERE workspace_id = $1 AND project_id = $2 AND version = $3;

-- name: ListRulesVersions :many
SELECT * FROM project_rules_version WHERE workspace_id = $1 AND project_id = $2
ORDER BY version DESC LIMIT sqlc.arg('limit');

-- name: UpsertLocation :exec
INSERT INTO project_location (id, workspace_id, project_id, host_id, path, reported_at)
VALUES ($1, $2, $3, $4, $5, $6)
ON CONFLICT (project_id, host_id, path) DO UPDATE SET reported_at = EXCLUDED.reported_at;

-- name: ListLocations :many
SELECT * FROM project_location WHERE workspace_id = $1 AND project_id = $2
ORDER BY host_id, path;

-- name: ListHostLocations :many
SELECT * FROM project_location WHERE workspace_id = $1 AND host_id = $2
ORDER BY project_id, path;

-- name: DeleteLocation :exec
DELETE FROM project_location WHERE workspace_id = $1 AND id = $2;

-- name: InsertEnvironment :exec
INSERT INTO project_environment (id, workspace_id, project_id, name, kind, production, host_id, ref, url, approval, lease,
    ttl_minutes, secret_names, created_at, updated_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15);

-- name: UpdateEnvironment :execrows
UPDATE project_environment SET name = $4, kind = $5, production = $6, host_id = $7, ref = $8, url = $9, approval = $10,
    lease = $11, ttl_minutes = $12, secret_names = $13, updated_at = $14
WHERE workspace_id = $1 AND project_id = $2 AND id = $3;

-- name: DeleteEnvironment :execrows
DELETE FROM project_environment WHERE workspace_id = $1 AND project_id = $2 AND id = $3;

-- name: GetEnvironment :one
SELECT * FROM project_environment WHERE workspace_id = $1 AND project_id = $2 AND id = $3;

-- name: ListEnvironments :many
SELECT * FROM project_environment WHERE workspace_id = $1 AND project_id = $2 ORDER BY name;

-- name: InsertTestSuite :exec
INSERT INTO project_test_suite (id, workspace_id, project_id, kind, path, command, created_at)
VALUES ($1, $2, $3, $4, $5, $6, $7);

-- name: DeleteTestSuite :execrows
DELETE FROM project_test_suite WHERE workspace_id = $1 AND project_id = $2 AND id = $3;

-- name: ListTestSuites :many
SELECT * FROM project_test_suite WHERE workspace_id = $1 AND project_id = $2 ORDER BY kind, path;

-- name: InsertProposal :exec
INSERT INTO project_rules_proposal (id, workspace_id, project_id, base_version, section_key, title, body, remove,
    base_title, base_body, summary, sources, kind, status, author_id, created_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16);

-- name: GetProposal :one
SELECT * FROM project_rules_proposal WHERE workspace_id = $1 AND project_id = $2 AND id = $3;

-- name: ListProposals :many
SELECT * FROM project_rules_proposal
WHERE workspace_id = $1 AND project_id = $2 AND (sqlc.arg(status)::text = '' OR status = sqlc.arg(status)::text)
ORDER BY created_at DESC, id DESC LIMIT sqlc.arg('limit');

-- name: DecideProposal :execrows
UPDATE project_rules_proposal
SET status = $4, decided_by = $5, decided_at = $6, decision_note = $7, accepted_version = $8
WHERE workspace_id = $1 AND project_id = $2 AND id = $3 AND status = 'open';

-- name: OpenProposalIDs :many
SELECT id FROM project_rules_proposal
WHERE workspace_id = $1 AND project_id = $2 AND section_key = $3 AND status = 'open'
ORDER BY created_at;

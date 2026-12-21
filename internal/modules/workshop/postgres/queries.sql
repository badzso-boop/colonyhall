-- name: InsertConnector :exec
INSERT INTO connector (id, workspace_id, slug, title, kind, base_url, auth, header_name, secret_id,
                       oauth_client_id, oauth_client_secret_id, oauth_token_secret_id, oauth_scopes,
                       oauth_issuer, oauth_token_endpoint, oauth_notified,
                       host_id, command, args, env, secret_env, sandbox, network, custom_project, active_version,
                       approval_off, risk_overrides, tools_cache, state, last_error, created_by, created_at, updated_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16,
        $17, $18, $19, $20, $21, $22, $23, $24, $25, $26, $27, $28, $29, $30, $31, $32, $33);

-- name: UpdateConnector :execrows
UPDATE connector SET title = $3, base_url = $4, auth = $5, header_name = $6, secret_id = $7,
                     oauth_client_id = $8, oauth_client_secret_id = $9, oauth_token_secret_id = $10,
                     oauth_scopes = $11, oauth_issuer = $12, oauth_token_endpoint = $13,
                     host_id = $14, command = $15, args = $16, env = $17, secret_env = $18, sandbox = $19, network = $20,
                     custom_project = $21, active_version = $22,
                     approval_off = $23, risk_overrides = $24, updated_at = $25
WHERE workspace_id = $1 AND id = $2 AND deleted_at IS NULL;

-- name: SetConnectorState :execrows
UPDATE connector SET state = $3, last_error = $4, oauth_notified = $5, updated_at = $6
WHERE workspace_id = $1 AND id = $2 AND deleted_at IS NULL;

-- name: SetConnectorTools :execrows
UPDATE connector SET tools_cache = $3, tools_cached_at = $4, state = $5, last_error = $6, updated_at = $4
WHERE workspace_id = $1 AND id = $2 AND deleted_at IS NULL;

-- name: GetConnector :one
SELECT * FROM connector WHERE workspace_id = $1 AND id = $2 AND deleted_at IS NULL;

-- name: GetConnectorForUpdate :one
SELECT * FROM connector WHERE workspace_id = $1 AND id = $2 AND deleted_at IS NULL FOR UPDATE;

-- name: ListConnectors :many
SELECT * FROM connector WHERE workspace_id = $1 AND deleted_at IS NULL ORDER BY slug;

-- name: DeleteConnector :execrows
UPDATE connector SET deleted_at = $3, updated_at = $3 WHERE workspace_id = $1 AND id = $2 AND deleted_at IS NULL;

-- name: InsertConnectorVersion :exec
INSERT INTO connector_version (id, workspace_id, connector_id, version, source_kind,
                               archive_sha256, archive_format, archive_size, git_url, git_ref,
                               runtime, install_command, build_command, start_command, start_args,
                               risk_accepted_by, risk_accepted_at, created_by, created_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19);

-- name: GetConnectorVersion :one
SELECT * FROM connector_version WHERE workspace_id = $1 AND connector_id = $2 AND version = $3;

-- name: ListConnectorVersions :many
SELECT * FROM connector_version WHERE workspace_id = $1 AND connector_id = $2 ORDER BY version DESC;

-- name: AcceptConnectorVersionRisk :execrows
UPDATE connector_version SET risk_accepted_by = $4, risk_accepted_at = $5
WHERE workspace_id = $1 AND connector_id = $2 AND version = $3;

-- name: CountArchiveRefs :one
SELECT count(*) FROM connector_version cv
JOIN connector c ON c.id = cv.connector_id
WHERE cv.archive_sha256 = $1 AND c.deleted_at IS NULL;

-- name: InsertOAuthPending :exec
INSERT INTO workshop_oauth_pending (id, workspace_id, connector_id, actor_id, state_hash,
                                    verifier_key_id, verifier_nonce, verifier_ciphertext,
                                    token_endpoint, scopes, issuer, redirect_uri, expires_at, created_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14);

-- name: GetOAuthPendingByHash :one
SELECT * FROM workshop_oauth_pending WHERE workspace_id = $1 AND state_hash = $2;

-- name: DeleteOAuthPending :execrows
DELETE FROM workshop_oauth_pending WHERE workspace_id = $1 AND id = $2;

-- name: DeleteExpiredOAuthPending :execrows
DELETE FROM workshop_oauth_pending WHERE expires_at < $1;

-- name: InsertGrant :exec
INSERT INTO agent_tool_grant (id, workspace_id, agent_id, target_kind, target_id, granted_by, created_at)
VALUES ($1, $2, $3, $4, $5, $6, $7);

-- name: RevokeGrant :execrows
UPDATE agent_tool_grant SET revoked_at = $3 WHERE workspace_id = $1 AND id = $2 AND revoked_at IS NULL;

-- name: RevokeGrantsForTarget :exec
UPDATE agent_tool_grant SET revoked_at = $4
WHERE workspace_id = $1 AND target_kind = $2 AND target_id = $3 AND revoked_at IS NULL;

-- name: ListGrants :many
SELECT * FROM agent_tool_grant WHERE workspace_id = $1 AND revoked_at IS NULL ORDER BY created_at, id;

-- name: GrantsForAgent :many
SELECT * FROM agent_tool_grant WHERE workspace_id = $1 AND agent_id = $2 AND revoked_at IS NULL ORDER BY created_at, id;

-- name: InsertToolCall :exec
INSERT INTO tool_call (id, workspace_id, actor_id, target_kind, target_id, tool, risk, approval_id, started_at,
                       duration_ms, in_bytes, out_bytes, outcome, error)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14);

-- name: ListToolCalls :many
SELECT * FROM tool_call
WHERE workspace_id = $1
  AND (sqlc.narg('target_id')::uuid IS NULL OR target_id = sqlc.narg('target_id'))
  AND (sqlc.narg('before')::timestamptz IS NULL OR started_at < sqlc.narg('before'))
ORDER BY started_at DESC, id DESC
LIMIT $2;

-- name: CountCallsSince :one
SELECT count(*) FROM tool_call WHERE workspace_id = $1 AND started_at >= $2 AND outcome <> 'denied';

-- name: InsertExtension :exec
INSERT INTO extension (id, workspace_id, slug, title, description, maintainer_id, bot_id, state, live_version, approval_off,
                       disabled_reason, created_at, updated_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13);

-- name: UpdateExtension :execrows
UPDATE extension SET title = $3, description = $4, state = $5, live_version = $6, approval_off = $7, disabled_reason = $8,
                     maintainer_id = $9, updated_at = $10
WHERE workspace_id = $1 AND id = $2 AND deleted_at IS NULL;

-- name: SetExtensionErrors :execrows
UPDATE extension SET consecutive_errors = $3, recent_errors = $4
WHERE workspace_id = $1 AND id = $2 AND deleted_at IS NULL;

-- name: GetExtension :one
SELECT * FROM extension WHERE workspace_id = $1 AND id = $2 AND deleted_at IS NULL;

-- name: ListExtensions :many
SELECT * FROM extension WHERE workspace_id = $1 AND deleted_at IS NULL ORDER BY slug;

-- name: DeleteExtension :execrows
UPDATE extension SET deleted_at = $3, updated_at = $3, state = 'disabled' WHERE workspace_id = $1 AND id = $2 AND deleted_at IS NULL;

-- name: InsertVersion :exec
INSERT INTO extension_version (id, workspace_id, extension_id, version, manifest, source, bundle, bundle_sha256, created_by, created_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10);

-- name: GetVersion :one
SELECT * FROM extension_version WHERE workspace_id = $1 AND extension_id = $2 AND version = $3;

-- name: ListVersions :many
SELECT id, workspace_id, extension_id, version, manifest, bundle_sha256, created_by, created_at
FROM extension_version WHERE workspace_id = $1 AND extension_id = $2 ORDER BY version DESC;

-- name: InsertApproval :exec
INSERT INTO extension_approval (id, workspace_id, extension_id, version, decided_by, diff, created_at)
VALUES ($1, $2, $3, $4, $5, $6, $7);

-- name: ListApprovals :many
SELECT * FROM extension_approval WHERE workspace_id = $1 AND extension_id = $2 ORDER BY created_at DESC, id DESC;

-- name: GetDoc :one
SELECT * FROM ext_store_doc WHERE workspace_id = $1 AND extension_id = $2 AND collection = $3 AND doc_id = $4;

-- name: PutDoc :exec
INSERT INTO ext_store_doc (workspace_id, extension_id, collection, doc_id, data, size_bytes, updated_at)
VALUES ($1, $2, $3, $4, $5, $6, $7)
ON CONFLICT (extension_id, collection, doc_id) DO UPDATE SET data = EXCLUDED.data, size_bytes = EXCLUDED.size_bytes,
    updated_at = EXCLUDED.updated_at;

-- name: DeleteDoc :exec
DELETE FROM ext_store_doc WHERE workspace_id = $1 AND extension_id = $2 AND collection = $3 AND doc_id = $4;

-- name: ListDocs :many
SELECT * FROM ext_store_doc WHERE workspace_id = $1 AND extension_id = $2 AND collection = $3 AND doc_id > $4
ORDER BY doc_id LIMIT $5;

-- name: StoreUsage :one
SELECT count(*)::integer AS docs, COALESCE(sum(size_bytes), 0)::integer AS bytes
FROM ext_store_doc WHERE workspace_id = $1 AND extension_id = $2;

-- name: UpsertRoutineState :exec
INSERT INTO routine_state (id, workspace_id, extension_id, routine, next_run_at)
VALUES ($1, $2, sqlc.narg(extension_id), $3, $4)
ON CONFLICT (extension_id, routine) DO UPDATE SET next_run_at = EXCLUDED.next_run_at;

-- name: UpsertAutomationRoutineState :exec
INSERT INTO routine_state (id, workspace_id, automation_id, routine, next_run_at, webhook_token_hash)
VALUES ($1, $2, sqlc.narg(automation_id), $3, $4, $5)
ON CONFLICT (automation_id) WHERE automation_id IS NOT NULL
DO UPDATE SET next_run_at = EXCLUDED.next_run_at,
    webhook_token_hash = COALESCE(EXCLUDED.webhook_token_hash, routine_state.webhook_token_hash);

-- name: ListRoutineStates :many
SELECT * FROM routine_state WHERE workspace_id = $1 AND extension_id = $2 ORDER BY routine;

-- name: GetRoutineState :one
SELECT * FROM routine_state WHERE workspace_id = $1 AND id = $2;

-- name: GetRoutineStateByAutomation :one
SELECT * FROM routine_state WHERE workspace_id = $1 AND automation_id = $2;

-- name: SetRoutineNext :exec
UPDATE routine_state SET next_run_at = $3, last_run_at = $4 WHERE workspace_id = $1 AND id = $2;

-- name: ClaimRoutineState :execrows
UPDATE routine_state SET next_run_at = sqlc.narg(next_run_at), last_run_at = sqlc.arg(last_run_at)
WHERE workspace_id = sqlc.arg(workspace_id) AND id = sqlc.arg(id) AND next_run_at = sqlc.arg(due_at);

-- name: SetRoutineWebhook :exec
UPDATE routine_state SET webhook_token_hash = $3 WHERE workspace_id = $1 AND id = $2;

-- name: DueRoutines :many
SELECT * FROM routine_state WHERE next_run_at IS NOT NULL AND next_run_at <= $1 ORDER BY next_run_at LIMIT $2;

-- name: InsertRoutineRun :exec
INSERT INTO routine_run (id, workspace_id, extension_id, automation_id, routine, trigger, input, state, error, due_at, message_id, skipped, manual, created_at, started_at, finished_at)
VALUES ($1, $2, sqlc.narg(extension_id), sqlc.narg(automation_id), $3, $4, $5, $6, $7, $8, sqlc.narg(message_id), $9, $10, $11, $12, $13);

-- name: ClaimRoutineRuns :many
UPDATE routine_run SET state = 'running', started_at = $1
WHERE id IN (SELECT id FROM routine_run WHERE state = 'pending' ORDER BY created_at LIMIT $2 FOR UPDATE SKIP LOCKED)
RETURNING *;

-- name: SetRoutineRunState :exec
UPDATE routine_run SET state = $3 WHERE workspace_id = $1 AND id = $2;

-- name: FinishRoutineRun :exec
UPDATE routine_run SET state = $3, error = $4, message_id = sqlc.narg(message_id), finished_at = $5 WHERE workspace_id = $1 AND id = $2;

-- name: ListRoutineRuns :many
SELECT * FROM routine_run WHERE workspace_id = $1 AND extension_id = $2 ORDER BY created_at DESC LIMIT $3;

-- name: ListAutomationRuns :many
SELECT * FROM routine_run WHERE workspace_id = $1 AND automation_id = $2 ORDER BY created_at DESC, id DESC LIMIT $3;

-- name: DeleteRoutineRunsBefore :execrows
DELETE FROM routine_run WHERE created_at < $1;

-- name: InsertAutomation :exec
INSERT INTO automation (id, workspace_id, created_by, drafted_by, title, state, trigger, action, output, draft_op, target_automation_id, approval_id, expires_at, created_at, updated_at)
VALUES ($1, $2, $3, sqlc.narg(drafted_by), $4, $5, $6, $7, $8, $9, sqlc.narg(target_automation_id), sqlc.narg(approval_id), $10, $11, $12);

-- name: UpdateAutomation :execrows
UPDATE automation SET title = $3, trigger = $4, action = $5, output = $6, updated_at = $7
WHERE workspace_id = $1 AND id = $2 AND deleted_at IS NULL;

-- name: GetAutomation :one
SELECT * FROM automation WHERE workspace_id = $1 AND id = $2 AND deleted_at IS NULL;

-- name: ListAutomations :many
SELECT * FROM automation WHERE workspace_id = $1 AND deleted_at IS NULL ORDER BY created_at DESC, id DESC;

-- name: SetAutomationState :execrows
UPDATE automation SET state = $3, updated_at = $4 WHERE workspace_id = $1 AND id = $2 AND deleted_at IS NULL;

-- name: RecordAutomationRun :execrows
UPDATE automation
SET last_run_at = $3, last_message_id = sqlc.narg(message_id), last_error = $4, run_count = run_count + 1
WHERE workspace_id = $1 AND id = $2 AND deleted_at IS NULL;

-- name: SetAutomationFailureState :execrows
UPDATE automation SET consecutive_failures = $3, failure_notified = $4
WHERE workspace_id = $1 AND id = $2 AND deleted_at IS NULL;

-- name: DeleteAutomation :execrows
UPDATE automation SET state = 'deleted', deleted_at = $3, updated_at = $3
WHERE workspace_id = $1 AND id = $2 AND deleted_at IS NULL;

-- name: GetAutomationByApproval :one
SELECT * FROM automation WHERE workspace_id = $1 AND approval_id = $2 AND deleted_at IS NULL;

-- name: CountOpenDraftsByAgent :one
SELECT count(*)::integer FROM automation
WHERE workspace_id = $1 AND drafted_by = $2 AND state = 'draft' AND deleted_at IS NULL
  AND (expires_at IS NULL OR expires_at > $3);

-- name: ListAutomationsByDrafter :many
SELECT * FROM automation WHERE workspace_id = $1 AND drafted_by = $2 AND deleted_at IS NULL ORDER BY created_at DESC, id DESC;

-- name: ActivateDraftAutomation :execrows
UPDATE automation SET created_by = $3, state = 'active', draft_op = '', expires_at = NULL, updated_at = $4
WHERE workspace_id = $1 AND id = $2 AND state = 'draft' AND deleted_at IS NULL;

-- name: ExpireDraftAutomations :execrows
UPDATE automation SET state = 'deleted', deleted_at = $1, updated_at = $1
WHERE state = 'draft' AND deleted_at IS NULL AND expires_at IS NOT NULL AND expires_at <= $1;

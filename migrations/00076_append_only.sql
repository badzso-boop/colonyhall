-- +goose Up
-- Append-only, enforced by the database (CLAUDE.md rule 4, migrations/RULES.md
-- DB-04): the rows of these tables are never deleted, and never updated except
-- for the columns named as trigger arguments (counters and the soft-delete
-- marker of a message). Until now the rule held only by convention.
--
-- A later migration that really must rewrite such rows (an expand-contract
-- backfill) switches the trigger off around the statement, in the same
-- migration: ALTER TABLE t DISABLE TRIGGER t_append_only; … ENABLE TRIGGER.
-- TRUNCATE (the tests' reset) does not fire row triggers.

-- +goose StatementBegin
CREATE FUNCTION colony_append_only() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
    mutable text[] := coalesce(TG_ARGV::text[], '{}');
BEGIN
    IF TG_OP = 'DELETE' THEN
        RAISE EXCEPTION 'append-only table %: rows are never deleted (use deleted_at)', TG_TABLE_NAME
            USING ERRCODE = 'restrict_violation';
    END IF;
    IF (to_jsonb(OLD) - mutable) IS DISTINCT FROM (to_jsonb(NEW) - mutable) THEN
        RAISE EXCEPTION 'append-only table %: only % may change', TG_TABLE_NAME, mutable
            USING ERRCODE = 'restrict_violation';
    END IF;
    RETURN NEW;
END
$$;
-- +goose StatementEnd

CREATE TRIGGER message_append_only BEFORE UPDATE OR DELETE ON message
    FOR EACH ROW EXECUTE FUNCTION colony_append_only('reply_count', 'last_reply_at', 'deleted_at', 'deleted_by');
CREATE TRIGGER event_append_only BEFORE UPDATE OR DELETE ON event
    FOR EACH ROW EXECUTE FUNCTION colony_append_only();
CREATE TRIGGER agent_run_append_only BEFORE UPDATE OR DELETE ON agent_run
    FOR EACH ROW EXECUTE FUNCTION colony_append_only();
CREATE TRIGGER run_error_append_only BEFORE UPDATE OR DELETE ON run_error
    FOR EACH ROW EXECUTE FUNCTION colony_append_only();
CREATE TRIGGER audit_log_append_only BEFORE UPDATE OR DELETE ON audit_log
    FOR EACH ROW EXECUTE FUNCTION colony_append_only();
CREATE TRIGGER operator_audit_append_only BEFORE UPDATE OR DELETE ON operator_audit
    FOR EACH ROW EXECUTE FUNCTION colony_append_only();
CREATE TRIGGER model_price_append_only BEFORE UPDATE OR DELETE ON model_price
    FOR EACH ROW EXECUTE FUNCTION colony_append_only();
CREATE TRIGGER wiki_revision_append_only BEFORE UPDATE OR DELETE ON wiki_revision
    FOR EACH ROW EXECUTE FUNCTION colony_append_only();
CREATE TRIGGER tool_call_append_only BEFORE UPDATE OR DELETE ON tool_call
    FOR EACH ROW EXECUTE FUNCTION colony_append_only();
CREATE TRIGGER extension_approval_append_only BEFORE UPDATE OR DELETE ON extension_approval
    FOR EACH ROW EXECUTE FUNCTION colony_append_only();
CREATE TRIGGER message_action_append_only BEFORE UPDATE OR DELETE ON message_action
    FOR EACH ROW EXECUTE FUNCTION colony_append_only();

-- +goose Down
DROP TRIGGER IF EXISTS message_append_only ON message;
DROP TRIGGER IF EXISTS event_append_only ON event;
DROP TRIGGER IF EXISTS agent_run_append_only ON agent_run;
DROP TRIGGER IF EXISTS run_error_append_only ON run_error;
DROP TRIGGER IF EXISTS audit_log_append_only ON audit_log;
DROP TRIGGER IF EXISTS operator_audit_append_only ON operator_audit;
DROP TRIGGER IF EXISTS model_price_append_only ON model_price;
DROP TRIGGER IF EXISTS wiki_revision_append_only ON wiki_revision;
DROP TRIGGER IF EXISTS tool_call_append_only ON tool_call;
DROP TRIGGER IF EXISTS extension_approval_append_only ON extension_approval;
DROP TRIGGER IF EXISTS message_action_append_only ON message_action;
DROP FUNCTION IF EXISTS colony_append_only();

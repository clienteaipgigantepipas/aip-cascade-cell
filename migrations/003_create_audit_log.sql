-- 003_create_audit_log.sql
-- Auditoria append-only: UPDATE, DELETE e TRUNCATE sao bloqueados por trigger.
CREATE TABLE IF NOT EXISTS audit_log (
    id           UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    request_id   UUID NOT NULL,
    user_id      UUID NOT NULL,
    action       TEXT NOT NULL,
    payload_hash BYTEA NOT NULL,
    target_row   JSONB NOT NULL,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),

    CONSTRAINT audit_log_action_check CHECK (action IN ('CAPTURA_APPEND')),
    -- SHA-256.
    CONSTRAINT audit_log_payload_hash_check CHECK (octet_length(payload_hash) = 32),
    -- Um retry do worker depois do append nao gera auditoria duplicada.
    CONSTRAINT audit_log_request_action_key UNIQUE (request_id, action)
);

CREATE INDEX IF NOT EXISTS idx_audit_user_id ON audit_log (user_id);
CREATE INDEX IF NOT EXISTS idx_audit_created_at ON audit_log (created_at);

CREATE OR REPLACE FUNCTION audit_log_bloquear_alteracao() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION 'audit_log e append-only: % bloqueado', TG_OP
        USING ERRCODE = 'insufficient_privilege';
END;
$$;

DROP TRIGGER IF EXISTS audit_log_append_only ON audit_log;
CREATE TRIGGER audit_log_append_only
    BEFORE UPDATE OR DELETE ON audit_log
    FOR EACH ROW EXECUTE FUNCTION audit_log_bloquear_alteracao();

DROP TRIGGER IF EXISTS audit_log_sem_truncate ON audit_log;
CREATE TRIGGER audit_log_sem_truncate
    BEFORE TRUNCATE ON audit_log
    FOR EACH STATEMENT EXECUTE FUNCTION audit_log_bloquear_alteracao();

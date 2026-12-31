-- 006_create_sheet_write_leases.sql
-- Lease de escrita na planilha, uma linha por modo (google | local).
-- Serializa "ler a aba + achar a proxima linha + escrever" entre workers e a API.
-- E um UPDATE condicional numa linha comum (sem advisory/session lock), entao
-- continua correto atras de pooler em modo transaction (porta 6543).
CREATE TABLE IF NOT EXISTS sheet_write_leases (
    source_mode TEXT PRIMARY KEY,
    owner       UUID,
    lease_until TIMESTAMPTZ,
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT now(),

    CONSTRAINT sheet_write_leases_mode_check CHECK (source_mode IN ('google', 'local')),
    -- Dono e prazo existem juntos.
    CONSTRAINT sheet_write_leases_coerencia_check CHECK ((owner IS NULL) = (lease_until IS NULL))
);

INSERT INTO sheet_write_leases (source_mode) VALUES ('google'), ('local')
ON CONFLICT DO NOTHING;

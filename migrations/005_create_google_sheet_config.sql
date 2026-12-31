-- 005_create_google_sheet_config.sql
-- Configuracao unica (id = 1). A credencial da service account so existe cifrada.
CREATE TABLE IF NOT EXISTS google_sheet_config (
    id             SMALLINT PRIMARY KEY,
    enabled        BOOLEAN NOT NULL,
    spreadsheet_id TEXT,
    ciphertext     BYTEA,
    key_version    INTEGER,
    updated_at     TIMESTAMPTZ NOT NULL DEFAULT now(),

    CONSTRAINT google_sheet_config_singleton_check CHECK (id = 1),
    -- Habilitado <=> tem credencial cifrada, planilha e versao de chave.
    CONSTRAINT google_sheet_config_coerencia_check CHECK (
        (enabled AND ciphertext IS NOT NULL AND spreadsheet_id IS NOT NULL AND key_version IS NOT NULL)
        OR (NOT enabled AND ciphertext IS NULL)
    ),
    CONSTRAINT google_sheet_config_ciphertext_check CHECK (ciphertext IS NULL OR octet_length(ciphertext) > 0)
);

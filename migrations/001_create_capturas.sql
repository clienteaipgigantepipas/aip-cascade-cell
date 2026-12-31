-- 001_create_capturas.sql
-- Uma linha por captura (produto ou OS). request_id e a chave de idempotencia do cliente.
CREATE TABLE IF NOT EXISTS capturas (
    id                 UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    request_id         UUID NOT NULL,
    user_id            UUID NOT NULL,
    categoria          TEXT NOT NULL,
    tipo               TEXT NOT NULL,
    payload            JSONB NOT NULL,
    foto_principal_url TEXT NOT NULL,
    qr_code_url        TEXT,
    status             TEXT NOT NULL DEFAULT 'PENDING',
    created_at         TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at         TIMESTAMPTZ NOT NULL DEFAULT now(),

    CONSTRAINT capturas_request_id_key UNIQUE (request_id),
    CONSTRAINT capturas_categoria_check CHECK (categoria IN (
        'fones', 'carregadores_fontes', 'carregadores_wireless', 'capas_protecao',
        'adaptadores', 'acessorios_gerais', 'assistencia_tecnica')),
    CONSTRAINT capturas_tipo_check CHECK (tipo IN ('PRODUTO', 'OS')),
    -- OS se e somente se a categoria for assistencia_tecnica.
    CONSTRAINT capturas_tipo_categoria_check CHECK ((categoria = 'assistencia_tecnica') = (tipo = 'OS')),
    CONSTRAINT capturas_status_check CHECK (status IN ('PENDING', 'SYNCED', 'FAILED')),
    CONSTRAINT capturas_payload_objeto_check CHECK (jsonb_typeof(payload) = 'object'),
    CONSTRAINT capturas_foto_https_check CHECK (foto_principal_url LIKE 'https://%'),
    CONSTRAINT capturas_qr_https_check CHECK (qr_code_url IS NULL OR qr_code_url LIKE 'https://%')
);

-- Historico por categoria (tabela/fila do desktop filtra por categoria).
CREATE INDEX IF NOT EXISTS idx_capturas_categoria_created
    ON capturas (categoria, created_at DESC);

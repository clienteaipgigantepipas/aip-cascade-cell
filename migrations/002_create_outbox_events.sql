-- 002_create_outbox_events.sql
-- Transactional outbox: gravado na MESMA transacao da captura.
-- Concorrencia so por FOR UPDATE SKIP LOCKED + lease (funciona atras de pooler em modo transaction).
CREATE TABLE IF NOT EXISTS outbox_events (
    id            UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    capture_id    UUID NOT NULL REFERENCES capturas (id) ON DELETE CASCADE,
    tipo_evento   TEXT NOT NULL DEFAULT 'SHEET_APPEND',
    aba           TEXT NOT NULL,
    status        TEXT NOT NULL DEFAULT 'PENDING',
    retry_count   INTEGER NOT NULL DEFAULT 0,
    next_retry_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    lease_until   TIMESTAMPTZ,
    last_error    TEXT,
    processed_at  TIMESTAMPTZ,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at    TIMESTAMPTZ NOT NULL DEFAULT now(),

    CONSTRAINT outbox_events_capture_tipo_key UNIQUE (capture_id, tipo_evento),
    CONSTRAINT outbox_events_tipo_check CHECK (tipo_evento IN ('SHEET_APPEND')),
    CONSTRAINT outbox_events_status_check CHECK (status IN ('PENDING', 'PROCESSING', 'PROCESSED', 'DEAD')),
    CONSTRAINT outbox_events_retry_check CHECK (retry_count >= 0),
    -- Lease existe somente enquanto o evento esta em PROCESSING.
    CONSTRAINT outbox_events_lease_check CHECK ((status = 'PROCESSING') = (lease_until IS NOT NULL)),
    CONSTRAINT outbox_events_processed_check CHECK ((status = 'PROCESSED') = (processed_at IS NOT NULL))
);

-- O claim filtra por status claimable e ordena por next_retry_at; eventos terminais ficam fora do indice.
CREATE INDEX IF NOT EXISTS idx_outbox_claimable_next_retry_at
    ON outbox_events (next_retry_at)
    WHERE status IN ('PENDING', 'PROCESSING');

-- 004_create_sheet_tabs.sql
-- Allowlist das abas da planilha: as 7 categorias do negocio, por modo (google | local).
CREATE TABLE IF NOT EXISTS sheet_tabs (
    source_mode  TEXT NOT NULL,
    name         TEXT NOT NULL,
    categoria    TEXT NOT NULL,
    ordinal      INTEGER NOT NULL,
    refreshed_at TIMESTAMPTZ NOT NULL DEFAULT now(),

    CONSTRAINT sheet_tabs_pkey PRIMARY KEY (source_mode, name),
    CONSTRAINT sheet_tabs_mode_ordinal_key UNIQUE (source_mode, ordinal),
    CONSTRAINT sheet_tabs_mode_categoria_key UNIQUE (source_mode, categoria),
    CONSTRAINT sheet_tabs_mode_check CHECK (source_mode IN ('google', 'local')),
    CONSTRAINT sheet_tabs_ordinal_check CHECK (ordinal >= 1)
);

-- Deve ficar igual a contracts/categorias.json (o teste de migration confere).
INSERT INTO sheet_tabs (source_mode, name, categoria, ordinal)
SELECT m.mode, t.name, t.categoria, t.ordinal
FROM (VALUES ('google'), ('local')) AS m (mode)
CROSS JOIN (VALUES
    ('Fones de Ouvido',                 'fones',                 1),
    ('Carregadores & Fontes',           'carregadores_fontes',   2),
    ('Carregadores Wireless',           'carregadores_wireless', 3),
    ('Capas & Proteção',                'capas_protecao',        4),
    ('Adaptadores & Conectividade',     'adaptadores',           5),
    ('Acessórios Gerais',               'acessorios_gerais',     6),
    ('Assistência Técnica (OS Básica)', 'assistencia_tecnica',   7)
) AS t (name, categoria, ordinal)
ON CONFLICT DO NOTHING;

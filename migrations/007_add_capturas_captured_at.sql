-- 007_add_capturas_captured_at.sql
-- Hora em que a captura foi feita no aparelho (event time), enviada pelo PWA no
-- cabecalho X-Captured-At. Uma captura feita offline pode chegar horas depois:
-- a planilha usa esta hora, e created_at (hora de chegada) quando ela falta.
-- Coluna nula e aditiva: codigo antigo e novo convivem durante o deploy.
ALTER TABLE capturas ADD COLUMN IF NOT EXISTS captured_at TIMESTAMPTZ;

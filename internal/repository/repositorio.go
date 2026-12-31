// Package repository is the Postgres side of the capture flow: the capture
// and its outbox event in one transaction, the claim with FOR UPDATE SKIP
// LOCKED and a lease, retries with backoff and jitter, DEAD after 8 failures,
// the append-only audit, the spreadsheet write lease and the Google config.
//
// Nothing here uses advisory or session locks: every query works behind a
// pooler in transaction mode (and the pool uses the simple protocol).
package repository

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// MaxTentativas is the number of failed attempts after which an event is DEAD.
const MaxTentativas = 8

var (
	// ErrAbaInexistente means the category tab is not in sheet_tabs for the mode.
	ErrAbaInexistente = errors.New("aba nao existe para este modo de planilha")
	// ErrLeasePerdido means another worker took the event after this lease expired.
	ErrLeasePerdido = errors.New("lease do evento perdido")
)

// Repositorio wraps the pool.
type Repositorio struct{ db *pgxpool.Pool }

// Novo returns a repository on the pool.
func Novo(db *pgxpool.Pool) *Repositorio { return &Repositorio{db: db} }

// Ping checks the database (readiness).
func (r *Repositorio) Ping(ctx context.Context) error { return r.db.Ping(ctx) }

// NovaCaptura is a validated capture ready to be stored.
type NovaCaptura struct {
	RequestID     string
	UserID        string
	Categoria     string
	Tipo          string
	Aba           string
	FotoPrincipal string
	QRCodeURL     string
	Payload       []byte     // normalized domain.Captura as JSON
	CapturadoEm   *time.Time // when the phone took it (X-Captured-At); nil = arrival time
}

// CapturaGravada is what the API answers after storing (or finding) a capture.
type CapturaGravada struct {
	ID        string    `json:"id"`
	RequestID string    `json:"request_id"`
	Categoria string    `json:"categoria"`
	Status    string    `json:"status"`
	CriadoEm  time.Time `json:"created_at"`
}

// CriarCaptura stores the capture and its SHEET_APPEND event in the same
// transaction and wakes the worker. A request_id that already exists returns
// the stored capture with criada=false (the caller answers 409, idempotent).
func (r *Repositorio) CriarCaptura(ctx context.Context, modo string, n NovaCaptura) (g CapturaGravada, criada bool, err error) {
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return CapturaGravada{}, false, fmt.Errorf("iniciando transacao: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var existe bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (
		SELECT 1 FROM sheet_tabs WHERE source_mode = $1 AND name = $2 AND categoria = $3)`,
		modo, n.Aba, n.Categoria).Scan(&existe); err != nil {
		return CapturaGravada{}, false, fmt.Errorf("conferindo a aba: %w", err)
	}
	if !existe {
		return CapturaGravada{}, false, ErrAbaInexistente
	}

	err = tx.QueryRow(ctx, `
		INSERT INTO capturas (request_id, user_id, categoria, tipo, payload, foto_principal_url, qr_code_url, captured_at)
		VALUES ($1, $2, $3, $4, $5::jsonb, $6, NULLIF($7, ''), $8)
		ON CONFLICT (request_id) DO NOTHING
		RETURNING id::text, request_id::text, categoria, status, created_at`,
		n.RequestID, n.UserID, n.Categoria, n.Tipo, string(n.Payload), n.FotoPrincipal, n.QRCodeURL, n.CapturadoEm,
	).Scan(&g.ID, &g.RequestID, &g.Categoria, &g.Status, &g.CriadoEm)
	if errors.Is(err, pgx.ErrNoRows) {
		_ = tx.Rollback(ctx)
		existente, err := r.CapturaPorRequestID(ctx, n.RequestID)
		return existente, false, err
	}
	if err != nil {
		return CapturaGravada{}, false, fmt.Errorf("gravando a captura: %w", err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO outbox_events (capture_id, aba) VALUES ($1, $2)`, g.ID, n.Aba); err != nil {
		return CapturaGravada{}, false, fmt.Errorf("gravando o evento do outbox: %w", err)
	}
	// Delivered on commit. Behind a pooler nobody may be listening: the worker also polls.
	if _, err := tx.Exec(ctx, `SELECT pg_notify('drain_kick', '')`); err != nil {
		return CapturaGravada{}, false, fmt.Errorf("avisando o worker: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return CapturaGravada{}, false, fmt.Errorf("confirmando a transacao: %w", err)
	}
	return g, true, nil
}

// CapturaPorRequestID loads a stored capture.
func (r *Repositorio) CapturaPorRequestID(ctx context.Context, requestID string) (CapturaGravada, error) {
	var g CapturaGravada
	err := r.db.QueryRow(ctx, `
		SELECT id::text, request_id::text, categoria, status, created_at
		FROM capturas WHERE request_id = $1`, requestID,
	).Scan(&g.ID, &g.RequestID, &g.Categoria, &g.Status, &g.CriadoEm)
	if err != nil {
		return CapturaGravada{}, fmt.Errorf("lendo a captura %s: %w", requestID, err)
	}
	return g, nil
}

// Evento is a claimed outbox event with its capture.
type Evento struct {
	ID          string
	CapturaID   string
	Aba         string
	Tentativas  int
	Lease       time.Time // also the claim token: settling checks it
	RequestID   string
	UserID      string
	Payload     []byte
	CapturadoEm time.Time
}

// Reivindicar claims up to limite due events with FOR UPDATE SKIP LOCKED:
// PENDING ones whose next_retry_at passed, and PROCESSING ones whose lease
// expired (their worker died). A reclaimed lease counts as a failed attempt,
// so a capture that crashes the worker every time ends DEAD instead of looping.
func (r *Repositorio) Reivindicar(ctx context.Context, limite int, lease time.Duration) ([]Evento, error) {
	if limite <= 0 {
		limite = 1
	}
	rows, err := r.db.Query(ctx, `
		WITH candidatos AS (
			SELECT id FROM outbox_events
			WHERE (status = 'PENDING' AND next_retry_at <= now())
			   OR (status = 'PROCESSING' AND lease_until <= now())
			ORDER BY next_retry_at, created_at
			LIMIT $1
			FOR UPDATE SKIP LOCKED
		), atualizados AS (
			UPDATE outbox_events e SET
				retry_count = e.retry_count + CASE WHEN e.status = 'PROCESSING' THEN 1 ELSE 0 END,
				status = CASE WHEN e.status = 'PROCESSING' AND e.retry_count + 1 >= $3 THEN 'DEAD' ELSE 'PROCESSING' END,
				lease_until = CASE WHEN e.status = 'PROCESSING' AND e.retry_count + 1 >= $3 THEN NULL
				                   ELSE now() + make_interval(secs => $2) END,
				last_error = CASE WHEN e.status = 'PROCESSING' THEN 'lease expirado (worker parou no meio)' ELSE e.last_error END,
				updated_at = now()
			FROM candidatos c
			WHERE e.id = c.id
			RETURNING e.id, e.capture_id, e.aba, e.retry_count, e.lease_until, e.status
		), mortos AS (
			UPDATE capturas SET status = 'FAILED', updated_at = now()
			WHERE id IN (SELECT capture_id FROM atualizados WHERE status = 'DEAD')
		)
		SELECT a.id::text, a.capture_id::text, a.aba, a.retry_count, a.lease_until,
		       k.request_id::text, k.user_id::text, k.payload::text, COALESCE(k.captured_at, k.created_at)
		FROM atualizados a JOIN capturas k ON k.id = a.capture_id
		WHERE a.status = 'PROCESSING'
		ORDER BY k.created_at`,
		limite, lease.Seconds(), MaxTentativas)
	if err != nil {
		return nil, fmt.Errorf("reivindicando eventos: %w", err)
	}
	defer rows.Close()
	var eventos []Evento
	for rows.Next() {
		var e Evento
		var payload string
		if err := rows.Scan(&e.ID, &e.CapturaID, &e.Aba, &e.Tentativas, &e.Lease,
			&e.RequestID, &e.UserID, &payload, &e.CapturadoEm); err != nil {
			return nil, fmt.Errorf("lendo evento reivindicado: %w", err)
		}
		e.Payload = []byte(payload)
		eventos = append(eventos, e)
	}
	return eventos, rows.Err()
}

// Liberar returns a claimed event to PENDING without counting an attempt
// (used when the spreadsheet write lease is busy).
func (r *Repositorio) Liberar(ctx context.Context, e Evento, atraso time.Duration) error {
	tag, err := r.db.Exec(ctx, `
		UPDATE outbox_events
		SET status = 'PENDING', lease_until = NULL, updated_at = now(),
		    next_retry_at = now() + make_interval(secs => $3)
		WHERE id = $1 AND status = 'PROCESSING' AND lease_until = $2`,
		e.ID, e.Lease, atraso.Seconds())
	if err != nil {
		return fmt.Errorf("liberando o evento %s: %w", e.ID, err)
	}
	if tag.RowsAffected() != 1 {
		return ErrLeasePerdido
	}
	return nil
}

// MarcarFalha counts a failed attempt. Before the 8th it schedules a retry
// with exponential backoff (2^n s, max 300 s) and jitter (50-100%); on the
// 8th, or when permanente is true, the event is DEAD and the capture FAILED.
func (r *Repositorio) MarcarFalha(ctx context.Context, e Evento, causa string, permanente bool) (morto bool, err error) {
	var status string
	err = r.db.QueryRow(ctx, `
		WITH falha AS (
			UPDATE outbox_events SET
				retry_count = CASE WHEN $4 THEN GREATEST(retry_count + 1, $3) ELSE retry_count + 1 END,
				status = CASE WHEN $4 OR retry_count + 1 >= $3 THEN 'DEAD' ELSE 'PENDING' END,
				next_retry_at = CASE WHEN $4 OR retry_count + 1 >= $3 THEN now()
					ELSE now() + make_interval(secs => LEAST(300, power(2, retry_count))::float8 * (0.5 + random() / 2)) END,
				lease_until = NULL,
				last_error = left($5, 500),
				updated_at = now()
			WHERE id = $1 AND status = 'PROCESSING' AND lease_until = $2
			RETURNING capture_id, status
		), captura AS (
			UPDATE capturas k SET status = CASE WHEN f.status = 'DEAD' THEN 'FAILED' ELSE 'PENDING' END, updated_at = now()
			FROM falha f WHERE k.id = f.capture_id
			RETURNING f.status
		)
		SELECT status FROM captura`,
		e.ID, e.Lease, MaxTentativas, permanente, causa).Scan(&status)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, ErrLeasePerdido
	}
	if err != nil {
		return false, fmt.Errorf("marcando falha do evento %s: %w", e.ID, err)
	}
	return status == "DEAD", nil
}

// AlvoAuditoria is where the capture landed in the spreadsheet.
type AlvoAuditoria struct {
	Modo      string   `json:"modo"`
	Aba       string   `json:"aba"`
	Linha     int      `json:"linha"`
	Valores   []string `json:"valores"`
	JaExistia bool     `json:"ja_existia"` // found by the 1st photo in column H, nothing appended
}

// MarcarProcessado settles the event, marks the capture SYNCED and writes the
// audit row, in one transaction. The audit insert is idempotent by
// (request_id, action), so a retry after a crash does not duplicate it.
func (r *Repositorio) MarcarProcessado(ctx context.Context, e Evento, alvo AlvoAuditoria) error {
	alvoJSON, err := json.Marshal(alvo)
	if err != nil {
		return fmt.Errorf("codificando o alvo da auditoria: %w", err)
	}
	hash := sha256.Sum256(e.Payload)
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return fmt.Errorf("iniciando transacao: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	tag, err := tx.Exec(ctx, `
		UPDATE outbox_events
		SET status = 'PROCESSED', processed_at = now(), lease_until = NULL, last_error = NULL, updated_at = now()
		WHERE id = $1 AND status = 'PROCESSING' AND lease_until = $2`, e.ID, e.Lease)
	if err != nil {
		return fmt.Errorf("marcando o evento processado: %w", err)
	}
	if tag.RowsAffected() != 1 {
		return ErrLeasePerdido
	}
	if _, err := tx.Exec(ctx, `UPDATE capturas SET status = 'SYNCED', updated_at = now() WHERE id = $1`, e.CapturaID); err != nil {
		return fmt.Errorf("marcando a captura sincronizada: %w", err)
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO audit_log (request_id, user_id, action, payload_hash, target_row)
		VALUES ($1, $2, 'CAPTURA_APPEND', $3, $4::jsonb)
		ON CONFLICT (request_id, action) DO NOTHING`,
		e.RequestID, e.UserID, hash[:], string(alvoJSON)); err != nil {
		return fmt.Errorf("gravando a auditoria: %w", err)
	}
	return tx.Commit(ctx)
}

// AdquirirEscrita takes the spreadsheet write lease of a mode for dono. It
// succeeds when the lease is free, expired, or already dono's (renewal).
func (r *Repositorio) AdquirirEscrita(ctx context.Context, modo, dono string, duracao time.Duration) (bool, error) {
	tag, err := r.db.Exec(ctx, `
		UPDATE sheet_write_leases
		SET owner = $2, lease_until = now() + make_interval(secs => $3), updated_at = now()
		WHERE source_mode = $1 AND (owner IS NULL OR lease_until <= now() OR owner = $2)`,
		modo, dono, duracao.Seconds())
	if err != nil {
		return false, fmt.Errorf("adquirindo o lease de escrita: %w", err)
	}
	return tag.RowsAffected() == 1, nil
}

// LiberarEscrita frees the write lease if dono still holds it.
func (r *Repositorio) LiberarEscrita(ctx context.Context, modo, dono string) error {
	_, err := r.db.Exec(ctx, `
		UPDATE sheet_write_leases SET owner = NULL, lease_until = NULL, updated_at = now()
		WHERE source_mode = $1 AND owner = $2`, modo, dono)
	if err != nil {
		return fmt.Errorf("liberando o lease de escrita: %w", err)
	}
	return nil
}

// FiltroCapturas filters the history list.
type FiltroCapturas struct {
	Categoria string
	Limite    int
	Antes     *time.Time // cursor: created_at of the last item of the previous page
}

// ResumoCaptura is a history row. It carries no customer data (LGPD).
type ResumoCaptura struct {
	ID            string    `json:"id"`
	RequestID     string    `json:"request_id"`
	Categoria     string    `json:"categoria"`
	Tipo          string    `json:"tipo"`
	SKU           string    `json:"sku"`
	Nome          string    `json:"nome"`
	Locacao       string    `json:"locacao"`
	PrecoCentavos *int64    `json:"preco_centavos"` // null: OS sem valor do servico
	FotoPrincipal string    `json:"foto_principal_url"`
	QRCodeURL     string    `json:"qr_code_url,omitempty"`
	Status        string    `json:"status"`
	Sincronizacao string    `json:"sincronizacao"`
	Tentativas    int       `json:"tentativas"`
	CriadoEm      time.Time `json:"created_at"`
}

// ListarCapturas returns the newest captures first.
// MaxConsultaExistentes caps one CapturasExistentes call (the PWA keeps 30 labels).
const MaxConsultaExistentes = 50

// CapturasExistentes returns which of the request_ids are still stored. The
// PWA drops a cached label whose capture was removed (e.g. a cleanup before
// handing the system to the store).
func (r *Repositorio) CapturasExistentes(ctx context.Context, requestIDs []string) ([]string, error) {
	if len(requestIDs) == 0 {
		return []string{}, nil
	}
	rows, err := r.db.Query(ctx, `SELECT request_id::text FROM capturas WHERE request_id = ANY($1::uuid[])`, requestIDs)
	if err != nil {
		return nil, fmt.Errorf("consultando capturas existentes: %w", err)
	}
	defer rows.Close()
	existentes := []string{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("lendo captura existente: %w", err)
		}
		existentes = append(existentes, id)
	}
	return existentes, rows.Err()
}

func (r *Repositorio) ListarCapturas(ctx context.Context, f FiltroCapturas) ([]ResumoCaptura, error) {
	if f.Limite <= 0 || f.Limite > 100 {
		f.Limite = 50
	}
	rows, err := r.db.Query(ctx, `
		SELECT c.id::text, c.request_id::text, c.categoria, c.tipo,
		       COALESCE(c.payload->>'sku', ''), COALESCE(c.payload->>'nome', ''), COALESCE(c.payload->>'locacao', ''),
		       (c.payload->>'preco_centavos')::bigint, c.foto_principal_url, COALESCE(c.qr_code_url, ''),
		       c.status, COALESCE(e.status, ''), COALESCE(e.retry_count, 0), c.created_at
		FROM capturas c
		LEFT JOIN outbox_events e ON e.capture_id = c.id AND e.tipo_evento = 'SHEET_APPEND'
		WHERE ($1 = '' OR c.categoria = $1) AND ($2::timestamptz IS NULL OR c.created_at < $2::timestamptz)
		ORDER BY c.created_at DESC, c.id DESC
		LIMIT $3`, f.Categoria, f.Antes, f.Limite)
	if err != nil {
		return nil, fmt.Errorf("listando capturas: %w", err)
	}
	defer rows.Close()
	out := []ResumoCaptura{}
	for rows.Next() {
		var c ResumoCaptura
		if err := rows.Scan(&c.ID, &c.RequestID, &c.Categoria, &c.Tipo, &c.SKU, &c.Nome, &c.Locacao,
			&c.PrecoCentavos, &c.FotoPrincipal, &c.QRCodeURL, &c.Status, &c.Sincronizacao, &c.Tentativas, &c.CriadoEm); err != nil {
			return nil, fmt.Errorf("lendo captura: %w", err)
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// EventoMorto is a DEAD event for the internal report.
type EventoMorto struct {
	ID           string    `json:"id"`
	CapturaID    string    `json:"capture_id"`
	Aba          string    `json:"aba"`
	Tentativas   int       `json:"retry_count"`
	UltimoErro   string    `json:"last_error"`
	AtualizadoEm time.Time `json:"updated_at"`
}

// ListarMortos lists DEAD events, oldest first.
func (r *Repositorio) ListarMortos(ctx context.Context, limite int) ([]EventoMorto, error) {
	if limite <= 0 || limite > 500 {
		limite = 100
	}
	rows, err := r.db.Query(ctx, `
		SELECT id::text, capture_id::text, aba, retry_count, COALESCE(last_error, ''), updated_at
		FROM outbox_events WHERE status = 'DEAD' ORDER BY updated_at LIMIT $1`, limite)
	if err != nil {
		return nil, fmt.Errorf("listando eventos mortos: %w", err)
	}
	defer rows.Close()
	out := []EventoMorto{}
	for rows.Next() {
		var e EventoMorto
		if err := rows.Scan(&e.ID, &e.CapturaID, &e.Aba, &e.Tentativas, &e.UltimoErro, &e.AtualizadoEm); err != nil {
			return nil, fmt.Errorf("lendo evento morto: %w", err)
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// ReenfileirarMortos puts every DEAD event back in the queue with a fresh
// retry budget (after the cause, e.g. a revoked credential, was fixed).
// The spreadsheet idempotency (column H) still prevents duplicate rows.
func (r *Repositorio) ReenfileirarMortos(ctx context.Context) (int, error) {
	var n int
	err := r.db.QueryRow(ctx, `
		WITH ev AS (
			UPDATE outbox_events
			SET status = 'PENDING', retry_count = 0, next_retry_at = now(), last_error = NULL, updated_at = now()
			WHERE status = 'DEAD'
			RETURNING capture_id
		), c AS (
			UPDATE capturas SET status = 'PENDING', updated_at = now()
			WHERE id IN (SELECT capture_id FROM ev)
			RETURNING 1
		)
		SELECT count(*) FROM ev`).Scan(&n)
	if err != nil {
		return 0, fmt.Errorf("reenfileirando eventos mortos: %w", err)
	}
	return n, nil
}

// Aba is a tab of the allowlist.
type Aba struct {
	Nome      string `json:"nome"`
	Categoria string `json:"categoria"`
	Ordem     int    `json:"ordem"`
}

// ListarAbas lists the tabs of a mode in order.
func (r *Repositorio) ListarAbas(ctx context.Context, modo string) ([]Aba, error) {
	rows, err := r.db.Query(ctx, `
		SELECT name, categoria, ordinal FROM sheet_tabs WHERE source_mode = $1 ORDER BY ordinal`, modo)
	if err != nil {
		return nil, fmt.Errorf("listando abas: %w", err)
	}
	defer rows.Close()
	out := []Aba{}
	for rows.Next() {
		var a Aba
		if err := rows.Scan(&a.Nome, &a.Categoria, &a.Ordem); err != nil {
			return nil, fmt.Errorf("lendo aba: %w", err)
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// ConfigGoogle is the stored Google Sheets configuration (credential encrypted).
type ConfigGoogle struct {
	Existe        bool
	Habilitado    bool
	SpreadsheetID string
	Cifrado       []byte
	VersaoChave   int
	AtualizadoEm  time.Time
}

// LerConfigGoogle reads the single config row.
func (r *Repositorio) LerConfigGoogle(ctx context.Context) (ConfigGoogle, error) {
	var c ConfigGoogle
	var id *string
	var versao *int
	err := r.db.QueryRow(ctx, `
		SELECT enabled, spreadsheet_id, ciphertext, key_version, updated_at
		FROM google_sheet_config WHERE id = 1`).Scan(&c.Habilitado, &id, &c.Cifrado, &versao, &c.AtualizadoEm)
	if errors.Is(err, pgx.ErrNoRows) {
		return ConfigGoogle{}, nil
	}
	if err != nil {
		return ConfigGoogle{}, fmt.Errorf("lendo a configuracao do Google Sheets: %w", err)
	}
	c.Existe = true
	if id != nil {
		c.SpreadsheetID = *id
	}
	if versao != nil {
		c.VersaoChave = *versao
	}
	return c, nil
}

// SalvarConfigGoogle enables Google Sheets with an encrypted credential.
func (r *Repositorio) SalvarConfigGoogle(ctx context.Context, spreadsheetID string, cifrado []byte, versaoChave int) error {
	return r.gravarConfig(ctx, `
		INSERT INTO google_sheet_config (id, enabled, spreadsheet_id, ciphertext, key_version, updated_at)
		VALUES (1, TRUE, $1, $2, $3, now())
		ON CONFLICT (id) DO UPDATE SET enabled = TRUE, spreadsheet_id = EXCLUDED.spreadsheet_id,
			ciphertext = EXCLUDED.ciphertext, key_version = EXCLUDED.key_version, updated_at = now()`,
		spreadsheetID, cifrado, versaoChave)
}

// DesativarConfigGoogle disables Google Sheets and drops the credential.
func (r *Repositorio) DesativarConfigGoogle(ctx context.Context) error {
	return r.gravarConfig(ctx, `
		INSERT INTO google_sheet_config (id, enabled, updated_at) VALUES (1, FALSE, now())
		ON CONFLICT (id) DO UPDATE SET enabled = FALSE, spreadsheet_id = NULL, ciphertext = NULL,
			key_version = NULL, updated_at = now()`)
}

func (r *Repositorio) gravarConfig(ctx context.Context, sql string, args ...any) error {
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return fmt.Errorf("iniciando transacao: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, sql, args...); err != nil {
		return fmt.Errorf("gravando a configuracao do Google Sheets: %w", err)
	}
	if _, err := tx.Exec(ctx, `SELECT pg_notify('spreadsheet_config_changed', '')`); err != nil {
		return fmt.Errorf("avisando a mudanca de configuracao: %w", err)
	}
	return tx.Commit(ctx)
}

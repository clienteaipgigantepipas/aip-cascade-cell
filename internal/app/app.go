// Package app holds the settings and wiring shared by cmd/api and cmd/worker.
package app

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"

	"aipcell/captura/internal/configplanilha"
	"aipcell/captura/internal/database"
	"aipcell/captura/internal/drain"
	"aipcell/captura/internal/repository"
	"aipcell/captura/internal/sheets"
)

// PlanilhaLocalPadrao is the default SHEET_PATH.
const PlanilhaLocalPadrao = "planilha-local.xlsx"

// Comum are the variables both processes read.
type Comum struct {
	DatabaseURL     string
	SegredoJWT      []byte
	Modo            string // SPREADSHEET_MODE: local | google
	CaminhoPlanilha string // SHEET_PATH (local mode)
}

// LerComum reads DATABASE_URL, JWT_SECRET, SPREADSHEET_MODE and SHEET_PATH.
func LerComum(getenv func(string) string) (Comum, error) {
	c := Comum{
		DatabaseURL:     strings.TrimSpace(getenv("DATABASE_URL")),
		SegredoJWT:      []byte(getenv("JWT_SECRET")),
		Modo:            strings.ToLower(strings.TrimSpace(getenv("SPREADSHEET_MODE"))),
		CaminhoPlanilha: strings.TrimSpace(getenv("SHEET_PATH")),
	}
	if c.DatabaseURL == "" {
		return Comum{}, errors.New("DATABASE_URL obrigatoria")
	}
	if len(c.SegredoJWT) < configplanilha.MinSegredo {
		return Comum{}, fmt.Errorf("JWT_SECRET obrigatorio, com pelo menos %d bytes", configplanilha.MinSegredo)
	}
	if c.Modo == "" {
		c.Modo = drain.ModoLocal
	}
	if c.Modo != drain.ModoLocal && c.Modo != drain.ModoGoogle {
		return Comum{}, fmt.Errorf("SPREADSHEET_MODE deve ser local ou google, veio %q", c.Modo)
	}
	if c.CaminhoPlanilha == "" {
		c.CaminhoPlanilha = PlanilhaLocalPadrao
	}
	return c, nil
}

// AbrirPool opens and pings the pool (simple protocol, pooler-safe).
func AbrirPool(ctx context.Context, url string, maxConns int32) (*pgxpool.Pool, error) {
	cfg, err := database.ConfigPool(url, maxConns)
	if err != nil {
		return nil, err
	}
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, errors.New("criando o pool do PostgreSQL")
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("conectando no PostgreSQL: %w", err)
	}
	return pool, nil
}

// NovoResolvedor builds the spreadsheet resolver of the configured mode.
func NovoResolvedor(c Comum, repo *repository.Repositorio) (*drain.Resolvedor, error) {
	fabrica := func(ctx context.Context, id string, cred []byte) (sheets.Planilha, error) {
		return sheets.NovaGoogle(ctx, id, cred)
	}
	return drain.NovoResolvedor(c.Modo, sheets.NovaLocal(c.CaminhoPlanilha), repo, c.SegredoJWT, fabrica)
}

// VerificarGoogle opens the spreadsheet with the credential and prepares the
// 7 tabs (creates missing ones, writes empty headers, refuses a different one).
func VerificarGoogle(ctx context.Context, c configplanilha.Google) error {
	p, err := sheets.NovaGoogle(ctx, c.SpreadsheetID, []byte(c.CredenciaisJSON))
	if err != nil {
		return err
	}
	defer p.Fechar()
	return sheets.PrepararTodas(ctx, p, drain.AbasDoCatalogo())
}

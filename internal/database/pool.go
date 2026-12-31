package database

import (
	"errors"
	"net/url"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// ConfigPool parses DATABASE_URL for a connection pool. Like the migrator it
// uses the simple query protocol (no server-side prepared statements), so the
// API and the worker work behind a transaction-mode pooler. channel_binding is
// dropped, as in AIP-CASCADE (some providers add it and pgx refuses it).
// The error never echoes the URL, which may hold the password.
func ConfigPool(connURL string, maxConns int32) (*pgxpool.Config, error) {
	u, err := url.Parse(connURL)
	if err != nil {
		return nil, errors.New("DATABASE_URL invalida")
	}
	q := u.Query()
	q.Del("channel_binding")
	u.RawQuery = q.Encode()
	cfg, err := pgxpool.ParseConfig(u.String())
	if err != nil {
		return nil, errors.New("opcoes de conexao do PostgreSQL invalidas")
	}
	cfg.ConnConfig.DefaultQueryExecMode = pgx.QueryExecModeSimpleProtocol
	if maxConns > 0 {
		cfg.MaxConns = maxConns
	}
	return cfg, nil
}

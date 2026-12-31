// Package database applies the SQL migrations.
//
// Concurrency uses only a transaction-scoped table lock (LOCK TABLE ... IN
// EXCLUSIVE MODE), never session or advisory locks, so it stays correct
// behind a pooler in transaction mode (e.g. port 6543).
package database

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"regexp"
	"sort"
	"strings"

	"github.com/jackc/pgx/v5"
)

var nomeMigration = regexp.MustCompile(`^[0-9]{3}_[a-z0-9_]+\.sql$`)

// ErrChecksumDivergente means an applied migration file was edited afterwards.
var ErrChecksumDivergente = errors.New("migration ja aplicada foi alterada")

// Migration is one SQL file.
type Migration struct {
	Versao   string
	SQL      string
	Checksum string
}

// LerMigrations lists the NNN_nome.sql files in order. Line endings are
// normalized before hashing, so a Windows checkout (CRLF) has the same checksum.
func LerMigrations(fsys fs.FS) ([]Migration, error) {
	entradas, err := fs.ReadDir(fsys, ".")
	if err != nil {
		return nil, err
	}
	var out []Migration
	for _, e := range entradas {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".sql") {
			continue
		}
		if !nomeMigration.MatchString(e.Name()) {
			return nil, fmt.Errorf("nome de migration invalido: %s", e.Name())
		}
		conteudo, err := fs.ReadFile(fsys, e.Name())
		if err != nil {
			return nil, err
		}
		sql := strings.ReplaceAll(string(conteudo), "\r\n", "\n")
		soma := sha256.Sum256([]byte(sql))
		out = append(out, Migration{
			Versao:   strings.TrimSuffix(e.Name(), ".sql"),
			SQL:      sql,
			Checksum: hex.EncodeToString(soma[:]),
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Versao < out[j].Versao })
	return out, nil
}

// Aplicar runs the pending migrations, each in its own transaction, and
// returns the versions it applied. Running it twice applies nothing.
func Aplicar(ctx context.Context, conn *pgx.Conn, fsys fs.FS) ([]string, error) {
	migrations, err := LerMigrations(fsys)
	if err != nil {
		return nil, err
	}
	if _, err := conn.Exec(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (
		version    TEXT PRIMARY KEY,
		checksum   TEXT NOT NULL,
		applied_at TIMESTAMPTZ NOT NULL DEFAULT now())`); err != nil {
		// Two migrators racing on CREATE TABLE IF NOT EXISTS can collide on the catalog.
		if !violacaoUnica(err) {
			return nil, fmt.Errorf("criar schema_migrations: %w", err)
		}
	}
	var aplicadas []string
	for _, m := range migrations {
		aplicou, err := aplicarUma(ctx, conn, m)
		if err != nil {
			return aplicadas, fmt.Errorf("%s: %w", m.Versao, err)
		}
		if aplicou {
			aplicadas = append(aplicadas, m.Versao)
		}
	}
	return aplicadas, nil
}

func aplicarUma(ctx context.Context, conn *pgx.Conn, m Migration) (bool, error) {
	tx, err := conn.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer tx.Rollback(ctx) //nolint:errcheck // no-op after commit

	if _, err := tx.Exec(ctx, `LOCK TABLE schema_migrations IN EXCLUSIVE MODE`); err != nil {
		return false, err
	}
	var checksum string
	err = tx.QueryRow(ctx, `SELECT checksum FROM schema_migrations WHERE version = $1`, m.Versao).Scan(&checksum)
	switch {
	case err == nil:
		if checksum != m.Checksum {
			return false, ErrChecksumDivergente
		}
		return false, tx.Commit(ctx)
	case !errors.Is(err, pgx.ErrNoRows):
		return false, err
	}
	if _, err := tx.Exec(ctx, m.SQL); err != nil {
		return false, err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO schema_migrations (version, checksum) VALUES ($1, $2)`, m.Versao, m.Checksum); err != nil {
		return false, err
	}
	return true, tx.Commit(ctx)
}

func violacaoUnica(err error) bool {
	return strings.Contains(err.Error(), "SQLSTATE 23505")
}

// ConfigConexao parses the URL with the simple query protocol, which works
// through transaction-mode poolers (no server-side prepared statements).
func ConfigConexao(url string) (*pgx.ConnConfig, error) {
	cfg, err := pgx.ParseConfig(url)
	if err != nil {
		return nil, err
	}
	cfg.DefaultQueryExecMode = pgx.QueryExecModeSimpleProtocol
	return cfg, nil
}

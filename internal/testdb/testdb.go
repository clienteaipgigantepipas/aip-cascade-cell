// Package testdb gives each test a fresh, migrated database in the Postgres
// of TEST_DATABASE_URL (scripts/test-db.ps1). Without that variable the test
// is skipped, and scripts/test-all.ps1 fails when any test was skipped.
package testdb

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"net/url"
	"os"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"aipcell/captura/internal/database"
	"aipcell/captura/migrations"
)

// URL creates an empty database with the migrations applied and returns its URL.
func URL(t testing.TB) string {
	t.Helper()
	admin := os.Getenv("TEST_DATABASE_URL")
	if admin == "" {
		t.Skip("TEST_DATABASE_URL nao definida (rode scripts/test-db.ps1)")
	}
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, admin)
	if err != nil {
		t.Fatalf("conectar no Postgres de teste: %v", err)
	}
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	nome := "aipcell_teste_" + hex.EncodeToString(b)
	if _, err := conn.Exec(ctx, "CREATE DATABASE "+nome); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = conn.Exec(context.Background(), "DROP DATABASE IF EXISTS "+nome+" WITH (FORCE)")
		_ = conn.Close(context.Background())
	})
	u, err := url.Parse(admin)
	if err != nil {
		t.Fatal(err)
	}
	u.Path = "/" + nome

	cfg, err := database.ConfigConexao(u.String())
	if err != nil {
		t.Fatal(err)
	}
	mig, err := pgx.ConnectConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer mig.Close(ctx)
	if _, err := database.Aplicar(ctx, mig, migrations.FS); err != nil {
		t.Fatalf("aplicar migrations: %v", err)
	}
	return u.String()
}

// Pool opens a pool (same settings as the API and worker) on a fresh database.
func Pool(t testing.TB) *pgxpool.Pool {
	t.Helper()
	cfg, err := database.ConfigPool(URL(t), 8)
	if err != nil {
		t.Fatal(err)
	}
	pool, err := pgxpool.NewWithConfig(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	return pool
}

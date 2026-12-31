// Command migrate applies migrations/*.sql to DATABASE_URL.
//
// Prefer the direct connection (port 5432) over the pooler for migrations.
package main

import (
	"context"
	"fmt"
	"os"
	"time"

	"github.com/jackc/pgx/v5"

	"aipcell/captura/internal/database"
	"aipcell/captura/migrations"
)

func main() {
	if err := run(os.Getenv("DATABASE_URL")); err != nil {
		fmt.Fprintln(os.Stderr, "migrate:", err)
		os.Exit(1)
	}
}

func run(url string) error {
	if url == "" {
		return fmt.Errorf("DATABASE_URL nao definida")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	cfg, err := database.ConfigConexao(url)
	if err != nil {
		return err
	}
	conn, err := pgx.ConnectConfig(ctx, cfg)
	if err != nil {
		return err
	}
	defer conn.Close(context.Background())

	aplicadas, err := database.Aplicar(ctx, conn, migrations.FS)
	if err != nil {
		return err
	}
	if len(aplicadas) == 0 {
		fmt.Println("nada a aplicar: banco atualizado")
		return nil
	}
	for _, v := range aplicadas {
		fmt.Println("aplicada:", v)
	}
	return nil
}

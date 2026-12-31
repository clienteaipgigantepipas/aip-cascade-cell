// Command worker drains the outbox into the spreadsheet. It does not depend on
// a once-a-day cron: it polls every WORKER_POLL_INTERVAL (2 s), wakes up
// earlier on NOTIFY drain_kick when the connection allows LISTEN, and stops
// cleanly on SIGINT/SIGTERM. "-once" runs one pass and exits (for a cron job
// or a manual run); the API also exposes POST /api/internal/drain (CRON_SECRET).
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"strconv"
	"sync"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"aipcell/captura/internal/app"
	"aipcell/captura/internal/drain"
	"aipcell/captura/internal/repository"
)

const conexoesWorker = 4

// prazoPasso bounds one pass: a database call that never answers must not
// freeze the loop. Events left unsettled go back to the queue (the drain is
// idempotent: the 1st photo in column H prevents a duplicate row).
const prazoPasso = 3 * time.Minute

type configWorker struct {
	app.Comum
	Intervalo time.Duration
	Lote      int
}

func lerConfig(getenv func(string) string) (configWorker, error) {
	comum, err := app.LerComum(getenv)
	if err != nil {
		return configWorker{}, err
	}
	c := configWorker{Comum: comum, Intervalo: 2 * time.Second, Lote: 10}
	if v := getenv("WORKER_POLL_INTERVAL"); v != "" {
		if c.Intervalo, err = time.ParseDuration(v); err != nil || c.Intervalo < 200*time.Millisecond || c.Intervalo > time.Hour {
			return configWorker{}, fmt.Errorf("WORKER_POLL_INTERVAL invalido (200ms a 1h): %q", v)
		}
	}
	if v := getenv("WORKER_BATCH"); v != "" {
		if c.Lote, err = strconv.Atoi(v); err != nil || c.Lote < 1 || c.Lote > 100 {
			return configWorker{}, fmt.Errorf("WORKER_BATCH invalido (1 a 100): %q", v)
		}
	}
	return c, nil
}

// rodarLaco calls passo right away, then on every tick or kick, until ctx ends.
// A kick that arrives during a pass is kept (buffer of 1), never lost.
func rodarLaco(ctx context.Context, intervalo time.Duration, kick <-chan struct{}, passo func(context.Context)) {
	t := time.NewTicker(intervalo)
	defer t.Stop()
	for {
		passo(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		case <-kick:
		}
	}
}

// ouvirKick turns NOTIFY drain_kick into a wake-up. Behind a transaction
// pooler LISTEN does not deliver; the ticker still drains, so this is only a
// latency improvement and every error just retries later.
func ouvirKick(ctx context.Context, pool *pgxpool.Pool, kick chan<- struct{}) {
	for ctx.Err() == nil {
		conn, err := pool.Acquire(ctx)
		if err == nil {
			if _, err = conn.Exec(ctx, "LISTEN drain_kick"); err == nil {
				for ctx.Err() == nil {
					if _, err = conn.Conn().WaitForNotification(ctx); err != nil {
						break
					}
					select {
					case kick <- struct{}{}:
					default:
					}
				}
			}
			conn.Release()
		}
		if ctx.Err() == nil {
			slog.Debug("listen_drain_kick", "erro", err)
			select {
			case <-ctx.Done():
			case <-time.After(5 * time.Second):
			}
		}
	}
}

func run(ctx context.Context, args []string, getenv func(string) string, stderr io.Writer) error {
	flags := flag.NewFlagSet("worker", flag.ContinueOnError)
	flags.SetOutput(stderr)
	umaVez := flags.Bool("once", false, "drena a fila uma vez e sai")
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	c, err := lerConfig(getenv)
	if err != nil {
		return err
	}
	pool, err := app.AbrirPool(ctx, c.DatabaseURL, conexoesWorker)
	if err != nil {
		return err
	}
	defer pool.Close()
	repo := repository.Novo(pool)
	resolvedor, err := app.NovoResolvedor(c.Comum, repo)
	if err != nil {
		return err
	}
	defer resolvedor.Fechar()
	d := drain.Novo(repo, resolvedor, drain.Opcoes{Lote: c.Lote})

	passo := func(pai context.Context) {
		ctx, cancel := context.WithTimeout(pai, prazoPasso)
		defer cancel()
		res, err := d.RodarAte(ctx, 0)
		if errors.Is(ctx.Err(), context.DeadlineExceeded) && pai.Err() == nil {
			slog.Warn("worker_passo_prazo", "prazo", prazoPasso.String())
		}
		if err != nil && pai.Err() == nil {
			slog.Error("worker_passo", "erro", err)
		}
		if res.Total() > 0 {
			slog.Info("worker_passo", "processados", res.Processados, "ja_existiam", res.JaExistiam,
				"falhas", res.Falhas, "mortos", res.Mortos, "adiados", res.Adiados)
		}
	}
	if *umaVez {
		passo(ctx)
		return nil
	}
	kick := make(chan struct{}, 1)
	var wg sync.WaitGroup
	wg.Go(func() { ouvirKick(ctx, pool, kick) })
	slog.Info("worker_no_ar", "modo_planilha", c.Modo, "intervalo", c.Intervalo.String(), "lote", c.Lote)
	rodarLaco(ctx, c.Intervalo, kick, passo)
	wg.Wait() // the LISTEN connection is back in the pool before pool.Close
	slog.Info("worker_parou")
	return nil
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, os.Args[1:], os.Getenv, os.Stderr); err != nil {
		slog.Error("worker", "erro", err)
		os.Exit(1)
	}
}

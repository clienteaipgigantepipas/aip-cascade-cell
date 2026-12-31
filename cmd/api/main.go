// Command api is the capture API: POST /api/v1/capturas (capture + outbox in
// one transaction), /presign, history, tabs, Google config and the drain
// triggers. Same structure as the AIP-CASCADE cmd/api.
package main

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"aipcell/captura/internal/app"
	"aipcell/captura/internal/configplanilha"
	"aipcell/captura/internal/domain"
	"aipcell/captura/internal/drain"
	"aipcell/captura/internal/gateway"
	"aipcell/captura/internal/repository"
	"aipcell/captura/internal/storage"
)

const (
	portaPadrao   = "8080"
	conexoesAPI   = 8
	tempoDesligar = 10 * time.Second
	timeoutGoogle = 45 * time.Second
)

type configAPI struct {
	app.Comum
	Host, Porta    string
	Origens        []string
	HostsBlob      []string
	PorMinuto      float64
	Proxies        []string
	SegredoCron    string
	Dev            bool
	DirUpload      string
	BaseUpload     string
	BasePublica    string
	GoogleID       string
	GoogleCredJSON []byte
}

func lerConfig(getenv func(string) string) (configAPI, error) {
	comum, err := app.LerComum(getenv)
	if err != nil {
		return configAPI{}, err
	}
	c := configAPI{Comum: comum, Host: getenv("API_HOST"), Porta: getenv("PORT"), SegredoCron: getenv("CRON_SECRET"),
		Dev: strings.EqualFold(getenv("DEV_MODE"), "true"), DirUpload: getenv("LOCAL_UPLOAD_DIR"),
		BaseUpload: getenv("LOCAL_UPLOAD_BASE_URL"), BasePublica: getenv("PHOTO_PUBLIC_BASE_URL"),
		GoogleID: strings.TrimSpace(getenv("GOOGLE_SPREADSHEET_ID"))}
	if c.Porta == "" {
		c.Porta = portaPadrao
	}
	if n, err := strconv.Atoi(c.Porta); err != nil || n < 1 || n > 65535 {
		return configAPI{}, fmt.Errorf("PORT invalida: %q", c.Porta)
	}
	if c.Origens, err = gateway.ParseOrigensCORS(getenv("CORS_ALLOWED_ORIGINS")); err != nil {
		return configAPI{}, fmt.Errorf("CORS_ALLOWED_ORIGINS: %w", err)
	}
	if c.HostsBlob, err = domain.ParseHostsBlob(getenv("ALLOWED_BLOB_HOSTS")); err != nil {
		return configAPI{}, err
	}
	if len(c.HostsBlob) == 0 {
		return configAPI{}, errors.New("ALLOWED_BLOB_HOSTS obrigatorio (ex.: *.blob.upstash.io): sem ele toda foto e recusada")
	}
	c.PorMinuto = gateway.RequisicoesPorMinutoPadrao
	if v := getenv("RATE_LIMIT_PER_MINUTE"); v != "" {
		if c.PorMinuto, err = strconv.ParseFloat(v, 64); err != nil || c.PorMinuto <= 0 {
			return configAPI{}, fmt.Errorf("RATE_LIMIT_PER_MINUTE invalido: %q", v)
		}
	}
	if v := strings.TrimSpace(getenv("TRUSTED_PROXIES")); v != "" {
		c.Proxies = strings.Split(v, ",")
	}
	if c.SegredoCron != "" && len(c.SegredoCron) < gateway.MinSegredoCron {
		return configAPI{}, fmt.Errorf("CRON_SECRET precisa de pelo menos %d bytes", gateway.MinSegredoCron)
	}
	if c.DirUpload == "" {
		c.DirUpload = filepath.Join("tmp", "local-uploads")
	}
	if c.BaseUpload == "" {
		c.BaseUpload = "http://127.0.0.1:" + c.Porta + "/api/v1/local-uploads"
	}
	if b64 := strings.TrimSpace(getenv("GOOGLE_SA_JSON_B64")); b64 != "" || c.GoogleID != "" {
		if b64 == "" || c.GoogleID == "" {
			return configAPI{}, errors.New("GOOGLE_SPREADSHEET_ID e GOOGLE_SA_JSON_B64 vao juntos")
		}
		if c.GoogleCredJSON, err = base64.StdEncoding.DecodeString(b64); err != nil {
			return configAPI{}, errors.New("GOOGLE_SA_JSON_B64 nao e base64 valido")
		}
	}
	return c, nil
}

// montar wires the routes; verificar checks a Google credential (app.VerificarGoogle).
func montar(ctx context.Context, c configAPI, pool *pgxpool.Pool, verificar gateway.VerificarGoogle) (http.Handler, *gateway.Limitador, func(), error) {
	repo := repository.Novo(pool)
	if err := importarGoogleDoAmbiente(ctx, c, repo, verificar); err != nil {
		return nil, nil, nil, err
	}
	jwt, err := gateway.NovoJWT(c.SegredoJWT)
	if err != nil {
		return nil, nil, nil, err
	}
	limitador, err := gateway.NovoLimitador(c.PorMinuto, c.Proxies)
	if err != nil {
		return nil, nil, nil, err
	}
	resolvedor, err := app.NovoResolvedor(c.Comum, repo)
	if err != nil {
		return nil, nil, nil, err
	}
	drenador := drain.Novo(repo, resolvedor, drain.Opcoes{})
	rotas := gateway.Rotas{
		JWT: jwt, Limitador: limitador, Origens: c.Origens, Ping: repo.Ping,
		Capturas:     gateway.NovoCapturaHandler(repo, c.Modo, c.HostsBlob),
		Abas:         gateway.AbasHandler(c.Modo, repo.ListarAbas),
		Config:       gateway.ConfigGoogleHandler(repo, c.SegredoJWT, verificar),
		Drenar:       drenador.RodarAte,
		Mortos:       repo.ListarMortos,
		Reenfileirar: repo.ReenfileirarMortos,
		SegredoCron:  c.SegredoCron,
	}
	if c.Dev {
		rotas.Upload = gateway.UploadLocalHandler(c.DirUpload)
		rotas.TokenDev = gateway.TokenDevHandler(c.SegredoJWT)
		if c.BasePublica != "" {
			local, err := storage.NovoLocal(c.BaseUpload, c.BasePublica, c.HostsBlob)
			if err != nil {
				return nil, nil, nil, err
			}
			rotas.Presign = gateway.PresignHandler(local)
		} else {
			slog.Warn("presign_desligado", "motivo", "defina PHOTO_PUBLIC_BASE_URL (origem https publica desta API)")
		}
	}
	return rotas.Handler(), limitador, func() { _ = resolvedor.Fechar() }, nil
}

// importarGoogleDoAmbiente stores GOOGLE_SPREADSHEET_ID + GOOGLE_SA_JSON_B64
// (checked and encrypted) when the database has no Google config yet, as the
// AIP-CASCADE API does. After that the database row is the source of truth,
// except when it can no longer be decrypted (JWT_SECRET was changed): then the
// environment replaces it, or the worker would postpone every capture forever.
func importarGoogleDoAmbiente(ctx context.Context, c configAPI, repo *repository.Repositorio, verificar gateway.VerificarGoogle) error {
	if c.GoogleID == "" {
		return nil
	}
	atual, err := repo.LerConfigGoogle(ctx)
	if err != nil {
		return err
	}
	if atual.Existe {
		if !atual.Habilitado || !configIlegivel(c.SegredoJWT, atual) {
			slog.Info("google_config_do_banco", "motivo", "GOOGLE_* do ambiente ignorados: o banco ja tem configuracao")
			return nil
		}
		slog.Warn("google_config_ilegivel", "acao", "reimportando GOOGLE_* do ambiente (JWT_SECRET mudou)")
		if err := gravarGoogleDoAmbiente(ctx, c, repo, verificar); err != nil {
			// Do not take the API down: captures keep queuing and an admin can
			// save the config again in the panel.
			slog.Error("google_config_reimportar", "erro", err)
		}
		return nil
	}
	return gravarGoogleDoAmbiente(ctx, c, repo, verificar)
}

// configIlegivel reports whether the stored config was encrypted with another JWT_SECRET.
func configIlegivel(segredo []byte, atual repository.ConfigGoogle) bool {
	_, err := configplanilha.Decifrar(segredo, atual.Cifrado, atual.SpreadsheetID, atual.VersaoChave)
	return errors.Is(err, configplanilha.ErrChaveErrada)
}

func gravarGoogleDoAmbiente(ctx context.Context, c configAPI, repo *repository.Repositorio, verificar gateway.VerificarGoogle) error {
	cfg := configplanilha.Google{SpreadsheetID: c.GoogleID, CredenciaisJSON: string(c.GoogleCredJSON)}
	if err := configplanilha.Validar(cfg); err != nil {
		return err
	}
	vctx, cancel := context.WithTimeout(ctx, timeoutGoogle)
	defer cancel()
	if err := verificar(vctx, cfg); err != nil {
		return fmt.Errorf("verificando a planilha do Google: %w", err)
	}
	cifrado, err := configplanilha.Cifrar(c.SegredoJWT, cfg)
	if err != nil {
		return err
	}
	return repo.SalvarConfigGoogle(ctx, cfg.SpreadsheetID, cifrado, configplanilha.VersaoChave)
}

func run(ctx context.Context, getenv func(string) string) error {
	c, err := lerConfig(getenv)
	if err != nil {
		return err
	}
	pool, err := app.AbrirPool(ctx, c.DatabaseURL, conexoesAPI)
	if err != nil {
		return err
	}
	defer pool.Close()
	handler, limitador, fechar, err := montar(ctx, c, pool, app.VerificarGoogle)
	if err != nil {
		return err
	}
	defer fechar()
	// Every exit path (server error included) stops and joins the cleanup
	// goroutine before the pool and the handler are closed.
	ctx, parar := context.WithCancel(ctx)
	var wg sync.WaitGroup
	defer wg.Wait()
	defer parar()
	wg.Go(func() { limitador.RodarLimpeza(ctx, time.Minute) })

	srv := &http.Server{
		Addr: c.Host + ":" + c.Porta, Handler: handler,
		ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 30 * time.Second,
		WriteTimeout: 60 * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 16 << 10,
	}
	erros := make(chan error, 1)
	go func() {
		slog.Info("api_no_ar", "endereco", srv.Addr, "modo_planilha", c.Modo, "dev", c.Dev)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			erros <- err
		}
	}()
	select {
	case err := <-erros:
		return err
	case <-ctx.Done():
	}
	dctx, cancel := context.WithTimeout(context.Background(), tempoDesligar)
	defer cancel()
	return srv.Shutdown(dctx)
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, os.Getenv); err != nil {
		slog.Error("api", "erro", err)
		os.Exit(1)
	}
}

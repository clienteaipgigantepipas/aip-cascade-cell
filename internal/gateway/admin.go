package gateway

import (
	"context"
	"crypto/subtle"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"aipcell/captura/internal/configplanilha"
	"aipcell/captura/internal/domain"
	"aipcell/captura/internal/drain"
	"aipcell/captura/internal/repository"
	"aipcell/captura/internal/sheets"
)

const (
	maxCorpoConfig = 64 << 10
	timeoutDreno   = 25 * time.Second
	maxDreno       = 50
	// MinSegredoCron is the minimum CRON_SECRET size.
	MinSegredoCron = 32
)

// FuncDrenar runs one bounded drain pass (drain.Drenador.RodarAte).
type FuncDrenar func(ctx context.Context, max int) (drain.Resultado, error)

// exigirSegredoCron protects internal routes with "Authorization: Bearer <CRON_SECRET>",
// compared in constant time. Without a configured secret the route is 503.
func exigirSegredoCron(segredo string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if len(segredo) < MinSegredoCron {
			escreverProblema(w, http.StatusServiceUnavailable, probIndisponivel, "CRON_SECRET nao configurado")
			return
		}
		token, motivo := extrairBearer(r)
		if motivo != "" || subtle.ConstantTimeCompare([]byte(token), []byte(segredo)) != 1 {
			escreverProblema(w, http.StatusUnauthorized, probTokenInvalido, "segredo do cron invalido")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// DrenoHandler runs a drain pass (up to 50 events, 25 s) and reports the counts.
// It is the reliable trigger besides the worker loop: a cron hitting it every
// few minutes keeps the spreadsheet in sync even without a running worker.
func DrenoHandler(drenar FuncDrenar) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), timeoutDreno)
		defer cancel()
		res, err := drenar(ctx, maxDreno)
		if err != nil {
			slog.Error("dreno_http", "erro", err)
			escreverProblema(w, http.StatusServiceUnavailable, probIndisponivel, "nao foi possivel drenar agora")
			return
		}
		escreverJSON(w, http.StatusOK, res)
	})
}

// MortosHandler lists DEAD events.
func MortosHandler(listar func(ctx context.Context, limite int) ([]repository.EventoMorto, error)) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mortos, err := listar(r.Context(), 100)
		if err != nil {
			escreverProblema(w, http.StatusInternalServerError, probInterno, "listando eventos mortos")
			return
		}
		escreverJSON(w, http.StatusOK, map[string]any{"eventos": mortos})
	})
}

// AbasHandler lists the catalog tabs of the current mode with the catalog data
// the PWA needs to render the category picker.
func AbasHandler(modo string, listar func(ctx context.Context, modo string) ([]repository.Aba, error)) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		abas, err := listar(r.Context(), modo)
		if err != nil {
			escreverProblema(w, http.StatusInternalServerError, probInterno, "listando abas")
			return
		}
		type item struct {
			repository.Aba
			Tipo          domain.Tipo `json:"tipo"`
			Subcategorias []string    `json:"subcategorias"`
		}
		out := make([]item, 0, len(abas))
		for _, a := range abas {
			c, ok := domain.CategoriaPorSlug(a.Categoria)
			if !ok {
				continue
			}
			out = append(out, item{Aba: a, Tipo: c.Tipo, Subcategorias: append([]string{}, c.Subcategorias...)})
		}
		cat := domain.CatalogoPadrao()
		escreverJSON(w, http.StatusOK, map[string]any{
			"modo": modo, "abas": out, "servicos_os": cat.ServicosOS, "estados_produto": cat.EstadosProduto,
		})
	})
}

// RepoConfig stores the Google config.
type RepoConfig interface {
	LerConfigGoogle(ctx context.Context) (repository.ConfigGoogle, error)
	SalvarConfigGoogle(ctx context.Context, spreadsheetID string, cifrado []byte, versao int) error
	DesativarConfigGoogle(ctx context.Context) error
}

// VerificarGoogle opens the spreadsheet and prepares the 7 tabs (production:
// sheets.NovaGoogle + sheets.PrepararTodas). Tests replace it.
type VerificarGoogle func(ctx context.Context, c configplanilha.Google) error

type pedidoConfig struct {
	SpreadsheetID      string `json:"spreadsheet_id"`
	ServiceAccountJSON string `json:"service_account_json"`
}

// ConfigGoogleHandler serves GET/PUT/DELETE /api/v1/google-spreadsheet-config
// (admin). The credential is checked against Google, encrypted and stored;
// it is never returned.
func ConfigGoogleHandler(repo RepoConfig, segredo []byte, verificar VerificarGoogle) http.Handler {
	segredo = append([]byte(nil), segredo...)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			c, err := repo.LerConfigGoogle(r.Context())
			if err != nil {
				escreverProblema(w, http.StatusInternalServerError, probInterno, "lendo a configuracao")
				return
			}
			resp := map[string]any{"habilitado": c.Existe && c.Habilitado}
			if c.Existe {
				resp["spreadsheet_id"] = c.SpreadsheetID
				resp["atualizado_em"] = c.AtualizadoEm
			}
			escreverJSON(w, http.StatusOK, resp)
		case http.MethodPut:
			corpo, ok := lerCorpoJSON(w, r, maxCorpoConfig)
			if !ok {
				return
			}
			var p pedidoConfig
			if err := decodificarEstrito(corpo, &p); err != nil {
				escreverProblema(w, http.StatusBadRequest, probConfigInvalida, "use spreadsheet_id e service_account_json")
				return
			}
			cfg := configplanilha.Google{SpreadsheetID: strings.TrimSpace(p.SpreadsheetID), CredenciaisJSON: p.ServiceAccountJSON}
			if err := configplanilha.Validar(cfg); err != nil {
				escreverProblema(w, http.StatusBadRequest, probConfigInvalida, err.Error())
				return
			}
			ctx, cancel := context.WithTimeout(r.Context(), 45*time.Second)
			defer cancel()
			if err := verificar(ctx, cfg); err != nil {
				slog.Warn("config_google_recusada", "erro", err)
				detalhe := "nao foi possivel abrir e preparar a planilha: compartilhe-a como Editor com o client_email da service account"
				if errors.Is(err, sheets.ErrCabecalho) {
					detalhe = "a planilha tem uma aba com cabecalho diferente do esperado: " + err.Error()
				}
				escreverProblema(w, http.StatusBadRequest, probGoogleInacessivel, detalhe)
				return
			}
			cifrado, err := configplanilha.Cifrar(segredo, cfg)
			if err != nil {
				escreverProblema(w, http.StatusInternalServerError, probInterno, "cifrando a configuracao")
				return
			}
			if err := repo.SalvarConfigGoogle(r.Context(), cfg.SpreadsheetID, cifrado, configplanilha.VersaoChave); err != nil {
				escreverProblema(w, http.StatusInternalServerError, probInterno, "salvando a configuracao")
				return
			}
			escreverJSON(w, http.StatusOK, map[string]any{"habilitado": true, "spreadsheet_id": cfg.SpreadsheetID})
		case http.MethodDelete:
			if err := repo.DesativarConfigGoogle(r.Context()); err != nil {
				escreverProblema(w, http.StatusInternalServerError, probInterno, "desativando a configuracao")
				return
			}
			w.WriteHeader(http.StatusNoContent)
		default:
			w.Header().Set("Allow", "GET, PUT, DELETE")
			escreverProblema(w, http.StatusMethodNotAllowed, probPayloadInvalido, "metodo nao permitido")
		}
	})
}

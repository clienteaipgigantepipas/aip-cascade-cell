package gateway

import (
	"context"
	"net/http"
	"time"

	"aipcell/captura/internal/repository"
)

// Rotas wires every route. A nil handler leaves its route out.
type Rotas struct {
	JWT       *JWT
	Limitador *Limitador
	Origens   []string

	Ping     func(ctx context.Context) error
	Capturas *CapturaHandler
	Abas     http.Handler
	Presign  http.Handler // development storage (production uses the PWA /api/upload)
	Upload   http.Handler // PUT /api/v1/local-uploads/, GET /captures/ (development)
	TokenDev http.Handler // /api/v1/dev/token (DEV_MODE)
	Config   http.Handler // Google Sheets config (admin)

	Drenar       FuncDrenar
	Mortos       func(ctx context.Context, limite int) ([]repository.EventoMorto, error)
	Reenfileirar func(ctx context.Context) (int, error)
	SegredoCron  string
}

// Handler builds the mux: CORS outside, then the rate limit, then the routes.
func (rt Rotas) Handler() http.Handler {
	mux := http.NewServeMux()
	todos := []string{PapelOperador, PapelTecnico, PapelAdmin}

	mux.HandleFunc("GET /health/live", func(w http.ResponseWriter, _ *http.Request) {
		escreverJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		if rt.Ping == nil || rt.Ping(ctx) != nil {
			escreverProblema(w, http.StatusServiceUnavailable, probIndisponivel, "banco de dados inacessivel")
			return
		}
		escreverJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})

	if rt.Capturas != nil {
		// Each check is per type inside Criar (OS also allows the technician).
		criar := rt.JWT.Exigir(http.HandlerFunc(rt.Capturas.Criar), todos...)
		mux.Handle("POST /api/v1/capturas", criar)
		mux.Handle("POST /captura", criar) // spec alias
		mux.Handle("GET /api/v1/capturas", rt.JWT.Exigir(http.HandlerFunc(rt.Capturas.Listar), todos...))
		mux.Handle("GET /api/v1/capturas/existentes", rt.JWT.Exigir(http.HandlerFunc(rt.Capturas.Existentes), todos...))
	}
	if rt.Abas != nil {
		mux.Handle("GET /api/v1/abas", rt.JWT.Exigir(rt.Abas, todos...))
	}
	if rt.Presign != nil {
		p := rt.JWT.Exigir(rt.Presign, todos...)
		mux.Handle("POST /api/v1/presign", p)
		mux.Handle("POST /presign", p)
	}
	if rt.Upload != nil {
		mux.Handle("/api/v1/local-uploads/", rt.Upload)
		mux.Handle("GET /captures/", rt.Upload)
	}
	if rt.TokenDev != nil {
		mux.Handle("GET /api/v1/dev/token", rt.TokenDev)
	}
	if rt.Config != nil {
		c := rt.JWT.Exigir(rt.Config, PapelAdmin)
		mux.Handle("GET /api/v1/google-spreadsheet-config", c)
		mux.Handle("PUT /api/v1/google-spreadsheet-config", c)
		mux.Handle("DELETE /api/v1/google-spreadsheet-config", c)
	}
	if rt.Drenar != nil {
		d := DrenoHandler(rt.Drenar)
		mux.Handle("POST /api/v1/drain/kick", rt.JWT.Exigir(d, PapelAdmin))
		mux.Handle("POST /api/internal/drain", exigirSegredoCron(rt.SegredoCron, d))
		// Vercel Cron calls with GET and the same Bearer CRON_SECRET.
		mux.Handle("GET /api/internal/drain", exigirSegredoCron(rt.SegredoCron, d))
	}
	if rt.Mortos != nil {
		mux.Handle("GET /api/internal/dead-events", exigirSegredoCron(rt.SegredoCron, MortosHandler(rt.Mortos)))
	}
	if rt.Reenfileirar != nil {
		mux.Handle("POST /api/internal/dead-events/requeue", exigirSegredoCron(rt.SegredoCron,
			http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				n, err := rt.Reenfileirar(r.Context())
				if err != nil {
					escreverProblema(w, http.StatusInternalServerError, probInterno, "reenfileirando")
					return
				}
				escreverJSON(w, http.StatusOK, map[string]int{"reenfileirados": n})
			})))
	}

	var h http.Handler = mux
	if rt.Limitador != nil {
		h = rt.Limitador.Middleware(h)
	}
	return cabecalhosSeguros(middlewareCORS(rt.Origens, h))
}

func cabecalhosSeguros(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Cache-Control", "no-store")
		next.ServeHTTP(w, r)
	})
}

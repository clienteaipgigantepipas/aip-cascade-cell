package drain

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"aipcell/captura/internal/configplanilha"
	"aipcell/captura/internal/domain"
	"aipcell/captura/internal/repository"
	"aipcell/captura/internal/sheets"
)

// Modes of spreadsheet.
const (
	ModoLocal  = "local"
	ModoGoogle = "google"
)

// ErrGoogleDesligado means SPREADSHEET_MODE=google but no enabled config is stored.
var ErrGoogleDesligado = errors.New("Google Sheets nao esta configurado")

// FonteConfig reads the stored Google config.
type FonteConfig interface {
	LerConfigGoogle(ctx context.Context) (repository.ConfigGoogle, error)
}

// FabricaGoogle opens a Google spreadsheet (sheets.NovaGoogle in production).
type FabricaGoogle func(ctx context.Context, spreadsheetID string, credenciais []byte) (sheets.Planilha, error)

// Resolvedor gives the drainer the spreadsheet of the configured mode. In
// Google mode it re-reads the config row on every call (one cheap query) and
// rebuilds the client only when updated_at changed, so a new credential saved
// by the admin is picked up without LISTEN (which a transaction pooler drops).
type Resolvedor struct {
	modo       string
	local      sheets.Planilha
	fonte      FonteConfig
	segredo    []byte
	novaGoogle FabricaGoogle

	mu             sync.Mutex
	google         sheets.Planilha
	versao         time.Time
	localPreparada bool
}

// NovoResolvedor checks the mode. local may be nil in Google mode.
func NovoResolvedor(modo string, local sheets.Planilha, fonte FonteConfig, segredo []byte, fabrica FabricaGoogle) (*Resolvedor, error) {
	switch modo {
	case ModoLocal:
		if local == nil {
			return nil, errors.New("modo local sem planilha local")
		}
	case ModoGoogle:
		if fonte == nil || fabrica == nil {
			return nil, errors.New("modo google sem fonte de configuracao")
		}
	default:
		return nil, fmt.Errorf("SPREADSHEET_MODE deve ser local ou google, veio %q", modo)
	}
	return &Resolvedor{modo: modo, local: local, fonte: fonte, segredo: segredo, novaGoogle: fabrica}, nil
}

// Modo is the configured mode.
func (r *Resolvedor) Modo() string { return r.modo }

// Planilha implements FontePlanilha. The first call (and each Google config
// change) creates the missing tabs and headers; the drainer holds the write
// lease while calling it.
func (r *Resolvedor) Planilha(ctx context.Context) (sheets.Planilha, error) {
	if r.modo == ModoLocal {
		r.mu.Lock()
		defer r.mu.Unlock()
		if !r.localPreparada {
			if err := sheets.PrepararTodas(ctx, r.local, AbasDoCatalogo()); err != nil {
				return nil, fmt.Errorf("preparando a planilha local: %w", err)
			}
			r.localPreparada = true
		}
		return r.local, nil
	}
	cfg, err := r.fonte.LerConfigGoogle(ctx)
	if err != nil {
		return nil, err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if !cfg.Existe || !cfg.Habilitado {
		r.trocar(nil, time.Time{})
		return nil, ErrGoogleDesligado
	}
	if r.google != nil && cfg.AtualizadoEm.Equal(r.versao) {
		return r.google, nil
	}
	dec, err := configplanilha.Decifrar(r.segredo, cfg.Cifrado, cfg.SpreadsheetID, cfg.VersaoChave)
	if err != nil {
		return nil, err
	}
	p, err := r.novaGoogle(ctx, dec.SpreadsheetID, []byte(dec.CredenciaisJSON))
	if err != nil {
		return nil, fmt.Errorf("abrindo o Google Sheets: %w", err)
	}
	if err := sheets.PrepararTodas(ctx, p, AbasDoCatalogo()); err != nil {
		_ = p.Fechar()
		return nil, fmt.Errorf("preparando as abas do Google Sheets: %w", err)
	}
	r.trocar(p, cfg.AtualizadoEm)
	return p, nil
}

func (r *Resolvedor) trocar(p sheets.Planilha, versao time.Time) {
	if r.google != nil && r.google != p {
		_ = r.google.Fechar()
	}
	r.google, r.versao = p, versao
}

// Fechar closes the Google client.
func (r *Resolvedor) Fechar() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.trocar(nil, time.Time{})
	return nil
}

// AbasDoCatalogo lists the 7 category tabs in order.
func AbasDoCatalogo() []string {
	cats := domain.Categorias()
	abas := make([]string, len(cats))
	for i, c := range cats {
		abas[i] = c.Aba
	}
	return abas
}

// Package drain moves captures from the outbox to the spreadsheet. It is the
// AIP-CASCADE drain without the session lock: the claim (SKIP LOCKED + lease)
// gives each event to one worker, and the write lease in sheet_write_leases
// serializes "read tab, find next row, write" across workers and the API.
package drain

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"

	"aipcell/captura/internal/domain"
	"aipcell/captura/internal/repository"
	"aipcell/captura/internal/sheets"
)

// Repo is the part of the repository the drainer uses.
type Repo interface {
	Reivindicar(ctx context.Context, limite int, lease time.Duration) ([]repository.Evento, error)
	Liberar(ctx context.Context, e repository.Evento, atraso time.Duration) error
	MarcarFalha(ctx context.Context, e repository.Evento, causa string, permanente bool) (bool, error)
	MarcarProcessado(ctx context.Context, e repository.Evento, alvo repository.AlvoAuditoria) error
	AdquirirEscrita(ctx context.Context, modo, dono string, duracao time.Duration) (bool, error)
	LiberarEscrita(ctx context.Context, modo, dono string) error
}

// FontePlanilha gives the spreadsheet of the configured mode. Planilha is
// called with the write lease held, so preparing tabs never races a write.
type FontePlanilha interface {
	Modo() string
	Planilha(ctx context.Context) (sheets.Planilha, error)
}

// Opcoes tunes the drainer; zero values take the defaults.
type Opcoes struct {
	Lote          int           // events per claim (10)
	LeaseEvento   time.Duration // claim lease (5 min, as in AIP-CASCADE)
	LeaseEscrita  time.Duration // spreadsheet write lease, renewed per event (2 min)
	AtrasoOcupado time.Duration // retry delay when the write lease is busy (2 s)
	AtrasoFora    time.Duration // retry delay when the spreadsheet is unavailable (30 s)
	Dono          string        // lease owner id (random UUID)
	Log           *slog.Logger
}

// Drenador drains the outbox.
type Drenador struct {
	repo  Repo
	fonte FontePlanilha
	op    Opcoes
}

// Novo builds a drainer.
func Novo(repo Repo, fonte FontePlanilha, op Opcoes) *Drenador {
	if op.Lote <= 0 {
		op.Lote = 10
	}
	if op.LeaseEvento <= 0 {
		op.LeaseEvento = 5 * time.Minute
	}
	if op.LeaseEscrita <= 0 {
		op.LeaseEscrita = 2 * time.Minute
	}
	if op.AtrasoOcupado <= 0 {
		op.AtrasoOcupado = 2 * time.Second
	}
	if op.AtrasoFora <= 0 {
		op.AtrasoFora = 30 * time.Second
	}
	if op.Dono == "" {
		op.Dono = uuid.NewString()
	}
	if op.Log == nil {
		op.Log = slog.Default()
	}
	return &Drenador{repo: repo, fonte: fonte, op: op}
}

// Resultado counts what a run did.
type Resultado struct {
	Processados int `json:"processados"`
	JaExistiam  int `json:"ja_existiam"` // found by the 1st photo in column H, not appended again
	Falhas      int `json:"falhas"`
	Mortos      int `json:"mortos"`
	Adiados     int `json:"adiados"` // write lease busy or spreadsheet unavailable: back to the queue, no attempt counted
}

func (r *Resultado) somar(o Resultado) {
	r.Processados += o.Processados
	r.JaExistiam += o.JaExistiam
	r.Falhas += o.Falhas
	r.Mortos += o.Mortos
	r.Adiados += o.Adiados
}

// Total is the number of events settled one way or another.
func (r Resultado) Total() int { return r.Processados + r.JaExistiam + r.Falhas + r.Adiados }

// RodarAte drains batches until the queue is empty, ctx ends, or about max
// events were handled (max <= 0 means no limit). A batch that only got
// postponed stops the loop: another process holds the write lease.
func (d *Drenador) RodarAte(ctx context.Context, max int) (Resultado, error) {
	var total Resultado
	for ctx.Err() == nil {
		r, err := d.RodarUmaVez(ctx)
		total.somar(r)
		if err != nil {
			return total, err
		}
		if r.Total() == 0 || r.Adiados == r.Total() || (max > 0 && total.Total() >= max) {
			break
		}
	}
	return total, nil
}

// errPermanente marks a failure retrying cannot fix (the event goes DEAD now).
type errPermanente struct{ error }

func permanente(format string, a ...any) error { return errPermanente{fmt.Errorf(format, a...)} }

// RodarUmaVez claims one batch and settles every event of it.
func (d *Drenador) RodarUmaVez(ctx context.Context) (Resultado, error) {
	var res Resultado
	eventos, err := d.repo.Reivindicar(ctx, d.op.Lote, d.op.LeaseEvento)
	if err != nil {
		return res, err
	}
	if len(eventos) == 0 {
		return res, nil
	}

	modo := d.fonte.Modo()
	ok, err := d.repo.AdquirirEscrita(ctx, modo, d.op.Dono, d.op.LeaseEscrita)
	if err != nil || !ok {
		for _, e := range eventos {
			d.adiar(ctx, &res, e, d.op.AtrasoOcupado)
		}
		return res, err
	}
	defer func() {
		// Released with a fresh context: the run's ctx may already be cancelled.
		liberar, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		if err := d.repo.LiberarEscrita(liberar, modo, d.op.Dono); err != nil {
			d.op.Log.Warn("liberar_lease_escrita", "erro", err)
		}
	}()

	// Google down, or not configured yet: not the capture's fault, so the
	// events wait without spending attempts (they would be DEAD in ~4 min).
	planilha, err := d.fonte.Planilha(ctx)
	if err != nil {
		d.op.Log.Warn("planilha_indisponivel", "modo", modo, "erro", err)
		for _, e := range eventos {
			d.adiar(ctx, &res, e, d.op.AtrasoFora)
		}
		return res, nil
	}

	// One full read per tab per batch (microbatch): later events of the same
	// tab reuse it, updated in memory after each write. Safe because the write
	// lease is held and EscreverLinha re-checks the target row is empty; any
	// error drops the cached tab so the next event reads it fresh.
	abas := map[string][][]string{}
	for i, e := range eventos {
		if ctx.Err() != nil {
			for _, resto := range eventos[i:] {
				d.adiar(context.WithoutCancel(ctx), &res, resto, d.op.AtrasoOcupado)
			}
			break
		}
		// Renew before each event so a long batch never outlives the write lease.
		if ok, err := d.repo.AdquirirEscrita(ctx, modo, d.op.Dono, d.op.LeaseEscrita); err != nil || !ok {
			for _, resto := range eventos[i:] {
				d.adiar(ctx, &res, resto, d.op.AtrasoOcupado)
			}
			break
		}
		jaExistia, err := d.processar(ctx, modo, planilha, e, abas)
		if err != nil {
			delete(abas, e.Aba)
		}
		switch {
		case err == nil && jaExistia:
			res.JaExistiam++
		case err == nil:
			res.Processados++
		case errors.Is(err, repository.ErrLeasePerdido):
			d.op.Log.Warn("evento_com_lease_perdido", "evento", e.ID)
		default:
			d.falhar(ctx, &res, e, err)
		}
	}
	return res, nil
}

func (d *Drenador) processar(ctx context.Context, modo string, p sheets.Planilha, e repository.Evento, abas map[string][][]string) (bool, error) {
	var c domain.Captura
	if err := json.Unmarshal(e.Payload, &c); err != nil {
		return false, permanente("payload da captura ilegivel: %v", err)
	}
	layout, err := sheets.LayoutPara(c.Tipo)
	if err != nil {
		return false, errPermanente{err}
	}
	if c.Aba() != e.Aba {
		return false, permanente("aba do evento %q difere da categoria %q", e.Aba, c.Categoria)
	}
	valores, lida := abas[e.Aba]
	if !lida {
		var err error
		if valores, err = p.LerTudo(ctx, e.Aba, layout.Largura()); err != nil {
			return false, err
		}
		abas[e.Aba] = valores
	}
	if linha, achou := sheets.AcharFoto1(valores, c.FotoPrincipal()); achou {
		return true, d.repo.MarcarProcessado(ctx, e, repository.AlvoAuditoria{
			Modo: modo, Aba: e.Aba, Linha: linha, Valores: valores[linha-1], JaExistia: true,
		})
	}
	linha, avisos := sheets.ProximaLinha(valores, layout.Largura())
	for _, a := range avisos {
		d.op.Log.Warn("planilha_aviso", "aba", e.Aba, "linha", a.Linha, "tipo", a.Tipo)
	}
	dados, err := sheets.LinhaDaCaptura(c, e.CapturadoEm)
	if err != nil {
		return false, errPermanente{err}
	}
	if err := p.EscreverLinha(ctx, e.Aba, linha, dados); err != nil {
		return false, err
	}
	abas[e.Aba] = comLinha(valores, linha, dados)
	if err := d.repo.MarcarProcessado(ctx, e, repository.AlvoAuditoria{
		Modo: modo, Aba: e.Aba, Linha: linha, Valores: dados,
	}); err != nil {
		// The row is written. If this commit is lost the lease expires, the
		// event comes back and AcharFoto1 finds the row: no duplicate.
		return false, err
	}
	d.op.Log.Info("captura_na_planilha", "evento", e.ID, "aba", e.Aba, "linha", linha)
	return false, nil
}

func (d *Drenador) falhar(ctx context.Context, res *Resultado, e repository.Evento, causa error) {
	var p errPermanente
	ehPermanente := errors.As(causa, &p)
	morto, err := d.repo.MarcarFalha(ctx, e, causa.Error(), ehPermanente)
	if err != nil {
		d.op.Log.Error("marcar_falha", "evento", e.ID, "erro", err, "causa", causa)
		return
	}
	res.Falhas++
	if morto {
		res.Mortos++
		d.op.Log.Error("captura_dead", "evento", e.ID, "captura", e.CapturaID, "causa", causa)
		return
	}
	d.op.Log.Warn("captura_falhou", "evento", e.ID, "tentativa", e.Tentativas+1, "causa", causa)
}

func (d *Drenador) adiar(ctx context.Context, res *Resultado, e repository.Evento, atraso time.Duration) {
	if err := d.repo.Liberar(ctx, e, atraso); err != nil {
		d.op.Log.Warn("liberar_evento", "evento", e.ID, "erro", err)
		return
	}
	res.Adiados++
}

// comLinha returns the tab values with row `linha` (1-based) set to dados,
// growing the slice with empty rows when needed.
func comLinha(valores [][]string, linha int, dados []string) [][]string {
	for len(valores) < linha {
		valores = append(valores, nil)
	}
	valores[linha-1] = append([]string(nil), dados...)
	return valores
}

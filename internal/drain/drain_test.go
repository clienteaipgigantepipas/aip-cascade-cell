package drain

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"sync"
	"testing"
	"time"

	"aipcell/captura/internal/domain"
	"aipcell/captura/internal/repository"
	"aipcell/captura/internal/sheets"
)

// ---- fakes ----

type repoFake struct {
	mu                 sync.Mutex
	eventos            []repository.Evento
	liberados          []string
	falhas             map[string]bool // id -> permanente
	processados        map[string]repository.AlvoAuditoria
	escritaLivre       bool
	errReivindicar     error
	errProcessado      error
	morreNaFalha       bool
	renovacoes         int
	negarRenovacaoApos int // 0 = never
}

func novoRepoFake(eventos ...repository.Evento) *repoFake {
	return &repoFake{eventos: eventos, falhas: map[string]bool{}, processados: map[string]repository.AlvoAuditoria{}, escritaLivre: true}
}

func (r *repoFake) Reivindicar(context.Context, int, time.Duration) ([]repository.Evento, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.errReivindicar != nil {
		return nil, r.errReivindicar
	}
	ev := r.eventos
	r.eventos = nil
	return ev, nil
}
func (r *repoFake) Liberar(_ context.Context, e repository.Evento, _ time.Duration) error {
	r.liberados = append(r.liberados, e.ID)
	return nil
}
func (r *repoFake) MarcarFalha(_ context.Context, e repository.Evento, _ string, p bool) (bool, error) {
	r.falhas[e.ID] = p
	return p || r.morreNaFalha, nil
}
func (r *repoFake) MarcarProcessado(_ context.Context, e repository.Evento, a repository.AlvoAuditoria) error {
	if r.errProcessado != nil {
		return r.errProcessado
	}
	r.processados[e.ID] = a
	return nil
}
func (r *repoFake) AdquirirEscrita(context.Context, string, string, time.Duration) (bool, error) {
	r.renovacoes++
	if r.negarRenovacaoApos > 0 && r.renovacoes > r.negarRenovacaoApos {
		return false, nil
	}
	return r.escritaLivre, nil
}
func (r *repoFake) LiberarEscrita(context.Context, string, string) error { return nil }

type planilhaFake struct {
	abas        map[string][][]string
	errLer      error
	errEscrever error
	escritas    int
	leituras    int
}

func (p *planilhaFake) LerTudo(_ context.Context, aba string, _ int) ([][]string, error) {
	p.leituras++
	if p.errLer != nil {
		return nil, p.errLer
	}
	return p.abas[aba], nil
}
func (p *planilhaFake) EscreverLinha(_ context.Context, aba string, linha int, v []string) error {
	if p.errEscrever != nil {
		return p.errEscrever
	}
	p.escritas++
	for len(p.abas[aba]) < linha {
		p.abas[aba] = append(p.abas[aba], nil)
	}
	p.abas[aba][linha-1] = v
	return nil
}
func (p *planilhaFake) PrepararAba(context.Context, string, sheets.Layout) error { return nil }
func (p *planilhaFake) Fechar() error                                            { return nil }

type fonteFake struct {
	p   sheets.Planilha
	err error
}

func (f fonteFake) Modo() string { return "google" }

func (f fonteFake) Planilha(context.Context) (sheets.Planilha, error) { return f.p, f.err }

// ---- helpers ----

const abaFones = "Fones de Ouvido"

func ptr(n int64) *int64 { return &n }

func evento(id, foto string) repository.Evento {
	c := domain.Captura{
		RequestID: "3f1c2b8e-1a2b-4c3d-8e9f-0a1b2c3d4e5f", Categoria: "fones", Tipo: domain.TipoProduto,
		SKU: "FON-" + id, Nome: "Fone " + id, Locacao: "Prateleira A2 (Fones)", PrecoCentavos: ptr(3990),
		Quantidade: ptr(1), Estado: "NOVO", Fotos: []string{foto},
	}
	payload, _ := json.Marshal(c)
	return repository.Evento{ID: id, CapturaID: "c-" + id, Aba: abaFones, Payload: payload, CapturadoEm: time.Now(), Lease: time.Now()}
}

func silencioso() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

func drenador(r Repo, p sheets.Planilha) *Drenador {
	return Novo(r, fonteFake{p: p}, Opcoes{Log: silencioso()})
}

func planilhaComCabecalho() *planilhaFake {
	l, _ := sheets.LayoutDaAba(abaFones)
	return &planilhaFake{abas: map[string][][]string{abaFones: {l.Titulos}}}
}

// ---- tests ----

func TestRodarUmaVez_EscreveNaProximaLinhaEAudita(t *testing.T) {
	// Arrange
	p := planilhaComCabecalho()
	p.abas[abaFones] = append(p.abas[abaFones], []string{"OUTRO"})
	r := novoRepoFake(evento("1", "https://f/captures/1.jpg"), evento("2", "https://f/captures/2.jpg"))
	// Act
	res, err := drenador(r, p).RodarUmaVez(context.Background())
	// Assert
	if err != nil || res.Processados != 2 || res.Falhas != 0 {
		t.Fatalf("%+v %v", res, err)
	}
	if r.processados["1"].Linha != 3 || r.processados["2"].Linha != 4 {
		t.Errorf("linhas: %d %d", r.processados["1"].Linha, r.processados["2"].Linha)
	}
	if got := p.abas[abaFones][2][sheets.ColFoto1]; got != "https://f/captures/1.jpg" {
		t.Errorf("coluna H = %q", got)
	}
	if r.processados["1"].Modo != "google" || len(r.processados["1"].Valores) != 14 {
		t.Errorf("auditoria = %+v", r.processados["1"])
	}
}

func TestRodarUmaVez_LeAAbaUmaVezPorLote(t *testing.T) {
	// Arrange: 3 events of the same tab, the 3rd repeats the 1st photo
	p := planilhaComCabecalho()
	r := novoRepoFake(evento("1", "https://f/captures/1.jpg"), evento("2", "https://f/captures/2.jpg"), evento("3", "https://f/captures/1.jpg"))
	// Act
	res, err := drenador(r, p).RodarUmaVez(context.Background())
	// Assert
	if err != nil || res.Processados != 2 || res.JaExistiam != 1 {
		t.Fatalf("%+v %v", res, err)
	}
	if p.leituras != 1 || p.escritas != 2 {
		t.Errorf("leituras=%d escritas=%d", p.leituras, p.escritas)
	}
	if r.processados["2"].Linha != 3 || r.processados["3"].Linha != 2 {
		t.Errorf("linhas: %d %d", r.processados["2"].Linha, r.processados["3"].Linha)
	}
}

func TestRodarUmaVez_FalhaDeEscritaReleAAba(t *testing.T) {
	// Arrange
	p := planilhaComCabecalho()
	p.errEscrever = errors.New("linha ocupada")
	r := novoRepoFake(evento("1", "https://f/captures/1.jpg"), evento("2", "https://f/captures/2.jpg"))
	// Act
	res, _ := drenador(r, p).RodarUmaVez(context.Background())
	// Assert
	if res.Falhas != 2 || p.leituras != 2 {
		t.Errorf("%+v leituras=%d", res, p.leituras)
	}
}

func TestRodarUmaVez_Foto1JaNaPlanilhaNaoEscreveDeNovo(t *testing.T) {
	// Arrange
	p := planilhaComCabecalho()
	linha := make([]string, 14)
	linha[sheets.ColFoto1] = "https://f/captures/1.jpg"
	p.abas[abaFones] = append(p.abas[abaFones], linha)
	r := novoRepoFake(evento("1", "https://f/captures/1.jpg"))
	// Act
	res, err := drenador(r, p).RodarUmaVez(context.Background())
	// Assert
	if err != nil || res.JaExistiam != 1 || p.escritas != 0 {
		t.Fatalf("%+v %v escritas=%d", res, err, p.escritas)
	}
	if a := r.processados["1"]; !a.JaExistia || a.Linha != 2 {
		t.Errorf("auditoria = %+v", a)
	}
}

func TestRodarUmaVez_LeaseDeEscritaOcupadoAdiaSemContarFalha(t *testing.T) {
	// Arrange
	r := novoRepoFake(evento("1", "https://f/captures/1.jpg"), evento("2", "https://f/captures/2.jpg"))
	r.escritaLivre = false
	// Act
	res, err := drenador(r, planilhaComCabecalho()).RodarUmaVez(context.Background())
	// Assert
	if err != nil || res.Adiados != 2 || len(r.liberados) != 2 || len(r.falhas) != 0 {
		t.Errorf("%+v %v liberados=%v falhas=%v", res, err, r.liberados, r.falhas)
	}
}

func TestRodarUmaVez_LeasePerdidoNoMeioDoLoteAdiaORestante(t *testing.T) {
	// Arrange: a 1a aquisicao e a 1a renovacao passam, a 2a renovacao falha
	r := novoRepoFake(evento("1", "https://f/captures/1.jpg"), evento("2", "https://f/captures/2.jpg"))
	r.negarRenovacaoApos = 2
	p := planilhaComCabecalho()
	// Act
	res, _ := drenador(r, p).RodarUmaVez(context.Background())
	// Assert
	if res.Processados != 1 || res.Adiados != 1 || p.escritas != 1 {
		t.Errorf("%+v escritas=%d", res, p.escritas)
	}
}

func TestRodarUmaVez_ErrosTransitoriosEPermanentes(t *testing.T) {
	ruim := evento("ruim", "https://f/captures/r.jpg")
	ruim.Payload = []byte(`{nao json`)
	outraAba := evento("aba", "https://f/captures/a.jpg")
	outraAba.Aba = "Capas & Proteção"
	semTipo := evento("tipo", "https://f/captures/t.jpg")
	semTipo.Payload = []byte(`{"categoria":"fones","tipo":"X","fotos":["https://f/captures/t.jpg"]}`)
	casos := []struct {
		nome       string
		ev         repository.Evento
		p          *planilhaFake
		permanente bool
	}{
		{"payload ilegivel", ruim, planilhaComCabecalho(), true},
		{"aba diferente da categoria", outraAba, planilhaComCabecalho(), true},
		{"tipo sem layout", semTipo, planilhaComCabecalho(), true},
		{"leitura falhou", evento("ler", "https://f/captures/l.jpg"), &planilhaFake{errLer: errors.New("timeout")}, false},
		{"escrita falhou", evento("esc", "https://f/captures/e.jpg"),
			&planilhaFake{abas: map[string][][]string{abaFones: {{"cab"}}}, errEscrever: sheets.ErrLinhaOcupada}, false},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			// Arrange
			r := novoRepoFake(c.ev)
			// Act
			res, err := drenador(r, c.p).RodarUmaVez(context.Background())
			// Assert
			perm, falhou := r.falhas[c.ev.ID]
			if err != nil || !falhou || perm != c.permanente || res.Falhas != 1 {
				t.Errorf("res=%+v err=%v falhou=%v permanente=%v", res, err, falhou, perm)
			}
		})
	}
}

func TestRodarUmaVez_PlanilhaIndisponivelAdiaSemGastarTentativa(t *testing.T) {
	// Arrange
	r := novoRepoFake(evento("1", "https://f/captures/1.jpg"), evento("2", "https://f/captures/2.jpg"))
	d := Novo(r, fonteFake{err: ErrGoogleDesligado}, Opcoes{Log: silencioso()})
	// Act
	res, err := d.RodarUmaVez(context.Background())
	// Assert
	if err != nil || res.Adiados != 2 || len(r.falhas) != 0 || len(r.liberados) != 2 {
		t.Errorf("%+v %v %v", res, err, r.falhas)
	}
}

func TestRodarUmaVez_FalhaTransitoriaNaOitavaMorre(t *testing.T) {
	// Arrange
	r := novoRepoFake(evento("1", "https://f/captures/1.jpg"))
	r.morreNaFalha = true
	// Act
	res, _ := drenador(r, &planilhaFake{errLer: errors.New("500")}).RodarUmaVez(context.Background())
	// Assert
	if res.Falhas != 1 || res.Mortos != 1 {
		t.Errorf("%+v", res)
	}
}

func TestRodarUmaVez_FalhaAoAssentarNaoMarcaFalha(t *testing.T) {
	// Arrange: escreveu na planilha mas o lease do evento foi perdido
	r := novoRepoFake(evento("1", "https://f/captures/1.jpg"))
	r.errProcessado = repository.ErrLeasePerdido
	// Act
	res, err := drenador(r, planilhaComCabecalho()).RodarUmaVez(context.Background())
	// Assert
	if err != nil || res.Falhas != 0 || len(r.falhas) != 0 {
		t.Errorf("%+v %v %v", res, err, r.falhas)
	}
}

func TestRodarUmaVez_FilaVaziaEErroDeBanco(t *testing.T) {
	// Arrange
	vazio := novoRepoFake()
	quebrado := novoRepoFake()
	quebrado.errReivindicar = errors.New("db fora")
	// Act
	res, err := drenador(vazio, planilhaComCabecalho()).RodarUmaVez(context.Background())
	_, errDB := drenador(quebrado, planilhaComCabecalho()).RodarUmaVez(context.Background())
	// Assert
	if err != nil || res.Total() != 0 || errDB == nil {
		t.Errorf("%+v %v %v", res, err, errDB)
	}
}

func TestRodarUmaVez_ContextoCanceladoAdiaOLote(t *testing.T) {
	// Arrange
	r := novoRepoFake(evento("1", "https://f/captures/1.jpg"))
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	// Act
	res, _ := drenador(r, planilhaComCabecalho()).RodarUmaVez(ctx)
	// Assert
	if res.Adiados != 1 || len(r.processados) != 0 {
		t.Errorf("%+v", res)
	}
}

func TestNovo_Padroes(t *testing.T) {
	// Arrange + Act
	d := Novo(novoRepoFake(), fonteFake{}, Opcoes{})
	// Assert
	if d.op.Lote != 10 || d.op.LeaseEvento != 5*time.Minute || d.op.LeaseEscrita != 2*time.Minute ||
		d.op.AtrasoOcupado != 2*time.Second || d.op.AtrasoFora != 30*time.Second || d.op.Dono == "" || d.op.Log == nil {
		t.Errorf("%+v", d.op)
	}
}

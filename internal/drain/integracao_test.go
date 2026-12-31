package drain

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"aipcell/captura/internal/configplanilha"
	"aipcell/captura/internal/domain"
	"aipcell/captura/internal/repository"
	"aipcell/captura/internal/sheets"
	"aipcell/captura/internal/testdb"
)

func capturaProduto(foto string) domain.Captura {
	return domain.Captura{
		RequestID: uuid.NewString(), Categoria: "fones", Tipo: domain.TipoProduto, SKU: "FON-TWS-001",
		Nome: "Fone TWS Pro (preto)", Locacao: "Prateleira A2 (Fones)", PrecoCentavos: ptr(3990),
		Quantidade: ptr(2), Estado: "NOVO", Fotos: []string{foto},
	}
}

func capturaOS(foto string) domain.Captura {
	return domain.Captura{
		RequestID: uuid.NewString(), Categoria: "assistencia_tecnica", Tipo: domain.TipoOS, SKU: "OS-0042",
		Nome: "Troca de tela iPhone 13", Locacao: "Bancada 1", PrecoCentavos: ptr(45000), Fotos: []string{foto},
		OS: &domain.DadosOS{Servico: "TROCA_TELA", Defeito: "Tela trincada", AparelhoModelo: "iPhone 13 / Tela",
			ClienteNome: "José", ClienteTelefone: "11987654321"},
	}
}

func gravar(t *testing.T, r *repository.Repositorio, modo string, c domain.Captura) {
	t.Helper()
	payload, _ := json.Marshal(c)
	_, criada, err := r.CriarCaptura(context.Background(), modo, repository.NovaCaptura{
		RequestID: c.RequestID, UserID: uuid.NewString(), Categoria: c.Categoria, Tipo: string(c.Tipo),
		Aba: c.Aba(), FotoPrincipal: c.FotoPrincipal(), Payload: payload,
	})
	if err != nil || !criada {
		t.Fatalf("gravar: %v %v", criada, err)
	}
}

func localPronta(t *testing.T) *sheets.Local {
	t.Helper()
	l := sheets.NovaLocal(filepath.Join(t.TempDir(), "planilha.xlsx"))
	if err := sheets.PrepararTodas(context.Background(), l, AbasDoCatalogo()); err != nil {
		t.Fatal(err)
	}
	return l
}

func TestIntegracao_DoOutboxAPlanilhaLocal(t *testing.T) {
	// Arrange: the workbook does not exist yet; the first drain creates it under the write lease
	pool := testdb.Pool(t)
	repo := repository.Novo(pool)
	local := sheets.NovaLocal(filepath.Join(t.TempDir(), "nova", "planilha.xlsx"))
	res, _ := NovoResolvedor(ModoLocal, local, nil, nil, nil)
	d := Novo(repo, res, Opcoes{Log: silencioso()})
	gravar(t, repo, ModoLocal, capturaProduto("https://f/captures/p1.jpg"))
	gravar(t, repo, ModoLocal, capturaOS("https://f/captures/os1.jpg"))
	gravar(t, repo, ModoLocal, capturaProduto("https://f/captures/p2.jpg"))
	// Act
	r, err := d.RodarAte(context.Background(), 0)
	// Assert
	if err != nil || r.Processados != 3 {
		t.Fatalf("%+v %v", r, err)
	}
	fones, _ := local.LerTudo(context.Background(), abaFones, 14)
	os, _ := local.LerTudo(context.Background(), "Assistência Técnica (OS Básica)", 17)
	if len(fones) != 3 || fones[1][sheets.ColFoto1] != "https://f/captures/p1.jpg" || fones[2][sheets.ColFoto1] != "https://f/captures/p2.jpg" {
		t.Errorf("fones = %v", fones)
	}
	if len(os) != 2 || os[1][6] != "(11) 9****-4321" {
		t.Errorf("os = %v", os)
	}
	var sincronizadas, auditorias int
	_ = pool.QueryRow(context.Background(), `SELECT (SELECT count(*) FROM capturas WHERE status='SYNCED'), (SELECT count(*) FROM audit_log)`).Scan(&sincronizadas, &auditorias)
	if sincronizadas != 3 || auditorias != 3 {
		t.Errorf("sincronizadas=%d auditorias=%d", sincronizadas, auditorias)
	}
}

func TestIntegracao_RetryDepoisDeEscreverNaoDuplica(t *testing.T) {
	// Arrange: a linha ja foi escrita, mas o commit do PROCESSED se perdeu (lease venceu)
	pool := testdb.Pool(t)
	repo := repository.Novo(pool)
	local := localPronta(t)
	c := capturaProduto("https://f/captures/p1.jpg")
	gravar(t, repo, ModoLocal, c)
	linha, _ := sheets.LinhaDaCaptura(c, time.Now())
	if err := local.EscreverLinha(context.Background(), abaFones, 2, linha); err != nil {
		t.Fatal(err)
	}
	res, _ := NovoResolvedor(ModoLocal, local, nil, nil, nil)
	// Act
	r, err := Novo(repo, res, Opcoes{Log: silencioso()}).RodarAte(context.Background(), 0)
	// Assert
	fones, _ := local.LerTudo(context.Background(), abaFones, 14)
	if err != nil || r.JaExistiam != 1 || len(fones) != 2 {
		t.Errorf("%+v %v linhas=%d", r, err, len(fones))
	}
}

func TestIntegracao_DoisWorkersNaoSobrescrevemLinhas(t *testing.T) {
	// Arrange
	pool := testdb.Pool(t)
	repo := repository.Novo(pool)
	local := localPronta(t)
	const total = 16
	for i := 0; i < total; i++ {
		gravar(t, repo, ModoLocal, capturaProduto(fmt.Sprintf("https://f/captures/%02d.jpg", i)))
	}
	// Each worker opens the same file through its own Local, like two processes.
	var wg sync.WaitGroup
	// Act
	for w := 0; w < 3; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			res, _ := NovoResolvedor(ModoLocal, sheets.NovaLocal(local.Caminho()), nil, nil, nil)
			d := Novo(repo, res, Opcoes{Log: silencioso(), Lote: 2, AtrasoOcupado: 10 * time.Millisecond})
			prazo := time.Now().Add(60 * time.Second)
			for time.Now().Before(prazo) {
				if _, err := d.RodarAte(context.Background(), 0); err != nil {
					t.Error(err)
					return
				}
				var pendentes int
				_ = pool.QueryRow(context.Background(), `SELECT count(*) FROM outbox_events WHERE status <> 'PROCESSED'`).Scan(&pendentes)
				if pendentes == 0 {
					return
				}
				time.Sleep(15 * time.Millisecond)
			}
		}()
	}
	wg.Wait()
	// Assert
	fones, _ := local.LerTudo(context.Background(), abaFones, 14)
	if len(fones) != total+1 {
		t.Fatalf("linhas = %d, esperado %d", len(fones)-1, total)
	}
	vistas := map[string]bool{}
	for _, l := range fones[1:] {
		if vistas[l[sheets.ColFoto1]] {
			t.Errorf("foto duplicada: %s", l[sheets.ColFoto1])
		}
		vistas[l[sheets.ColFoto1]] = true
	}
}

type fabricaFake struct {
	aberturas int
	ultimoID  string
	p         sheets.Planilha
}

func (f *fabricaFake) abrir(_ context.Context, id string, _ []byte) (sheets.Planilha, error) {
	f.aberturas++
	f.ultimoID = id
	return f.p, nil
}

func TestResolvedor_GoogleReabreSoQuandoAConfigMuda(t *testing.T) {
	// Arrange
	pool := testdb.Pool(t)
	repo := repository.Novo(pool)
	segredo := []byte("segredo-de-teste-com-mais-de-32-bytes!!")
	f := &fabricaFake{p: localPronta(t)}
	r, err := NovoResolvedor(ModoGoogle, nil, repo, segredo, f.abrir)
	if err != nil {
		t.Fatal(err)
	}
	salvar := func(id string) {
		cfg := configplanilha.Google{SpreadsheetID: id, CredenciaisJSON: `{"client_email":"a@b","private_key":"k"}`}
		cifrado, _ := configplanilha.Cifrar(segredo, cfg)
		if err := repo.SalvarConfigGoogle(context.Background(), id, cifrado, configplanilha.VersaoChave); err != nil {
			t.Fatal(err)
		}
	}
	ctx := context.Background()
	// Act + Assert
	if _, err := r.Planilha(ctx); err != ErrGoogleDesligado {
		t.Fatalf("sem config: %v", err)
	}
	salvar("planilha-1")
	for i := 0; i < 3; i++ {
		if _, err := r.Planilha(ctx); err != nil || r.Modo() != ModoGoogle {
			t.Fatal(err)
		}
	}
	if f.aberturas != 1 || f.ultimoID != "planilha-1" {
		t.Errorf("aberturas=%d id=%s", f.aberturas, f.ultimoID)
	}
	time.Sleep(5 * time.Millisecond)
	salvar("planilha-2")
	_, _ = r.Planilha(ctx)
	if f.aberturas != 2 || f.ultimoID != "planilha-2" {
		t.Errorf("depois da troca: aberturas=%d id=%s", f.aberturas, f.ultimoID)
	}
	_ = repo.DesativarConfigGoogle(ctx)
	if _, err := r.Planilha(ctx); err != ErrGoogleDesligado {
		t.Errorf("desativada: %v", err)
	}
	_ = r.Fechar()
}

func TestResolvedor_SegredoErradoNaoAbre(t *testing.T) {
	// Arrange
	pool := testdb.Pool(t)
	repo := repository.Novo(pool)
	cfg := configplanilha.Google{SpreadsheetID: "p", CredenciaisJSON: `{"client_email":"a@b","private_key":"k"}`}
	cifrado, _ := configplanilha.Cifrar([]byte("segredo-de-teste-com-mais-de-32-bytes!!"), cfg)
	_ = repo.SalvarConfigGoogle(context.Background(), "p", cifrado, 1)
	f := &fabricaFake{}
	r, _ := NovoResolvedor(ModoGoogle, nil, repo, []byte("outro-segredo-com-mais-de-32-bytes-aqui"), f.abrir)
	// Act
	_, err := r.Planilha(context.Background())
	// Assert
	if err == nil || f.aberturas != 0 {
		t.Errorf("err=%v aberturas=%d", err, f.aberturas)
	}
}

func TestNovoResolvedor_Recusas(t *testing.T) {
	// Arrange + Act
	_, e1 := NovoResolvedor("excel", nil, nil, nil, nil)
	_, e2 := NovoResolvedor(ModoLocal, nil, nil, nil, nil)
	_, e3 := NovoResolvedor(ModoGoogle, nil, nil, nil, nil)
	// Assert
	if e1 == nil || e2 == nil || e3 == nil {
		t.Errorf("%v %v %v", e1, e2, e3)
	}
}

package repository

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"aipcell/captura/internal/testdb"
)

const (
	abaFones = "Fones de Ouvido"
	lease    = time.Minute
)

func novaCaptura(foto string) NovaCaptura {
	return NovaCaptura{
		RequestID: uuid.NewString(), UserID: uuid.NewString(), Categoria: "fones", Tipo: "PRODUTO",
		Aba: abaFones, FotoPrincipal: foto, Payload: []byte(`{"sku":"FON-1","nome":"Fone TWS","locacao":"Prateleira A2 (Fones)","preco_centavos":3990}`),
	}
}

func repoComBanco(t *testing.T) (*Repositorio, *pgxpool.Pool) {
	t.Helper()
	pool := testdb.Pool(t)
	return Novo(pool), pool
}

func criar(t *testing.T, r *Repositorio, n NovaCaptura) CapturaGravada {
	t.Helper()
	g, criada, err := r.CriarCaptura(context.Background(), "google", n)
	if err != nil || !criada {
		t.Fatalf("criar captura: %v %v", criada, err)
	}
	return g
}

func status(t *testing.T, pool *pgxpool.Pool, capturaID string) (captura, evento string, tentativas int) {
	t.Helper()
	err := pool.QueryRow(context.Background(), `
		SELECT c.status, e.status, e.retry_count FROM capturas c JOIN outbox_events e ON e.capture_id = c.id
		WHERE c.id = $1`, capturaID).Scan(&captura, &evento, &tentativas)
	if err != nil {
		t.Fatal(err)
	}
	return
}

// vencer moves next_retry_at / lease_until to the past so the next claim sees the event.
func vencer(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()
	_, err := pool.Exec(context.Background(), `
		UPDATE outbox_events SET next_retry_at = now() - interval '1 second',
		lease_until = CASE WHEN lease_until IS NULL THEN NULL ELSE now() - interval '1 second' END`)
	if err != nil {
		t.Fatal(err)
	}
}

func TestCriarCaptura_GravaCapturaEOutboxNaMesmaTransacao(t *testing.T) {
	// Arrange
	r, pool := repoComBanco(t)
	n := novaCaptura("https://f.blob.upstash.io/captures/a/1.jpg")
	n.QRCodeURL = "https://f.blob.upstash.io/captures/a/qrcode.png"
	// Act
	g, criada, err := r.CriarCaptura(context.Background(), "google", n)
	// Assert
	if err != nil || !criada {
		t.Fatalf("%v %v", criada, err)
	}
	if g.RequestID != n.RequestID || g.Status != "PENDING" || g.Categoria != "fones" {
		t.Errorf("gravada = %+v", g)
	}
	var aba, qr, evStatus string
	err = pool.QueryRow(context.Background(), `
		SELECT e.aba, c.qr_code_url, e.status FROM outbox_events e JOIN capturas c ON c.id = e.capture_id
		WHERE c.request_id = $1`, n.RequestID).Scan(&aba, &qr, &evStatus)
	if err != nil || aba != abaFones || qr != n.QRCodeURL || evStatus != "PENDING" {
		t.Errorf("aba=%q qr=%q status=%q err=%v", aba, qr, evStatus, err)
	}
}

func TestCriarCaptura_RequestIDRepetidoDevolveOriginal(t *testing.T) {
	// Arrange
	r, pool := repoComBanco(t)
	n := novaCaptura("https://f.blob.upstash.io/captures/a/1.jpg")
	original := criar(t, r, n)
	// Act
	n.FotoPrincipal = "https://f.blob.upstash.io/captures/outra.jpg"
	repetida, criada, err := r.CriarCaptura(context.Background(), "google", n)
	// Assert
	if err != nil || criada {
		t.Fatalf("%v %v", criada, err)
	}
	if repetida.ID != original.ID {
		t.Errorf("id %s != %s", repetida.ID, original.ID)
	}
	var capturas, eventos int
	_ = pool.QueryRow(context.Background(), `SELECT (SELECT count(*) FROM capturas), (SELECT count(*) FROM outbox_events)`).Scan(&capturas, &eventos)
	if capturas != 1 || eventos != 1 {
		t.Errorf("capturas=%d eventos=%d", capturas, eventos)
	}
}

func TestCriarCaptura_ConcorrenciaNoMesmoRequestID(t *testing.T) {
	// Arrange
	r, pool := repoComBanco(t)
	n := novaCaptura("https://f.blob.upstash.io/captures/a/1.jpg")
	const n_ = 8
	var wg sync.WaitGroup
	criadas := make(chan bool, n_)
	erros := make(chan error, n_)
	// Act
	for i := 0; i < n_; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, criada, err := r.CriarCaptura(context.Background(), "google", n)
			criadas <- criada
			erros <- err
		}()
	}
	wg.Wait()
	close(criadas)
	close(erros)
	// Assert
	total := 0
	for c := range criadas {
		if c {
			total++
		}
	}
	for err := range erros {
		if err != nil {
			t.Error(err)
		}
	}
	var eventos int
	_ = pool.QueryRow(context.Background(), `SELECT count(*) FROM outbox_events`).Scan(&eventos)
	if total != 1 || eventos != 1 {
		t.Errorf("criadas=%d eventos=%d", total, eventos)
	}
}

func TestCriarCaptura_AbaInexistenteNaoGravaNada(t *testing.T) {
	// Arrange
	r, pool := repoComBanco(t)
	n := novaCaptura("https://f.blob.upstash.io/captures/a/1.jpg")
	n.Aba = "Planilha1"
	// Act
	_, _, err := r.CriarCaptura(context.Background(), "google", n)
	_, _, errModo := r.CriarCaptura(context.Background(), "excel", novaCaptura("https://f/captures/b.jpg"))
	// Assert
	if !errors.Is(err, ErrAbaInexistente) || !errors.Is(errModo, ErrAbaInexistente) {
		t.Errorf("%v %v", err, errModo)
	}
	var capturas int
	_ = pool.QueryRow(context.Background(), `SELECT count(*) FROM capturas`).Scan(&capturas)
	if capturas != 0 {
		t.Errorf("capturas = %d", capturas)
	}
}

func TestReivindicar_SkipLockedNaoEntregaOMesmoEventoDuasVezes(t *testing.T) {
	// Arrange
	r, _ := repoComBanco(t)
	for i := 0; i < 20; i++ {
		criar(t, r, novaCaptura(fmt.Sprintf("https://f.blob.upstash.io/captures/%d.jpg", i)))
	}
	var mu sync.Mutex
	vistos := map[string]int{}
	var wg sync.WaitGroup
	// Act
	for w := 0; w < 5; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				eventos, err := r.Reivindicar(context.Background(), 3, lease)
				if err != nil {
					t.Error(err)
					return
				}
				if len(eventos) == 0 {
					return
				}
				mu.Lock()
				for _, e := range eventos {
					vistos[e.ID]++
				}
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	// Assert
	if len(vistos) != 20 {
		t.Errorf("reivindicados %d de 20", len(vistos))
	}
	for id, n := range vistos {
		if n != 1 {
			t.Errorf("evento %s entregue %d vezes", id, n)
		}
	}
}

func TestReivindicar_TrazPayloadEDadosDaCaptura(t *testing.T) {
	// Arrange
	r, _ := repoComBanco(t)
	n := novaCaptura("https://f.blob.upstash.io/captures/a/1.jpg")
	g := criar(t, r, n)
	// Act
	eventos, err := r.Reivindicar(context.Background(), 10, lease)
	// Assert
	if err != nil || len(eventos) != 1 {
		t.Fatalf("%v %v", eventos, err)
	}
	e := eventos[0]
	if e.CapturaID != g.ID || e.RequestID != n.RequestID || e.UserID != n.UserID || e.Aba != abaFones ||
		e.Tentativas != 0 || e.Lease.Before(time.Now()) || string(e.Payload) == "" || e.CapturadoEm.IsZero() {
		t.Errorf("evento = %+v", e)
	}
	again, _ := r.Reivindicar(context.Background(), 10, lease)
	if len(again) != 0 {
		t.Error("evento com lease valido foi entregue de novo")
	}
}

func TestReivindicar_LeaseExpiradoContaTentativaEMorreNaOitava(t *testing.T) {
	// Arrange
	r, pool := repoComBanco(t)
	g := criar(t, r, novaCaptura("https://f.blob.upstash.io/captures/a/1.jpg"))
	// Act: o worker "morre" 8 vezes segurando o evento
	var entregas int
	for i := 0; i < MaxTentativas+2; i++ {
		eventos, err := r.Reivindicar(context.Background(), 1, lease)
		if err != nil {
			t.Fatal(err)
		}
		entregas += len(eventos)
		vencer(t, pool)
	}
	// Assert
	captura, evento, tentativas := status(t, pool, g.ID)
	if entregas != MaxTentativas || evento != "DEAD" || captura != "FAILED" || tentativas != MaxTentativas {
		t.Errorf("entregas=%d evento=%s captura=%s tentativas=%d", entregas, evento, captura, tentativas)
	}
}

func TestMarcarFalha_BackoffComJitterEDeadNaOitava(t *testing.T) {
	// Arrange
	r, pool := repoComBanco(t)
	g := criar(t, r, novaCaptura("https://f.blob.upstash.io/captures/a/1.jpg"))
	// Act + Assert
	for tentativa := 0; tentativa < MaxTentativas; tentativa++ {
		eventos, err := r.Reivindicar(context.Background(), 1, lease)
		if err != nil || len(eventos) != 1 {
			t.Fatalf("tentativa %d: %v %v", tentativa, eventos, err)
		}
		antes := time.Now()
		morto, err := r.MarcarFalha(context.Background(), eventos[0], "planilha fora do ar", false)
		if err != nil {
			t.Fatal(err)
		}
		if tentativa < MaxTentativas-1 {
			var atraso float64
			_ = pool.QueryRow(context.Background(), `
				SELECT extract(epoch FROM next_retry_at) - $1 FROM outbox_events`, float64(antes.UnixMicro())/1e6).Scan(&atraso)
			teto := float64(min(300, 1<<tentativa))
			if morto || atraso < teto*0.5-0.5 || atraso > teto+0.5 {
				t.Errorf("tentativa %d: morto=%v atraso=%.2fs (esperado %.1f..%.1f)", tentativa, morto, atraso, teto*0.5, teto)
			}
		} else if !morto {
			t.Error("deveria morrer na oitava falha")
		}
		vencer(t, pool)
	}
	captura, evento, tentativas := status(t, pool, g.ID)
	var ultimoErro string
	_ = pool.QueryRow(context.Background(), `SELECT last_error FROM outbox_events`).Scan(&ultimoErro)
	if captura != "FAILED" || evento != "DEAD" || tentativas != MaxTentativas || ultimoErro != "planilha fora do ar" {
		t.Errorf("captura=%s evento=%s tentativas=%d erro=%q", captura, evento, tentativas, ultimoErro)
	}
	if eventos, _ := r.Reivindicar(context.Background(), 1, lease); len(eventos) != 0 {
		t.Error("evento DEAD foi reivindicado")
	}
}

func TestMarcarFalha_PermanenteMorreNaHora(t *testing.T) {
	// Arrange
	r, pool := repoComBanco(t)
	g := criar(t, r, novaCaptura("https://f.blob.upstash.io/captures/a/1.jpg"))
	eventos, _ := r.Reivindicar(context.Background(), 1, lease)
	// Act
	morto, err := r.MarcarFalha(context.Background(), eventos[0], "payload ilegivel", true)
	// Assert
	captura, evento, _ := status(t, pool, g.ID)
	if err != nil || !morto || captura != "FAILED" || evento != "DEAD" {
		t.Errorf("morto=%v err=%v captura=%s evento=%s", morto, err, captura, evento)
	}
}

func TestMarcarFalha_ErroLongoECortado(t *testing.T) {
	// Arrange
	r, pool := repoComBanco(t)
	criar(t, r, novaCaptura("https://f.blob.upstash.io/captures/a/1.jpg"))
	eventos, _ := r.Reivindicar(context.Background(), 1, lease)
	longo := make([]byte, 2000)
	for i := range longo {
		longo[i] = 'x'
	}
	// Act
	_, err := r.MarcarFalha(context.Background(), eventos[0], string(longo), false)
	// Assert
	var n int
	_ = pool.QueryRow(context.Background(), `SELECT length(last_error) FROM outbox_events`).Scan(&n)
	if err != nil || n != 500 {
		t.Errorf("err=%v tamanho=%d", err, n)
	}
}

func TestLeaseRoubadoNaoAssentaOEvento(t *testing.T) {
	// Arrange: A reivindica, o lease vence, B reivindica o mesmo evento
	r, pool := repoComBanco(t)
	criar(t, r, novaCaptura("https://f.blob.upstash.io/captures/a/1.jpg"))
	a, _ := r.Reivindicar(context.Background(), 1, lease)
	vencer(t, pool)
	b, _ := r.Reivindicar(context.Background(), 1, lease)
	if len(a) != 1 || len(b) != 1 || a[0].ID != b[0].ID {
		t.Fatalf("a=%v b=%v", a, b)
	}
	alvo := AlvoAuditoria{Modo: "google", Aba: abaFones, Linha: 2}
	// Act
	errProc := r.MarcarProcessado(context.Background(), a[0], alvo)
	_, errFalha := r.MarcarFalha(context.Background(), a[0], "x", false)
	errLib := r.Liberar(context.Background(), a[0], time.Second)
	errB := r.MarcarProcessado(context.Background(), b[0], alvo)
	// Assert
	for nome, err := range map[string]error{"processado": errProc, "falha": errFalha, "liberar": errLib} {
		if !errors.Is(err, ErrLeasePerdido) {
			t.Errorf("%s com lease velho: %v", nome, err)
		}
	}
	if errB != nil {
		t.Errorf("dono atual nao conseguiu assentar: %v", errB)
	}
}

func TestMarcarProcessado_AuditoriaIdempotenteEAppendOnly(t *testing.T) {
	// Arrange
	r, pool := repoComBanco(t)
	n := novaCaptura("https://f.blob.upstash.io/captures/a/1.jpg")
	g := criar(t, r, n)
	eventos, _ := r.Reivindicar(context.Background(), 1, lease)
	alvo := AlvoAuditoria{Modo: "google", Aba: abaFones, Linha: 7, Valores: []string{"FON-1", "Película"}}
	// Act
	err := r.MarcarProcessado(context.Background(), eventos[0], alvo)
	// Assert
	if err != nil {
		t.Fatal(err)
	}
	captura, evento, _ := status(t, pool, g.ID)
	if captura != "SYNCED" || evento != "PROCESSED" {
		t.Errorf("captura=%s evento=%s", captura, evento)
	}
	var linha int
	var usuario string
	var hash []byte
	err = pool.QueryRow(context.Background(), `
		SELECT (target_row->>'linha')::int, user_id::text, payload_hash FROM audit_log WHERE request_id = $1`,
		n.RequestID).Scan(&linha, &usuario, &hash)
	if err != nil || linha != 7 || usuario != n.UserID || len(hash) != 32 {
		t.Errorf("linha=%d usuario=%s hash=%d err=%v", linha, usuario, len(hash), err)
	}
	if _, err := pool.Exec(context.Background(), `UPDATE audit_log SET user_id = gen_random_uuid()`); err == nil {
		t.Error("audit_log aceitou UPDATE")
	}
	// Um retry do worker depois do commit (evento reprocessado a mao) nao duplica a auditoria.
	_, _ = pool.Exec(context.Background(), `UPDATE outbox_events SET status='PENDING', processed_at=NULL`)
	de_novo, _ := r.Reivindicar(context.Background(), 1, lease)
	if err := r.MarcarProcessado(context.Background(), de_novo[0], alvo); err != nil {
		t.Fatal(err)
	}
	var auditorias int
	_ = pool.QueryRow(context.Background(), `SELECT count(*) FROM audit_log`).Scan(&auditorias)
	if auditorias != 1 {
		t.Errorf("auditorias = %d", auditorias)
	}
}

func TestLiberar_VoltaParaPendingSemContarTentativa(t *testing.T) {
	// Arrange
	r, pool := repoComBanco(t)
	g := criar(t, r, novaCaptura("https://f.blob.upstash.io/captures/a/1.jpg"))
	eventos, _ := r.Reivindicar(context.Background(), 1, lease)
	// Act
	err := r.Liberar(context.Background(), eventos[0], 30*time.Second)
	// Assert
	captura, evento, tentativas := status(t, pool, g.ID)
	if err != nil || captura != "PENDING" || evento != "PENDING" || tentativas != 0 {
		t.Errorf("err=%v captura=%s evento=%s tentativas=%d", err, captura, evento, tentativas)
	}
	if again, _ := r.Reivindicar(context.Background(), 1, lease); len(again) != 0 {
		t.Error("evento liberado com atraso voltou antes da hora")
	}
}

func TestLeaseDeEscrita(t *testing.T) {
	// Arrange
	r, pool := repoComBanco(t)
	ctx := context.Background()
	a, b := uuid.NewString(), uuid.NewString()
	// Act + Assert
	if ok, err := r.AdquirirEscrita(ctx, "google", a, time.Minute); !ok || err != nil {
		t.Fatalf("A: %v %v", ok, err)
	}
	if ok, _ := r.AdquirirEscrita(ctx, "google", b, time.Minute); ok {
		t.Error("B pegou o lease de A")
	}
	if ok, _ := r.AdquirirEscrita(ctx, "local", b, time.Minute); !ok {
		t.Error("modo local e independente do google")
	}
	if ok, _ := r.AdquirirEscrita(ctx, "google", a, time.Minute); !ok {
		t.Error("A nao renovou o proprio lease")
	}
	if err := r.LiberarEscrita(ctx, "google", b); err != nil {
		t.Fatal(err)
	}
	if ok, _ := r.AdquirirEscrita(ctx, "google", b, time.Minute); ok {
		t.Error("B liberou o lease de A")
	}
	_, _ = pool.Exec(ctx, `UPDATE sheet_write_leases SET lease_until = now() - interval '1 second' WHERE owner IS NOT NULL`)
	if ok, _ := r.AdquirirEscrita(ctx, "google", b, time.Minute); !ok {
		t.Error("lease vencido nao foi tomado")
	}
	if err := r.LiberarEscrita(ctx, "google", b); err != nil {
		t.Fatal(err)
	}
	if ok, _ := r.AdquirirEscrita(ctx, "google", a, time.Minute); !ok {
		t.Error("lease liberado nao foi tomado")
	}
}

func TestLeaseDeEscrita_ExclusivoSobConcorrencia(t *testing.T) {
	// Arrange
	r, _ := repoComBanco(t)
	var wg sync.WaitGroup
	ganhos := make(chan string, 20)
	// Act
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			dono := uuid.NewString()
			if ok, err := r.AdquirirEscrita(context.Background(), "local", dono, time.Minute); err == nil && ok {
				ganhos <- dono
			}
		}()
	}
	wg.Wait()
	close(ganhos)
	// Assert
	if len(ganhos) != 1 {
		t.Errorf("%d donos ao mesmo tempo", len(ganhos))
	}
}

func TestListarCapturas_FiltroECursor(t *testing.T) {
	// Arrange
	r, pool := repoComBanco(t)
	for i := 0; i < 3; i++ {
		criar(t, r, novaCaptura(fmt.Sprintf("https://f/captures/%d.jpg", i)))
	}
	capa := novaCaptura("https://f/captures/capa.jpg")
	capa.Categoria, capa.Aba = "capas_protecao", "Capas & Proteção"
	criar(t, r, capa)
	_, _ = pool.Exec(context.Background(), `UPDATE capturas SET created_at = created_at - (random() * interval '1 hour')`)
	// Act
	todas, err := r.ListarCapturas(context.Background(), FiltroCapturas{})
	fones, _ := r.ListarCapturas(context.Background(), FiltroCapturas{Categoria: "fones", Limite: 2})
	resto, _ := r.ListarCapturas(context.Background(), FiltroCapturas{Categoria: "fones", Limite: 2, Antes: &fones[1].CriadoEm})
	// Assert
	if err != nil || len(todas) != 4 {
		t.Fatalf("todas: %d %v", len(todas), err)
	}
	for i := 1; i < len(todas); i++ {
		if todas[i].CriadoEm.After(todas[i-1].CriadoEm) {
			t.Error("lista fora de ordem")
		}
	}
	if len(fones) != 2 || len(resto) != 1 || fones[0].Categoria != "fones" {
		t.Errorf("fones=%d resto=%d", len(fones), len(resto))
	}
	c := todas[0]
	if c.SKU != "FON-1" || c.PrecoCentavos == nil || *c.PrecoCentavos != 3990 || c.Locacao != "Prateleira A2 (Fones)" || c.Sincronizacao != "PENDING" {
		t.Errorf("resumo = %+v", c)
	}
}

func TestListarMortosEAbas(t *testing.T) {
	// Arrange
	r, _ := repoComBanco(t)
	criar(t, r, novaCaptura("https://f/captures/1.jpg"))
	eventos, _ := r.Reivindicar(context.Background(), 1, lease)
	_, _ = r.MarcarFalha(context.Background(), eventos[0], "credencial revogada", true)
	// Act
	mortos, err := r.ListarMortos(context.Background(), 0)
	abas, errAbas := r.ListarAbas(context.Background(), "local")
	// Assert
	if err != nil || len(mortos) != 1 || mortos[0].UltimoErro != "credencial revogada" || mortos[0].Aba != abaFones {
		t.Errorf("mortos=%+v err=%v", mortos, err)
	}
	if errAbas != nil || len(abas) != 7 || abas[6].Categoria != "assistencia_tecnica" {
		t.Errorf("abas=%v err=%v", abas, errAbas)
	}
	if err := r.Ping(context.Background()); err != nil {
		t.Error(err)
	}
}

func TestConfigGoogle_SalvarLerDesativar(t *testing.T) {
	// Arrange
	r, _ := repoComBanco(t)
	ctx := context.Background()
	// Act + Assert
	vazio, err := r.LerConfigGoogle(ctx)
	if err != nil || vazio.Existe {
		t.Fatalf("%+v %v", vazio, err)
	}
	if err := r.SalvarConfigGoogle(ctx, "planilha-123", []byte{1, 2, 3, 0, 255}, 1); err != nil {
		t.Fatal(err)
	}
	c, err := r.LerConfigGoogle(ctx)
	if err != nil || !c.Existe || !c.Habilitado || c.SpreadsheetID != "planilha-123" || c.VersaoChave != 1 ||
		string(c.Cifrado) != string([]byte{1, 2, 3, 0, 255}) {
		t.Errorf("salva = %+v %v", c, err)
	}
	if err := r.DesativarConfigGoogle(ctx); err != nil {
		t.Fatal(err)
	}
	d, _ := r.LerConfigGoogle(ctx)
	if !d.Existe || d.Habilitado || d.Cifrado != nil || d.SpreadsheetID != "" {
		t.Errorf("desativada = %+v", d)
	}
}

func TestReenfileirarMortos(t *testing.T) {
	// Arrange
	r, pool := repoComBanco(t)
	g := criar(t, r, novaCaptura("https://f/captures/1.jpg"))
	eventos, _ := r.Reivindicar(context.Background(), 1, lease)
	_, _ = r.MarcarFalha(context.Background(), eventos[0], "credencial revogada", true)
	// Act
	n, err := r.ReenfileirarMortos(context.Background())
	// Assert
	captura, evento, tentativas := status(t, pool, g.ID)
	if err != nil || n != 1 || captura != "PENDING" || evento != "PENDING" || tentativas != 0 {
		t.Errorf("n=%d err=%v captura=%s evento=%s tentativas=%d", n, err, captura, evento, tentativas)
	}
	if again, _ := r.Reivindicar(context.Background(), 1, lease); len(again) != 1 {
		t.Error("evento reenfileirado nao voltou")
	}
	if n, _ := r.ReenfileirarMortos(context.Background()); n != 0 {
		t.Errorf("segunda vez: %d", n)
	}
}

func TestReivindicar_UsaAHoraDoAparelhoOuADeChegada(t *testing.T) {
	// Arrange: one capture taken offline 5 h ago, one from an old PWA (no time)
	r, _ := repoComBanco(t)
	feita := time.Now().Add(-5 * time.Hour).UTC().Truncate(time.Microsecond)
	comHora := novaCaptura("https://f/captures/hora.jpg")
	comHora.CapturadoEm = &feita
	gHora := criar(t, r, comHora)
	gSem := criar(t, r, novaCaptura("https://f/captures/sem.jpg"))
	// Act
	eventos, err := r.Reivindicar(context.Background(), 10, lease)
	// Assert
	if err != nil || len(eventos) != 2 {
		t.Fatalf("%d eventos, %v", len(eventos), err)
	}
	for _, e := range eventos {
		switch e.CapturaID {
		case gHora.ID:
			if !e.CapturadoEm.Equal(feita) {
				t.Errorf("com hora: %v, quer %v", e.CapturadoEm, feita)
			}
		case gSem.ID:
			if time.Since(e.CapturadoEm) > time.Minute {
				t.Errorf("sem hora devia ser a de chegada: %v", e.CapturadoEm)
			}
		}
	}
}

func TestCapturasExistentes_SoAsGuardadas(t *testing.T) {
	// Arrange
	r, _ := repoComBanco(t)
	n := novaCaptura("https://f/captures/existe.jpg")
	criar(t, r, n)
	sumiu := uuid.NewString()
	// Act
	existentes, err := r.CapturasExistentes(context.Background(), []string{n.RequestID, sumiu})
	vazio, errVazio := r.CapturasExistentes(context.Background(), nil)
	// Assert
	if err != nil || len(existentes) != 1 || existentes[0] != n.RequestID {
		t.Errorf("existentes = %v %v", existentes, err)
	}
	if errVazio != nil || len(vazio) != 0 {
		t.Errorf("vazio = %v %v", vazio, errVazio)
	}
}

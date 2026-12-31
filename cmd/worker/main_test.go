package main

import (
	"bytes"
	"context"
	"encoding/json"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"aipcell/captura/internal/app"
	"aipcell/captura/internal/repository"
	"aipcell/captura/internal/sheets"
	"aipcell/captura/internal/testdb"
)

const segredo = "segredo-de-teste-com-mais-de-32-bytes!!"

func env(m map[string]string) func(string) string {
	base := map[string]string{"DATABASE_URL": "postgres://x/y", "JWT_SECRET": segredo}
	for k, v := range m {
		base[k] = v
	}
	return func(k string) string { return base[k] }
}

func TestLerConfig(t *testing.T) {
	// Arrange + Act
	padrao, err := lerConfig(env(nil))
	custom, err2 := lerConfig(env(map[string]string{"WORKER_POLL_INTERVAL": "500ms", "WORKER_BATCH": "25"}))
	// Assert
	if err != nil || padrao.Intervalo != 2*time.Second || padrao.Lote != 10 {
		t.Errorf("padrao %+v %v", padrao, err)
	}
	if err2 != nil || custom.Intervalo != 500*time.Millisecond || custom.Lote != 25 {
		t.Errorf("custom %+v %v", custom, err2)
	}
	for _, ruim := range []map[string]string{{"WORKER_POLL_INTERVAL": "10ms"}, {"WORKER_POLL_INTERVAL": "x"},
		{"WORKER_BATCH": "0"}, {"WORKER_BATCH": "101"}, {"DATABASE_URL": ""}} {
		if _, err := lerConfig(env(ruim)); err == nil {
			t.Errorf("%v aceito", ruim)
		}
	}
}

func TestRodarLaco_TickEKickAteCancelar(t *testing.T) {
	// Arrange
	ctx, cancel := context.WithCancel(context.Background())
	kick := make(chan struct{}, 1)
	var passos atomic.Int32
	passo := func(context.Context) {
		n := passos.Add(1)
		switch n {
		case 1:
			kick <- struct{}{} // acorda antes do tick de 1h
		case 2:
			cancel()
		}
	}
	feito := make(chan struct{})
	// Act
	go func() { rodarLaco(ctx, time.Hour, kick, passo); close(feito) }()
	// Assert
	select {
	case <-feito:
	case <-time.After(5 * time.Second):
		t.Fatal("laco nao parou")
	}
	if passos.Load() != 2 {
		t.Errorf("passos = %d", passos.Load())
	}
}

func TestRodarLaco_TickerSemKick(t *testing.T) {
	// Arrange
	ctx, cancel := context.WithCancel(context.Background())
	var passos atomic.Int32
	// Act
	go rodarLaco(ctx, 5*time.Millisecond, make(chan struct{}), func(context.Context) {
		if passos.Add(1) == 3 {
			cancel()
		}
	})
	// Assert
	deadline := time.Now().Add(5 * time.Second)
	for ctx.Err() == nil && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if passos.Load() < 3 {
		t.Errorf("passos = %d", passos.Load())
	}
}

func capturaNaFila(t *testing.T, url string) string {
	t.Helper()
	pool, err := app.AbrirPool(context.Background(), url, 2)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	id := uuid.NewString()
	foto := "https://loja.blob.upstash.io/captures/" + id + "/foto-1.jpg"
	payload, _ := json.Marshal(map[string]any{
		"request_id": id, "categoria": "fones", "tipo": "PRODUTO", "subcategoria": "TWS", "sku": "FON-1",
		"nome": "Fone TWS", "locacao": "Prateleira A2 (Fones)", "preco_centavos": 5990, "quantidade": 1, "estado": "NOVO",
		"fotos": []string{foto},
	})
	_, _, err = repository.Novo(pool).CriarCaptura(context.Background(), "local", repository.NovaCaptura{
		RequestID: id, Categoria: "fones", Aba: "Fones de Ouvido", Tipo: "PRODUTO", FotoPrincipal: foto,
		Payload: payload, UserID: uuid.NewString(),
	})
	if err != nil {
		t.Fatal(err)
	}
	return foto
}

func TestRun_OnceDrenaParaAPlanilhaLocal(t *testing.T) {
	// Arrange
	url := testdb.URL(t)
	foto := capturaNaFila(t, url)
	planilha := filepath.Join(t.TempDir(), "planilha.xlsx")
	// Act
	err := run(context.Background(), []string{"-once"}, env(map[string]string{"DATABASE_URL": url, "SHEET_PATH": planilha}), &bytes.Buffer{})
	// Assert
	if err != nil {
		t.Fatal(err)
	}
	valores, err := sheets.NovaLocal(planilha).LerTudo(context.Background(), "Fones de Ouvido", 14)
	if err != nil || len(valores) != 2 || valores[1][7] != foto {
		t.Errorf("planilha = %v %v", valores, err)
	}
}

func TestRun_LacoPegaCapturaNovaEParaNoSinal(t *testing.T) {
	// Arrange
	url := testdb.URL(t)
	planilha := filepath.Join(t.TempDir(), "planilha.xlsx")
	ctx, cancel := context.WithCancel(context.Background())
	feito := make(chan error, 1)
	go func() {
		feito <- run(ctx, nil, env(map[string]string{"DATABASE_URL": url, "SHEET_PATH": planilha, "WORKER_POLL_INTERVAL": "200ms"}), &bytes.Buffer{})
	}()
	// Act
	foto := capturaNaFila(t, url)
	// Assert
	var valores [][]string
	for fim := time.Now().Add(20 * time.Second); time.Now().Before(fim); time.Sleep(100 * time.Millisecond) {
		valores, _ = sheets.NovaLocal(planilha).LerTudo(context.Background(), "Fones de Ouvido", 14)
		if len(valores) == 2 {
			break
		}
	}
	cancel()
	if err := <-feito; err != nil {
		t.Errorf("run: %v", err)
	}
	if len(valores) != 2 || valores[1][7] != foto {
		t.Errorf("planilha = %v", valores)
	}
}

func TestRun_FlagsEConfig(t *testing.T) {
	// Arrange + Act + Assert
	if err := run(context.Background(), []string{"-h"}, env(nil), &bytes.Buffer{}); err != nil {
		t.Errorf("-h: %v", err)
	}
	if err := run(context.Background(), []string{"-x"}, env(nil), &bytes.Buffer{}); err == nil {
		t.Error("flag desconhecida aceita")
	}
	if err := run(context.Background(), nil, env(map[string]string{"SPREADSHEET_MODE": "excel"}), &bytes.Buffer{}); err == nil {
		t.Error("modo invalido aceito")
	}
}

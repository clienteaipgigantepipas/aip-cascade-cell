package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"aipcell/captura/internal/app"
	"aipcell/captura/internal/configplanilha"
	"aipcell/captura/internal/repository"
	"aipcell/captura/internal/sheets"
	"aipcell/captura/internal/testdb"
)

const (
	segredo = "segredo-de-teste-com-mais-de-32-bytes!!"
	cron    = "cron-secret-com-mais-de-32-bytes-ok!!"
	cred    = `{"client_email":"a@b.iam.gserviceaccount.com","private_key":"-----BEGIN PRIVATE KEY-----\nx\n-----END PRIVATE KEY-----\n"}`
)

func env(extra map[string]string) func(string) string {
	m := map[string]string{
		"DATABASE_URL": "postgres://x/y", "JWT_SECRET": segredo,
		"ALLOWED_BLOB_HOSTS": "*.blob.upstash.io", "CORS_ALLOWED_ORIGINS": "https://loja.test",
	}
	for k, v := range extra {
		m[k] = v
	}
	return func(k string) string { return m[k] }
}

func TestLerConfig_Padroes(t *testing.T) {
	// Arrange + Act
	c, err := lerConfig(env(nil))
	// Assert
	if err != nil {
		t.Fatal(err)
	}
	if c.Porta != "8080" || c.Modo != "local" || c.Dev || c.BaseUpload != "http://127.0.0.1:8080/api/v1/local-uploads" ||
		len(c.HostsBlob) != 1 || c.Origens[0] != "https://loja.test" || c.PorMinuto != 600 {
		t.Errorf("%+v", c)
	}
}

func TestLerConfig_Recusas(t *testing.T) {
	casos := map[string]map[string]string{
		"porta":           {"PORT": "99999"},
		"sem blob":        {"ALLOWED_BLOB_HOSTS": ""},
		"blob invalido":   {"ALLOWED_BLOB_HOSTS": "https://x.com/a"},
		"cors wildcard":   {"CORS_ALLOWED_ORIGINS": "*"},
		"cors http":       {"CORS_ALLOWED_ORIGINS": "http://loja.test"},
		"rate":            {"RATE_LIMIT_PER_MINUTE": "-1"},
		"cron curto":      {"CRON_SECRET": "curto"},
		"google sem cred": {"GOOGLE_SPREADSHEET_ID": "abc"},
		"cred sem id":     {"GOOGLE_SA_JSON_B64": "e30="},
		"b64 invalido":    {"GOOGLE_SPREADSHEET_ID": "abc", "GOOGLE_SA_JSON_B64": "%%%"},
		"sem jwt":         {"JWT_SECRET": ""},
	}
	for nome, extra := range casos {
		// Arrange + Act
		_, err := lerConfig(env(extra))
		// Assert
		if err == nil {
			t.Errorf("%s: aceito", nome)
		}
	}
}

// servidor sobe a API inteira sobre um banco de teste, em modo local + dev.
func servidor(t *testing.T, extra map[string]string, verificar func(context.Context, configplanilha.Google) error) (*httptest.Server, string, *repository.Repositorio) {
	t.Helper()
	url := testdb.URL(t)
	planilha := filepath.Join(t.TempDir(), "planilha.xlsx")
	base := map[string]string{"DATABASE_URL": url, "SHEET_PATH": planilha, "DEV_MODE": "true", "CRON_SECRET": cron,
		"ALLOWED_BLOB_HOSTS": "*.blob.upstash.io,fotos.loja.test", "PHOTO_PUBLIC_BASE_URL": "https://fotos.loja.test",
		"LOCAL_UPLOAD_DIR": t.TempDir()}
	for k, v := range extra {
		base[k] = v
	}
	c, err := lerConfig(env(base))
	if err != nil {
		t.Fatal(err)
	}
	pool, err := app.AbrirPool(context.Background(), c.DatabaseURL, 4)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if verificar == nil {
		verificar = func(context.Context, configplanilha.Google) error { return nil }
	}
	h, _, fechar, err := montar(context.Background(), c, pool, verificar)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(fechar)
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return srv, planilha, repository.Novo(pool)
}

func chamar(t *testing.T, metodo, url, tok string, corpo []byte) (*http.Response, []byte) {
	t.Helper()
	r, _ := http.NewRequest(metodo, url, bytes.NewReader(corpo))
	if corpo != nil {
		r.Header.Set("Content-Type", "application/json")
	}
	if tok != "" {
		r.Header.Set("Authorization", "Bearer "+tok)
	}
	resp, err := http.DefaultClient.Do(r)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var b bytes.Buffer
	_, _ = b.ReadFrom(resp.Body)
	return resp, b.Bytes()
}

func TestAPI_DaCapturaAteAPlanilhaLocal(t *testing.T) {
	// Arrange
	srv, planilha, _ := servidor(t, nil, nil)
	_, corpoTok := chamar(t, http.MethodGet, srv.URL+"/api/v1/dev/token?papel=operador", "", nil)
	var tok map[string]string
	_ = json.Unmarshal(corpoTok, &tok)
	requestID := uuid.NewString()
	foto := "https://loja.blob.upstash.io/captures/" + requestID + "/foto-1.jpg"
	captura, _ := json.Marshal(map[string]any{
		"request_id": requestID, "categoria": "capas_protecao", "tipo": "PRODUTO", "subcategoria": "Película 3D",
		"sku": "CAP-001", "nome": "Película 3D iPhone 13", "modelo": "iPhone 13 / Tela", "locacao": "Prateleira A2 (Fones)",
		"preco_centavos": 2990, "quantidade": 5, "estado": "NOVO", "fotos": []string{foto},
	})
	// Act
	criada, _ := chamar(t, http.MethodPost, srv.URL+"/captura", tok["token"], captura)
	repetida, corpoRep := chamar(t, http.MethodPost, srv.URL+"/api/v1/capturas", tok["token"], captura)
	dreno, corpoDreno := chamar(t, http.MethodPost, srv.URL+"/api/internal/drain", cron, nil)
	// Assert
	if criada.StatusCode != 201 || repetida.StatusCode != 409 || !strings.Contains(string(corpoRep), requestID) {
		t.Fatalf("criada=%d repetida=%d %s", criada.StatusCode, repetida.StatusCode, corpoRep)
	}
	if dreno.StatusCode != 200 || !strings.Contains(string(corpoDreno), `"processados":1`) {
		t.Fatalf("dreno=%d %s", dreno.StatusCode, corpoDreno)
	}
	valores, err := sheets.NovaLocal(planilha).LerTudo(context.Background(), "Capas & Proteção", 14)
	if err != nil || len(valores) != 2 || valores[1][0] != "CAP-001" || valores[1][7] != foto || valores[1][3] != "iPhone 13 / Tela" || valores[1][6] != "R$ 29,90" {
		t.Errorf("planilha = %v %v", valores, err)
	}
	_, hist := chamar(t, http.MethodGet, srv.URL+"/api/v1/capturas?categoria=capas_protecao", tok["token"], nil)
	if !strings.Contains(string(hist), `"status":"SYNCED"`) {
		t.Errorf("historico: %s", hist)
	}
	if health, _ := chamar(t, http.MethodGet, srv.URL+"/health", "", nil); health.StatusCode != 200 {
		t.Errorf("health %d", health.StatusCode)
	}
}

func TestAPI_PresignEFotoPublica(t *testing.T) {
	// Arrange
	srv, _, _ := servidor(t, map[string]string{"LOCAL_UPLOAD_BASE_URL": "", "PORT": "8080"}, nil)
	_, corpoTok := chamar(t, http.MethodGet, srv.URL+"/api/v1/dev/token?papel=tecnico", "", nil)
	var tok map[string]string
	_ = json.Unmarshal(corpoTok, &tok)
	// Act
	resp, corpo := chamar(t, http.MethodPost, srv.URL+"/presign", tok["token"], []byte(`{"filename":"foto-1.png","contentType":"image/png","size":100}`))
	// Assert
	var up map[string]string
	_ = json.Unmarshal(corpo, &up)
	if resp.StatusCode != 200 || !strings.HasPrefix(up["publicUrl"], "https://fotos.loja.test/captures/") {
		t.Errorf("%d %s", resp.StatusCode, corpo)
	}
}

func TestAPI_SemDevNaoExpoeTokenNemUpload(t *testing.T) {
	// Arrange
	srv, _, _ := servidor(t, map[string]string{"DEV_MODE": "false"}, nil)
	// Act
	tokResp, _ := chamar(t, http.MethodGet, srv.URL+"/api/v1/dev/token", "", nil)
	upResp, _ := chamar(t, http.MethodGet, srv.URL+"/captures/a/b.png", "", nil)
	// Assert
	if tokResp.StatusCode != 404 || upResp.StatusCode != 404 {
		t.Errorf("token=%d upload=%d", tokResp.StatusCode, upResp.StatusCode)
	}
}

func TestImportarGoogleDoAmbiente(t *testing.T) {
	// Arrange
	b64 := base64.StdEncoding.EncodeToString([]byte(cred))
	chamadas := 0
	verificar := func(_ context.Context, c configplanilha.Google) error {
		chamadas++
		if c.SpreadsheetID != "planilha-123" {
			t.Errorf("id = %q", c.SpreadsheetID)
		}
		return nil
	}
	// Act
	_, _, repo := servidor(t, map[string]string{"GOOGLE_SPREADSHEET_ID": "planilha-123", "GOOGLE_SA_JSON_B64": b64}, verificar)
	// Assert
	cfg, err := repo.LerConfigGoogle(context.Background())
	if err != nil || !cfg.Existe || !cfg.Habilitado || cfg.SpreadsheetID != "planilha-123" || chamadas != 1 {
		t.Fatalf("%+v %v chamadas=%d", cfg, err, chamadas)
	}
	aberto, err := configplanilha.Decifrar([]byte(segredo), cfg.Cifrado, cfg.SpreadsheetID, cfg.VersaoChave)
	if err != nil || aberto.CredenciaisJSON != cred {
		t.Errorf("decifrar: %v", err)
	}
}

func TestImportarGoogleDoAmbiente_ConfigDeOutroSegredoEReimportada(t *testing.T) {
	// Arrange: the stored config was encrypted with an old JWT_SECRET
	ctx := context.Background()
	url := testdb.URL(t)
	pool, err := app.AbrirPool(ctx, url, 2)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	c, _ := lerConfig(env(map[string]string{"DATABASE_URL": url, "GOOGLE_SPREADSHEET_ID": "planilha-123",
		"GOOGLE_SA_JSON_B64": base64.StdEncoding.EncodeToString([]byte(cred))}))
	ok := func(context.Context, configplanilha.Google) error { return nil }
	_, _, fechar, err := montar(ctx, c, pool, ok) // applies the schema and the 1st import
	if err != nil {
		t.Fatal(err)
	}
	fechar()
	repo := repository.Novo(pool)
	velho, _ := configplanilha.Cifrar([]byte("outro-segredo-antigo-com-mais-de-32-bytes"), configplanilha.Google{SpreadsheetID: "antiga", CredenciaisJSON: cred})
	if err := repo.SalvarConfigGoogle(ctx, "antiga", velho, configplanilha.VersaoChave); err != nil {
		t.Fatal(err)
	}
	// Act
	_, _, fechar, err = montar(ctx, c, pool, ok)
	// Assert
	if err != nil {
		t.Fatal(err)
	}
	fechar()
	cfg, _ := repo.LerConfigGoogle(ctx)
	aberto, err := configplanilha.Decifrar([]byte(segredo), cfg.Cifrado, cfg.SpreadsheetID, cfg.VersaoChave)
	if err != nil || aberto.SpreadsheetID != "planilha-123" {
		t.Errorf("config = %+v %v", aberto, err)
	}
}

func TestImportarGoogleDoAmbiente_VerificacaoFalhaImpedeSubir(t *testing.T) {
	// Arrange
	url := testdb.URL(t)
	c, _ := lerConfig(env(map[string]string{"DATABASE_URL": url, "GOOGLE_SPREADSHEET_ID": "x",
		"GOOGLE_SA_JSON_B64": base64.StdEncoding.EncodeToString([]byte(cred))}))
	pool, _ := app.AbrirPool(context.Background(), url, 2)
	defer pool.Close()
	// Act
	_, _, _, err := montar(context.Background(), c, pool, func(context.Context, configplanilha.Google) error { return errors.New("403") })
	// Assert
	if err == nil || !strings.Contains(err.Error(), "403") {
		t.Errorf("err = %v", err)
	}
}

func TestRun_ConfigInvalidaNaoSobe(t *testing.T) {
	// Arrange + Act
	err := run(context.Background(), env(map[string]string{"ALLOWED_BLOB_HOSTS": ""}))
	// Assert
	if err == nil {
		t.Error("subiu sem ALLOWED_BLOB_HOSTS")
	}
}

func TestRun_SobeEDesligaComOContexto(t *testing.T) {
	// Arrange
	url := testdb.URL(t)
	l, _ := net.Listen("tcp", "127.0.0.1:0")
	porta := strconv.Itoa(l.Addr().(*net.TCPAddr).Port)
	_ = l.Close()
	ctx, cancel := context.WithCancel(context.Background())
	feito := make(chan error, 1)
	// Act
	go func() {
		feito <- run(ctx, env(map[string]string{"DATABASE_URL": url, "API_HOST": "127.0.0.1", "PORT": porta, "SHEET_PATH": filepath.Join(t.TempDir(), "p.xlsx")}))
	}()
	var vivo bool
	for fim := time.Now().Add(10 * time.Second); time.Now().Before(fim) && !vivo; time.Sleep(50 * time.Millisecond) {
		if resp, err := http.Get("http://127.0.0.1:" + porta + "/health/live"); err == nil {
			vivo = resp.StatusCode == 200
			resp.Body.Close()
		}
	}
	cancel()
	// Assert
	if err := <-feito; err != nil || !vivo {
		t.Errorf("run: %v vivo=%v", err, vivo)
	}
}

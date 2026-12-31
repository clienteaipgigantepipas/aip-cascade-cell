package gateway

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"aipcell/captura/internal/configplanilha"
	"aipcell/captura/internal/drain"
	"aipcell/captura/internal/repository"
	"aipcell/captura/internal/sheets"
	"aipcell/captura/internal/storage"
)

const segredoCron = "cron-secret-com-mais-de-32-bytes-ok!!"

func rotasAdmin(t *testing.T, drenar FuncDrenar) http.Handler {
	return Rotas{JWT: novoJWT(t), Drenar: drenar, SegredoCron: segredoCron,
		Mortos: func(context.Context, int) ([]repository.EventoMorto, error) {
			return []repository.EventoMorto{{ID: "m1", UltimoErro: "credencial revogada"}}, nil
		}}.Handler()
}

func TestDreno_CronSecret(t *testing.T) {
	// Arrange
	chamadas := 0
	drenar := func(_ context.Context, max int) (drain.Resultado, error) {
		chamadas++
		if max != maxDreno {
			t.Errorf("max = %d", max)
		}
		return drain.Resultado{Processados: 3}, nil
	}
	h := rotasAdmin(t, drenar)
	// Act
	ok := pedir(h, http.MethodPost, "/api/internal/drain", segredoCron, nil, nil)
	okGET := pedir(h, http.MethodGet, "/api/internal/drain", segredoCron, nil, nil)
	errado := pedir(h, http.MethodPost, "/api/internal/drain", segredoCron+"x", nil, nil)
	sem := pedir(h, http.MethodPost, "/api/internal/drain", "", nil, nil)
	jwtNaoServe := pedir(h, http.MethodPost, "/api/internal/drain", tokenDe(t, PapelAdmin), nil, nil)
	// Assert
	if ok.Code != 200 || !strings.Contains(ok.Body.String(), `"processados":3`) || okGET.Code != 200 {
		t.Errorf("ok: %d %s", ok.Code, ok.Body)
	}
	if errado.Code != 401 || sem.Code != 401 || jwtNaoServe.Code != 401 || chamadas != 2 {
		t.Errorf("errado=%d sem=%d jwt=%d chamadas=%d", errado.Code, sem.Code, jwtNaoServe.Code, chamadas)
	}
}

func TestDreno_SemSegredoConfigurado503(t *testing.T) {
	// Arrange
	h := Rotas{JWT: novoJWT(t), Drenar: func(context.Context, int) (drain.Resultado, error) { return drain.Resultado{}, nil }, SegredoCron: "curto"}.Handler()
	// Act
	w := pedir(h, http.MethodPost, "/api/internal/drain", "curto", nil, nil)
	// Assert
	if w.Code != 503 {
		t.Errorf("status %d", w.Code)
	}
}

func TestDreno_KickSoAdmin(t *testing.T) {
	// Arrange
	h := rotasAdmin(t, func(context.Context, int) (drain.Resultado, error) {
		return drain.Resultado{}, errors.New("planilha fora")
	})
	// Act
	admin := pedir(h, http.MethodPost, "/api/v1/drain/kick", tokenDe(t, PapelAdmin), nil, nil)
	operador := pedir(h, http.MethodPost, "/api/v1/drain/kick", tokenDe(t, PapelOperador), nil, nil)
	// Assert
	if admin.Code != 503 || operador.Code != 403 {
		t.Errorf("admin=%d operador=%d", admin.Code, operador.Code)
	}
}

func TestMortos(t *testing.T) {
	// Arrange
	h := rotasAdmin(t, nil)
	// Act
	w := pedir(h, http.MethodGet, "/api/internal/dead-events", segredoCron, nil, nil)
	// Assert
	if w.Code != 200 || !strings.Contains(w.Body.String(), "credencial revogada") {
		t.Errorf("%d %s", w.Code, w.Body)
	}
}

func TestReenfileirar(t *testing.T) {
	// Arrange
	falhar := false
	h := Rotas{JWT: novoJWT(t), SegredoCron: segredoCron, Reenfileirar: func(context.Context) (int, error) {
		if falhar {
			return 0, errors.New("x")
		}
		return 4, nil
	}}.Handler()
	// Act
	ok := pedir(h, http.MethodPost, "/api/internal/dead-events/requeue", segredoCron, nil, nil)
	sem := pedir(h, http.MethodPost, "/api/internal/dead-events/requeue", tokenDe(t, PapelAdmin), nil, nil)
	falhar = true
	erro := pedir(h, http.MethodPost, "/api/internal/dead-events/requeue", segredoCron, nil, nil)
	// Assert
	if ok.Code != 200 || !strings.Contains(ok.Body.String(), `"reenfileirados":4`) || sem.Code != 401 || erro.Code != 500 {
		t.Errorf("ok=%d sem=%d erro=%d", ok.Code, sem.Code, erro.Code)
	}
}

func TestAbas(t *testing.T) {
	// Arrange
	h := Rotas{JWT: novoJWT(t), Abas: AbasHandler("local", func(_ context.Context, modo string) ([]repository.Aba, error) {
		return []repository.Aba{{Nome: "Fones de Ouvido", Categoria: "fones", Ordem: 1}, {Nome: "X", Categoria: "nao-existe", Ordem: 9}}, nil
	})}.Handler()
	// Act
	w := pedir(h, http.MethodGet, "/api/v1/abas", tokenDe(t, PapelTecnico), nil, nil)
	// Assert
	var resp struct {
		Modo string `json:"modo"`
		Abas []struct {
			Nome          string   `json:"nome"`
			Tipo          string   `json:"tipo"`
			Subcategorias []string `json:"subcategorias"`
		} `json:"abas"`
		Servicos []map[string]string `json:"servicos_os"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &resp)
	if w.Code != 200 || resp.Modo != "local" || len(resp.Abas) != 1 || resp.Abas[0].Tipo != "PRODUTO" || len(resp.Servicos) != 5 {
		t.Errorf("%d %s", w.Code, w.Body)
	}
}

// ---- Google config ----

type repoConfigFake struct {
	cfg      repository.ConfigGoogle
	salvo    []byte
	desligou bool
}

func (r *repoConfigFake) LerConfigGoogle(context.Context) (repository.ConfigGoogle, error) {
	return r.cfg, nil
}
func (r *repoConfigFake) SalvarConfigGoogle(_ context.Context, id string, c []byte, v int) error {
	r.salvo = c
	r.cfg = repository.ConfigGoogle{Existe: true, Habilitado: true, SpreadsheetID: id, Cifrado: c, VersaoChave: v, AtualizadoEm: time.Now()}
	return nil
}
func (r *repoConfigFake) DesativarConfigGoogle(context.Context) error {
	r.desligou = true
	r.cfg = repository.ConfigGoogle{Existe: true}
	return nil
}

const credencial = `{"client_email":"cell@proj.iam.gserviceaccount.com","private_key":"-----BEGIN PRIVATE KEY-----\nabc\n-----END PRIVATE KEY-----\n"}`

func TestConfigGoogle_FluxoCompleto(t *testing.T) {
	// Arrange
	repo := &repoConfigFake{}
	var verificado configplanilha.Google
	h := Rotas{JWT: novoJWT(t), Config: ConfigGoogleHandler(repo, segredoTeste, func(_ context.Context, c configplanilha.Google) error {
		verificado = c
		return nil
	})}.Handler()
	tok := tokenDe(t, PapelAdmin)
	corpo, _ := json.Marshal(map[string]string{"spreadsheet_id": " 1AbC_d-E ", "service_account_json": credencial})
	// Act
	put := pedir(h, http.MethodPut, "/api/v1/google-spreadsheet-config", tok, corpo, nil)
	get := pedir(h, http.MethodGet, "/api/v1/google-spreadsheet-config", tok, nil, nil)
	del := pedir(h, http.MethodDelete, "/api/v1/google-spreadsheet-config", tok, nil, nil)
	// Assert
	if put.Code != 200 || verificado.SpreadsheetID != "1AbC_d-E" {
		t.Fatalf("put: %d %s", put.Code, put.Body)
	}
	aberto, err := configplanilha.Decifrar(segredoTeste, repo.salvo, "1AbC_d-E", configplanilha.VersaoChave)
	if err != nil || aberto.CredenciaisJSON != credencial {
		t.Errorf("cifrado: %v", err)
	}
	if get.Code != 200 || strings.Contains(get.Body.String(), "PRIVATE") || !strings.Contains(get.Body.String(), `"habilitado":true`) {
		t.Errorf("get: %s", get.Body)
	}
	if del.Code != 204 || !repo.desligou {
		t.Errorf("delete: %d", del.Code)
	}
}

func TestConfigGoogle_Recusas(t *testing.T) {
	falhaGoogle := func(context.Context, configplanilha.Google) error { return errors.New("403 PERMISSION_DENIED") }
	cabecalho := func(context.Context, configplanilha.Google) error {
		return fmt.Errorf("aba %q: %w", "Fones de Ouvido", sheets.ErrCabecalho)
	}
	casos := []struct {
		nome      string
		corpo     string
		verificar VerificarGoogle
		status    int
		contem    string
	}{
		{"campo desconhecido", `{"spreadsheet_id":"a","service_account_json":"{}","x":1}`, nil, 400, probConfigInvalida},
		{"url no lugar do id", `{"spreadsheet_id":"https://docs.google.com/x","service_account_json":` + jsonString(credencial) + `}`, nil, 400, "spreadsheet_id"},
		{"sem chave", `{"spreadsheet_id":"a","service_account_json":"{\"client_email\":\"a\"}"}`, nil, 400, "private_key"},
		{"google recusou", `{"spreadsheet_id":"a","service_account_json":` + jsonString(credencial) + `}`, falhaGoogle, 400, "compartilhe"},
		{"cabecalho divergente", `{"spreadsheet_id":"a","service_account_json":` + jsonString(credencial) + `}`, cabecalho, 400, "cabecalho"},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			// Arrange
			repo := &repoConfigFake{}
			v := c.verificar
			if v == nil {
				v = func(context.Context, configplanilha.Google) error { return nil }
			}
			h := Rotas{JWT: novoJWT(t), Config: ConfigGoogleHandler(repo, segredoTeste, v)}.Handler()
			// Act
			w := pedir(h, http.MethodPut, "/api/v1/google-spreadsheet-config", tokenDe(t, PapelAdmin), []byte(c.corpo), nil)
			// Assert
			if w.Code != c.status || !strings.Contains(w.Body.String(), c.contem) || repo.salvo != nil {
				t.Errorf("%d %s", w.Code, w.Body)
			}
		})
	}
}

func TestConfigGoogle_SoAdmin(t *testing.T) {
	// Arrange
	h := Rotas{JWT: novoJWT(t), Config: ConfigGoogleHandler(&repoConfigFake{}, segredoTeste, nil)}.Handler()
	// Act
	w := pedir(h, http.MethodGet, "/api/v1/google-spreadsheet-config", tokenDe(t, PapelOperador), nil, nil)
	// Assert
	if w.Code != 403 {
		t.Errorf("status %d", w.Code)
	}
}

func jsonString(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

// ---- presign, local upload, dev token ----

func TestPresign(t *testing.T) {
	// Arrange
	local, err := storage.NovoLocal("http://127.0.0.1:8080/api/v1/local-uploads", "https://fotos.loja.test/", []string{"fotos.loja.test"})
	if err != nil {
		t.Fatal(err)
	}
	h := Rotas{JWT: novoJWT(t), Presign: PresignHandler(local)}.Handler()
	tok := tokenDe(t, PapelOperador)
	// Act
	ok := pedir(h, http.MethodPost, "/api/v1/presign", tok, []byte(`{"filename":"foto-1.jpg","contentType":"image/jpeg","size":1024}`), nil)
	alias := pedir(h, http.MethodPost, "/presign", tok, []byte(`{"filename":"qrcode.png","contentType":"image/png","size":10}`), nil)
	grande := pedir(h, http.MethodPost, "/api/v1/presign", tok, []byte(`{"filename":"a.jpg","contentType":"image/jpeg","size":3145728}`), nil)
	tipo := pedir(h, http.MethodPost, "/api/v1/presign", tok, []byte(`{"filename":"a.gif","contentType":"image/gif","size":10}`), nil)
	troca := pedir(h, http.MethodPost, "/api/v1/presign", tok, []byte(`{"filename":"a.png","contentType":"image/jpeg","size":10}`), nil)
	caminho := pedir(h, http.MethodPost, "/api/v1/presign", tok, []byte(`{"filename":"../a.jpg","contentType":"image/jpeg","size":10}`), nil)
	extra := pedir(h, http.MethodPost, "/api/v1/presign", tok, []byte(`{"filename":"a.jpg","contentType":"image/jpeg","size":10,"key":"x"}`), nil)
	enorme := pedir(h, http.MethodPost, "/api/v1/presign", tok, bytes.Repeat([]byte(" "), 9<<10), nil)
	// Assert
	var resp map[string]any
	_ = json.Unmarshal(ok.Body.Bytes(), &resp)
	public, _ := resp["publicUrl"].(string)
	if ok.Code != 200 || resp["method"] != "PUT" || !strings.HasPrefix(public, "https://fotos.loja.test/captures/") ||
		!strings.HasPrefix(resp["url"].(string), "http://127.0.0.1:8080/api/v1/local-uploads/captures/") {
		t.Errorf("ok: %d %s", ok.Code, ok.Body)
	}
	if alias.Code != 200 || grande.Code != 413 || tipo.Code != 400 || troca.Code != 400 || caminho.Code != 400 || extra.Code != 400 || enorme.Code != 413 {
		t.Errorf("alias=%d grande=%d tipo=%d troca=%d caminho=%d extra=%d enorme=%d",
			alias.Code, grande.Code, tipo.Code, troca.Code, caminho.Code, extra.Code, enorme.Code)
	}
}

func TestStorageLocal_BasePublicaPrecisaPassarNoContrato(t *testing.T) {
	hosts := []string{"fotos.loja.test"}
	for _, base := range []string{"http://fotos.loja.test", "https://fotos.loja.test:8443", "https://outro.test", "https://fotos.loja.test/api"} {
		// Arrange + Act
		_, err := storage.NovoLocal("http://127.0.0.1:8080/u", base, hosts)
		// Assert
		if err == nil {
			t.Errorf("%q aceito", base)
		}
	}
	if _, err := storage.NovoLocal("ftp://x", "https://fotos.loja.test", hosts); err == nil {
		t.Error("base de upload ftp aceita")
	}
}

func pngValido(t *testing.T) []byte {
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewRGBA(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestUploadLocal(t *testing.T) {
	// Arrange
	dir := t.TempDir()
	h := Rotas{JWT: novoJWT(t), Upload: UploadLocalHandler(dir)}.Handler()
	put := func(chave, tipo string, corpo []byte) int {
		r := httptest.NewRequest(http.MethodPut, "/api/v1/local-uploads/"+chave, bytes.NewReader(corpo))
		r.Header.Set("Content-Type", tipo)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Code
	}
	imagem := pngValido(t)
	// Act + Assert
	if c := put("captures/u1/qrcode.png", "image/png", imagem); c != 201 {
		t.Fatalf("put: %d", c)
	}
	if c := put("captures/u1/qrcode.png", "image/png", imagem); c != 409 {
		t.Errorf("sobrescrita: %d", c)
	}
	if c := put("captures/u2/foto.jpg", "image/jpeg", imagem); c != 415 {
		t.Errorf("png declarado como jpeg: %d", c)
	}
	if c := put("captures/u3/foto.png", "image/png", []byte("<html>")); c != 415 {
		t.Errorf("html: %d", c)
	}
	if c := put("captures/u4/foto.png", "image/png", bytes.Repeat([]byte{0}, storage.MaxImagemBytes+1)); c != 413 {
		t.Errorf("grande: %d", c)
	}
	if c := put("captures/u5/foto.gif", "image/gif", imagem); c != 415 {
		t.Errorf("gif: %d", c)
	}
	for _, ruim := range []string{"outra/a.png", "captures/../a.png", "captures//a.png", "captures/a\\b.png", "captures/a:b.png"} {
		// 404 do handler ou 301 do ServeMux, que limpa o caminho: nunca grava.
		if c := put(ruim, "image/png", imagem); c != 404 && c != 301 {
			t.Errorf("%q: %d", ruim, c)
		}
	}
	get := pedir(h, http.MethodGet, "/api/v1/local-uploads/captures/u1/qrcode.png", "", nil, nil)
	if get.Code != 200 || !bytes.Equal(get.Body.Bytes(), imagem) || !strings.Contains(get.Header().Get("Cache-Control"), "immutable") {
		t.Errorf("get: %d %v", get.Code, get.Header())
	}
	publico := pedir(h, http.MethodGet, "/captures/u1/qrcode.png", "", nil, nil)
	if publico.Code != 200 || !bytes.Equal(publico.Body.Bytes(), imagem) {
		t.Errorf("GET /captures: %d", publico.Code)
	}
	if w := pedir(h, http.MethodPut, "/captures/u9/a.png", "", imagem, map[string]string{"Content-Type": "image/png"}); w.Code == 201 {
		t.Error("PUT pelo caminho publico gravou")
	}
	if w := pedir(h, http.MethodDelete, "/api/v1/local-uploads/captures/u1/qrcode.png", "", nil, nil); w.Code != 405 {
		t.Errorf("delete: %d", w.Code)
	}
	if w := pedir(h, http.MethodGet, "/api/v1/local-uploads/captures/nada.png", "", nil, nil); w.Code != 404 {
		t.Errorf("inexistente: %d", w.Code)
	}
	entradas, _ := os.ReadDir(filepath.Join(dir, "captures", "u1"))
	if len(entradas) != 1 {
		t.Errorf("sobrou temporario: %d arquivos", len(entradas))
	}
}

func TestTokenDev(t *testing.T) {
	h := Rotas{JWT: novoJWT(t), TokenDev: TokenDevHandler(segredoTeste)}.Handler()
	pedirDe := func(remoto, host, query string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodGet, "/api/v1/dev/token"+query, nil)
		r.RemoteAddr, r.Host = remoto, host
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	// Arrange + Act
	ok := pedirDe("127.0.0.1:5000", "localhost:8080", "?papel=tecnico")
	remoto := pedirDe("10.0.0.5:5000", "localhost:8080", "")
	hostFalso := pedirDe("127.0.0.1:5000", "loja.com", "")
	papel := pedirDe("[::1]:5000", "127.0.0.1:8080", "?papel=root")
	// Assert
	var resp map[string]string
	_ = json.Unmarshal(ok.Body.Bytes(), &resp)
	if ok.Code != 200 || resp["papel"] != "tecnico" {
		t.Fatalf("ok: %d %s", ok.Code, ok.Body)
	}
	usa := pedir(Rotas{JWT: novoJWT(t), Capturas: NovoCapturaHandler(&repoCapturasFake{}, "local", []string{hostBlob})}.Handler(),
		http.MethodPost, "/api/v1/capturas", resp["token"], osJSON(), nil)
	if usa.Code != 201 {
		t.Errorf("token dev nao autenticou: %d", usa.Code)
	}
	if remoto.Code != 403 || hostFalso.Code != 403 || papel.Code != 400 {
		t.Errorf("remoto=%d host=%d papel=%d", remoto.Code, hostFalso.Code, papel.Code)
	}
}

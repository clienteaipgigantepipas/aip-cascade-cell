package gateway

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"aipcell/captura/internal/domain"
	"aipcell/captura/internal/repository"
)

func TestCriar_ProdutoValido201(t *testing.T) {
	// Arrange
	repo := &repoCapturasFake{}
	h := rotasCom(t, repo)
	// Act
	w := pedir(h, http.MethodPost, "/api/v1/capturas", tokenDe(t, PapelOperador), produtoJSON(nil), nil)
	// Assert
	if w.Code != http.StatusCreated {
		t.Fatalf("status %d: %s", w.Code, w.Body)
	}
	var g repository.CapturaGravada
	_ = json.Unmarshal(w.Body.Bytes(), &g)
	if g.ID != "id-1" || g.Status != "PENDING" || w.Header().Get("Location") != "/api/v1/capturas/id-1" {
		t.Errorf("resposta = %+v", g)
	}
	n := repo.criadas[0]
	if n.Aba != "Fones de Ouvido" || n.FotoPrincipal != fotoOK || n.Tipo != "PRODUTO" {
		t.Errorf("gravada = %+v", n)
	}
	var payload domain.Captura
	if err := json.Unmarshal(n.Payload, &payload); err != nil || payload.Locacao != "Prateleira A2 (Fones)" {
		t.Errorf("payload = %+v %v", payload, err)
	}
}

func TestCriar_GuardaAHoraDaCapturaDoAparelho(t *testing.T) {
	// Arrange
	repo := &repoCapturasFake{}
	h := rotasCom(t, repo)
	feita := time.Now().Add(-3 * time.Hour).Truncate(time.Second)
	// Act
	w := pedir(h, http.MethodPost, "/api/v1/capturas", tokenDe(t, PapelOperador), produtoJSON(nil),
		map[string]string{"X-Captured-At": feita.Format(time.RFC3339)})
	// Assert
	if w.Code != http.StatusCreated {
		t.Fatalf("status %d: %s", w.Code, w.Body)
	}
	if got := repo.criadas[0].CapturadoEm; got == nil || !got.Equal(feita) {
		t.Errorf("CapturadoEm = %v, quer %v", got, feita)
	}
}

func TestHorarioCaptura_RelogioRuimUsaAHoraDeChegada(t *testing.T) {
	agora := time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)
	casos := map[string]bool{
		"":                          false,
		"ontem":                     false,
		"2026-12-31T12:10:00Z":      false, // future beyond the 5 min tolerance
		"2026-12-31T12:04:00Z":      true,  // small clock skew is accepted
		"2026-01-01T00:00:00Z":      false, // older than 90 days
		"2026-12-31T08:00:00-03:00": true,
	}
	for valor, aceito := range casos {
		if got := horarioCaptura(valor, agora); (got != nil) != aceito {
			t.Errorf("%q: %v", valor, got)
		}
	}
}

func TestCriar_AliasDaEspecificacao(t *testing.T) {
	// Arrange
	h := rotasCom(t, &repoCapturasFake{})
	// Act
	w := pedir(h, http.MethodPost, "/captura", tokenDe(t, PapelAdmin), produtoJSON(nil), nil)
	// Assert
	if w.Code != http.StatusCreated {
		t.Errorf("status %d", w.Code)
	}
}

func TestCriar_CaracteresReaisNaoSaoRecusados(t *testing.T) {
	for _, v := range []string{"Prateleira A2 (Fones)", "iPhone 13 / Tela", "Bancada-1 / Gaveta 3º", "Vitrine Ç & Ã"} {
		// Arrange
		repo := &repoCapturasFake{}
		corpo := produtoJSON(func(m map[string]any) { m["locacao"], m["modelo"] = v, v })
		// Act
		w := pedir(rotasCom(t, repo), http.MethodPost, "/api/v1/capturas", tokenDe(t, PapelOperador), corpo, nil)
		// Assert
		if w.Code != http.StatusCreated {
			t.Errorf("%q recusado: %d %s", v, w.Code, w.Body)
		}
	}
}

func TestCriar_CampoInvalido400ComCaminho(t *testing.T) {
	// Arrange
	corpo := produtoJSON(func(m map[string]any) {
		m["preco_centavos"] = 39.9
		m["fotos"] = []string{"https://evil.test/captures/a.jpg"}
		m["NOME"] = "x"
	})
	// Act
	w := pedir(rotasCom(t, &repoCapturasFake{}), http.MethodPost, "/api/v1/capturas", tokenDe(t, PapelOperador), corpo, nil)
	// Assert
	p := problemaDe(t, w)
	if w.Code != http.StatusBadRequest || p.Type != probPayloadInvalido {
		t.Fatalf("%d %+v", w.Code, p)
	}
	campos := map[string]string{}
	for _, e := range p.Erros {
		campos[e.Campo] = e.Codigo
	}
	if campos["preco_centavos"] != "tipo" || campos["NOME"] != "desconhecido" {
		t.Errorf("erros = %v", p.Erros)
	}
}

func TestCriar_FotoForaDoStorageRecusada(t *testing.T) {
	// Arrange
	corpo := produtoJSON(func(m map[string]any) { m["fotos"] = []string{"https://evil.test/captures/a.jpg"} })
	// Act
	w := pedir(rotasCom(t, &repoCapturasFake{}), http.MethodPost, "/api/v1/capturas", tokenDe(t, PapelOperador), corpo, nil)
	// Assert
	p := problemaDe(t, w)
	if w.Code != 400 || len(p.Erros) != 1 || p.Erros[0].Campo != "fotos.0" || p.Erros[0].Codigo != "nao_permitido" {
		t.Errorf("%d %+v", w.Code, p.Erros)
	}
}

func TestCriar_Duplicado409ComOriginal(t *testing.T) {
	// Arrange
	original := repository.CapturaGravada{ID: "orig", RequestID: uuid.NewString(), Status: "SYNCED", CriadoEm: time.Now()}
	h := rotasCom(t, &repoCapturasFake{existente: &original})
	// Act
	w := pedir(h, http.MethodPost, "/api/v1/capturas", tokenDe(t, PapelOperador), produtoJSON(nil), nil)
	// Assert
	p := problemaDe(t, w)
	if w.Code != http.StatusConflict || p.Type != probDuplicado {
		t.Fatalf("%d %+v", w.Code, p)
	}
	captura, _ := p.Captura.(map[string]any)
	if captura["id"] != "orig" || captura["status"] != "SYNCED" {
		t.Errorf("captura = %v", p.Captura)
	}
}

func TestCriar_IdempotencyKeyTemQueBaterComOCorpo(t *testing.T) {
	// Arrange
	id := uuid.NewString()
	corpo := produtoJSON(func(m map[string]any) { m["request_id"] = id })
	h := rotasCom(t, &repoCapturasFake{})
	// Act
	diferente := pedir(h, http.MethodPost, "/api/v1/capturas", tokenDe(t, PapelOperador), corpo, map[string]string{"X-Idempotency-Key": uuid.NewString()})
	igual := pedir(h, http.MethodPost, "/api/v1/capturas", tokenDe(t, PapelOperador), corpo, map[string]string{"X-Idempotency-Key": strings.ToUpper(id)})
	// Assert
	if diferente.Code != 400 || problemaDe(t, diferente).Type != probIdempotencia {
		t.Errorf("diferente: %d", diferente.Code)
	}
	if igual.Code != http.StatusCreated {
		t.Errorf("igual: %d %s", igual.Code, igual.Body)
	}
}

func TestCriar_PapeisPorTipo(t *testing.T) {
	casos := []struct {
		papel  string
		corpo  []byte
		status int
	}{
		{PapelOperador, produtoJSON(nil), 201},
		{PapelAdmin, produtoJSON(nil), 201},
		{PapelTecnico, produtoJSON(nil), 403},
		{PapelTecnico, osJSON(), 201},
		{PapelOperador, osJSON(), 201},
		{"visitante", osJSON(), 403},
	}
	for _, c := range casos {
		// Arrange + Act
		w := pedir(rotasCom(t, &repoCapturasFake{}), http.MethodPost, "/api/v1/capturas", tokenDe(t, c.papel), c.corpo, nil)
		// Assert
		if w.Code != c.status {
			t.Errorf("%s: %d, esperado %d (%s)", c.papel, w.Code, c.status, w.Body)
		}
	}
}

func TestCriar_SubPrecisaSerUUID(t *testing.T) {
	// Arrange
	tok := token(t, "operador-1", PapelOperador, time.Hour)
	// Act
	w := pedir(rotasCom(t, &repoCapturasFake{}), http.MethodPost, "/api/v1/capturas", tok, produtoJSON(nil), nil)
	// Assert
	if w.Code != http.StatusUnauthorized {
		t.Errorf("status %d", w.Code)
	}
}

func TestCriar_CorpoGrandeTipoErradoEJSONQuebrado(t *testing.T) {
	// Arrange
	h := rotasCom(t, &repoCapturasFake{})
	tok := tokenDe(t, PapelOperador)
	grande := produtoJSON(func(m map[string]any) { m["nome"] = strings.Repeat("a", 17<<10) })
	// Act
	w413 := pedir(h, http.MethodPost, "/api/v1/capturas", tok, grande, nil)
	w415 := pedir(h, http.MethodPost, "/api/v1/capturas", tok, produtoJSON(nil), map[string]string{"Content-Type": "text/plain"})
	w400 := pedir(h, http.MethodPost, "/api/v1/capturas", tok, []byte(`{"sku":`), nil)
	// Assert
	if w413.Code != 413 || w415.Code != 415 || w400.Code != 400 {
		t.Errorf("413=%d 415=%d 400=%d", w413.Code, w415.Code, w400.Code)
	}
	if p := problemaDe(t, w400); len(p.Erros) != 1 || p.Erros[0].Codigo != domain.CodigoJSON {
		t.Errorf("json quebrado: %+v", p)
	}
}

func TestCriar_ErrosDoRepositorio(t *testing.T) {
	// Arrange
	aba := rotasCom(t, &repoCapturasFake{err: repository.ErrAbaInexistente})
	banco := rotasCom(t, &repoCapturasFake{err: errors.New("conexao recusada senha=xyz")})
	tok := tokenDe(t, PapelOperador)
	// Act
	wAba := pedir(aba, http.MethodPost, "/api/v1/capturas", tok, produtoJSON(nil), nil)
	wBanco := pedir(banco, http.MethodPost, "/api/v1/capturas", tok, produtoJSON(nil), nil)
	// Assert
	if wAba.Code != 400 || problemaDe(t, wAba).Erros[0].Campo != "categoria" {
		t.Errorf("aba: %d %s", wAba.Code, wAba.Body)
	}
	if wBanco.Code != 500 || strings.Contains(wBanco.Body.String(), "senha") {
		t.Errorf("banco: %d %s", wBanco.Code, wBanco.Body)
	}
}

func TestListar_FiltrosECursor(t *testing.T) {
	// Arrange
	agora := time.Now().UTC()
	repo := &repoCapturasFake{lista: []repository.ResumoCaptura{{ID: "a", CriadoEm: agora}, {ID: "b", CriadoEm: agora.Add(-time.Minute)}}}
	h := rotasCom(t, repo)
	tok := tokenDe(t, PapelTecnico)
	// Act
	w := pedir(h, http.MethodGet, "/api/v1/capturas?categoria=fones&limite=2&antes="+agora.Format(time.RFC3339Nano), tok, nil, nil)
	// Assert
	if w.Code != 200 {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	var resp struct {
		Capturas []repository.ResumoCaptura `json:"capturas"`
		Proximo  string                     `json:"proximo"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &resp)
	if len(resp.Capturas) != 2 || resp.Proximo == "" || repo.filtro.Categoria != "fones" || repo.filtro.Limite != 2 || repo.filtro.Antes == nil {
		t.Errorf("resp=%+v filtro=%+v", resp, repo.filtro)
	}
}

func TestListar_ParametrosInvalidos(t *testing.T) {
	h := rotasCom(t, &repoCapturasFake{})
	tok := tokenDe(t, PapelOperador)
	for _, q := range []string{"categoria=celulares", "limite=0", "limite=101", "limite=x", "antes=ontem", "pagina=2"} {
		// Arrange + Act
		w := pedir(h, http.MethodGet, "/api/v1/capturas?"+q, tok, nil, nil)
		// Assert
		if w.Code != 400 {
			t.Errorf("%s: %d", q, w.Code)
		}
	}
	if w := pedir(rotasCom(t, &repoCapturasFake{err: errors.New("x")}), http.MethodGet, "/api/v1/capturas", tok, nil, nil); w.Code != 500 {
		t.Errorf("erro do banco: %d", w.Code)
	}
}

func TestExistentes_DevolveSoAsQueAindaEstaoGuardadas(t *testing.T) {
	// Arrange
	a, b := uuid.NewString(), uuid.NewString()
	repo := &repoCapturasFake{guardados: map[string]bool{a: true}}
	h := rotasCom(t, repo)
	// Act
	w := pedir(h, http.MethodGet, "/api/v1/capturas/existentes?ids="+a+","+b, tokenDe(t, PapelOperador), nil, nil)
	// Assert
	if w.Code != http.StatusOK {
		t.Fatalf("status %d: %s", w.Code, w.Body)
	}
	var corpo struct{ Existentes []string }
	_ = json.Unmarshal(w.Body.Bytes(), &corpo)
	if len(corpo.Existentes) != 1 || corpo.Existentes[0] != a {
		t.Errorf("existentes = %v", corpo.Existentes)
	}
}

func TestExistentes_RecusaIdInvalidoExcessoESemToken(t *testing.T) {
	// Arrange
	h := rotasCom(t, &repoCapturasFake{})
	muitos := make([]string, 51)
	for i := range muitos {
		muitos[i] = uuid.NewString()
	}
	// Act + Assert
	if w := pedir(h, http.MethodGet, "/api/v1/capturas/existentes?ids=nao-uuid", tokenDe(t, PapelOperador), nil, nil); w.Code != http.StatusBadRequest {
		t.Errorf("id invalido: %d", w.Code)
	}
	if w := pedir(h, http.MethodGet, "/api/v1/capturas/existentes?ids="+strings.Join(muitos, ","), tokenDe(t, PapelOperador), nil, nil); w.Code != http.StatusBadRequest {
		t.Errorf("51 ids: %d", w.Code)
	}
	if w := pedir(h, http.MethodGet, "/api/v1/capturas/existentes?ids="+uuid.NewString(), "", nil, nil); w.Code != http.StatusUnauthorized {
		t.Errorf("sem token: %d", w.Code)
	}
}

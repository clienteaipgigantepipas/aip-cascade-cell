package gateway

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"

	"aipcell/captura/internal/repository"
)

var segredoTeste = []byte("segredo-de-teste-com-mais-de-32-bytes!!")

const (
	hostBlob = "*.blob.upstash.io"
	fotoOK   = "https://loja.blob.upstash.io/captures/a1/foto1.jpg"
)

func token(t *testing.T, sub string, papel any, exp time.Duration) string {
	t.Helper()
	claims := jwt.MapClaims{"sub": sub, "exp": time.Now().Add(exp).Unix()}
	if papel != nil {
		claims["role"] = papel
	}
	s, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString(segredoTeste)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func tokenDe(t *testing.T, papel string) string { return token(t, uuid.NewString(), papel, time.Hour) }

func novoJWT(t *testing.T) *JWT {
	t.Helper()
	j, err := NovoJWT(segredoTeste)
	if err != nil {
		t.Fatal(err)
	}
	return j
}

func produtoJSON(alterar func(map[string]any)) []byte {
	c := map[string]any{
		"request_id": uuid.NewString(), "categoria": "fones", "tipo": "PRODUTO", "subcategoria": "TWS",
		"sku": "FON-TWS-001", "nome": "Fone TWS Pro", "modelo": "iPhone 13 / Tela",
		"locacao": "Prateleira A2 (Fones)", "preco_centavos": 3990, "quantidade": 2, "estado": "NOVO",
		"fotos": []string{fotoOK},
	}
	if alterar != nil {
		alterar(c)
	}
	b, _ := json.Marshal(c)
	return b
}

func osJSON() []byte {
	b, _ := json.Marshal(map[string]any{
		"request_id": uuid.NewString(), "categoria": "assistencia_tecnica", "tipo": "OS",
		"sku": "OS-0042", "nome": "Troca de tela", "locacao": "Bancada 1 / Gaveta 3", "preco_centavos": 45000,
		"fotos": []string{fotoOK},
		"os": map[string]any{"servico": "TROCA_TELA", "defeito": "Tela trincada", "aparelho_modelo": "iPhone 13 / Tela",
			"cliente_nome": "José da Silva", "cliente_telefone": "(11) 98765-4321"},
	})
	return b
}

type repoCapturasFake struct {
	criadas   []repository.NovaCaptura
	existente *repository.CapturaGravada
	err       error
	lista     []repository.ResumoCaptura
	filtro    repository.FiltroCapturas
	guardados map[string]bool
	consulta  []string
}

func (r *repoCapturasFake) CapturasExistentes(_ context.Context, ids []string) ([]string, error) {
	r.consulta = ids
	if r.err != nil {
		return nil, r.err
	}
	out := []string{}
	for _, id := range ids {
		if r.guardados[id] {
			out = append(out, id)
		}
	}
	return out, nil
}

func (r *repoCapturasFake) CriarCaptura(_ context.Context, modo string, n repository.NovaCaptura) (repository.CapturaGravada, bool, error) {
	if r.err != nil {
		return repository.CapturaGravada{}, false, r.err
	}
	if r.existente != nil {
		return *r.existente, false, nil
	}
	r.criadas = append(r.criadas, n)
	return repository.CapturaGravada{ID: "id-1", RequestID: n.RequestID, Categoria: n.Categoria, Status: "PENDING", CriadoEm: time.Now()}, true, nil
}

func (r *repoCapturasFake) ListarCapturas(_ context.Context, f repository.FiltroCapturas) ([]repository.ResumoCaptura, error) {
	r.filtro = f
	return r.lista, r.err
}

func rotasCom(t *testing.T, repo RepoCapturas) http.Handler {
	t.Helper()
	return Rotas{JWT: novoJWT(t), Capturas: NovoCapturaHandler(repo, "google", []string{hostBlob}),
		Ping: func(context.Context) error { return nil }}.Handler()
}

func pedir(h http.Handler, metodo, alvo, tok string, corpo []byte, cab map[string]string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(metodo, alvo, bytes.NewReader(corpo))
	if corpo != nil {
		r.Header.Set("Content-Type", "application/json")
	}
	if tok != "" {
		r.Header.Set("Authorization", "Bearer "+tok)
	}
	for k, v := range cab {
		r.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func problemaDe(t *testing.T, w *httptest.ResponseRecorder) Problema {
	t.Helper()
	if ct := w.Header().Get("Content-Type"); ct != "application/problem+json" {
		t.Fatalf("Content-Type = %q (status %d, corpo %s)", ct, w.Code, w.Body)
	}
	var p Problema
	if err := json.Unmarshal(w.Body.Bytes(), &p); err != nil {
		t.Fatal(err)
	}
	return p
}

package gateway

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
)

func protegido(t *testing.T, papeis ...string) http.Handler {
	return novoJWT(t).Exigir(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u, _ := UsuarioDoContexto(r.Context())
		_, _ = w.Write([]byte(u.ID))
	}), papeis...)
}

func TestJWT_Recusas(t *testing.T) {
	hs512, _ := jwt.NewWithClaims(jwt.SigningMethodHS512, jwt.MapClaims{"sub": "a", "role": "admin", "exp": time.Now().Add(time.Hour).Unix()}).SignedString(segredoTeste)
	outraChave, _ := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{"sub": "a", "role": "admin", "exp": time.Now().Add(time.Hour).Unix()}).SignedString([]byte(strings.Repeat("x", 40)))
	semExp, _ := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{"sub": "a", "role": "admin"}).SignedString(segredoTeste)
	nenhum, _ := jwt.NewWithClaims(jwt.SigningMethodNone, jwt.MapClaims{"sub": "a", "role": "admin", "exp": time.Now().Add(time.Hour).Unix()}).SignedString(jwt.UnsafeAllowNoneSignatureType)
	casos := []struct {
		nome, auth string
		status     int
		tipo       string
	}{
		{"sem cabecalho", "", 401, probSemToken},
		{"esquema basic", "Basic abc", 401, probSemToken},
		{"bearer vazio", "Bearer   ", 401, probSemToken},
		{"HS512", "Bearer " + hs512, 401, probTokenInvalido},
		{"alg none", "Bearer " + nenhum, 401, probTokenInvalido},
		{"outra chave", "Bearer " + outraChave, 401, probTokenInvalido},
		{"sem exp", "Bearer " + semExp, 401, probTokenInvalido},
		{"expirado", "Bearer " + token(t, "a", "admin", -time.Minute), 401, probTokenInvalido},
		{"sem sub", "Bearer " + token(t, " ", "admin", time.Hour), 401, probTokenInvalido},
		{"sem papel", "Bearer " + token(t, "a", nil, time.Hour), 403, probProibido},
		{"papel errado", "Bearer " + token(t, "a", "tecnico", time.Hour), 403, probProibido},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			// Arrange
			r := httptest.NewRequest(http.MethodGet, "/", nil)
			if c.auth != "" {
				r.Header.Set("Authorization", c.auth)
			}
			w := httptest.NewRecorder()
			// Act
			protegido(t, PapelAdmin).ServeHTTP(w, r)
			// Assert
			if w.Code != c.status || problemaDe(t, w).Type != c.tipo {
				t.Errorf("%d %s", w.Code, w.Body)
			}
		})
	}
}

func TestJWT_PapelEmListaEBearerMinusculo(t *testing.T) {
	// Arrange
	sub := uuid.NewString()
	tok := token(t, sub, []any{"tecnico", 7, "admin"}, time.Hour)
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	r.Header.Set("Authorization", "bearer "+tok)
	w := httptest.NewRecorder()
	// Act
	protegido(t, PapelAdmin).ServeHTTP(w, r)
	// Assert
	if w.Code != 200 || w.Body.String() != sub {
		t.Errorf("%d %s", w.Code, w.Body)
	}
}

func TestNovoJWT_SegredoCurto(t *testing.T) {
	// Arrange + Act
	_, err := NovoJWT([]byte("curto"))
	// Assert
	if err == nil {
		t.Error("segredo curto aceito")
	}
}

func TestParseOrigensCORS(t *testing.T) {
	// Arrange + Act
	ok, err := ParseOrigensCORS(" https://Loja.Exemplo.com.br/ ,http://localhost:3000,http://127.0.0.1:3000,https://loja.exemplo.com.br,")
	// Assert
	if err != nil || strings.Join(ok, " ") != "https://loja.exemplo.com.br http://localhost:3000 http://127.0.0.1:3000" {
		t.Errorf("%v %v", ok, err)
	}
	for _, ruim := range []string{"*", "https://*.loja.com", "http://loja.com", "https://loja.com/app", "https://loja.com?x=1",
		"https://u@loja.com", "https://loja.com:", "https://loja.com:abc", "ftp://loja.com", "loja.com"} {
		if _, err := ParseOrigensCORS(ruim); err == nil {
			t.Errorf("%q aceito", ruim)
		}
	}
}

func TestCORS(t *testing.T) {
	h := Rotas{JWT: novoJWT(t), Origens: []string{"https://loja.test"}, Ping: func(context.Context) error { return nil }}.Handler()
	preflight := func(origem string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodOptions, "/api/v1/capturas", nil)
		r.Header.Set("Origin", origem)
		r.Header.Set("Access-Control-Request-Method", "POST")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	// Arrange + Act
	permitido := preflight("https://LOJA.test")
	proibido := preflight("https://evil.test")
	r := httptest.NewRequest(http.MethodGet, "/health", nil)
	r.Header.Set("Origin", "https://loja.test")
	simples := httptest.NewRecorder()
	h.ServeHTTP(simples, r)
	// Assert
	if permitido.Code != 204 || permitido.Header().Get("Access-Control-Allow-Origin") != "https://loja.test" ||
		permitido.Header().Get("Access-Control-Max-Age") != "600" || !strings.Contains(permitido.Header().Get("Access-Control-Allow-Headers"), "X-Idempotency-Key") {
		t.Errorf("permitido: %d %v", permitido.Code, permitido.Header())
	}
	if proibido.Code != 403 || proibido.Header().Get("Access-Control-Allow-Origin") != "" {
		t.Errorf("proibido: %d", proibido.Code)
	}
	if simples.Header().Get("Access-Control-Allow-Origin") != "https://loja.test" || simples.Header().Get("Vary") != "Origin" {
		t.Errorf("simples: %v", simples.Header())
	}
	if simples.Header().Get("X-Content-Type-Options") != "nosniff" || simples.Header().Get("Cache-Control") != "no-store" {
		t.Errorf("cabecalhos de seguranca: %v", simples.Header())
	}
}

func TestLimitador_429ComRetryAfterEReposicao(t *testing.T) {
	// Arrange
	l, _ := NovoLimitador(2, nil)
	agora := time.Now()
	l.agora = func() time.Time { return agora }
	h := l.Middleware(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(204) }))
	pedirDe := func(ip string) int {
		r := httptest.NewRequest(http.MethodGet, "/", nil)
		r.RemoteAddr = ip + ":5000"
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code == 429 && w.Header().Get("Retry-After") != "60" {
			t.Error("429 sem Retry-After")
		}
		return w.Code
	}
	// Act + Assert
	if pedirDe("10.0.0.1") != 204 || pedirDe("10.0.0.1") != 204 || pedirDe("10.0.0.1") != 429 {
		t.Error("limite nao aplicado")
	}
	if pedirDe("10.0.0.2") != 204 {
		t.Error("outro IP afetado")
	}
	agora = agora.Add(30 * time.Second) // 2/min -> 1 token
	if pedirDe("10.0.0.1") != 204 || pedirDe("10.0.0.1") != 429 {
		t.Error("reposicao errada")
	}
	agora = agora.Add(11 * time.Minute)
	l.Limpar()
	if l.tamanho() != 0 {
		t.Errorf("baldes ociosos: %d", l.tamanho())
	}
}

func TestLimitador_XForwardedForSoDeProxyConfiavel(t *testing.T) {
	// Arrange
	l, err := NovoLimitador(1, []string{"10.0.0.0/8", "192.168.1.1"})
	if err != nil {
		t.Fatal(err)
	}
	ip := func(remoto, xff, real string) string {
		r := httptest.NewRequest(http.MethodGet, "/", nil)
		r.RemoteAddr = remoto
		if xff != "" {
			r.Header.Set("X-Forwarded-For", xff)
		}
		if real != "" {
			r.Header.Set("X-Real-IP", real)
		}
		return ipDoCliente(r, l.proxies)
	}
	// Act + Assert
	if got := ip("8.8.8.8:1", "1.2.3.4", ""); got != "8.8.8.8" {
		t.Errorf("cliente direto forjando XFF: %s", got)
	}
	if got := ip("10.1.1.1:1", "1.2.3.4, 10.2.2.2", ""); got != "1.2.3.4" {
		t.Errorf("atras de proxies: %s", got)
	}
	if got := ip("10.1.1.1:1", "lixo", ""); got != "10.1.1.1" {
		t.Errorf("XFF invalido: %s", got)
	}
	if got := ip("192.168.1.1:1", "", "5.6.7.8"); got != "5.6.7.8" {
		t.Errorf("X-Real-IP: %s", got)
	}
	if got := ip("10.1.1.1:1", "10.3.3.3", ""); got != "10.3.3.3" {
		t.Errorf("so proxies: %s", got)
	}
	if _, err := NovoLimitador(1, []string{"nao-e-ip"}); err == nil {
		t.Error("proxy invalido aceito")
	}
}

func TestLimitador_RodarLimpezaParaComOContexto(t *testing.T) {
	// Arrange
	l, _ := NovoLimitador(0, nil)
	ctx, cancel := context.WithCancel(context.Background())
	var wg sync.WaitGroup
	wg.Add(1)
	// Act
	go func() { defer wg.Done(); l.RodarLimpeza(ctx, time.Millisecond) }()
	time.Sleep(5 * time.Millisecond)
	cancel()
	wg.Wait()
	// Assert
	if l.capacidade != RequisicoesPorMinutoPadrao {
		t.Errorf("capacidade = %v", l.capacidade)
	}
}

func TestHealth(t *testing.T) {
	// Arrange
	ok := Rotas{JWT: novoJWT(t), Ping: func(context.Context) error { return nil }}.Handler()
	fora := Rotas{JWT: novoJWT(t), Ping: func(context.Context) error { return errors.New("x") }}.Handler()
	// Act
	wOK := pedir(ok, http.MethodGet, "/health", "", nil, nil)
	wFora := pedir(fora, http.MethodGet, "/health", "", nil, nil)
	wVivo := pedir(fora, http.MethodGet, "/health/live", "", nil, nil)
	// Assert
	if wOK.Code != 200 || wFora.Code != 503 || wVivo.Code != 200 {
		t.Errorf("ok=%d fora=%d vivo=%d", wOK.Code, wFora.Code, wVivo.Code)
	}
}

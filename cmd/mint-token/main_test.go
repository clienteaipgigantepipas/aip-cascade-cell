package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"

	"aipcell/captura/internal/gateway"
)

var segredo = "segredo-de-teste-com-mais-de-32-bytes!!"

func env(k string) string {
	if k == "JWT_SECRET" {
		return segredo
	}
	return ""
}

func TestRun_EmiteTokenQueOGatewayAceita(t *testing.T) {
	for _, papel := range []string{"operador", "tecnico", "admin"} {
		// Arrange
		var saida, erros bytes.Buffer
		sub := uuid.NewString()
		// Act
		err := run([]string{"-sub", sub, "-role", papel, "-days", "7"}, env, &saida, &erros, time.Now)
		// Assert
		if err != nil {
			t.Fatal(err)
		}
		tok := strings.TrimSpace(saida.String())
		j, _ := gateway.NovoJWT([]byte(segredo))
		var visto string
		h := j.Exigir(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			u, _ := gateway.UsuarioDoContexto(r.Context())
			visto = u.ID
		}), papel)
		r := httptest.NewRequest(http.MethodGet, "/", nil)
		r.Header.Set("Authorization", "Bearer "+tok)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != 200 || visto != sub {
			t.Errorf("%s: %d %s", papel, w.Code, w.Body)
		}
	}
}

func TestEmitir_ClaimsEValidade(t *testing.T) {
	// Arrange
	agora := time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)
	sub := strings.ToUpper(uuid.NewString())
	// Act
	tok, err := emitir([]byte(segredo), sub, "tecnico", 30, agora)
	// Assert
	if err != nil {
		t.Fatal(err)
	}
	claims := jwt.MapClaims{}
	_, _, err = jwt.NewParser().ParseUnverified(tok, claims)
	if err != nil {
		t.Fatal(err)
	}
	if claims["sub"] != strings.ToLower(sub) || claims["role"] != "tecnico" ||
		int64(claims["exp"].(float64)) != agora.Add(30*24*time.Hour).Unix() || int64(claims["iat"].(float64)) != agora.Unix() {
		t.Errorf("claims = %v", claims)
	}
}

func TestRun_Recusas(t *testing.T) {
	sub := uuid.NewString()
	casos := map[string][]string{
		"sem sub":           {"-role", "admin"},
		"sub nao uuid":      {"-sub", "joao", "-role", "admin"},
		"papel antigo":      {"-sub", sub, "-role", "operador_estoque"},
		"sem papel":         {"-sub", sub},
		"dias zero":         {"-sub", sub, "-role", "admin", "-days", "0"},
		"dias demais":       {"-sub", sub, "-role", "admin", "-days", "400"},
		"posicional":        {"-sub", sub, "-role", "admin", "extra"},
		"flag desconhecida": {"-x"},
	}
	for nome, args := range casos {
		// Arrange
		var saida, erros bytes.Buffer
		// Act
		err := run(args, env, &saida, &erros, time.Now)
		// Assert
		if err == nil || saida.Len() != 0 {
			t.Errorf("%s: err=%v saida=%q", nome, err, saida.String())
		}
	}
	semSegredo := func(string) string { return "curto" }
	if err := run([]string{"-sub", sub, "-role", "admin"}, semSegredo, &bytes.Buffer{}, &bytes.Buffer{}, time.Now); err == nil {
		t.Error("segredo curto aceito")
	}
	if err := run([]string{"-h"}, env, &bytes.Buffer{}, &bytes.Buffer{}, time.Now); err != nil {
		t.Errorf("-h: %v", err)
	}
}

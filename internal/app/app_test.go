package app

import (
	"context"
	"testing"

	"aipcell/captura/internal/configplanilha"
	"aipcell/captura/internal/repository"
	"aipcell/captura/internal/testdb"
)

func envDe(m map[string]string) func(string) string { return func(k string) string { return m[k] } }

const segredo = "segredo-de-teste-com-mais-de-32-bytes!!"

func TestLerComum_Padroes(t *testing.T) {
	// Arrange
	env := envDe(map[string]string{"DATABASE_URL": "postgres://x/y", "JWT_SECRET": segredo})
	// Act
	c, err := LerComum(env)
	// Assert
	if err != nil || c.Modo != "local" || c.CaminhoPlanilha != PlanilhaLocalPadrao {
		t.Errorf("%+v %v", c, err)
	}
}

func TestLerComum_Recusas(t *testing.T) {
	casos := map[string]map[string]string{
		"sem banco": {"JWT_SECRET": segredo},
		"segredo":   {"DATABASE_URL": "postgres://x/y", "JWT_SECRET": "curto"},
		"modo":      {"DATABASE_URL": "postgres://x/y", "JWT_SECRET": segredo, "SPREADSHEET_MODE": "excel"},
	}
	for nome, m := range casos {
		// Arrange + Act
		_, err := LerComum(envDe(m))
		// Assert
		if err == nil {
			t.Errorf("%s: aceito", nome)
		}
	}
	if c, err := LerComum(envDe(map[string]string{"DATABASE_URL": "u", "JWT_SECRET": segredo, "SPREADSHEET_MODE": " GOOGLE "})); err != nil || c.Modo != "google" {
		t.Errorf("google: %+v %v", c, err)
	}
}

func TestAbrirPoolENovoResolvedor(t *testing.T) {
	// Arrange
	url := testdb.URL(t)
	// Act
	pool, err := AbrirPool(context.Background(), url, 2)
	// Assert
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	repo := repository.Novo(pool)
	for _, modo := range []string{"local", "google"} {
		r, err := NovoResolvedor(Comum{Modo: modo, CaminhoPlanilha: t.TempDir() + "/p.xlsx", SegredoJWT: []byte(segredo)}, repo)
		if err != nil || r.Modo() != modo {
			t.Errorf("%s: %v", modo, err)
		}
	}
	if _, err := AbrirPool(context.Background(), "postgres://u:p@127.0.0.1:1/x?connect_timeout=1", 1); err == nil {
		t.Error("banco inexistente aceito")
	}
}

func TestVerificarGoogle_CredencialInvalida(t *testing.T) {
	// Arrange
	c := configplanilha.Google{SpreadsheetID: "x", CredenciaisJSON: `{"client_email":"a@b","private_key":"nao-e-pem"}`}
	// Act
	err := VerificarGoogle(context.Background(), c)
	// Assert
	if err == nil {
		t.Error("credencial invalida aceita")
	}
}

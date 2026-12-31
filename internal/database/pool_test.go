package database

import (
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
)

func TestConfigPool_ProtocoloSimplesESemChannelBinding(t *testing.T) {
	// Arrange
	u := "postgres://u:segredo@db.test:6543/app?sslmode=require&channel_binding=require"
	// Act
	cfg, err := ConfigPool(u, 4)
	// Assert
	if err != nil {
		t.Fatal(err)
	}
	if cfg.ConnConfig.DefaultQueryExecMode != pgx.QueryExecModeSimpleProtocol {
		t.Error("pool deveria usar o protocolo simples (pooler em modo transaction)")
	}
	if cfg.MaxConns != 4 || cfg.ConnConfig.Port != 6543 {
		t.Errorf("max=%d porta=%d", cfg.MaxConns, cfg.ConnConfig.Port)
	}
	if _, ok := cfg.ConnConfig.RuntimeParams["channel_binding"]; ok {
		t.Error("channel_binding deveria sair")
	}
}

func TestConfigPool_ErroNaoVazaSenha(t *testing.T) {
	// Arrange
	u := "postgres://u:senha-secreta@db.test:abc/app"
	// Act
	_, err := ConfigPool(u, 0)
	// Assert
	if err == nil || strings.Contains(err.Error(), "senha-secreta") {
		t.Errorf("err = %v", err)
	}
}

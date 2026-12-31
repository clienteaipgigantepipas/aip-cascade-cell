package domain

import (
	"slices"
	"strings"
	"testing"
)

func TestFormatarCentavos(t *testing.T) {
	casos := map[int64]string{
		0:          "R$ 0,00",
		5:          "R$ 0,05",
		3990:       "R$ 39,90",
		25000:      "R$ 250,00",
		123456:     "R$ 1.234,56",
		10000000:   "R$ 100.000,00",
		123456789:  "R$ 1.234.567,89",
		-3990:      "-R$ 39,90",
		1000000000: "R$ 10.000.000,00",
	}
	for centavos, esperado := range casos {
		// Arrange + Act
		obtido := FormatarCentavos(centavos)
		// Assert
		if obtido != esperado {
			t.Errorf("FormatarCentavos(%d) = %q, esperado %q", centavos, obtido, esperado)
		}
	}
}

func TestMascararTelefone(t *testing.T) {
	casos := map[string]string{
		"11987654321": "(11) 9****-4321",
		"1133334444":  "(11) ****-4444",
		"119":         "****",
		"":            "****",
		"11a87654321": "****",
	}
	for entrada, esperado := range casos {
		// Arrange + Act
		obtido := MascararTelefone(entrada)
		// Assert
		if obtido != esperado {
			t.Errorf("MascararTelefone(%q) = %q, esperado %q", entrada, obtido, esperado)
		}
	}
}

func TestMascararTelefone_NaoExpoeODigitoDoMeio(t *testing.T) {
	// Arrange
	telefone := "11912345678"
	// Act
	mascarado := MascararTelefone(telefone)
	// Assert
	for _, trecho := range []string{"1234", "2345", "3456", "912345"} {
		if strings.Contains(mascarado, trecho) {
			t.Errorf("mascara %q deixou %q visivel", mascarado, trecho)
		}
	}
}

func TestNomeServico(t *testing.T) {
	// Arrange + Act + Assert
	if got := NomeServico("TROCA_TELA"); got != "Troca de tela" {
		t.Errorf("TROCA_TELA = %q", got)
	}
	if got := NomeServico("NAO_EXISTE"); got != "NAO_EXISTE" {
		t.Errorf("codigo desconhecido = %q", got)
	}
}

func TestParseHostsBlob(t *testing.T) {
	// Arrange
	entrada := " fotos.AIPCELL.test , *.blob.upstash.io,,fotos.aipcell.test "
	// Act
	hosts, err := ParseHostsBlob(entrada)
	// Assert
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(hosts, []string{"fotos.aipcell.test", "*.blob.upstash.io"}) {
		t.Errorf("hosts = %v", hosts)
	}
}

func TestParseHostsBlob_RecusaHostInvalido(t *testing.T) {
	for _, entrada := range []string{"*.io", "https://fotos.test", "fotos.test:443", "*", "fo_tos.test", "-a.test"} {
		// Arrange + Act
		_, err := ParseHostsBlob(entrada)
		// Assert
		if err == nil {
			t.Errorf("%q deveria ser recusado", entrada)
		}
	}
}

func TestURLBlobValidaExportada(t *testing.T) {
	// Arrange
	hosts := []string{"*.blob.upstash.io"}
	// Act + Assert
	if !URLBlobValida("https://x.blob.upstash.io/captures/a/b.jpg", hosts) {
		t.Error("URL do storage recusada")
	}
	if URLBlobValida("https://x.blob.upstash.io/outra/b.jpg", hosts) {
		t.Error("URL fora de /captures/ aceita")
	}
	if URLBlobValida("https://x.blob.upstash.io/captures/a/b.jpg", nil) {
		t.Error("sem hosts deveria recusar")
	}
}

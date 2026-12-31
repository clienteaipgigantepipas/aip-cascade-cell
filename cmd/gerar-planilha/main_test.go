package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/xuri/excelize/v2"

	"aipcell/captura/internal/domain"
	"aipcell/captura/internal/drain"
	"aipcell/captura/internal/sheets"
)

func TestRun_GeraAbasECabecalhosQueOWorkerAceita(t *testing.T) {
	// Arrange
	caminho := filepath.Join(t.TempDir(), "modelo.xlsx")
	var saida bytes.Buffer
	// Act
	err := run([]string{"-saida", caminho}, &saida, &bytes.Buffer{})
	// Assert
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(saida.String(), "7 abas") {
		t.Errorf("saida = %q", saida.String())
	}
	f, err := excelize.OpenFile(caminho)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	nomes := f.GetSheetList()
	esperado := append(drain.AbasDoCatalogo(), abaLeiaMe)
	if strings.Join(nomes, "|") != strings.Join(esperado, "|") {
		t.Errorf("abas = %v", nomes)
	}
	local := sheets.NovaLocal(caminho)
	for _, aba := range drain.AbasDoCatalogo() {
		l, _ := sheets.LayoutDaAba(aba)
		linhas, err := local.LerTudo(context.Background(), aba, l.Largura())
		if err != nil || len(linhas) != 1 {
			t.Fatalf("%s: %v %v", aba, linhas, err)
		}
		if err := sheets.ValidarCabecalho(linhas[0], l); err != nil {
			t.Errorf("%s: %v", aba, err)
		}
		if p, _ := f.GetPanes(aba); !p.Freeze {
			t.Errorf("%s: cabecalho nao congelado", aba)
		}
	}
	// the worker prepares it again without complaining (same headers)
	if err := sheets.PrepararTodas(context.Background(), local, drain.AbasDoCatalogo()); err != nil {
		t.Errorf("PrepararTodas na planilha gerada: %v", err)
	}
}

func TestPlanilhaGerada_RecebeCapturaENaoPerdeFormatacao(t *testing.T) {
	// Arrange
	caminho := filepath.Join(t.TempDir(), "modelo.xlsx")
	if err := run([]string{"-saida", caminho}, &bytes.Buffer{}, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	c := domain.Captura{
		RequestID: "11111111-1111-4111-8111-111111111111", Categoria: "fones", Tipo: domain.TipoProduto,
		SKU: "00123", Nome: "Fone TWS", Locacao: "Prateleira A2 (Fones)",
		Fotos: []string{"https://b.blob.upstash.io/captures/a/foto-1.jpg"},
	}
	q, preco := int64(1), int64(3990)
	c.Quantidade, c.Estado, c.PrecoCentavos = &q, "NOVO", &preco
	linha, err := sheets.LinhaDaCaptura(c, time.Date(2026, 12, 29, 15, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	local := sheets.NovaLocal(caminho)
	// Act
	err = local.EscreverLinha(context.Background(), "Fones de Ouvido", 2, linha)
	// Assert
	if err != nil {
		t.Fatal(err)
	}
	f, _ := excelize.OpenFile(caminho)
	defer f.Close()
	if v, _ := f.GetCellValue("Fones de Ouvido", "A2"); v != "00123" {
		t.Errorf("SKU com zero a esquerda virou %q", v)
	}
	if v, _ := f.GetCellValue("Fones de Ouvido", "H2"); v != c.Fotos[0] {
		t.Errorf("FOTO 1 = %q", v)
	}
	estilo, _ := f.GetCellStyle("Fones de Ouvido", "A1")
	if estilo == 0 {
		t.Error("formatacao do cabecalho se perdeu depois da escrita")
	}
	if p, _ := f.GetPanes("Fones de Ouvido"); !p.Freeze {
		t.Error("painel congelado se perdeu")
	}
}

func TestRun_Recusas(t *testing.T) {
	// Arrange
	dir := t.TempDir()
	existente := filepath.Join(dir, "ja.xlsx")
	_ = os.WriteFile(existente, []byte("dados da loja"), 0o600)
	// Act + Assert
	if err := run([]string{"-saida", existente}, &bytes.Buffer{}, &bytes.Buffer{}); err == nil || !strings.Contains(err.Error(), "ja existe") {
		t.Errorf("sobrescreveu sem pedir: %v", err)
	}
	if b, _ := os.ReadFile(existente); string(b) != "dados da loja" {
		t.Error("arquivo existente foi alterado")
	}
	if err := run([]string{"-saida", existente, "-sobrescrever"}, &bytes.Buffer{}, &bytes.Buffer{}); err != nil {
		t.Errorf("-sobrescrever: %v", err)
	}
	if err := run([]string{"-saida", filepath.Join(dir, "x.csv")}, &bytes.Buffer{}, &bytes.Buffer{}); err == nil {
		t.Error("extensao errada aceita")
	}
	if err := run([]string{"-h"}, &bytes.Buffer{}, &bytes.Buffer{}); err != nil {
		t.Errorf("-h: %v", err)
	}
	if err := run([]string{"-x"}, &bytes.Buffer{}, &bytes.Buffer{}); err == nil {
		t.Error("flag desconhecida aceita")
	}
}

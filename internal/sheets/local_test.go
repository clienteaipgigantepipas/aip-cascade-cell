package sheets

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/xuri/excelize/v2"

	"aipcell/captura/internal/domain"
)

func abasDoCatalogo() []string {
	var abas []string
	for _, c := range domain.Categorias() {
		abas = append(abas, c.Aba)
	}
	return abas
}

func localPreparada(t *testing.T) *Local {
	t.Helper()
	l := NovaLocal(filepath.Join(t.TempDir(), "sub", "planilha.xlsx"))
	if err := PrepararTodas(context.Background(), l, abasDoCatalogo()); err != nil {
		t.Fatal(err)
	}
	return l
}

func TestLocal_PrepararCriaPastaArquivoESeteAbas(t *testing.T) {
	// Arrange + Act
	l := localPreparada(t)
	// Assert
	nomes, err := l.NomesAbas(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(nomes) != 7 || nomes[0] != "Fones de Ouvido" || nomes[6] != "Assistência Técnica (OS Básica)" {
		t.Errorf("abas = %v", nomes)
	}
	os, _ := LayoutDaAba(nomes[6])
	linhas, err := l.LerTudo(context.Background(), nomes[6], os.Largura())
	if err != nil || ValidarCabecalho(linhas[0], os) != nil {
		t.Errorf("cabecalho: %v %v", linhas, err)
	}
}

func TestLocal_PrepararDuasVezesNaoMudaNada(t *testing.T) {
	// Arrange
	l := localPreparada(t)
	antes, _ := os.ReadFile(l.Caminho())
	// Act
	err := PrepararTodas(context.Background(), l, abasDoCatalogo())
	// Assert
	if err != nil {
		t.Fatal(err)
	}
	nomes, _ := l.NomesAbas(context.Background())
	if len(nomes) != 7 || len(antes) == 0 {
		t.Errorf("abas = %v", nomes)
	}
}

func TestLocal_EscreverELerComAcentoEFormula(t *testing.T) {
	// Arrange
	l := localPreparada(t)
	linha, _ := LinhaDaCaptura(produtoExemplo(), time.Now())
	linha[1] = "=1+1 Película 3D çãõ"
	// Act
	err := l.EscreverLinha(context.Background(), abaFones, 2, linha)
	// Assert
	if err != nil {
		t.Fatal(err)
	}
	linhas, err := l.LerTudo(context.Background(), abaFones, len(linha))
	if err != nil || len(linhas) != 2 || !iguais(linhas[1], linha) {
		t.Fatalf("lido %v %v", linhas, err)
	}
	f, err := excelize.OpenFile(l.Caminho())
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if formula, _ := f.GetCellFormula(abaFones, "B2"); formula != "" {
		t.Errorf("celula virou formula: %q", formula)
	}
}

func TestLocal_EscreverLinhaOcupada(t *testing.T) {
	// Arrange
	l := localPreparada(t)
	if err := l.EscreverLinha(context.Background(), abaFones, 2, []string{"A"}); err != nil {
		t.Fatal(err)
	}
	// Act
	err := l.EscreverLinha(context.Background(), abaFones, 2, []string{"B"})
	// Assert
	if !errors.Is(err, ErrLinhaOcupada) {
		t.Errorf("err = %v", err)
	}
}

func TestLocal_SemArquivoOuAba(t *testing.T) {
	// Arrange
	l := NovaLocal(filepath.Join(t.TempDir(), "nao-existe.xlsx"))
	pronta := localPreparada(t)
	// Act
	_, errLer := l.LerTudo(context.Background(), abaFones, 14)
	errEscrever := l.EscreverLinha(context.Background(), abaFones, 2, []string{"A"})
	nomes, errNomes := l.NomesAbas(context.Background())
	_, errAba := pronta.LerTudo(context.Background(), "Planilha1", 14)
	// Assert
	if errLer == nil || errEscrever == nil || errAba == nil {
		t.Errorf("%v %v %v", errLer, errEscrever, errAba)
	}
	if errNomes != nil || len(nomes) != 0 {
		t.Errorf("nomes de arquivo inexistente: %v %v", nomes, errNomes)
	}
}

func TestLocal_CabecalhoDiferenteERecusado(t *testing.T) {
	// Arrange
	l := localPreparada(t)
	f, _ := excelize.OpenFile(l.Caminho())
	_ = f.SetCellStr(abaFones, "H1", "FOTO")
	if err := f.SaveAs(l.Caminho()); err != nil {
		t.Fatal(err)
	}
	_ = f.Close()
	layout, _ := LayoutDaAba(abaFones)
	// Act
	err := l.PrepararAba(context.Background(), abaFones, layout)
	// Assert
	if !errors.Is(err, ErrCabecalho) {
		t.Errorf("err = %v", err)
	}
}

func TestLocal_NaoDeixaTemporarios(t *testing.T) {
	// Arrange
	l := localPreparada(t)
	// Act
	for linha := 2; linha < 6; linha++ {
		if err := l.EscreverLinha(context.Background(), abaFones, linha, []string{"x"}); err != nil {
			t.Fatal(err)
		}
	}
	// Assert
	entradas, _ := os.ReadDir(filepath.Dir(l.Caminho()))
	if len(entradas) != 1 {
		var nomes []string
		for _, e := range entradas {
			nomes = append(nomes, e.Name())
		}
		t.Errorf("arquivos na pasta: %v", nomes)
	}
}

func TestLocal_ArquivoCorrompido(t *testing.T) {
	// Arrange
	caminho := filepath.Join(t.TempDir(), "ruim.xlsx")
	_ = os.WriteFile(caminho, []byte("nao e xlsx"), 0o600)
	l := NovaLocal(caminho)
	layout, _ := LayoutDaAba(abaFones)
	// Act
	err := l.PrepararAba(context.Background(), abaFones, layout)
	// Assert
	if err == nil {
		t.Error("arquivo corrompido aceito")
	}
	if dados, _ := os.ReadFile(caminho); string(dados) != "nao e xlsx" {
		t.Error("arquivo do usuario foi sobrescrito")
	}
}

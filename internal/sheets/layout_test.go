package sheets

import (
	"errors"
	"testing"
	"time"

	"aipcell/captura/internal/domain"
)

func ptr(n int64) *int64 { return &n }

func produtoExemplo() domain.Captura {
	return domain.Captura{
		RequestID: "3f1c2b8e-1a2b-4c3d-8e9f-0a1b2c3d4e5f", Categoria: "fones", Tipo: domain.TipoProduto,
		Subcategoria: "TWS", SKU: "FON-TWS-001", Nome: "Fone TWS Pro (preto)", Modelo: "i12 / v5.0",
		Locacao: "Prateleira A2 (Fones)", PrecoCentavos: ptr(3990), Quantidade: ptr(3), Estado: "NOVO",
		Fotos:     []string{"https://f.blob.upstash.io/captures/a/1.jpg", "https://f.blob.upstash.io/captures/a/2.jpg"},
		QRCodeURL: "https://f.blob.upstash.io/captures/a/qrcode.png",
	}
}

func osExemplo() domain.Captura {
	return domain.Captura{
		RequestID: "9b2c2b8e-1a2b-4c3d-8e9f-0a1b2c3d4e5f", Categoria: "assistencia_tecnica", Tipo: domain.TipoOS,
		SKU: "OS-2026-0042", Nome: "Troca de tela iPhone 13", Locacao: "Bancada 1 / Gaveta 3",
		PrecoCentavos: ptr(45000), Fotos: []string{"https://f.blob.upstash.io/captures/b/1.jpg"},
		OS: &domain.DadosOS{
			Servico: "TROCA_TELA", Defeito: "Tela trincada\nToque falhando", AparelhoModelo: "iPhone 13 / Tela",
			ClienteNome: "José da Silva", ClienteTelefone: "11987654321", OrcamentoCentavos: ptr(42000), Prazo: "2026-12-31",
		},
	}
}

func TestLayout_ColunaHEFoto1NosDoisTipos(t *testing.T) {
	for _, tipo := range []domain.Tipo{domain.TipoProduto, domain.TipoOS} {
		// Arrange + Act
		l, err := LayoutPara(tipo)
		// Assert
		if err != nil {
			t.Fatal(err)
		}
		if NomeColuna(ColFoto1) != "H" || l.Titulos[ColFoto1] != "FOTO 1" {
			t.Errorf("%s: coluna H = %q", tipo, l.Titulos[ColFoto1])
		}
		if l.Titulos[ColRequestID] != "REQUEST ID" || l.Titulos[ColQRCode] != "QR CODE" {
			t.Errorf("%s: colunas comuns fora do lugar: %v", tipo, l.Titulos)
		}
	}
}

func TestLayoutPara_TipoDesconhecido(t *testing.T) {
	// Arrange + Act
	_, err := LayoutPara("SERVICO")
	// Assert
	if err == nil {
		t.Fatal("esperava erro")
	}
}

func TestLayoutDaAba(t *testing.T) {
	// Arrange + Act
	os, errOS := LayoutDaAba("Assistência Técnica (OS Básica)")
	prod, errProd := LayoutDaAba("Capas & Proteção")
	_, errFora := LayoutDaAba("Planilha1")
	// Assert
	if errOS != nil || os.Tipo != domain.TipoOS || os.Largura() != 17 {
		t.Errorf("OS: %v %v", os, errOS)
	}
	if errProd != nil || prod.Tipo != domain.TipoProduto || prod.Largura() != 14 {
		t.Errorf("produto: %v %v", prod, errProd)
	}
	if errFora == nil {
		t.Error("aba fora do catalogo aceita")
	}
}

func TestNomeColuna(t *testing.T) {
	casos := map[int]string{0: "A", 7: "H", 13: "N", 16: "Q", 25: "Z", 26: "AA", 51: "AZ", 52: "BA", 701: "ZZ", 702: "AAA"}
	for i, esperado := range casos {
		// Arrange + Act + Assert
		if got := NomeColuna(i); got != esperado {
			t.Errorf("NomeColuna(%d) = %q, esperado %q", i, got, esperado)
		}
	}
}

func TestIntervalo(t *testing.T) {
	// Arrange
	l, _ := LayoutPara(domain.TipoOS)
	// Act + Assert
	if got := l.Intervalo(5); got != "A5:Q5" {
		t.Errorf("Intervalo = %q", got)
	}
}

func TestLinhaDaCaptura_Produto(t *testing.T) {
	// Arrange
	c := produtoExemplo()
	criado := time.Date(2026, 12, 29, 17, 3, 0, 0, time.UTC)
	// Act
	linha, err := LinhaDaCaptura(c, criado)
	// Assert
	if err != nil {
		t.Fatal(err)
	}
	esperado := []string{
		"FON-TWS-001", "Fone TWS Pro (preto)", "TWS", "i12 / v5.0", "NOVO", "3", "R$ 39,90",
		c.Fotos[0], c.Fotos[1], "", c.QRCodeURL, "Prateleira A2 (Fones)", "29/12/2026 14:03", c.RequestID,
	}
	if len(linha) != len(esperado) {
		t.Fatalf("largura %d", len(linha))
	}
	for i := range esperado {
		if linha[i] != esperado[i] {
			t.Errorf("coluna %s = %q, esperado %q", NomeColuna(i), linha[i], esperado[i])
		}
	}
}

func TestLinhaDaCaptura_OSMascaraTelefone(t *testing.T) {
	// Arrange
	c := osExemplo()
	// Act
	linha, err := LinhaDaCaptura(c, time.Date(2026, 1, 2, 12, 0, 0, 0, time.UTC))
	// Assert
	if err != nil {
		t.Fatal(err)
	}
	verificar := map[int]string{
		0: "OS-2026-0042", 2: "Troca de tela", 3: "iPhone 13 / Tela", 4: "Tela trincada\nToque falhando",
		5: "José da Silva", 6: "(11) 9****-4321", ColFoto1: c.Fotos[0], ColFoto2: "", ColCapturado: "02/01/2026 09:00",
		14: "R$ 450,00", 15: "R$ 420,00", 16: "31/12/2026",
	}
	for col, esperado := range verificar {
		if linha[col] != esperado {
			t.Errorf("coluna %s = %q, esperado %q", NomeColuna(col), linha[col], esperado)
		}
	}
	for _, celula := range linha {
		if celula == "11987654321" {
			t.Fatal("telefone completo foi para a planilha")
		}
	}
}

func TestLinhaDaCaptura_OSOpcionaisVazios(t *testing.T) {
	// Arrange
	c := osExemplo()
	c.OS.OrcamentoCentavos, c.OS.Prazo = nil, ""
	// Act
	linha, err := LinhaDaCaptura(c, time.Now())
	// Assert
	if err != nil || linha[15] != "" || linha[16] != "" {
		t.Errorf("opcionais: %q %q %v", linha[15], linha[16], err)
	}
}

func TestLinhaDaCaptura_Recusas(t *testing.T) {
	semFoto := produtoExemplo()
	semFoto.Fotos = nil
	semOS := osExemplo()
	semOS.OS = nil
	prazoRuim := osExemplo()
	prazoRuim.OS.Prazo = "31/12/2026"
	tipoRuim := produtoExemplo()
	tipoRuim.Tipo = "X"
	for nome, c := range map[string]domain.Captura{"sem foto": semFoto, "sem OS": semOS, "prazo": prazoRuim, "tipo": tipoRuim} {
		// Arrange + Act
		_, err := LinhaDaCaptura(c, time.Now())
		// Assert
		if err == nil {
			t.Errorf("%s: esperava erro", nome)
		}
	}
}

func TestValidarCabecalho(t *testing.T) {
	// Arrange
	l, _ := LayoutPara(domain.TipoProduto)
	certo := append(append([]string(nil), l.Titulos...), "OBS DA LOJA")
	comEspaco := append([]string(nil), l.Titulos...)
	comEspaco[0] = "  SKU "
	errado := append([]string(nil), l.Titulos...)
	errado[ColFoto1] = "FOTO"
	// Act + Assert
	if err := ValidarCabecalho(certo, l); err != nil {
		t.Errorf("coluna extra a direita recusada: %v", err)
	}
	if err := ValidarCabecalho(comEspaco, l); err != nil {
		t.Errorf("espacos recusados: %v", err)
	}
	if err := ValidarCabecalho(errado, l); !errors.Is(err, ErrCabecalho) {
		t.Errorf("titulo errado: %v", err)
	}
	if err := ValidarCabecalho(l.Titulos[:5], l); !errors.Is(err, ErrCabecalho) {
		t.Errorf("cabecalho curto: %v", err)
	}
}

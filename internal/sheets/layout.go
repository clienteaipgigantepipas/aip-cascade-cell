// Package sheets writes captures to the spreadsheet: Google Sheets (always RAW)
// or a local .xlsx for development. Every tab is append-only and the next free
// row is found by one function, ProximaLinha, used by both backends.
package sheets

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
	_ "time/tzdata" // America/Sao_Paulo also on Windows and slim containers.

	"aipcell/captura/internal/domain"
)

// ColFoto1 is column H in every tab: the URL of the 1st photo, the
// spreadsheet idempotency key (searched before any append).
const ColFoto1 = 7

// Columns shared by both layouts (H..N).
const (
	ColFoto2      = 8
	ColFoto3      = 9
	ColQRCode     = 10
	ColLocacao    = 11
	ColCapturado  = 12
	ColRequestID  = 13
	fusoDaLoja    = "America/Sao_Paulo"
	formatoData   = "02/01/2006 15:04"
	formatoPrazo  = "02/01/2006"
	formatoISODia = "2006-01-02"
)

var (
	titulosProduto = []string{
		"SKU", "NOME", "SUBCATEGORIA", "MODELO", "ESTADO", "QUANTIDADE", "PREÇO",
		"FOTO 1", "FOTO 2", "FOTO 3", "QR CODE", "LOCAÇÃO", "CAPTURADO EM", "REQUEST ID",
	}
	titulosOS = []string{
		"Nº OS", "DESCRIÇÃO", "SERVIÇO", "APARELHO", "DEFEITO", "CLIENTE", "TELEFONE",
		"FOTO 1", "FOTO 2", "FOTO 3", "QR CODE", "LOCAÇÃO", "CAPTURADO EM", "REQUEST ID",
		"PREÇO", "ORÇAMENTO", "PRAZO",
	}
	fuso = deveCarregarFuso()
)

func deveCarregarFuso() *time.Location {
	loc, err := time.LoadLocation(fusoDaLoja)
	if err != nil {
		panic(err)
	}
	return loc
}

// Layout is the fixed column set of a tab.
type Layout struct {
	Tipo    domain.Tipo
	Titulos []string
}

// LayoutPara returns the layout of a capture type.
func LayoutPara(tipo domain.Tipo) (Layout, error) {
	switch tipo {
	case domain.TipoProduto:
		return Layout{Tipo: tipo, Titulos: append([]string(nil), titulosProduto...)}, nil
	case domain.TipoOS:
		return Layout{Tipo: tipo, Titulos: append([]string(nil), titulosOS...)}, nil
	default:
		return Layout{}, fmt.Errorf("tipo sem layout de planilha: %q", tipo)
	}
}

// LayoutDaAba returns the layout of a category tab name.
func LayoutDaAba(aba string) (Layout, error) {
	for _, c := range domain.Categorias() {
		if c.Aba == aba {
			return LayoutPara(c.Tipo)
		}
	}
	return Layout{}, fmt.Errorf("aba fora do catalogo: %q", aba)
}

// Largura is the number of columns.
func (l Layout) Largura() int { return len(l.Titulos) }

// Intervalo is the A1 range of one row, e.g. "A5:N5".
func (l Layout) Intervalo(linha int) string {
	return fmt.Sprintf("A%d:%s%d", linha, NomeColuna(l.Largura()-1), linha)
}

// NomeColuna converts a zero-based index to letters: 0 -> A, 25 -> Z, 26 -> AA.
func NomeColuna(indice int) string {
	nome := ""
	for n := indice + 1; n > 0; n = (n - 1) / 26 {
		nome = string(rune('A'+(n-1)%26)) + nome
	}
	return nome
}

// ErrCabecalho means row 1 of a tab does not match its layout.
var ErrCabecalho = errors.New("cabecalho da aba diferente do layout")

// ValidarCabecalho checks row 1 title by title (trimmed). Extra columns to
// the right are allowed, so the shop can add its own notes after the layout.
func ValidarCabecalho(cabecalho []string, l Layout) error {
	for i, titulo := range l.Titulos {
		obtido := ""
		if i < len(cabecalho) {
			obtido = strings.TrimSpace(cabecalho[i])
		}
		if obtido != titulo {
			return fmt.Errorf("%w: coluna %s deveria ser %q, esta %q", ErrCabecalho, NomeColuna(i), titulo, obtido)
		}
	}
	return nil
}

// LinhaDaCaptura renders a capture as the cells of its tab. criadoEm is when
// the API accepted it. The phone of an OS is masked; the full number stays in
// the database only.
func LinhaDaCaptura(c domain.Captura, criadoEm time.Time) ([]string, error) {
	l, err := LayoutPara(c.Tipo)
	if err != nil {
		return nil, err
	}
	if c.FotoPrincipal() == "" {
		return nil, errors.New("captura sem foto principal")
	}
	linha := make([]string, l.Largura())
	foto := func(i int) string {
		if i < len(c.Fotos) {
			return c.Fotos[i]
		}
		return ""
	}
	linha[ColFoto1], linha[ColFoto2], linha[ColFoto3] = foto(0), foto(1), foto(2)
	linha[ColQRCode] = c.QRCodeURL
	linha[ColLocacao] = c.Locacao
	linha[ColCapturado] = criadoEm.In(fuso).Format(formatoData)
	linha[ColRequestID] = c.RequestID
	preco := ""
	if c.PrecoCentavos != nil {
		preco = domain.FormatarCentavos(*c.PrecoCentavos)
	}

	switch c.Tipo {
	case domain.TipoProduto:
		quantidade := ""
		if c.Quantidade != nil {
			quantidade = strconv.FormatInt(*c.Quantidade, 10)
		}
		copy(linha, []string{c.SKU, c.Nome, c.Subcategoria, c.Modelo, c.Estado, quantidade, preco})
	case domain.TipoOS:
		if c.OS == nil {
			return nil, errors.New("OS sem dados de atendimento")
		}
		o := c.OS
		copy(linha, []string{
			c.SKU, c.Nome, domain.NomeServico(o.Servico), o.AparelhoModelo, o.Defeito,
			o.ClienteNome, domain.MascararTelefone(o.ClienteTelefone),
		})
		linha[14] = preco
		if o.OrcamentoCentavos != nil {
			linha[15] = domain.FormatarCentavos(*o.OrcamentoCentavos)
		}
		if o.Prazo != "" {
			dia, err := time.Parse(formatoISODia, o.Prazo)
			if err != nil {
				return nil, fmt.Errorf("prazo invalido: %w", err)
			}
			linha[16] = dia.Format(formatoPrazo)
		}
	}
	return linha, nil
}

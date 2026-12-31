package sheets

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

// Planilha is a spreadsheet the worker appends captures to.
type Planilha interface {
	// LerTudo returns the first largura columns of every row of a tab, header included.
	LerTudo(ctx context.Context, aba string, largura int) ([][]string, error)
	// EscreverLinha writes one row, literally (never as a formula), only if that
	// row is still empty, and checks the result. ErrLinhaOcupada means someone
	// wrote there first; ErrConflitoEscrita means the read-back differs.
	EscreverLinha(ctx context.Context, aba string, linha int, valores []string) error
	// PrepararAba creates the tab if it is missing and writes the header if
	// row 1 is empty. A different header is an error (ErrCabecalho), never overwritten.
	PrepararAba(ctx context.Context, aba string, l Layout) error
	Fechar() error
}

var (
	ErrLinhaOcupada    = errors.New("linha da planilha nao esta mais vazia")
	ErrConflitoEscrita = errors.New("conferencia da escrita na planilha falhou")
)

// PrepararTodas prepares the 7 category tabs.
func PrepararTodas(ctx context.Context, p Planilha, abas []string) error {
	for _, aba := range abas {
		l, err := LayoutDaAba(aba)
		if err != nil {
			return err
		}
		if err := p.PrepararAba(ctx, aba, l); err != nil {
			return fmt.Errorf("aba %q: %w", aba, err)
		}
	}
	return nil
}

func validarLinha(linha int, valores []string) error {
	if linha < 2 {
		return fmt.Errorf("linha %d invalida: a linha 1 e o cabecalho", linha)
	}
	if len(valores) == 0 {
		return errors.New("linha sem valores")
	}
	return nil
}

func iguais(escrito, esperado []string) bool {
	for i, v := range esperado {
		obtido := ""
		if i < len(escrito) {
			obtido = escrito[i]
		}
		if strings.TrimSpace(obtido) != strings.TrimSpace(v) {
			return false
		}
	}
	return true
}

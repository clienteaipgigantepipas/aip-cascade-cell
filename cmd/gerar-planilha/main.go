// Command gerar-planilha writes the spreadsheet template the application
// expects: the 7 tabs of the catalog with the exact headers the worker
// validates, plus formatting (frozen header, filters, widths, text columns)
// and a LEIA-ME tab. The tabs and headers come from the same code the worker
// uses (sheets.PrepararTodas), so the file can never drift from it.
//
//	go run ./cmd/gerar-planilha -saida planilha-aipcell.xlsx
//
// Use it as SHEET_PATH (local mode), or upload it to Google Drive and open it
// as Google Sheets (google mode).
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/xuri/excelize/v2"

	"aipcell/captura/internal/domain"
	"aipcell/captura/internal/drain"
	"aipcell/captura/internal/sheets"
)

const abaLeiaMe = "LEIA-ME"

func main() {
	if err := run(os.Args[1:], os.Stdout, os.Stderr); err != nil {
		fmt.Fprintf(os.Stderr, "gerar-planilha: %v\n", err)
		os.Exit(1)
	}
}

func run(args []string, stdout, stderr io.Writer) error {
	flags := flag.NewFlagSet("gerar-planilha", flag.ContinueOnError)
	flags.SetOutput(stderr)
	saida := flags.String("saida", "planilha-aipcell.xlsx", "arquivo .xlsx a criar")
	sobrescrever := flags.Bool("sobrescrever", false, "substitui o arquivo se ele existir")
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if !strings.HasSuffix(strings.ToLower(*saida), ".xlsx") {
		return errors.New("-saida precisa terminar em .xlsx")
	}
	if _, err := os.Stat(*saida); err == nil && !*sobrescrever {
		return fmt.Errorf("%s ja existe (use -sobrescrever para substituir; os dados dele seriam perdidos)", *saida)
	} else if err == nil {
		if err := os.Remove(*saida); err != nil {
			return err
		}
	}
	if err := gerar(context.Background(), *saida); err != nil {
		return err
	}
	_, err := fmt.Fprintf(stdout, "planilha criada: %s (%d abas + %s)\n", *saida, len(drain.AbasDoCatalogo()), abaLeiaMe)
	return err
}

func gerar(ctx context.Context, caminho string) error {
	// 1) tabs and headers exactly as the worker creates them
	if err := sheets.PrepararTodas(ctx, sheets.NovaLocal(caminho), drain.AbasDoCatalogo()); err != nil {
		return err
	}
	// 2) formatting on top (the worker keeps it: it only sets cell values)
	f, err := excelize.OpenFile(caminho)
	if err != nil {
		return err
	}
	defer f.Close()
	if err := formatar(f); err != nil {
		return err
	}
	if err := leiaMe(f); err != nil {
		return err
	}
	if idx, err := f.GetSheetIndex(drain.AbasDoCatalogo()[0]); err == nil {
		f.SetActiveSheet(idx)
	}
	return f.Save()
}

// larguras by header title (characters).
var larguras = map[string]float64{
	"SKU": 16, "Nº OS": 14, "NOME": 34, "DESCRIÇÃO": 34, "SUBCATEGORIA": 18, "SERVIÇO": 22, "MODELO": 24,
	"APARELHO": 24, "ESTADO": 12, "DEFEITO": 40, "QUANTIDADE": 12, "CLIENTE": 26, "PREÇO": 14, "TELEFONE": 18,
	"FOTO 1": 48, "FOTO 2": 48, "FOTO 3": 48, "QR CODE": 48, "LOCAÇÃO": 26, "CAPTURADO EM": 18,
	"REQUEST ID": 38, "ORÇAMENTO": 14, "PRAZO": 12,
}

func formatar(f *excelize.File) error {
	cabecalho, err := f.NewStyle(&excelize.Style{
		Font:      &excelize.Font{Bold: true, Color: "FFFFFF", Family: "Calibri", Size: 11},
		Fill:      excelize.Fill{Type: "pattern", Pattern: 1, Color: []string{"0E7490"}},
		Alignment: &excelize.Alignment{Vertical: "center", WrapText: true},
		Border:    []excelize.Border{{Type: "bottom", Color: "164E63", Style: 2}},
	})
	if err != nil {
		return err
	}
	// text format (@): Excel never turns an SKU, phone or date text into a number
	texto, err := f.NewStyle(&excelize.Style{NumFmt: 49})
	if err != nil {
		return err
	}
	for _, aba := range drain.AbasDoCatalogo() {
		layout, err := sheets.LayoutDaAba(aba)
		if err != nil {
			return err
		}
		ultima := sheets.NomeColuna(layout.Largura() - 1)
		for i, t := range layout.Titulos {
			col := sheets.NomeColuna(i)
			w := larguras[t]
			if w == 0 {
				w = 18
			}
			if err := f.SetColWidth(aba, col, col, w); err != nil {
				return err
			}
		}
		if err := f.SetColStyle(aba, "A:"+ultima, texto); err != nil {
			return err
		}
		if err := f.SetCellStyle(aba, "A1", ultima+"1", cabecalho); err != nil {
			return err
		}
		if err := f.SetRowHeight(aba, 1, 22); err != nil {
			return err
		}
		if err := f.SetPanes(aba, &excelize.Panes{Freeze: true, YSplit: 1, TopLeftCell: "A2", ActivePane: "bottomLeft"}); err != nil {
			return err
		}
		if err := f.AutoFilter(aba, "A1:"+ultima+"1", nil); err != nil {
			return err
		}
		cor := "0E7490"
		if layout.Tipo == domain.TipoOS {
			cor = "F59E0B"
		}
		if err := f.SetSheetProps(aba, &excelize.SheetPropsOptions{TabColorRGB: &cor}); err != nil {
			return err
		}
	}
	return nil
}

func leiaMe(f *excelize.File) error {
	if _, err := f.NewSheet(abaLeiaMe); err != nil {
		return err
	}
	linhas := []string{
		"AIP CASCADE CELL · planilha da loja",
		"",
		"Esta planilha é preenchida pelo sistema (worker). Cada captura vira UMA linha nova no fim da aba da categoria.",
		"",
		"NÃO FAÇA:",
		"• Não renomeie as abas nem mude a linha 1 (cabeçalho): o sistema recusa escrever em cabeçalho diferente.",
		"• Não apague nem esvazie linhas no meio: o sistema só acrescenta no fim e nunca preenche buracos.",
		"• Não edite a coluna H (FOTO 1) nem N (REQUEST ID): é por elas que o sistema evita duplicar capturas.",
		"• Modo local: feche o arquivo no Excel para o sistema conseguir gravar (ele tenta de novo sozinho).",
		"",
		"PODE:",
		"• Formatar, filtrar, ordenar a visualização e criar colunas DEPOIS da última coluna de cada aba.",
		"• Criar outras abas (como esta).",
		"",
		"ABAS:",
	}
	for _, aba := range drain.AbasDoCatalogo() {
		l, err := sheets.LayoutDaAba(aba)
		if err != nil {
			return err
		}
		linhas = append(linhas, fmt.Sprintf("• %s — %s (%d colunas, A até %s)", aba, l.Tipo, l.Largura(), sheets.NomeColuna(l.Largura()-1)))
	}
	linhas = append(linhas, "",
		"Preço sai como R$ 1.234,56 · datas em horário de Brasília (dd/mm/aaaa hh:mm) · telefone do cliente mascarado (LGPD).",
		"Google Sheets: envie este arquivo ao Google Drive, abra como Planilhas Google, compartilhe com o e-mail da conta de serviço (editor) e cadastre o ID no painel do admin.",
	)
	for i, t := range linhas {
		if err := f.SetCellStr(abaLeiaMe, fmt.Sprintf("A%d", i+1), t); err != nil {
			return err
		}
	}
	titulo, err := f.NewStyle(&excelize.Style{Font: &excelize.Font{Bold: true, Size: 14, Color: "0E7490"}})
	if err != nil {
		return err
	}
	if err := f.SetCellStyle(abaLeiaMe, "A1", "A1", titulo); err != nil {
		return err
	}
	return f.SetColWidth(abaLeiaMe, "A", "A", 130)
}

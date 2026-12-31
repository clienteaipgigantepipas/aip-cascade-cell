package sheets

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/xuri/excelize/v2"
)

// Local is a .xlsx file for development and for shops without Google. Every
// operation reopens the file and every write replaces it atomically (temp
// file + rename), so the API and the worker can share it: the write lease in
// Postgres serializes them, and a crash never leaves a half-written workbook.
type Local struct {
	caminho string
	mu      sync.Mutex
}

// NovaLocal points at a workbook path; the file is created by PrepararAba.
func NovaLocal(caminho string) *Local { return &Local{caminho: caminho} }

// Caminho is the workbook path.
func (l *Local) Caminho() string { return l.caminho }

// NomesAbas lists the worksheet names (empty if the file does not exist yet).
func (l *Local) NomesAbas(context.Context) ([]string, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	f, err := l.abrir(false)
	if err != nil || f == nil {
		return nil, err
	}
	defer f.Close()
	return f.GetSheetList(), nil
}

// LerTudo implements Planilha.
func (l *Local) LerTudo(_ context.Context, aba string, largura int) ([][]string, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	f, err := l.abrir(false)
	if err != nil {
		return nil, err
	}
	if f == nil {
		return nil, fmt.Errorf("planilha local %s nao existe", l.caminho)
	}
	defer f.Close()
	return lerAba(f, aba, largura)
}

// EscreverLinha implements Planilha. Cells are written as strings, never formulas.
func (l *Local) EscreverLinha(_ context.Context, aba string, linha int, valores []string) error {
	if err := validarLinha(linha, valores); err != nil {
		return err
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	f, err := l.abrir(false)
	if err != nil {
		return err
	}
	if f == nil {
		return fmt.Errorf("planilha local %s nao existe", l.caminho)
	}
	defer f.Close()
	linhas, err := lerAba(f, aba, len(valores))
	if err != nil {
		return err
	}
	if linha <= len(linhas) && !LinhaLimpa(linhas[linha-1], len(valores)) {
		return fmt.Errorf("%w: %s linha %d", ErrLinhaOcupada, aba, linha)
	}
	for i, v := range valores {
		celula, _ := excelize.CoordinatesToCellName(i+1, linha)
		if err := f.SetCellStr(aba, celula, v); err != nil {
			return fmt.Errorf("escrevendo %s!%s: %w", aba, celula, err)
		}
	}
	if err := l.salvar(f); err != nil {
		return err
	}
	conferir, err := l.abrir(false)
	if err != nil || conferir == nil {
		return fmt.Errorf("%w: reabrindo %s", ErrConflitoEscrita, l.caminho)
	}
	defer conferir.Close()
	escrito, err := lerAba(conferir, aba, len(valores))
	if err != nil || linha > len(escrito) || !iguais(escrito[linha-1], valores) {
		return fmt.Errorf("%w: %s linha %d", ErrConflitoEscrita, aba, linha)
	}
	return nil
}

// PrepararAba implements Planilha; it creates the workbook if needed.
func (l *Local) PrepararAba(_ context.Context, aba string, layout Layout) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	f, err := l.abrir(true)
	if err != nil {
		return err
	}
	defer f.Close()
	if idx, err := f.GetSheetIndex(aba); err != nil || idx < 0 {
		if _, err := f.NewSheet(aba); err != nil {
			return fmt.Errorf("criando a aba: %w", err)
		}
	}
	linhas, err := lerAba(f, aba, layout.Largura())
	if err != nil {
		return err
	}
	if len(linhas) > 0 && !LinhaLimpa(linhas[0], layout.Largura()) {
		return ValidarCabecalho(linhas[0], layout)
	}
	for i, t := range layout.Titulos {
		celula, _ := excelize.CoordinatesToCellName(i+1, 1)
		if err := f.SetCellStr(aba, celula, t); err != nil {
			return err
		}
	}
	// A new workbook starts with "Sheet1"; drop it once a real tab exists.
	if idx, _ := f.GetSheetIndex("Sheet1"); idx >= 0 && aba != "Sheet1" {
		if vazia, _ := f.GetRows("Sheet1"); len(vazia) == 0 {
			_ = f.DeleteSheet("Sheet1")
		}
	}
	return l.salvar(f)
}

// Fechar implements Planilha (nothing stays open).
func (l *Local) Fechar() error { return nil }

func (l *Local) abrir(criar bool) (*excelize.File, error) {
	f, err := excelize.OpenFile(l.caminho)
	if err == nil {
		return f, nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("abrindo %s: %w", l.caminho, err)
	}
	if !criar {
		return nil, nil
	}
	return excelize.NewFile(), nil
}

func (l *Local) salvar(f *excelize.File) error {
	dir := filepath.Dir(l.caminho)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return fmt.Errorf("criando a pasta da planilha: %w", err)
	}
	tmp, err := os.CreateTemp(dir, ".planilha-*.xlsx.tmp")
	if err != nil {
		return fmt.Errorf("criando arquivo temporario: %w", err)
	}
	caminhoTmp := tmp.Name()
	defer func() { _ = os.Remove(caminhoTmp) }()
	if err := f.Write(tmp); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("gravando a planilha: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("sincronizando a planilha: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("fechando a planilha: %w", err)
	}
	if err := renomearComRetry(caminhoTmp, l.caminho); err != nil {
		return fmt.Errorf("substituindo a planilha (feche o arquivo se estiver aberto no Excel): %w", err)
	}
	return nil
}

// renomearComRetry: on Windows a rename over a file that another process is
// reading fails for a moment. Short readers (a viewer, antivirus) pass within
// the retries; a file left open in Excel still fails, and the drain retries later.
func renomearComRetry(de, para string) error {
	var err error
	for i := 0; i < 20; i++ {
		if err = os.Rename(de, para); err == nil {
			return nil
		}
		time.Sleep(25 * time.Millisecond)
	}
	return err
}

func lerAba(f *excelize.File, aba string, largura int) ([][]string, error) {
	if idx, err := f.GetSheetIndex(aba); err != nil || idx < 0 {
		return nil, fmt.Errorf("aba %q nao existe na planilha local", aba)
	}
	linhas, err := f.GetRows(aba, excelize.Options{RawCellValue: true})
	if err != nil {
		return nil, fmt.Errorf("lendo a aba %q: %w", aba, err)
	}
	for i, linha := range linhas {
		if len(linha) > largura {
			linhas[i] = linha[:largura]
		}
	}
	return linhas, nil
}

var _ Planilha = (*Local)(nil)

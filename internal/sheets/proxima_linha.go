package sheets

import (
	"strings"
	"unicode"
)

// Aviso flags something odd found while scanning a tab. It never blocks the append.
type Aviso struct {
	Linha int    `json:"linha"`
	Tipo  string `json:"tipo"`
}

// AvisoLinhaVaziaNoMeio is an empty row above the last used one (someone
// cleared it by hand). Append-only: it is left alone, never reused.
const AvisoLinhaVaziaNoMeio = "linha_vazia_no_meio"

// ProximaLinha is the single "cell check" of the project: the 1-based row
// where the next capture goes. Row 1 is the header. The next row is the one
// after the last row with any value in the layout columns, so a capture
// never lands on a row that ever held data, and gaps are reported, not filled.
// Values the API returns are already trimmed of empty trailing rows; this
// function does not depend on it.
func ProximaLinha(valores [][]string, largura int) (int, []Aviso) {
	ultima := 1
	var vazias []int
	for i := 1; i < len(valores); i++ {
		if LinhaLimpa(valores[i], largura) {
			vazias = append(vazias, i+1)
			continue
		}
		ultima = i + 1
	}
	var avisos []Aviso
	for _, linha := range vazias {
		if linha < ultima {
			avisos = append(avisos, Aviso{Linha: linha, Tipo: AvisoLinhaVaziaNoMeio})
		}
	}
	return ultima + 1, avisos
}

// LinhaLimpa reports whether every layout cell of a row is empty. Spaces,
// non-breaking spaces and zero-width characters count as empty.
func LinhaLimpa(linha []string, largura int) bool {
	for i := 0; i < largura && i < len(linha); i++ {
		if !CelulaVazia(linha[i]) {
			return false
		}
	}
	return true
}

// CelulaVazia reports whether a cell has no visible content.
func CelulaVazia(valor string) bool {
	return strings.TrimFunc(valor, func(r rune) bool {
		return unicode.IsSpace(r) || r == '\u200b' || r == '\u200c' || r == '\u200d' || r == '\ufeff' || r == '\u00a0'
	}) == ""
}

// AcharFoto1 finds the row whose column H is the 1st photo URL (1-based).
// It is the second idempotency check, after request_id in Postgres: a retry
// that already wrote the row finds it here and does not append again.
func AcharFoto1(valores [][]string, foto string) (int, bool) {
	foto = strings.TrimSpace(foto)
	if foto == "" {
		return 0, false
	}
	for i := 1; i < len(valores); i++ {
		if ColFoto1 < len(valores[i]) && strings.TrimSpace(valores[i][ColFoto1]) == foto {
			return i + 1, true
		}
	}
	return 0, false
}

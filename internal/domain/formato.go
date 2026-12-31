package domain

import (
	"fmt"
	"strconv"
	"strings"
)

// FormatarCentavos writes an amount the way the counter reads it: "R$ 1.234,56".
// It is the same format as the qr-service label (etiqueta.formatar_preco).
func FormatarCentavos(centavos int64) string {
	sinal := ""
	if centavos < 0 {
		sinal = "-"
		centavos = -centavos
	}
	reais := strconv.FormatInt(centavos/100, 10)
	var b strings.Builder
	for i, r := range reais {
		if i > 0 && (len(reais)-i)%3 == 0 {
			b.WriteByte('.')
		}
		b.WriteRune(r)
	}
	return fmt.Sprintf("%sR$ %s,%02d", sinal, b.String(), centavos%100)
}

// MascararTelefone hides the middle of a normalized phone (digits only, with
// area code) for the spreadsheet: "(11) 9****-4321" or "(11) ****-4321".
// The full number stays only in the database (LGPD).
func MascararTelefone(digitos string) string {
	for _, r := range digitos {
		if r < '0' || r > '9' {
			return "****"
		}
	}
	switch len(digitos) {
	case 11:
		return "(" + digitos[:2] + ") " + digitos[2:3] + "****-" + digitos[7:]
	case 10:
		return "(" + digitos[:2] + ") ****-" + digitos[6:]
	default:
		return "****"
	}
}

// NomeServico returns the display name of an OS service code, or the code itself.
func NomeServico(codigo string) string {
	for _, s := range catalogo.ServicosOS {
		if s.Codigo == codigo {
			return s.Nome
		}
	}
	return codigo
}

// ParseHostsBlob reads ALLOWED_BLOB_HOSTS: comma-separated exact hosts or
// "*.sufixo" (the suffix needs a dot). Same rule as qr-service config.parse_hosts.
func ParseHostsBlob(valor string) ([]string, error) {
	var hosts []string
	vistos := map[string]bool{}
	for _, item := range strings.Split(valor, ",") {
		h := strings.ToLower(strings.TrimSpace(item))
		if h == "" {
			continue
		}
		alvo, curinga := strings.CutPrefix(h, "*.")
		if !hostPadrao.MatchString(alvo) || (curinga && !strings.Contains(alvo, ".")) {
			return nil, fmt.Errorf("host invalido em ALLOWED_BLOB_HOSTS: %q", strings.TrimSpace(item))
		}
		if !vistos[h] {
			vistos[h] = true
			hosts = append(hosts, h)
		}
	}
	return hosts, nil
}

// URLBlobValida exposes the photo-storage URL rule of the contract
// (allowlisted host, inside prefixo_blob, no query, fragment or dot segments).
func URLBlobValida(raw string, hosts []string) bool {
	return urlBlobValida(raw, catalogo.Limites.URLMax, catalogo.PrefixoBlob, hosts)
}

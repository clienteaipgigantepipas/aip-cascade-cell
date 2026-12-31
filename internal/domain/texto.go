package domain

import (
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

// ehEspaco is the whitespace set every implementation uses (Go, Python, TS).
func ehEspaco(r rune) bool {
	switch r {
	case ' ', '\t', '\n', '\r', '\f', '\v', 0x00A0, 0x1680, 0x202F, 0x205F, 0x3000:
		return true
	}
	return r >= 0x2000 && r <= 0x200A
}

// colapsar applies NFC, turns every whitespace run into one space and trims.
func colapsar(s string) string {
	return strings.Join(strings.FieldsFunc(norm.NFC.String(s), ehEspaco), " ")
}

// aparar applies NFC and trims whitespace, keeping inner line breaks.
func aparar(s string) string {
	s = strings.ReplaceAll(norm.NFC.String(s), "\r\n", "\n")
	return strings.TrimFunc(s, ehEspaco)
}

func tamanho(s string) int { return utf8.RuneCountInString(s) }

func letraOuNumero(r rune) bool { return unicode.IsLetter(r) || unicode.IsNumber(r) }

// – — ‘ ’ “ ” º ª: teclados de celular trocam - e aspas por essas formas sozinhos (anti-falsa-rejeicao)
const pontuacaoRotulo = " ()[]./:_#+,&'\"-°\u2013\u2014\u2018\u2019\u201c\u201d\u00ba\u00aa"
const pontuacaoSKU = " ()./:_#+-"

// rotuloValido: locacao and modelo text such as "Prateleira A2 (Fones)" or "iPhone 13 / Tela".
func rotuloValido(s string) bool {
	for i, r := range s {
		if i == 0 {
			if !letraOuNumero(r) {
				return false
			}
			continue
		}
		if !letraOuNumero(r) && !unicode.In(r, unicode.M) && !strings.ContainsRune(pontuacaoRotulo, r) {
			return false
		}
	}
	return s != ""
}

func skuValido(s string) bool {
	for i, r := range s {
		if i == 0 && !letraOuNumero(r) {
			return false
		}
		if i > 0 && !letraOuNumero(r) && !strings.ContainsRune(pontuacaoSKU, r) {
			return false
		}
	}
	return s != ""
}

// semControle rejects control characters, except the ones explicitly allowed.
func semControle(s string, permitidos string) bool {
	for _, r := range s {
		if unicode.IsControl(r) && !strings.ContainsRune(permitidos, r) {
			return false
		}
	}
	return true
}

var (
	uuidPadrao = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)
	dataPadrao = regexp.MustCompile(`^[0-9]{4}-[0-9]{2}-[0-9]{2}$`)
	// A "%" must start a valid escape: Go's parser refuses some bad escapes and the others accept them.
	escapeRuim = regexp.MustCompile(`%([^0-9A-Fa-f]|[0-9A-Fa-f][^0-9A-Fa-f]|[0-9A-Fa-f]?$)`)
	// Same host rule in Go, Python and TS: each URL parser accepts different
	// characters, so the allowed host shape is spelled out (no IP literals, no "_").
	hostPadrao = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]*[a-z0-9])?(\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)*$`)
)

func dataValida(s string) bool {
	if !dataPadrao.MatchString(s) || strings.HasPrefix(s, "0000") {
		return false
	}
	_, err := time.Parse("2006-01-02", s)
	return err == nil
}

// normalizarTelefone accepts Brazilian numbers with DDD, optionally +55,
// and returns only the 10 or 11 digits.
func normalizarTelefone(s string) (string, bool) {
	var digitos strings.Builder
	for _, r := range strings.TrimFunc(s, ehEspaco) {
		switch {
		case r >= '0' && r <= '9':
			digitos.WriteRune(r)
		case strings.ContainsRune(" ()+-", r):
		default:
			return "", false
		}
	}
	d := digitos.String()
	if (len(d) == 12 || len(d) == 13) && strings.HasPrefix(d, "55") {
		d = d[2:]
	}
	if (len(d) != 10 && len(d) != 11) || d[0] == '0' {
		return "", false
	}
	return d, true
}

// urlHTTPSValida checks an https URL without userinfo, port, spaces or
// backslashes. hosts nil accepts any host; otherwise the host must match an
// entry exactly, or be a subdomain of a "*.dominio" entry.
func urlHTTPSValida(raw string, max int, hosts []string) bool {
	if tamanho(raw) > max || !strings.HasPrefix(strings.ToLower(raw), "https://") {
		return false
	}
	for _, r := range raw {
		if ehEspaco(r) || unicode.IsSpace(r) || unicode.IsControl(r) || r == '\\' {
			return false
		}
	}
	if escapeRuim.MatchString(raw) {
		return false
	}
	u, err := url.Parse(raw)
	// Any ":" in the authority (a port, even an empty one) is refused, as in Python and TS.
	if err != nil || u.Scheme != "https" || u.Opaque != "" || u.User != nil || strings.Contains(u.Host, ":") {
		return false
	}
	host := strings.ToLower(u.Hostname())
	if !hostPadrao.MatchString(host) {
		return false
	}
	if hosts == nil {
		return true
	}
	return HostPermitido(host, hosts)
}

// urlBlobValida is urlHTTPSValida for a file in the photo storage: the host
// must be in the allowlist, there is no query or fragment, and the path is
// prefixo followed by one or more non-empty segments, none of them "." or ".."
// (also when written as %2e). Same rule as the AIP-CASCADE photo check.
func urlBlobValida(raw string, max int, prefixo string, hosts []string) bool {
	if hosts == nil || !urlHTTPSValida(raw, max, hosts) || strings.ContainsAny(raw, "?#") {
		return false
	}
	resto := raw[len("https://"):]
	inicio := strings.IndexByte(resto, '/')
	if inicio < 0 {
		return false
	}
	caminho, ok := strings.CutPrefix(resto[inicio:], prefixo)
	if !ok || caminho == "" {
		return false
	}
	for _, seg := range strings.Split(caminho, "/") {
		s := strings.ReplaceAll(strings.ToLower(seg), "%2e", ".")
		if s == "" || s == "." || s == ".." {
			return false
		}
	}
	return true
}

// HostPermitido reports whether host is in the allowlist (exact or "*.sufixo").
func HostPermitido(host string, hosts []string) bool {
	host = strings.ToLower(host)
	for _, h := range hosts {
		h = strings.ToLower(strings.TrimSpace(h))
		if sufixo, ok := strings.CutPrefix(h, "*."); ok {
			if strings.HasSuffix(host, "."+sufixo) {
				return true
			}
		} else if h != "" && host == h {
			return true
		}
	}
	return false
}

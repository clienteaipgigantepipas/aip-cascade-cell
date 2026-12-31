package sheets

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"aipcell/captura/internal/domain"
)

// fakeSheets is a minimal Google Sheets v4 server: spreadsheets.get,
// values.get, values.update and batchUpdate(addSheet), with the A1 ranges
// this package uses. It records every update so the tests can check RAW.
type fakeSheets struct {
	mu          sync.Mutex
	abas        map[string][][]string
	ordem       []string
	updates     []string // "aba!intervalo valueInputOption"
	falhas      []int    // status codes returned before serving (consumed in order)
	retryHdr    string
	adulterar   bool // read-back returns a different value
	requisicoes int
}

func novoFake(abas ...string) *fakeSheets {
	f := &fakeSheets{abas: map[string][][]string{}}
	for _, a := range abas {
		f.abas[a] = nil
		f.ordem = append(f.ordem, a)
	}
	return f
}

var reIntervalo = regexp.MustCompile(`^'((?:[^']|'')+)'!([A-Z]*)([0-9]*)(?::([A-Z]*)([0-9]*))?$`)

func colunaIndice(letras string) int {
	n := 0
	for _, r := range letras {
		n = n*26 + int(r-'A'+1)
	}
	return n - 1
}

type intervalo struct {
	aba                        string
	col0, col1, linha0, linha1 int // zero-based columns, 1-based rows; -1 = open
}

func lerIntervaloA1(t *testing.T, s string) intervalo {
	m := reIntervalo.FindStringSubmatch(s)
	if m == nil {
		t.Fatalf("intervalo A1 inesperado: %q", s)
	}
	iv := intervalo{aba: strings.ReplaceAll(m[1], "''", "'"), col0: 0, col1: 1 << 20, linha0: 1, linha1: 1 << 20}
	if m[2] != "" {
		iv.col0 = colunaIndice(m[2])
	}
	if m[3] != "" {
		iv.linha0, _ = strconv.Atoi(m[3])
	}
	fimCol, fimLinha := m[4], m[5]
	if m[4] == "" && m[5] == "" { // single cell or "1" without ":"
		fimCol, fimLinha = m[2], m[3]
	}
	if fimCol != "" {
		iv.col1 = colunaIndice(fimCol)
	}
	if fimLinha != "" {
		iv.linha1, _ = strconv.Atoi(fimLinha)
	}
	return iv
}

func (f *fakeSheets) handler(t *testing.T) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.requisicoes++
		if len(f.falhas) > 0 {
			status := f.falhas[0]
			f.falhas = f.falhas[1:]
			if f.retryHdr != "" {
				w.Header().Set("Retry-After", f.retryHdr)
			}
			w.WriteHeader(status)
			_, _ = w.Write([]byte(`{"error":{"code":` + strconv.Itoa(status) + `,"message":"falha simulada"}}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		caminho := strings.TrimPrefix(r.URL.Path, "/v4/spreadsheets/planilha-teste")
		switch {
		case r.Method == http.MethodGet && caminho == "":
			var sheets []map[string]any
			for _, a := range f.ordem {
				sheets = append(sheets, map[string]any{"properties": map[string]any{"title": a}})
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"sheets": sheets})
		case r.Method == http.MethodPost && caminho == ":batchUpdate":
			var corpo struct {
				Requests []struct {
					AddSheet struct {
						Properties struct{ Title string } `json:"properties"`
					} `json:"addSheet"`
				} `json:"requests"`
			}
			_ = json.NewDecoder(r.Body).Decode(&corpo)
			for _, req := range corpo.Requests {
				f.abas[req.AddSheet.Properties.Title] = nil
				f.ordem = append(f.ordem, req.AddSheet.Properties.Title)
			}
			_, _ = w.Write([]byte(`{}`))
		case strings.HasPrefix(caminho, "/values/"):
			iv := lerIntervaloA1(t, strings.TrimPrefix(caminho, "/values/"))
			linhas, ok := f.abas[iv.aba]
			if !ok {
				w.WriteHeader(http.StatusBadRequest)
				_, _ = w.Write([]byte(`{"error":{"code":400,"message":"Unable to parse range"}}`))
				return
			}
			if r.Method == http.MethodGet {
				_ = json.NewEncoder(w).Encode(map[string]any{"values": f.recorte(linhas, iv)})
				return
			}
			var corpo struct{ Values [][]any }
			_ = json.NewDecoder(r.Body).Decode(&corpo)
			f.updates = append(f.updates, iv.aba+"!"+strconv.Itoa(iv.linha0)+" "+r.URL.Query().Get("valueInputOption"))
			for len(linhas) < iv.linha0 {
				linhas = append(linhas, nil)
			}
			linha := linhas[iv.linha0-1]
			for i, v := range corpo.Values[0] {
				col := iv.col0 + i
				for len(linha) <= col {
					linha = append(linha, "")
				}
				texto, _ := v.(string)
				if f.adulterar && i == 0 {
					texto += "?"
				}
				linha[col] = texto
			}
			linhas[iv.linha0-1] = linha
			f.abas[iv.aba] = linhas
			_, _ = w.Write([]byte(`{}`))
		default:
			t.Errorf("rota inesperada: %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	})
}

// recorte mimics values.get: only the range, empty trailing cells and rows trimmed.
func (f *fakeSheets) recorte(linhas [][]string, iv intervalo) [][]string {
	var out [][]string
	for n := iv.linha0; n <= iv.linha1 && n <= len(linhas); n++ {
		var linha []string
		for c := iv.col0; c <= iv.col1 && c < len(linhas[n-1]); c++ {
			linha = append(linha, linhas[n-1][c])
		}
		for len(linha) > 0 && linha[len(linha)-1] == "" {
			linha = linha[:len(linha)-1]
		}
		out = append(out, linha)
	}
	for len(out) > 0 && len(out[len(out)-1]) == 0 {
		out = out[:len(out)-1]
	}
	if out == nil {
		out = [][]string{}
	}
	return out
}

func novaGoogleFake(t *testing.T, f *fakeSheets) *Google {
	t.Helper()
	srv := httptest.NewServer(f.handler(t))
	t.Cleanup(srv.Close)
	g, err := novaGoogle(context.Background(), "planilha-teste", srv.Client(), srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	g.cliente.Transport.(*transporteComRetry).espera = func(context.Context, time.Duration) error { return nil }
	t.Cleanup(func() { _ = g.Fechar() })
	return g
}

const abaFones = "Fones de Ouvido"

func TestGoogle_PrepararAbaCriaAbaECabecalhoRAW(t *testing.T) {
	// Arrange
	f := novoFake()
	g := novaGoogleFake(t, f)
	l, _ := LayoutDaAba("Capas & Proteção")
	// Act
	err := g.PrepararAba(context.Background(), "Capas & Proteção", l)
	// Assert
	if err != nil {
		t.Fatal(err)
	}
	if got := f.abas["Capas & Proteção"][0]; !iguais(got, l.Titulos) {
		t.Errorf("cabecalho = %v", got)
	}
	if len(f.updates) != 1 || !strings.HasSuffix(f.updates[0], " RAW") {
		t.Errorf("updates = %v", f.updates)
	}
}

func TestGoogle_PrepararAbaNaoSobrescreveCabecalhoDiferente(t *testing.T) {
	// Arrange
	f := novoFake(abaFones)
	f.abas[abaFones] = [][]string{{"CODIGO", "DESCRICAO"}}
	g := novaGoogleFake(t, f)
	l, _ := LayoutDaAba(abaFones)
	// Act
	err := g.PrepararAba(context.Background(), abaFones, l)
	// Assert
	if !errors.Is(err, ErrCabecalho) {
		t.Fatalf("erro = %v", err)
	}
	if f.abas[abaFones][0][0] != "CODIGO" || len(f.updates) != 0 {
		t.Error("cabecalho do usuario foi alterado")
	}
}

func TestGoogle_PrepararAbaAceitaCabecalhoCerto(t *testing.T) {
	// Arrange
	l, _ := LayoutDaAba(abaFones)
	f := novoFake(abaFones)
	f.abas[abaFones] = [][]string{append([]string(nil), l.Titulos...)}
	g := novaGoogleFake(t, f)
	// Act
	err := g.PrepararAba(context.Background(), abaFones, l)
	// Assert
	if err != nil || len(f.updates) != 0 {
		t.Errorf("err=%v updates=%v", err, f.updates)
	}
}

func TestGoogle_EscreverLinhaRAWEConfere(t *testing.T) {
	// Arrange
	f := novoFake(abaFones)
	f.abas[abaFones] = [][]string{{"SKU"}, {"X"}}
	g := novaGoogleFake(t, f)
	valores := []string{"=HYPERLINK(\"https://mal.test\")", "Fone", "", "", "", "", "", "https://f/captures/a.jpg"}
	// Act
	err := g.EscreverLinha(context.Background(), abaFones, 3, valores)
	// Assert
	if err != nil {
		t.Fatal(err)
	}
	if f.abas[abaFones][2][0] != valores[0] {
		t.Errorf("formula foi alterada: %q", f.abas[abaFones][2][0])
	}
	if len(f.updates) != 1 || f.updates[0] != abaFones+"!3 RAW" {
		t.Errorf("updates = %v", f.updates)
	}
}

func TestGoogle_EscreverLinhaRecusaLinhaOcupada(t *testing.T) {
	// Arrange
	f := novoFake(abaFones)
	f.abas[abaFones] = [][]string{{"SKU"}, {"", "ja tem"}}
	g := novaGoogleFake(t, f)
	// Act
	err := g.EscreverLinha(context.Background(), abaFones, 2, []string{"A", "B"})
	// Assert
	if !errors.Is(err, ErrLinhaOcupada) || len(f.updates) != 0 {
		t.Errorf("err=%v updates=%v", err, f.updates)
	}
}

func TestGoogle_EscreverLinhaDetectaConflito(t *testing.T) {
	// Arrange: a leitura de volta nao bate com o que foi enviado
	f := novoFake(abaFones)
	f.abas[abaFones] = [][]string{{"SKU"}}
	f.adulterar = true
	g := novaGoogleFake(t, f)
	// Act
	err := g.EscreverLinha(context.Background(), abaFones, 2, []string{"A", "B"})
	// Assert
	if !errors.Is(err, ErrConflitoEscrita) {
		t.Errorf("err = %v", err)
	}
}

func TestGoogle_EscreverLinhaRecusaLinha1(t *testing.T) {
	// Arrange
	g := novaGoogleFake(t, novoFake(abaFones))
	// Act + Assert
	if err := g.EscreverLinha(context.Background(), abaFones, 1, []string{"A"}); err == nil {
		t.Error("escreveu no cabecalho")
	}
	if err := g.EscreverLinha(context.Background(), abaFones, 2, nil); err == nil {
		t.Error("linha sem valores aceita")
	}
}

func TestGoogle_LerTudoComAspasNoNome(t *testing.T) {
	// Arrange
	aba := "Aba d'Água"
	f := novoFake(aba)
	f.abas[aba] = [][]string{{"A", "B", "C"}, {"1", "2", "3"}}
	g := novaGoogleFake(t, f)
	// Act
	linhas, err := g.LerTudo(context.Background(), aba, 2)
	// Assert
	if err != nil {
		t.Fatal(err)
	}
	if len(linhas) != 2 || len(linhas[1]) != 2 || linhas[1][1] != "2" {
		t.Errorf("linhas = %v", linhas)
	}
}

func TestGoogle_RepeteEm429E5xx(t *testing.T) {
	// Arrange
	f := novoFake(abaFones)
	f.falhas = []int{429, 503, 500}
	f.retryHdr = "0"
	g := novaGoogleFake(t, f)
	// Act
	nomes, err := g.NomesAbas(context.Background())
	// Assert
	if err != nil || len(nomes) != 1 || f.requisicoes != 4 {
		t.Errorf("nomes=%v err=%v requisicoes=%d", nomes, err, f.requisicoes)
	}
}

func TestGoogle_DesisteDepoisDasTentativas(t *testing.T) {
	// Arrange
	f := novoFake(abaFones)
	f.falhas = []int{500, 500, 500, 500, 500, 500}
	g := novaGoogleFake(t, f)
	// Act
	_, err := g.NomesAbas(context.Background())
	// Assert
	if err == nil || f.requisicoes != googleTentativas {
		t.Errorf("err=%v requisicoes=%d", err, f.requisicoes)
	}
}

func TestGoogle_NaoRepete4xx(t *testing.T) {
	// Arrange
	f := novoFake(abaFones)
	f.falhas = []int{403}
	g := novaGoogleFake(t, f)
	// Act
	_, err := g.NomesAbas(context.Background())
	// Assert
	if err == nil || f.requisicoes != 1 {
		t.Errorf("err=%v requisicoes=%d", err, f.requisicoes)
	}
}

func TestRetryAfter(t *testing.T) {
	agora := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	casos := []struct {
		valor string
		d     time.Duration
		ok    bool
	}{
		{"", 0, false}, {"2", 2 * time.Second, true}, {"0.5", 500 * time.Millisecond, true},
		{"999", 30 * time.Second, true}, {"abc", 0, false}, {"-1", 0, false},
		{agora.Add(3 * time.Second).Format(http.TimeFormat), 3 * time.Second, true},
		{agora.Add(-time.Hour).Format(http.TimeFormat), 0, true},
	}
	for _, c := range casos {
		// Arrange + Act
		d, ok := retryAfter(c.valor, agora)
		// Assert
		if d != c.d || ok != c.ok {
			t.Errorf("retryAfter(%q) = %v %v", c.valor, d, ok)
		}
	}
}

func TestBackoffComJitterTemTeto(t *testing.T) {
	for tentativa := 0; tentativa < 10; tentativa++ {
		// Arrange + Act
		d := backoffComJitter(tentativa)
		// Assert
		if d < 0 || d > googleBackoffMax {
			t.Errorf("tentativa %d: %v", tentativa, d)
		}
	}
}

func TestLerContaServico(t *testing.T) {
	// Arrange + Act
	_, errOK := LerContaServico([]byte(`{"client_email":"a@b.iam.gserviceaccount.com","private_key":"-----BEGIN"}`))
	_, errSemChave := LerContaServico([]byte(`{"client_email":"a@b"}`))
	_, errJSON := LerContaServico([]byte(`nao json`))
	// Assert
	if errOK != nil || errSemChave == nil || errJSON == nil {
		t.Errorf("%v %v %v", errOK, errSemChave, errJSON)
	}
}

func TestNovaGoogle_RecusaCredencialRuim(t *testing.T) {
	// Arrange + Act
	_, err := NovaGoogle(context.Background(), "id", []byte(`{"client_email":"a@b","private_key":"nao e pem"}`))
	// Assert
	if err == nil {
		t.Error("credencial invalida aceita")
	}
}

func TestNovaGoogle_RecusaSemID(t *testing.T) {
	// Arrange + Act
	_, err := novaGoogle(context.Background(), " ", nil, "")
	_, errEndpoint := novaGoogle(context.Background(), "id", nil, "::")
	// Assert
	if err == nil || errEndpoint == nil {
		t.Errorf("%v %v", err, errEndpoint)
	}
}

func TestPrepararTodas_SeteAbasDoCatalogo(t *testing.T) {
	// Arrange
	f := novoFake()
	g := novaGoogleFake(t, f)
	var abas []string
	for _, c := range domain.Categorias() {
		abas = append(abas, c.Aba)
	}
	// Act
	err := PrepararTodas(context.Background(), g, abas)
	errFora := PrepararTodas(context.Background(), g, []string{"Planilha1"})
	// Assert
	if err != nil {
		t.Fatal(err)
	}
	if len(f.ordem) != 7 {
		t.Errorf("abas criadas: %v", f.ordem)
	}
	if errFora == nil {
		t.Error("aba fora do catalogo aceita")
	}
}

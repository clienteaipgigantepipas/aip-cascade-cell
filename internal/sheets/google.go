package sheets

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"golang.org/x/oauth2"
	"golang.org/x/oauth2/google"
	"google.golang.org/api/option"
	gsheets "google.golang.org/api/sheets/v4"
)

const (
	googleTimeout     = 15 * time.Second
	googleTentativas  = 5
	googleBackoffBase = 100 * time.Millisecond
	googleBackoffMax  = 2 * time.Second
)

// Google writes to a Google spreadsheet with a service account. Values are
// always sent with valueInputOption RAW, so "=HYPERLINK(...)" stays text.
type Google struct {
	servico       *gsheets.Service
	spreadsheetID string
	cliente       *http.Client
}

// ContaServico is the part of a service-account JSON the config check needs.
type ContaServico struct {
	ClientEmail string `json:"client_email"`
	PrivateKey  string `json:"private_key"`
}

// LerContaServico checks a service-account JSON without contacting Google.
func LerContaServico(credenciais []byte) (ContaServico, error) {
	var c ContaServico
	if err := json.Unmarshal(credenciais, &c); err != nil {
		return ContaServico{}, errors.New("JSON da service account invalido")
	}
	if strings.TrimSpace(c.ClientEmail) == "" || strings.TrimSpace(c.PrivateKey) == "" {
		return ContaServico{}, errors.New("JSON da service account precisa de client_email e private_key")
	}
	return c, nil
}

// NovaGoogle opens a spreadsheet with service-account credentials.
func NovaGoogle(ctx context.Context, spreadsheetID string, credenciais []byte) (*Google, error) {
	if _, err := LerContaServico(credenciais); err != nil {
		return nil, err
	}
	cred, err := google.CredentialsFromJSON(ctx, credenciais, gsheets.SpreadsheetsScope)
	if err != nil {
		return nil, errors.New("credencial da service account recusada")
	}
	cliente := oauth2.NewClient(ctx, cred.TokenSource)
	return novaGoogle(ctx, spreadsheetID, cliente, "")
}

// novaGoogle is the constructor the tests use with a fake Sheets server.
func novaGoogle(ctx context.Context, spreadsheetID string, cliente *http.Client, endpoint string) (*Google, error) {
	if strings.TrimSpace(spreadsheetID) == "" {
		return nil, errors.New("spreadsheet_id obrigatorio")
	}
	if cliente == nil {
		cliente = &http.Client{}
	}
	base := cliente.Transport
	if base == nil {
		base = http.DefaultTransport
	}
	comRetry := *cliente
	comRetry.Transport = &transporteComRetry{base: base}
	opcoes := []option.ClientOption{option.WithHTTPClient(&comRetry)}
	if endpoint != "" {
		u, err := url.Parse(endpoint)
		if err != nil || u.Scheme == "" || u.Host == "" {
			return nil, fmt.Errorf("endpoint invalido %q", endpoint)
		}
		opcoes = append(opcoes, option.WithEndpoint(strings.TrimRight(endpoint, "/")+"/"))
	}
	servico, err := gsheets.NewService(ctx, opcoes...)
	if err != nil {
		return nil, fmt.Errorf("criando cliente do Google Sheets: %w", err)
	}
	return &Google{servico: servico, spreadsheetID: spreadsheetID, cliente: &comRetry}, nil
}

// NomesAbas lists the tab titles.
func (g *Google) NomesAbas(ctx context.Context) ([]string, error) {
	ctx, cancel := context.WithTimeout(ctx, googleTimeout)
	defer cancel()
	planilha, err := g.servico.Spreadsheets.Get(g.spreadsheetID).Fields("sheets.properties.title").Context(ctx).Do()
	if err != nil {
		return nil, fmt.Errorf("listando abas do Google Sheets: %w", err)
	}
	nomes := make([]string, 0, len(planilha.Sheets))
	for _, aba := range planilha.Sheets {
		if aba.Properties != nil {
			nomes = append(nomes, aba.Properties.Title)
		}
	}
	return nomes, nil
}

// LerTudo implements Planilha.
func (g *Google) LerTudo(ctx context.Context, aba string, largura int) ([][]string, error) {
	return g.lerIntervalo(ctx, aba, "A:"+NomeColuna(largura-1))
}

// EscreverLinha implements Planilha: check the row is empty, write it RAW in
// one range, read it back.
func (g *Google) EscreverLinha(ctx context.Context, aba string, linha int, valores []string) error {
	if err := validarLinha(linha, valores); err != nil {
		return err
	}
	intervalo := fmt.Sprintf("A%d:%s%d", linha, NomeColuna(len(valores)-1), linha)
	atual, err := g.lerIntervalo(ctx, aba, intervalo)
	if err != nil {
		return fmt.Errorf("conferindo a linha %d: %w", linha, err)
	}
	if len(atual) > 0 && !LinhaLimpa(atual[0], len(valores)) {
		return fmt.Errorf("%w: %s linha %d", ErrLinhaOcupada, aba, linha)
	}

	celulas := make([]any, len(valores))
	for i, v := range valores {
		celulas[i] = v
	}
	wctx, cancel := context.WithTimeout(ctx, googleTimeout)
	defer cancel()
	_, err = g.servico.Spreadsheets.Values.Update(g.spreadsheetID, intervaloComAba(aba, intervalo),
		&gsheets.ValueRange{MajorDimension: "ROWS", Values: [][]any{celulas}}).
		ValueInputOption("RAW").Context(wctx).Do()
	if err != nil {
		return fmt.Errorf("escrevendo %s linha %d: %w", aba, linha, err)
	}

	escrito, err := g.lerIntervalo(ctx, aba, intervalo)
	if err != nil {
		return fmt.Errorf("lendo de volta %s linha %d: %w", aba, linha, err)
	}
	if len(escrito) == 0 || !iguais(escrito[0], valores) {
		return fmt.Errorf("%w: %s linha %d", ErrConflitoEscrita, aba, linha)
	}
	return nil
}

// PrepararAba implements Planilha.
func (g *Google) PrepararAba(ctx context.Context, aba string, l Layout) error {
	nomes, err := g.NomesAbas(ctx)
	if err != nil {
		return err
	}
	existe := false
	for _, n := range nomes {
		existe = existe || n == aba
	}
	if !existe {
		cctx, cancel := context.WithTimeout(ctx, googleTimeout)
		defer cancel()
		_, err := g.servico.Spreadsheets.BatchUpdate(g.spreadsheetID, &gsheets.BatchUpdateSpreadsheetRequest{
			Requests: []*gsheets.Request{{AddSheet: &gsheets.AddSheetRequest{
				Properties: &gsheets.SheetProperties{Title: aba},
			}}},
		}).Context(cctx).Do()
		if err != nil {
			return fmt.Errorf("criando a aba: %w", err)
		}
	}
	cabecalho, err := g.lerIntervalo(ctx, aba, "1:1")
	if err != nil {
		return err
	}
	if len(cabecalho) > 0 && !LinhaLimpa(cabecalho[0], len(cabecalho[0])) {
		return ValidarCabecalho(cabecalho[0], l)
	}
	titulos := make([]any, len(l.Titulos))
	for i, t := range l.Titulos {
		titulos[i] = t
	}
	wctx, cancel := context.WithTimeout(ctx, googleTimeout)
	defer cancel()
	_, err = g.servico.Spreadsheets.Values.Update(g.spreadsheetID, intervaloComAba(aba, l.Intervalo(1)),
		&gsheets.ValueRange{MajorDimension: "ROWS", Values: [][]any{titulos}}).
		ValueInputOption("RAW").Context(wctx).Do()
	if err != nil {
		return fmt.Errorf("escrevendo o cabecalho: %w", err)
	}
	return nil
}

// Fechar implements Planilha.
func (g *Google) Fechar() error {
	if t, ok := g.cliente.Transport.(*transporteComRetry); ok {
		if c, ok := t.base.(interface{ CloseIdleConnections() }); ok {
			c.CloseIdleConnections()
		}
	}
	return nil
}

func (g *Google) lerIntervalo(ctx context.Context, aba, intervalo string) ([][]string, error) {
	ctx, cancel := context.WithTimeout(ctx, googleTimeout)
	defer cancel()
	resp, err := g.servico.Spreadsheets.Values.Get(g.spreadsheetID, intervaloComAba(aba, intervalo)).
		MajorDimension("ROWS").ValueRenderOption("FORMATTED_VALUE").Context(ctx).Do()
	if err != nil {
		return nil, fmt.Errorf("lendo %s!%s: %w", aba, intervalo, err)
	}
	linhas := make([][]string, len(resp.Values))
	for i, linha := range resp.Values {
		linhas[i] = make([]string, len(linha))
		for j, v := range linha {
			linhas[i][j] = comoTexto(v)
		}
	}
	return linhas, nil
}

// intervaloComAba quotes the tab name: "Capas & Proteção" -> 'Capas & Proteção'!A1.
func intervaloComAba(aba, intervalo string) string {
	return "'" + strings.ReplaceAll(aba, "'", "''") + "'!" + intervalo
}

func comoTexto(v any) string {
	switch v := v.(type) {
	case nil:
		return ""
	case string:
		return v
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	case bool:
		return strconv.FormatBool(v)
	default:
		return fmt.Sprint(v)
	}
}

// transporteComRetry retries 429 and 5xx with jittered backoff or Retry-After,
// like the AIP-CASCADE Google client.
type transporteComRetry struct {
	base http.RoundTripper
	// espera is replaced in tests.
	espera func(ctx context.Context, d time.Duration) error
}

func (t *transporteComRetry) RoundTrip(req *http.Request) (*http.Response, error) {
	var corpo []byte
	if req.Body != nil {
		b, err := io.ReadAll(req.Body)
		_ = req.Body.Close()
		if err != nil {
			return nil, err
		}
		corpo = b
	}
	espera := t.espera
	if espera == nil {
		espera = esperar
	}
	for tentativa := 0; ; tentativa++ {
		r := req.Clone(req.Context())
		if req.Body != nil {
			r.Body = io.NopCloser(bytes.NewReader(corpo))
			r.ContentLength = int64(len(corpo))
			r.GetBody = func() (io.ReadCloser, error) { return io.NopCloser(bytes.NewReader(corpo)), nil }
		}
		resp, err := t.base.RoundTrip(r)
		if err != nil {
			return nil, err
		}
		if !repetivel(resp.StatusCode) || tentativa == googleTentativas-1 {
			return resp, nil
		}
		atraso, ok := retryAfter(resp.Header.Get("Retry-After"), time.Now())
		if !ok {
			atraso = backoffComJitter(tentativa)
		}
		_, _ = io.Copy(io.Discard, resp.Body)
		_ = resp.Body.Close()
		if err := espera(req.Context(), atraso); err != nil {
			return nil, err
		}
	}
}

func esperar(ctx context.Context, d time.Duration) error {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func repetivel(status int) bool {
	return status == http.StatusTooManyRequests || status >= http.StatusInternalServerError
}

func retryAfter(valor string, agora time.Time) (time.Duration, bool) {
	valor = strings.TrimSpace(valor)
	if valor == "" {
		return 0, false
	}
	if s, err := strconv.ParseFloat(valor, 64); err == nil && s >= 0 {
		d := time.Duration(s * float64(time.Second))
		return min(d, 30*time.Second), true
	}
	if quando, err := http.ParseTime(valor); err == nil {
		return min(max(quando.Sub(agora), 0), 30*time.Second), true
	}
	return 0, false
}

func backoffComJitter(tentativa int) time.Duration {
	teto := min(googleBackoffBase<<tentativa, googleBackoffMax)
	return time.Duration(rand.Int64N(int64(teto) + 1))
}

var _ Planilha = (*Google)(nil)

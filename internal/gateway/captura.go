package gateway

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"aipcell/captura/internal/domain"
	"aipcell/captura/internal/repository"
)

const (
	maxCorpoCaptura = 16 << 10
	timeoutCaptura  = 10 * time.Second
)

// RepoCapturas is the part of the repository the capture routes use.
type RepoCapturas interface {
	CriarCaptura(ctx context.Context, modo string, n repository.NovaCaptura) (repository.CapturaGravada, bool, error)
	ListarCapturas(ctx context.Context, f repository.FiltroCapturas) ([]repository.ResumoCaptura, error)
	CapturasExistentes(ctx context.Context, requestIDs []string) ([]string, error)
}

// CapturaHandler serves POST and GET /api/v1/capturas.
type CapturaHandler struct {
	repo   RepoCapturas
	modo   string
	regras domain.Regras
}

// NovoCapturaHandler needs the spreadsheet mode and ALLOWED_BLOB_HOSTS.
func NovoCapturaHandler(repo RepoCapturas, modo string, hostsBlob []string) *CapturaHandler {
	return &CapturaHandler{repo: repo, modo: modo, regras: domain.Regras{HostsBlobPermitidos: append([]string{}, hostsBlob...)}}
}

// Criar validates with the shared contract and stores capture + outbox in one
// transaction. Answers: 201 created; 409 same request_id already stored
// (idempotent success, with the stored capture); 400 with erros[] for invalid
// fields (never retried by the PWA); 401/403; 413; 415.
func (h *CapturaHandler) Criar(w http.ResponseWriter, r *http.Request) {
	u, ok := UsuarioDoContexto(r.Context())
	if !ok {
		escreverProblema(w, http.StatusUnauthorized, probTokenInvalido, "usuario nao autenticado")
		return
	}
	if _, err := uuid.Parse(u.ID); err != nil {
		escreverProblema(w, http.StatusUnauthorized, probTokenInvalido, "o sub do token deve ser um UUID")
		return
	}
	corpo, ok := lerCorpoJSON(w, r, maxCorpoCaptura)
	if !ok {
		return
	}
	c, err := domain.ProcessarCaptura(corpo, h.regras)
	if err != nil {
		var erros domain.ErrosValidacao
		if errors.As(err, &erros) {
			escreverProblemaCom(w, Problema{Type: probPayloadInvalido, Status: http.StatusBadRequest,
				Detail: "captura invalida", Erros: erros})
			return
		}
		escreverProblema(w, http.StatusBadRequest, probPayloadInvalido, "captura invalida")
		return
	}
	if chave := strings.TrimSpace(r.Header.Get("X-Idempotency-Key")); chave != "" && !strings.EqualFold(chave, c.RequestID) {
		escreverProblema(w, http.StatusBadRequest, probIdempotencia, "X-Idempotency-Key deve ser igual ao request_id do corpo")
		return
	}
	// Products are counter/cashier work; service orders also the technician's.
	if c.Tipo == domain.TipoOS && !u.Tem(PapelOperador, PapelTecnico, PapelAdmin) ||
		c.Tipo == domain.TipoProduto && !u.Tem(PapelOperador, PapelAdmin) {
		escreverProblema(w, http.StatusForbidden, probProibido, "seu papel nao pode registrar "+strings.ToLower(string(c.Tipo)))
		return
	}

	payload, err := json.Marshal(c)
	if err != nil {
		escreverProblema(w, http.StatusInternalServerError, probInterno, "codificando a captura")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), timeoutCaptura)
	defer cancel()
	g, criada, err := h.repo.CriarCaptura(ctx, h.modo, repository.NovaCaptura{
		RequestID: c.RequestID, UserID: u.ID, Categoria: c.Categoria, Tipo: string(c.Tipo), Aba: c.Aba(),
		FotoPrincipal: c.FotoPrincipal(), QRCodeURL: c.QRCodeURL, Payload: payload,
		CapturadoEm: horarioCaptura(r.Header.Get("X-Captured-At"), time.Now()),
	})
	switch {
	case errors.Is(err, repository.ErrAbaInexistente):
		escreverProblemaCom(w, Problema{Type: probPayloadInvalido, Status: http.StatusBadRequest,
			Detail: "a aba da categoria nao existe na planilha", Erros: []domain.ErroCampo{{Campo: "categoria", Codigo: domain.CodigoNaoPermitido}}})
	case err != nil:
		escreverProblema(w, http.StatusInternalServerError, probInterno, "gravando a captura")
	case !criada:
		escreverProblemaCom(w, Problema{Type: probDuplicado, Status: http.StatusConflict,
			Detail: "request_id ja registrado: a captura original esta salva", Captura: g})
	default:
		w.Header().Set("Location", "/api/v1/capturas/"+g.ID)
		escreverJSON(w, http.StatusCreated, g)
	}
}

// Listar serves the history: ?categoria=&limite=&antes=RFC3339 (newest first).
func (h *CapturaHandler) Listar(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	f := repository.FiltroCapturas{Categoria: q.Get("categoria"), Limite: 50}
	if f.Categoria != "" {
		if _, ok := domain.CategoriaPorSlug(f.Categoria); !ok {
			erroConsulta(w, "categoria")
			return
		}
	}
	if v := q.Get("limite"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > 100 {
			erroConsulta(w, "limite")
			return
		}
		f.Limite = n
	}
	if v := q.Get("antes"); v != "" {
		t, err := time.Parse(time.RFC3339Nano, v)
		if err != nil {
			erroConsulta(w, "antes")
			return
		}
		f.Antes = &t
	}
	if desconhecido := chaveDesconhecida(q, "categoria", "limite", "antes"); desconhecido != "" {
		erroConsulta(w, desconhecido)
		return
	}
	lista, err := h.repo.ListarCapturas(r.Context(), f)
	if err != nil {
		escreverProblema(w, http.StatusInternalServerError, probInterno, "listando capturas")
		return
	}
	resp := map[string]any{"capturas": lista}
	if len(lista) == f.Limite {
		resp["proximo"] = lista[len(lista)-1].CriadoEm.Format(time.RFC3339Nano)
	}
	escreverJSON(w, http.StatusOK, resp)
}

// Existentes serves GET /api/v1/capturas/existentes?ids=uuid,uuid (up to 50):
// {"existentes": [...]}, the request_ids still stored.
func (h *CapturaHandler) Existentes(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	if desconhecido := chaveDesconhecida(q, "ids"); desconhecido != "" {
		erroConsulta(w, desconhecido)
		return
	}
	var ids []string
	for _, v := range strings.Split(q.Get("ids"), ",") {
		v = strings.TrimSpace(v)
		if v == "" {
			continue
		}
		u, err := uuid.Parse(v)
		if err != nil {
			erroConsulta(w, "ids")
			return
		}
		ids = append(ids, u.String())
	}
	if len(ids) > repository.MaxConsultaExistentes {
		erroConsulta(w, "ids")
		return
	}
	existentes, err := h.repo.CapturasExistentes(r.Context(), ids)
	if err != nil {
		escreverProblema(w, http.StatusInternalServerError, probInterno, "consultando capturas")
		return
	}
	escreverJSON(w, http.StatusOK, map[string][]string{"existentes": existentes})
}

func erroConsulta(w http.ResponseWriter, campo string) {
	escreverProblemaCom(w, Problema{Type: probPayloadInvalido, Status: http.StatusBadRequest,
		Detail: "parametro de consulta invalido", Erros: []domain.ErroCampo{{Campo: campo, Codigo: domain.CodigoInvalido}}})
}

func chaveDesconhecida(q url.Values, conhecidas ...string) string {
	for k := range q {
		achou := false
		for _, c := range conhecidas {
			achou = achou || k == c
		}
		if !achou {
			return k
		}
	}
	return ""
}

func bytesLeitor(b []byte) io.Reader { return bytes.NewReader(b) }

// Bounds for X-Captured-At. A phone clock can be wrong: a bad value never
// rejects the capture, it only falls back to the arrival time.
const (
	toleranciaRelogio = 5 * time.Minute
	idadeMaxCaptura   = 90 * 24 * time.Hour
)

// horarioCaptura reads X-Captured-At (RFC 3339, when the phone took the
// capture, so an offline capture keeps its real time). Missing, invalid, in
// the future or too old: nil, and the arrival time is used.
func horarioCaptura(valor string, agora time.Time) *time.Time {
	valor = strings.TrimSpace(valor)
	if valor == "" {
		return nil
	}
	t, err := time.Parse(time.RFC3339Nano, valor)
	if err != nil || t.After(agora.Add(toleranciaRelogio)) || t.Before(agora.Add(-idadeMaxCaptura)) {
		return nil
	}
	t = t.UTC()
	return &t
}

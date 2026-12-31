// Package gateway is the HTTP API, with the AIP-CASCADE gateway patterns:
// errors as application/problem+json, JWT HS256 with roles, CORS for exact
// origins, a token-bucket rate limit and small JSON bodies.
package gateway

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"

	"aipcell/captura/internal/domain"
)

const tipoBase = "https://aipcell/captura/probs/"

// Problem types.
const (
	probPayloadInvalido   = tipoBase + "invalid-payload"
	probJSONInvalido      = tipoBase + "invalid-json"
	probDuplicado         = tipoBase + "duplicate-request"
	probIdempotencia      = tipoBase + "invalid-idempotency-key"
	probGrandeDemais      = tipoBase + "request-too-large"
	probTipoMidia         = tipoBase + "unsupported-media-type"
	probSemToken          = tipoBase + "missing-token"
	probTokenInvalido     = tipoBase + "invalid-token"
	probProibido          = tipoBase + "forbidden"
	probLimite            = tipoBase + "rate-limited"
	probInterno           = tipoBase + "internal-error"
	probIndisponivel      = tipoBase + "unhealthy"
	probPresignInvalido   = tipoBase + "invalid-presign-request"
	probArquivoGrande     = tipoBase + "presign-file-too-large"
	probConfigInvalida    = tipoBase + "invalid-google-config"
	probGoogleInacessivel = tipoBase + "google-sheet-unreachable"
	probNaoEncontrado     = tipoBase + "not-found"
)

// Problema is an RFC 9457 problem with the extensions this API uses.
type Problema struct {
	Type    string             `json:"type"`
	Title   string             `json:"title"`
	Status  int                `json:"status"`
	Detail  string             `json:"detail,omitempty"`
	Erros   []domain.ErroCampo `json:"erros,omitempty"`
	Captura any                `json:"captura,omitempty"`
}

func escreverProblema(w http.ResponseWriter, status int, tipo, detalhe string) {
	escreverProblemaCom(w, Problema{Type: tipo, Status: status, Detail: detalhe})
}

func escreverProblemaCom(w http.ResponseWriter, p Problema) {
	if p.Title == "" {
		p.Title = http.StatusText(p.Status)
	}
	w.Header().Set("Content-Type", "application/problem+json")
	w.WriteHeader(p.Status)
	_ = json.NewEncoder(w).Encode(p)
}

func escreverJSON(w http.ResponseWriter, status int, corpo any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(corpo)
}

var errCorpoGrande = errors.New("corpo grande demais")

// lerCorpoJSON reads a JSON body up to max bytes. A missing or different
// Content-Type is 415; a bigger body is 413 (errCorpoGrande).
func lerCorpoJSON(w http.ResponseWriter, r *http.Request, max int64) ([]byte, bool) {
	tipo, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || tipo != "application/json" {
		escreverProblema(w, http.StatusUnsupportedMediaType, probTipoMidia, "o corpo deve ser application/json")
		return nil, false
	}
	corpo, err := io.ReadAll(http.MaxBytesReader(w, r.Body, max))
	if err != nil {
		var grande *http.MaxBytesError
		if errors.As(err, &grande) {
			escreverProblema(w, http.StatusRequestEntityTooLarge, probGrandeDemais,
				fmt.Sprintf("o corpo passa de %d KiB", max>>10))
			return nil, false
		}
		escreverProblema(w, http.StatusBadRequest, probJSONInvalido, "nao foi possivel ler o corpo")
		return nil, false
	}
	return corpo, true
}

// decodificarEstrito decodes a single JSON object with no unknown fields.
func decodificarEstrito(corpo []byte, alvo any) error {
	dec := json.NewDecoder(bytesLeitor(corpo))
	dec.DisallowUnknownFields()
	if err := dec.Decode(alvo); err != nil {
		return err
	}
	if dec.More() {
		return errors.New("o corpo deve ter um unico valor JSON")
	}
	var resto json.RawMessage
	if err := dec.Decode(&resto); !errors.Is(err, io.EOF) {
		return errors.New("o corpo deve ter um unico valor JSON")
	}
	return nil
}

// Package storage authorizes photo uploads. As in AIP-CASCADE, production
// uploads go through the PWA route /api/upload (Upstash Blob); this package is
// the development storage behind POST /api/v1/presign and the local PUT route.
package storage

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"

	"aipcell/captura/internal/domain"
)

const (
	// MaxImagemBytes is the photo limit, the same 2 MiB the qr-service accepts.
	MaxImagemBytes = 2 << 20
	// ValidadePresign is how long an upload authorization lasts.
	ValidadePresign = 15 * time.Minute
)

var (
	ErrTipoInvalido    = errors.New("o tipo deve ser image/jpeg ou image/png")
	ErrNomeInvalido    = errors.New("nome de arquivo invalido (letras, numeros, _ e -, com .jpg, .jpeg ou .png)")
	ErrArquivoGrande   = fmt.Errorf("o arquivo passa de %d MiB", MaxImagemBytes>>20)
	ErrTipoNaoBateNome = errors.New("a extensao do arquivo nao bate com o tipo")
)

// TiposPermitidos are the accepted MIME types.
var TiposPermitidos = []string{"image/jpeg", "image/png"}

var nomeValido = regexp.MustCompile(`^[A-Za-z0-9_-]{1,80}\.(jpg|jpeg|png)$`)

// Upload is an authorization to PUT one file.
type Upload struct {
	URL       string `json:"url"`       // where the client PUTs the bytes
	PublicURL string `json:"publicUrl"` // what goes in fotos[] / qr_code_url
	Key       string `json:"key"`
}

// Local issues keys under captures/<uuid>/ for the local PUT handler.
type Local struct {
	baseUpload  string
	basePublica string
}

// NovoLocal checks both bases. The public base must produce URLs the capture
// contract accepts (https, host in ALLOWED_BLOB_HOSTS, no port), otherwise
// every capture made with these photos would be refused.
func NovoLocal(baseUpload, basePublica string, hostsBlob []string) (*Local, error) {
	u, err := url.Parse(baseUpload)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.RawQuery != "" || u.Fragment != "" {
		return nil, errors.New("LOCAL_UPLOAD_BASE_URL deve ser uma URL http(s) absoluta")
	}
	basePublica = strings.TrimRight(basePublica, "/")
	if p, err := url.Parse(basePublica); err != nil || p.Path != "" ||
		!domain.URLBlobValida(basePublica+"/captures/00000000/foto.jpg", hostsBlob) {
		return nil, errors.New("PHOTO_PUBLIC_BASE_URL deve ser so a origem https publica da API (sem caminho nem porta), com host em ALLOWED_BLOB_HOSTS")
	}
	return &Local{baseUpload: strings.TrimRight(baseUpload, "/"), basePublica: basePublica}, nil
}

// Autorizar validates the request and returns where to PUT the file.
func (s *Local) Autorizar(_ context.Context, nome, tipo string, tamanho int64) (Upload, error) {
	if err := Validar(nome, tipo, tamanho); err != nil {
		return Upload{}, err
	}
	chave := "captures/" + uuid.NewString() + "/" + nome
	return Upload{URL: s.baseUpload + "/" + chave, PublicURL: s.basePublica + "/" + chave, Key: chave}, nil
}

// Validar checks name, MIME type and size.
func Validar(nome, tipo string, tamanho int64) error {
	if !nomeValido.MatchString(nome) {
		return ErrNomeInvalido
	}
	if tipo != "image/jpeg" && tipo != "image/png" {
		return ErrTipoInvalido
	}
	if png := strings.HasSuffix(nome, ".png"); png != (tipo == "image/png") {
		return ErrTipoNaoBateNome
	}
	if tamanho <= 0 || tamanho > MaxImagemBytes {
		return ErrArquivoGrande
	}
	return nil
}

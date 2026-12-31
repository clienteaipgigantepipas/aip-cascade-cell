package gateway

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"

	"aipcell/captura/internal/storage"
)

const maxCorpoPresign = 8 << 10

// Autorizador issues upload authorizations (storage.Local in development).
type Autorizador interface {
	Autorizar(ctx context.Context, nome, tipo string, tamanho int64) (storage.Upload, error)
}

type pedidoPresign struct {
	Filename    string `json:"filename"`
	ContentType string `json:"contentType"`
	Size        int64  `json:"size"`
}

// PresignHandler serves POST /api/v1/presign (body up to 8 KiB).
func PresignHandler(a Autorizador) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		corpo, ok := lerCorpoJSON(w, r, maxCorpoPresign)
		if !ok {
			return
		}
		var p pedidoPresign
		if err := decodificarEstrito(corpo, &p); err != nil {
			escreverProblema(w, http.StatusBadRequest, probPresignInvalido, "corpo invalido: use filename, contentType e size")
			return
		}
		up, err := a.Autorizar(r.Context(), p.Filename, p.ContentType, p.Size)
		switch {
		case errors.Is(err, storage.ErrArquivoGrande):
			escreverProblema(w, http.StatusRequestEntityTooLarge, probArquivoGrande, err.Error())
		case errors.Is(err, storage.ErrNomeInvalido), errors.Is(err, storage.ErrTipoInvalido), errors.Is(err, storage.ErrTipoNaoBateNome):
			escreverProblema(w, http.StatusBadRequest, probPresignInvalido, err.Error())
		case err != nil:
			escreverProblema(w, http.StatusInternalServerError, probInterno, "gerando a autorizacao de upload")
		default:
			escreverJSON(w, http.StatusOK, map[string]any{
				"url": up.URL, "publicUrl": up.PublicURL, "key": up.Key, "method": http.MethodPut,
				"expiresIn": int(storage.ValidadePresign.Seconds()), "maxSizeBytes": storage.MaxImagemBytes,
				"allowedMime": storage.TiposPermitidos,
			})
		}
	})
}

// UploadLocalHandler stores and serves files (development). PUT goes to
// /api/v1/local-uploads/captures/...; GET also answers on /captures/..., the
// path the capture contract requires, so PHOTO_PUBLIC_BASE_URL is just the
// public origin of this API. PUT checks the real type by magic bytes, never
// overwrites a key and writes atomically; GET serves the file as immutable.
func UploadLocalHandler(dir string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		chave := strings.TrimPrefix(r.URL.Path, "/api/v1/local-uploads/")
		if chave == r.URL.Path {
			chave = strings.TrimPrefix(r.URL.Path, "/")
			if r.Method != http.MethodGet && r.Method != http.MethodHead {
				w.Header().Set("Allow", "GET, HEAD")
				http.Error(w, "metodo nao permitido", http.StatusMethodNotAllowed)
				return
			}
		}
		if chave == "" || strings.ContainsAny(chave, "\\\x00:") || filepath.IsAbs(chave) ||
			filepath.ToSlash(filepath.Clean(chave)) != chave || !strings.HasPrefix(chave, "captures/") {
			http.NotFound(w, r)
			return
		}
		caminho := filepath.Join(dir, filepath.FromSlash(chave))
		switch r.Method {
		case http.MethodGet, http.MethodHead:
			info, err := os.Stat(caminho)
			if err != nil || !info.Mode().IsRegular() {
				http.NotFound(w, r)
				return
			}
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
			http.ServeFile(w, r, caminho)
		case http.MethodPut:
			receberUpload(w, r, caminho)
		default:
			w.Header().Set("Allow", "GET, HEAD, PUT")
			http.Error(w, "metodo nao permitido", http.StatusMethodNotAllowed)
		}
	})
}

func receberUpload(w http.ResponseWriter, r *http.Request, caminho string) {
	tipo := r.Header.Get("Content-Type")
	if tipo != "image/jpeg" && tipo != "image/png" {
		http.Error(w, "tipo nao suportado", http.StatusUnsupportedMediaType)
		return
	}
	if err := storage.Validar(filepath.Base(caminho), tipo, 1); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	dados, err := io.ReadAll(http.MaxBytesReader(w, r.Body, storage.MaxImagemBytes))
	if err != nil {
		var grande *http.MaxBytesError
		if errors.As(err, &grande) {
			http.Error(w, "arquivo passa de 2 MiB", http.StatusRequestEntityTooLarge)
			return
		}
		http.Error(w, "lendo o upload", http.StatusBadRequest)
		return
	}
	if len(dados) == 0 || http.DetectContentType(dados) != tipo {
		http.Error(w, "o conteudo nao e "+tipo, http.StatusUnsupportedMediaType)
		return
	}
	if err := os.MkdirAll(filepath.Dir(caminho), 0o750); err != nil {
		http.Error(w, "criando a pasta", http.StatusInternalServerError)
		return
	}
	tmp, err := os.CreateTemp(filepath.Dir(caminho), ".upload-*.tmp")
	if err != nil {
		http.Error(w, "criando arquivo temporario", http.StatusInternalServerError)
		return
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	if _, err := tmp.Write(dados); err != nil {
		_ = tmp.Close()
		http.Error(w, "gravando o upload", http.StatusInternalServerError)
		return
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		http.Error(w, "gravando o upload", http.StatusInternalServerError)
		return
	}
	if err := tmp.Close(); err != nil {
		http.Error(w, "gravando o upload", http.StatusInternalServerError)
		return
	}
	// os.Link fails if the key exists: an upload never replaces another photo.
	if err := os.Link(tmp.Name(), caminho); err != nil {
		if errors.Is(err, os.ErrExist) {
			http.Error(w, "essa chave ja tem um arquivo", http.StatusConflict)
			return
		}
		slog.Error("upload_local", "erro", err)
		http.Error(w, "instalando o upload", http.StatusInternalServerError)
		return
	}
	w.WriteHeader(http.StatusCreated)
}

// TokenDevHandler issues a 1-hour token for local tests only: the peer must be
// loopback and the Host localhost/127.0.0.1. ?papel= picks the role (admin).
func TokenDevHandler(segredo []byte) http.Handler {
	segredo = append([]byte(nil), segredo...)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host, _, err := net.SplitHostPort(r.RemoteAddr)
		ip := net.ParseIP(host)
		nomeHost := r.Host
		if h, _, err := net.SplitHostPort(r.Host); err == nil {
			nomeHost = h
		}
		if err != nil || ip == nil || !ip.IsLoopback() || (nomeHost != "localhost" && nomeHost != "127.0.0.1") {
			escreverProblema(w, http.StatusForbidden, probProibido, "so para desenvolvimento local")
			return
		}
		papel := r.URL.Query().Get("papel")
		if papel == "" {
			papel = PapelAdmin
		}
		valido := false
		for _, p := range PapeisValidos {
			valido = valido || p == papel
		}
		if !valido {
			escreverProblema(w, http.StatusBadRequest, probPayloadInvalido, "papel deve ser operador, tecnico ou admin")
			return
		}
		agora := time.Now()
		assinado, err := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
			"sub": uuid.NewString(), "role": papel, "iat": agora.Unix(), "exp": agora.Add(time.Hour).Unix(),
		}).SignedString(segredo)
		if err != nil {
			escreverProblema(w, http.StatusInternalServerError, probInterno, "assinando o token")
			return
		}
		escreverJSON(w, http.StatusOK, map[string]string{"token": assinado, "papel": papel})
	})
}

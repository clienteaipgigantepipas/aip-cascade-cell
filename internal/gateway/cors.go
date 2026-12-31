package gateway

import (
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
)

const (
	corsMetodos    = "GET, POST, PUT, DELETE, OPTIONS"
	corsCabecalhos = "Authorization, Content-Type, X-Idempotency-Key, X-Captured-At"
)

// ParseOrigensCORS reads CORS_ALLOWED_ORIGINS: exact https origins (http only
// for localhost), never "*". Same rule as AIP-CASCADE and the qr-service.
func ParseOrigensCORS(valor string) ([]string, error) {
	var origens []string
	vistas := map[string]bool{}
	for _, item := range strings.Split(valor, ",") {
		bruta := strings.TrimSpace(item)
		if bruta == "" {
			continue
		}
		origem, err := origemCanonica(bruta, true)
		if err != nil {
			return nil, fmt.Errorf("origem CORS invalida %q: %w", bruta, err)
		}
		if !vistas[origem] {
			vistas[origem] = true
			origens = append(origens, origem)
		}
	}
	return origens, nil
}

func origemCanonica(valor string, permitirBarraFinal bool) (string, error) {
	u, err := url.Parse(valor)
	if err != nil || u.Host == "" || u.User != nil ||
		(u.Path != "" && !(permitirBarraFinal && u.Path == "/")) ||
		u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.Opaque != "" ||
		strings.ContainsAny(u.Host, "*/ \t\r\n@") {
		return "", fmt.Errorf("origem invalida")
	}
	if p := u.Port(); p != "" {
		if strings.HasSuffix(u.Host, ":") || strings.Trim(p, "0123456789") != "" {
			return "", fmt.Errorf("porta invalida")
		}
	} else if strings.HasSuffix(u.Host, ":") {
		return "", fmt.Errorf("porta invalida")
	}
	esquema := strings.ToLower(u.Scheme)
	if esquema != "https" && !(esquema == "http" && ehLocalhost(u.Hostname())) {
		return "", fmt.Errorf("a origem deve usar HTTPS (HTTP so para localhost)")
	}
	return esquema + "://" + strings.ToLower(u.Host), nil
}

func ehLocalhost(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func middlewareCORS(origens []string, next http.Handler) http.Handler {
	permitidas := make(map[string]bool, len(origens))
	for _, o := range origens {
		permitidas[o] = true
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		pedida := r.Header.Get("Origin")
		if pedida == "" {
			next.ServeHTTP(w, r)
			return
		}
		w.Header().Add("Vary", "Origin")
		origem, err := origemCanonica(pedida, false)
		if err != nil || !permitidas[origem] {
			if r.Method == http.MethodOptions {
				http.Error(w, http.StatusText(http.StatusForbidden), http.StatusForbidden)
				return
			}
			next.ServeHTTP(w, r)
			return
		}
		w.Header().Set("Access-Control-Allow-Origin", origem)
		if r.Method == http.MethodOptions && r.Header.Get("Access-Control-Request-Method") != "" {
			w.Header().Set("Access-Control-Allow-Methods", corsMetodos)
			w.Header().Set("Access-Control-Allow-Headers", corsCabecalhos)
			w.Header().Set("Access-Control-Max-Age", "600")
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

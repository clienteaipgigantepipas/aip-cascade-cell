package gateway

import (
	"context"
	"fmt"
	"math"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

// RequisicoesPorMinutoPadrao is the per-IP limit (as in AIP-CASCADE).
const RequisicoesPorMinutoPadrao = 600.0

const (
	ttlBalde = 10 * time.Minute
)

type balde struct {
	tokens float64
	ultimo time.Time
	visto  time.Time
}

// Limitador is a token bucket per client IP. X-Forwarded-For is honored only
// when the direct peer is a trusted proxy (TRUSTED_PROXIES).
type Limitador struct {
	mu         sync.Mutex
	baldes     map[string]*balde
	capacidade float64
	taxa       float64 // tokens per second
	proxies    []*net.IPNet
	agora      func() time.Time
}

// NovoLimitador builds a limiter; proxies are IPs or CIDRs.
func NovoLimitador(porMinuto float64, proxies []string) (*Limitador, error) {
	if porMinuto <= 0 {
		porMinuto = RequisicoesPorMinutoPadrao
	}
	l := &Limitador{baldes: map[string]*balde{}, capacidade: porMinuto, taxa: porMinuto / 60, agora: time.Now}
	for _, p := range proxies {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		if _, rede, err := net.ParseCIDR(p); err == nil {
			l.proxies = append(l.proxies, rede)
			continue
		}
		ip := net.ParseIP(p)
		if ip == nil {
			return nil, fmt.Errorf("proxy confiavel invalido %q", p)
		}
		bits := 128
		if ip.To4() != nil {
			ip, bits = ip.To4(), 32
		}
		l.proxies = append(l.proxies, &net.IPNet{IP: ip, Mask: net.CIDRMask(bits, bits)})
	}
	return l, nil
}

// Permitir consumes one token for the key.
func (l *Limitador) Permitir(chave string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	agora := l.agora()
	b, ok := l.baldes[chave]
	if !ok {
		b = &balde{tokens: l.capacidade, ultimo: agora}
		l.baldes[chave] = b
	}
	if d := agora.Sub(b.ultimo).Seconds(); d > 0 {
		b.tokens = math.Min(l.capacidade, b.tokens+d*l.taxa)
		b.ultimo = agora
	}
	b.visto = agora
	if b.tokens >= 1 {
		b.tokens--
		return true
	}
	return false
}

// Middleware answers 429 with Retry-After when the client is over the limit.
func (l *Limitador) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !l.Permitir(ipDoCliente(r, l.proxies)) {
			w.Header().Set("Retry-After", "60")
			escreverProblema(w, http.StatusTooManyRequests, probLimite, "limite de requisicoes, tente de novo em instantes")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// Limpar drops buckets idle for 10 minutes.
func (l *Limitador) Limpar() {
	l.mu.Lock()
	defer l.mu.Unlock()
	agora := l.agora()
	for k, b := range l.baldes {
		if agora.Sub(b.visto) > ttlBalde {
			delete(l.baldes, k)
		}
	}
}

// RodarLimpeza cleans every intervalo until ctx ends.
func (l *Limitador) RodarLimpeza(ctx context.Context, intervalo time.Duration) {
	t := time.NewTicker(intervalo)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			l.Limpar()
		}
	}
}

func (l *Limitador) tamanho() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.baldes)
}

func ipDoCliente(r *http.Request, proxies []*net.IPNet) string {
	remoto := ipRemoto(r.RemoteAddr)
	if !confiavel(remoto, proxies) {
		return remoto
	}
	if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
		partes := strings.Split(xff, ",")
		atual := remoto
		for i := len(partes) - 1; i >= 0; i-- {
			if !confiavel(atual, proxies) {
				return atual
			}
			ip := net.ParseIP(strings.TrimSpace(partes[i]))
			if ip == nil {
				return remoto
			}
			atual = ip.String()
		}
		return atual
	}
	if ip := net.ParseIP(strings.TrimSpace(r.Header.Get("X-Real-IP"))); ip != nil {
		return ip.String()
	}
	return remoto
}

func ipRemoto(endereco string) string {
	host, _, err := net.SplitHostPort(endereco)
	if err != nil {
		host = endereco
	}
	if ip := net.ParseIP(host); ip != nil {
		return ip.String()
	}
	return host
}

func confiavel(ip string, proxies []*net.IPNet) bool {
	p := net.ParseIP(ip)
	for _, rede := range proxies {
		if p != nil && rede.Contains(p) {
			return true
		}
	}
	return false
}

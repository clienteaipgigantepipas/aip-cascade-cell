package gateway

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	"github.com/golang-jwt/jwt/v5"
)

// Roles.
const (
	PapelOperador = "operador"
	PapelTecnico  = "tecnico"
	PapelAdmin    = "admin"
)

// PapeisValidos are the roles cmd/mint-token issues.
var PapeisValidos = []string{PapelOperador, PapelTecnico, PapelAdmin}

// MinSegredoJWT is the minimum JWT_SECRET size (HS256).
const MinSegredoJWT = 32

type chaveUsuario struct{}

// Usuario is the authenticated caller.
type Usuario struct {
	ID     string
	Papeis []string
}

// Tem reports whether the user has any of the roles.
func (u Usuario) Tem(papeis ...string) bool {
	for _, p := range papeis {
		for _, q := range u.Papeis {
			if p == q {
				return true
			}
		}
	}
	return false
}

// UsuarioDoContexto returns the user the JWT middleware stored.
func UsuarioDoContexto(ctx context.Context) (Usuario, bool) {
	u, ok := ctx.Value(chaveUsuario{}).(Usuario)
	return u, ok && u.ID != ""
}

// JWT validates HS256 bearer tokens (exp and sub required), as AIP-CASCADE.
type JWT struct{ segredo []byte }

// NovoJWT refuses a short secret.
func NovoJWT(segredo []byte) (*JWT, error) {
	if len(segredo) < MinSegredoJWT {
		return nil, fmt.Errorf("JWT_SECRET precisa de pelo menos %d bytes", MinSegredoJWT)
	}
	return &JWT{segredo: append([]byte(nil), segredo...)}, nil
}

// Exigir wraps next: 401 without a valid token, 403 without one of the roles.
func (j *JWT) Exigir(next http.Handler, papeis ...string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		bruto, motivo := extrairBearer(r)
		if motivo != "" {
			escreverProblema(w, http.StatusUnauthorized, probSemToken, motivo)
			return
		}
		token, err := jwt.Parse(bruto, func(*jwt.Token) (any, error) { return j.segredo, nil },
			jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}),
			jwt.WithExpirationRequired(),
		)
		if err != nil || !token.Valid {
			escreverProblema(w, http.StatusUnauthorized, probTokenInvalido, "token invalido ou expirado")
			return
		}
		claims, _ := token.Claims.(jwt.MapClaims)
		sub, _ := claims["sub"].(string)
		if strings.TrimSpace(sub) == "" {
			escreverProblema(w, http.StatusUnauthorized, probTokenInvalido, "token sem sub")
			return
		}
		u := Usuario{ID: sub, Papeis: papeisDoToken(claims)}
		if !u.Tem(papeis...) {
			escreverProblema(w, http.StatusForbidden, probProibido,
				"papel necessario: "+strings.Join(papeis, " ou "))
			return
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), chaveUsuario{}, u)))
	})
}

func papeisDoToken(claims jwt.MapClaims) []string {
	var out []string
	switch v := claims["role"].(type) {
	case string:
		out = append(out, v)
	case []any:
		for _, item := range v {
			if s, ok := item.(string); ok {
				out = append(out, s)
			}
		}
	}
	return out
}

func extrairBearer(r *http.Request) (string, string) {
	h := r.Header.Get("Authorization")
	if h == "" {
		return "", "cabecalho Authorization ausente"
	}
	esquema, token, ok := strings.Cut(h, " ")
	if !ok || !strings.EqualFold(esquema, "Bearer") {
		return "", "Authorization deve usar o esquema Bearer"
	}
	token = strings.TrimSpace(token)
	if token == "" {
		return "", "token Bearer vazio"
	}
	return token, ""
}

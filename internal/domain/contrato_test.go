package domain

import (
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"strings"
	"testing"

	"aipcell/captura/contracts"
)

// The fixtures in contracts/fixtures are shared with the Pydantic and zod
// tests: a case that Go accepts and another language rejects (or the
// opposite) breaks one of the three suites.

type fixtureValidas struct {
	AllowedBlobHosts []string                  `json:"allowed_blob_hosts"`
	Bases            map[string]map[string]any `json:"bases"`
	Casos            []casoFixture             `json:"casos"`
}

type fixtureInvalidas struct {
	Casos []casoFixture `json:"casos"`
}

type casoFixture struct {
	Nome     string         `json:"nome"`
	Base     string         `json:"base"`
	Alterar  map[string]any `json:"alterar"`
	Remover  []string       `json:"remover"`
	Esperado map[string]any `json:"esperado"`
	Campo    string         `json:"campo"`
}

func carregarFixtures(t *testing.T) (fixtureValidas, fixtureInvalidas) {
	t.Helper()
	var v fixtureValidas
	var inv fixtureInvalidas
	if err := json.Unmarshal(contracts.FixtureCapturasValidas, &v); err != nil {
		t.Fatalf("fixture de validas: %v", err)
	}
	if err := json.Unmarshal(contracts.FixtureCapturasInvalidas, &inv); err != nil {
		t.Fatalf("fixture de invalidas: %v", err)
	}
	return v, inv
}

// montarPayload copies the base and applies the dotted-path patch.
func montarPayload(t *testing.T, base map[string]any, caso casoFixture) []byte {
	t.Helper()
	var copia map[string]any
	raw, _ := json.Marshal(base)
	_ = json.Unmarshal(raw, &copia)
	for caminho, valor := range caso.Alterar {
		definir(t, copia, strings.Split(caminho, "."), valor)
	}
	for _, caminho := range caso.Remover {
		partes := strings.Split(caminho, ".")
		pai := navegar(t, copia, partes[:len(partes)-1]).(map[string]any)
		delete(pai, partes[len(partes)-1])
	}
	out, err := json.Marshal(copia)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func navegar(t *testing.T, atual any, partes []string) any {
	t.Helper()
	for _, p := range partes {
		switch no := atual.(type) {
		case map[string]any:
			atual = no[p]
		case []any:
			i, _ := strconv.Atoi(p)
			atual = no[i]
		default:
			t.Fatalf("caminho invalido em %q", p)
		}
	}
	return atual
}

func definir(t *testing.T, raiz map[string]any, partes []string, valor any) {
	t.Helper()
	pai := navegar(t, raiz, partes[:len(partes)-1])
	ultimo := partes[len(partes)-1]
	switch no := pai.(type) {
	case map[string]any:
		no[ultimo] = valor
	case []any:
		i, _ := strconv.Atoi(ultimo)
		no[i] = valor
	}
}

// valorNormalizado reads a dotted path from the normalized capture; nil = absent.
func valorNormalizado(t *testing.T, c Captura, caminho string) any {
	t.Helper()
	raw, _ := json.Marshal(c)
	var m map[string]any
	_ = json.Unmarshal(raw, &m)
	var atual any = m
	for _, p := range strings.Split(caminho, ".") {
		switch no := atual.(type) {
		case map[string]any:
			atual = no[p]
		case []any:
			i, _ := strconv.Atoi(p)
			if i >= len(no) {
				return nil
			}
			atual = no[i]
		default:
			return nil
		}
	}
	return atual
}

func TestContrato_CapturasValidasSaoAceitasENormalizadas(t *testing.T) {
	validas, _ := carregarFixtures(t)
	regras := Regras{HostsBlobPermitidos: validas.AllowedBlobHosts}

	for _, caso := range validas.Casos {
		t.Run(caso.Nome, func(t *testing.T) {
			// Arrange
			payload := montarPayload(t, validas.Bases[caso.Base], caso)

			// Act
			captura, err := ProcessarCaptura(payload, regras)

			// Assert
			if err != nil {
				t.Fatalf("deveria aceitar, rejeitou: %v", err)
			}
			for caminho, esperado := range caso.Esperado {
				obtido := valorNormalizado(t, captura, caminho)
				if !iguaisJSON(obtido, esperado) {
					t.Errorf("%s: esperado %#v, obtido %#v", caminho, esperado, obtido)
				}
			}
		})
	}
}

func TestContrato_CapturasInvalidasApontamOCampo(t *testing.T) {
	validas, invalidas := carregarFixtures(t)
	regras := Regras{HostsBlobPermitidos: validas.AllowedBlobHosts}

	for _, caso := range invalidas.Casos {
		t.Run(caso.Nome, func(t *testing.T) {
			// Arrange
			payload := montarPayload(t, validas.Bases[caso.Base], caso)

			// Act
			_, err := ProcessarCaptura(payload, regras)

			// Assert
			var erros ErrosValidacao
			if !errors.As(err, &erros) {
				t.Fatalf("deveria rejeitar com ErrosValidacao, obtido %v", err)
			}
			if !slices.Contains(erros.Campos(), caso.Campo) {
				t.Errorf("esperado erro em %q, obtido %v", caso.Campo, erros.Campos())
			}
		})
	}
}

func iguaisJSON(a, b any) bool {
	ja, _ := json.Marshal(a)
	jb, _ := json.Marshal(b)
	return string(ja) == string(jb)
}

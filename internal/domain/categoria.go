// Package domain holds the capture contract shared by the API and the worker.
// The catalog comes from contracts/categorias.json, the same file Python and
// TypeScript read, so the three validators cannot drift apart silently.
package domain

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"aipcell/captura/contracts"
)

// Tipo separates retail items from service orders.
type Tipo string

const (
	TipoProduto Tipo = "PRODUTO"
	TipoOS      Tipo = "OS"
)

// Categoria is one of the business categories; Aba is its Google Sheets tab.
type Categoria struct {
	Slug          string   `json:"slug"`
	Aba           string   `json:"aba"`
	Tipo          Tipo     `json:"tipo"`
	Ordem         int      `json:"ordem"`
	Subcategorias []string `json:"subcategorias"`
}

// ServicoOS is a basic repair service offered on the counter.
type ServicoOS struct {
	Codigo string `json:"codigo"`
	Nome   string `json:"nome"`
}

// Limites are the length and range limits of the contract.
type Limites struct {
	SKUMax        int   `json:"sku_max"`
	NomeMin       int   `json:"nome_min"`
	NomeMax       int   `json:"nome_max"`
	ModeloMax     int   `json:"modelo_max"`
	LocacaoMax    int   `json:"locacao_max"`
	DefeitoMin    int   `json:"defeito_min"`
	DefeitoMax    int   `json:"defeito_max"`
	URLMax        int   `json:"url_max"`
	FotosMin      int   `json:"fotos_min"`
	FotosMax      int   `json:"fotos_max"`
	QuantidadeMin int64 `json:"quantidade_min"`
	QuantidadeMax int64 `json:"quantidade_max"`
	CentavosMax   int64 `json:"centavos_max"`
}

// Catalogo is the parsed contracts/categorias.json.
type Catalogo struct {
	Versao         int         `json:"versao"`
	Categorias     []Categoria `json:"categorias"`
	ServicosOS     []ServicoOS `json:"servicos_os"`
	EstadosProduto []string    `json:"estados_produto"`
	PrefixoBlob    string      `json:"prefixo_blob"`
	Limites        Limites     `json:"limites"`
}

var catalogo = deveCarregarCatalogo(contracts.CategoriasJSON)

// CarregarCatalogo parses and checks a catalog document.
func CarregarCatalogo(data []byte) (Catalogo, error) {
	var c Catalogo
	if err := json.Unmarshal(data, &c); err != nil {
		return Catalogo{}, fmt.Errorf("catalogo invalido: %w", err)
	}
	if len(c.PrefixoBlob) < 3 || !strings.HasPrefix(c.PrefixoBlob, "/") || !strings.HasSuffix(c.PrefixoBlob, "/") {
		return Catalogo{}, fmt.Errorf("prefixo_blob invalido: %q", c.PrefixoBlob)
	}
	if len(c.Categorias) == 0 {
		return Catalogo{}, fmt.Errorf("catalogo sem categorias")
	}
	vistos := map[string]bool{}
	for _, cat := range c.Categorias {
		if cat.Slug == "" || cat.Aba == "" {
			return Catalogo{}, fmt.Errorf("categoria sem slug ou aba: %+v", cat)
		}
		if cat.Tipo != TipoProduto && cat.Tipo != TipoOS {
			return Catalogo{}, fmt.Errorf("categoria %s com tipo invalido %q", cat.Slug, cat.Tipo)
		}
		if vistos[cat.Slug] || vistos["aba:"+cat.Aba] {
			return Catalogo{}, fmt.Errorf("categoria repetida: %s", cat.Slug)
		}
		vistos[cat.Slug], vistos["aba:"+cat.Aba] = true, true
	}
	sort.SliceStable(c.Categorias, func(i, j int) bool { return c.Categorias[i].Ordem < c.Categorias[j].Ordem })
	return c, nil
}

func deveCarregarCatalogo(data []byte) Catalogo {
	c, err := CarregarCatalogo(data)
	if err != nil {
		panic(err)
	}
	return c
}

// CatalogoPadrao returns the embedded catalog.
func CatalogoPadrao() Catalogo { return catalogo }

// Categorias returns the categories in tab order.
func Categorias() []Categoria {
	out := make([]Categoria, len(catalogo.Categorias))
	copy(out, catalogo.Categorias)
	return out
}

// CategoriaPorSlug finds a category by its slug.
func CategoriaPorSlug(slug string) (Categoria, bool) {
	for _, c := range catalogo.Categorias {
		if c.Slug == slug {
			return c, true
		}
	}
	return Categoria{}, false
}

func servicoValido(codigo string) bool {
	for _, s := range catalogo.ServicosOS {
		if s.Codigo == codigo {
			return true
		}
	}
	return false
}

func estadoValido(estado string) bool {
	for _, e := range catalogo.EstadosProduto {
		if e == estado {
			return true
		}
	}
	return false
}

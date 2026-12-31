package domain

import (
	"encoding/json"
	"strconv"
	"strings"
)

// Captura is one counter capture: a retail item or a service order (OS).
// Optional text fields are empty when absent; optional numbers are nil.
type Captura struct {
	RequestID     string   `json:"request_id"`
	Categoria     string   `json:"categoria"`
	Tipo          Tipo     `json:"tipo"`
	Subcategoria  string   `json:"subcategoria,omitempty"`
	SKU           string   `json:"sku"`
	Nome          string   `json:"nome"`
	Modelo        string   `json:"modelo,omitempty"`
	Locacao       string   `json:"locacao"`
	PrecoCentavos *int64   `json:"preco_centavos"`
	Quantidade    *int64   `json:"quantidade,omitempty"`
	Estado        string   `json:"estado,omitempty"`
	Fotos         []string `json:"fotos"`
	QRCodeURL     string   `json:"qr_code_url,omitempty"`
	TargetURL     string   `json:"target_url,omitempty"`
	OS            *DadosOS `json:"os,omitempty"`
}

// DadosOS is required when the category is assistencia_tecnica.
type DadosOS struct {
	Servico           string `json:"servico"`
	Defeito           string `json:"defeito"`
	AparelhoModelo    string `json:"aparelho_modelo"`
	ClienteNome       string `json:"cliente_nome"`
	ClienteTelefone   string `json:"cliente_telefone"`
	OrcamentoCentavos *int64 `json:"orcamento_centavos,omitempty"`
	Prazo             string `json:"prazo,omitempty"`
}

// FotoPrincipal is the first photo: the QR code and the sheet idempotency key point to it.
func (c Captura) FotoPrincipal() string {
	if len(c.Fotos) == 0 {
		return ""
	}
	return c.Fotos[0]
}

// Aba is the Google Sheets tab of the capture's category.
func (c Captura) Aba() string {
	cat, _ := CategoriaPorSlug(c.Categoria)
	return cat.Aba
}

// Regras are the runtime settings validation depends on.
type Regras struct {
	// HostsBlobPermitidos is ALLOWED_BLOB_HOSTS: photo and QR URLs must be on these hosts.
	HostsBlobPermitidos []string
}

// ErroCampo points at one invalid field, with a dotted path such as "fotos.0" or "os.prazo".
type ErroCampo struct {
	Campo  string `json:"campo"`
	Codigo string `json:"codigo"`
}

// ErrosValidacao is returned when a capture is rejected (HTTP 400, never retried).
type ErrosValidacao []ErroCampo

func (e ErrosValidacao) Error() string {
	partes := make([]string, len(e))
	for i, c := range e {
		partes[i] = c.Campo + ": " + c.Codigo
	}
	return "captura invalida: " + strings.Join(partes, "; ")
}

// Campos lists the invalid field paths.
func (e ErrosValidacao) Campos() []string {
	out := make([]string, len(e))
	for i, c := range e {
		out[i] = c.Campo
	}
	return out
}

const (
	CodigoObrigatorio  = "obrigatorio"
	CodigoInvalido     = "invalido"
	CodigoTamanho      = "tamanho"
	CodigoTipo         = "tipo"
	CodigoDesconhecido = "desconhecido"
	CodigoNaoPermitido = "nao_permitido"
	CodigoDuplicado    = "duplicado"
	CodigoJSON         = "json_invalido"
)

var chavesCaptura = []string{
	"request_id", "categoria", "tipo", "subcategoria", "sku", "nome", "modelo", "locacao",
	"preco_centavos", "quantidade", "estado", "fotos", "qr_code_url", "target_url", "os",
}

var chavesOS = []string{
	"servico", "defeito", "aparelho_modelo", "cliente_nome", "cliente_telefone", "orcamento_centavos", "prazo",
}

// ProcessarCaptura decodes, normalizes and validates a JSON capture.
// On rejection the error is ErrosValidacao.
func ProcessarCaptura(data []byte, regras Regras) (Captura, error) {
	c, erros := DecodificarCaptura(data)
	if len(erros) > 0 {
		return Captura{}, erros
	}
	return NormalizarEValidar(c, regras)
}

// DecodificarCaptura reads the JSON field by field: keys are matched exactly
// (Go's decoder would accept "NOME" for "nome") and every type error keeps its path.
func DecodificarCaptura(data []byte) (Captura, ErrosValidacao) {
	var raiz map[string]json.RawMessage
	if err := json.Unmarshal(data, &raiz); err != nil || raiz == nil {
		return Captura{}, ErrosValidacao{{Campo: "", Codigo: CodigoJSON}}
	}
	d := decodificador{}
	d.chavesDesconhecidas(raiz, chavesCaptura, "")

	var c Captura
	c.RequestID = d.texto(raiz, "request_id", "request_id")
	c.Categoria = d.texto(raiz, "categoria", "categoria")
	c.Tipo = Tipo(d.texto(raiz, "tipo", "tipo"))
	c.Subcategoria = d.texto(raiz, "subcategoria", "subcategoria")
	c.SKU = d.texto(raiz, "sku", "sku")
	c.Nome = d.texto(raiz, "nome", "nome")
	c.Modelo = d.texto(raiz, "modelo", "modelo")
	c.Locacao = d.texto(raiz, "locacao", "locacao")
	c.PrecoCentavos = d.inteiro(raiz, "preco_centavos", "preco_centavos")
	c.Quantidade = d.inteiro(raiz, "quantidade", "quantidade")
	c.Estado = d.texto(raiz, "estado", "estado")
	c.QRCodeURL = d.texto(raiz, "qr_code_url", "qr_code_url")
	c.TargetURL = d.texto(raiz, "target_url", "target_url")
	c.Fotos = d.fotos(raiz)
	c.OS = d.os(raiz)
	return c, d.erros
}

type decodificador struct{ erros ErrosValidacao }

func (d *decodificador) erro(campo, codigo string) {
	d.erros = append(d.erros, ErroCampo{Campo: campo, Codigo: codigo})
}

func (d *decodificador) chavesDesconhecidas(m map[string]json.RawMessage, conhecidas []string, prefixo string) {
	for k := range m {
		conhecida := false
		for _, c := range conhecidas {
			if k == c {
				conhecida = true
				break
			}
		}
		if !conhecida {
			d.erro(prefixo+k, CodigoDesconhecido)
		}
	}
}

func ausente(raw json.RawMessage) bool {
	return raw == nil || strings.TrimSpace(string(raw)) == "null"
}

func (d *decodificador) texto(m map[string]json.RawMessage, chave, campo string) string {
	raw, ok := m[chave]
	if !ok || ausente(raw) {
		return ""
	}
	var s string
	if err := json.Unmarshal(raw, &s); err != nil {
		d.erro(campo, CodigoTipo)
		return ""
	}
	return s
}

// inteiro only accepts an integer literal: 39.9, 1e3, "3990" and true are type errors.
func (d *decodificador) inteiro(m map[string]json.RawMessage, chave, campo string) *int64 {
	raw, ok := m[chave]
	if !ok || ausente(raw) {
		return nil
	}
	lit := strings.TrimSpace(string(raw))
	n, err := strconv.ParseInt(lit, 10, 64)
	if err != nil {
		d.erro(campo, CodigoTipo)
		return nil
	}
	return &n
}

func (d *decodificador) fotos(m map[string]json.RawMessage) []string {
	raw, ok := m["fotos"]
	if !ok || ausente(raw) {
		return nil
	}
	var itens []json.RawMessage
	if err := json.Unmarshal(raw, &itens); err != nil {
		d.erro("fotos", CodigoTipo)
		return nil
	}
	out := make([]string, len(itens))
	for i, item := range itens {
		campo := "fotos." + strconv.Itoa(i)
		if ausente(item) || json.Unmarshal(item, &out[i]) != nil {
			d.erro(campo, CodigoTipo)
		}
	}
	return out
}

func (d *decodificador) os(m map[string]json.RawMessage) *DadosOS {
	raw, ok := m["os"]
	if !ok || ausente(raw) {
		return nil
	}
	var bloco map[string]json.RawMessage
	if err := json.Unmarshal(raw, &bloco); err != nil || bloco == nil {
		d.erro("os", CodigoTipo)
		return nil
	}
	d.chavesDesconhecidas(bloco, chavesOS, "os.")
	return &DadosOS{
		Servico:           d.texto(bloco, "servico", "os.servico"),
		Defeito:           d.texto(bloco, "defeito", "os.defeito"),
		AparelhoModelo:    d.texto(bloco, "aparelho_modelo", "os.aparelho_modelo"),
		ClienteNome:       d.texto(bloco, "cliente_nome", "os.cliente_nome"),
		ClienteTelefone:   d.texto(bloco, "cliente_telefone", "os.cliente_telefone"),
		OrcamentoCentavos: d.inteiro(bloco, "orcamento_centavos", "os.orcamento_centavos"),
		Prazo:             d.texto(bloco, "prazo", "os.prazo"),
	}
}

// NormalizarEValidar normalizes the text fields (NFC, collapsed spaces,
// lowercase request_id, phone digits) and validates every rule of the contract.
func NormalizarEValidar(c Captura, regras Regras) (Captura, error) {
	lim := catalogo.Limites
	v := decodificador{}
	// Normalization must not change the caller's value through shared pointers.
	c.Fotos = append([]string(nil), c.Fotos...)
	if c.OS != nil {
		copia := *c.OS
		c.OS = &copia
	}

	if !uuidPadrao.MatchString(c.RequestID) {
		v.erro("request_id", obrigatorioOu(c.RequestID, CodigoInvalido))
	}
	c.RequestID = strings.ToLower(c.RequestID)

	cat, catOK := CategoriaPorSlug(c.Categoria)
	if !catOK {
		v.erro("categoria", obrigatorioOu(c.Categoria, CodigoInvalido))
	}
	if c.Tipo != TipoProduto && c.Tipo != TipoOS {
		v.erro("tipo", obrigatorioOu(string(c.Tipo), CodigoInvalido))
	} else if catOK && c.Tipo != cat.Tipo {
		v.erro("tipo", CodigoInvalido)
	}

	c.SKU = colapsar(c.SKU)
	switch {
	case c.SKU == "":
		v.erro("sku", CodigoObrigatorio)
	case tamanho(c.SKU) > lim.SKUMax:
		v.erro("sku", CodigoTamanho)
	case !skuValido(c.SKU):
		v.erro("sku", CodigoInvalido)
	}

	c.Nome = colapsar(c.Nome)
	validarNome(&v, "nome", c.Nome, lim)

	c.Modelo = colapsar(c.Modelo)
	if c.Modelo != "" {
		validarRotulo(&v, "modelo", c.Modelo, lim.ModeloMax)
	}

	c.Locacao = colapsar(c.Locacao)
	if c.Locacao == "" {
		v.erro("locacao", CodigoObrigatorio)
	} else {
		validarRotulo(&v, "locacao", c.Locacao, lim.LocacaoMax)
	}

	// OS: o valor do servico costuma nao existir na recepcao (so o orcamento), entao e opcional
	validarCentavos(&v, "preco_centavos", c.PrecoCentavos, !(catOK && cat.Tipo == TipoOS), lim)
	validarFotos(&v, c.Fotos, regras, lim)

	c.QRCodeURL = strings.TrimFunc(c.QRCodeURL, ehEspaco)
	if c.QRCodeURL != "" && !urlBlobValida(c.QRCodeURL, lim.URLMax, catalogo.PrefixoBlob, hostsOuVazio(regras)) {
		v.erro("qr_code_url", CodigoNaoPermitido)
	}
	c.TargetURL = strings.TrimFunc(c.TargetURL, ehEspaco)
	if c.TargetURL != "" && !urlHTTPSValida(c.TargetURL, lim.URLMax, nil) {
		v.erro("target_url", CodigoInvalido)
	}

	c.Subcategoria = colapsar(c.Subcategoria)
	c.Estado = strings.TrimFunc(c.Estado, ehEspaco)

	if catOK {
		if cat.Tipo == TipoOS {
			validarOS(&v, &c, lim)
		} else {
			validarProduto(&v, &c, cat, lim)
		}
	}

	if len(v.erros) > 0 {
		return Captura{}, v.erros
	}
	return c, nil
}

func obrigatorioOu(valor, codigo string) string {
	if valor == "" {
		return CodigoObrigatorio
	}
	return codigo
}

func hostsOuVazio(r Regras) []string {
	if r.HostsBlobPermitidos == nil {
		return []string{}
	}
	return r.HostsBlobPermitidos
}

func validarNome(v *decodificador, campo, valor string, lim Limites) {
	switch {
	case valor == "":
		v.erro(campo, CodigoObrigatorio)
	case tamanho(valor) < lim.NomeMin || tamanho(valor) > lim.NomeMax:
		v.erro(campo, CodigoTamanho)
	case !semControle(valor, ""):
		v.erro(campo, CodigoInvalido)
	}
}

func validarRotulo(v *decodificador, campo, valor string, max int) {
	switch {
	case tamanho(valor) > max:
		v.erro(campo, CodigoTamanho)
	case !rotuloValido(valor):
		v.erro(campo, CodigoInvalido)
	}
}

func validarCentavos(v *decodificador, campo string, valor *int64, obrigatorio bool, lim Limites) {
	if valor == nil {
		if obrigatorio {
			v.erro(campo, CodigoObrigatorio)
		}
		return
	}
	if *valor < 0 || *valor > lim.CentavosMax {
		v.erro(campo, CodigoInvalido)
	}
}

func validarFotos(v *decodificador, fotos []string, regras Regras, lim Limites) {
	if len(fotos) < lim.FotosMin {
		v.erro("fotos", CodigoObrigatorio)
		return
	}
	if len(fotos) > lim.FotosMax {
		v.erro("fotos", CodigoTamanho)
		return
	}
	vistas := map[string]bool{}
	for i, f := range fotos {
		campo := "fotos." + strconv.Itoa(i)
		switch {
		case !urlBlobValida(f, lim.URLMax, catalogo.PrefixoBlob, hostsOuVazio(regras)):
			v.erro(campo, CodigoNaoPermitido)
		case vistas[f]:
			v.erro(campo, CodigoDuplicado)
		}
		vistas[f] = true
	}
}

func validarProduto(v *decodificador, c *Captura, cat Categoria, lim Limites) {
	if c.Subcategoria != "" {
		achou := false
		for _, s := range cat.Subcategorias {
			if s == c.Subcategoria {
				achou = true
				break
			}
		}
		if !achou {
			v.erro("subcategoria", CodigoInvalido)
		}
	}
	if c.Quantidade == nil {
		v.erro("quantidade", CodigoObrigatorio)
	} else if *c.Quantidade < lim.QuantidadeMin || *c.Quantidade > lim.QuantidadeMax {
		v.erro("quantidade", CodigoInvalido)
	}
	if c.Estado == "" {
		v.erro("estado", CodigoObrigatorio)
	} else if !estadoValido(c.Estado) {
		v.erro("estado", CodigoInvalido)
	}
	if c.OS != nil {
		v.erro("os", CodigoNaoPermitido)
	}
}

func validarOS(v *decodificador, c *Captura, lim Limites) {
	if c.Subcategoria != "" {
		v.erro("subcategoria", CodigoNaoPermitido)
	}
	if c.Quantidade != nil {
		v.erro("quantidade", CodigoNaoPermitido)
	}
	if c.Estado != "" {
		v.erro("estado", CodigoNaoPermitido)
	}
	if c.OS == nil {
		v.erro("os", CodigoObrigatorio)
		return
	}
	o := c.OS
	if o.Servico == "" {
		v.erro("os.servico", CodigoObrigatorio)
	} else if !servicoValido(o.Servico) {
		v.erro("os.servico", CodigoInvalido)
	}

	o.Defeito = aparar(o.Defeito)
	switch {
	case o.Defeito == "":
		v.erro("os.defeito", CodigoObrigatorio)
	case tamanho(o.Defeito) < lim.DefeitoMin || tamanho(o.Defeito) > lim.DefeitoMax:
		v.erro("os.defeito", CodigoTamanho)
	case !semControle(o.Defeito, "\n\t"):
		v.erro("os.defeito", CodigoInvalido)
	}

	o.AparelhoModelo = colapsar(o.AparelhoModelo)
	if o.AparelhoModelo == "" {
		v.erro("os.aparelho_modelo", CodigoObrigatorio)
	} else {
		validarRotulo(v, "os.aparelho_modelo", o.AparelhoModelo, lim.ModeloMax)
	}

	o.ClienteNome = colapsar(o.ClienteNome)
	validarNome(v, "os.cliente_nome", o.ClienteNome, lim)

	if strings.TrimFunc(o.ClienteTelefone, ehEspaco) == "" {
		v.erro("os.cliente_telefone", CodigoObrigatorio)
	} else if tel, ok := normalizarTelefone(o.ClienteTelefone); ok {
		o.ClienteTelefone = tel
	} else {
		v.erro("os.cliente_telefone", CodigoInvalido)
	}

	validarCentavos(v, "os.orcamento_centavos", o.OrcamentoCentavos, false, lim)

	o.Prazo = strings.TrimFunc(o.Prazo, ehEspaco)
	if o.Prazo != "" && !dataValida(o.Prazo) {
		v.erro("os.prazo", CodigoInvalido)
	}
}

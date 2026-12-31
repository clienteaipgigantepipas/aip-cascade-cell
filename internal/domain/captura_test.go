package domain

import (
	"errors"
	"strings"
	"testing"

	"aipcell/captura/contracts"
)

const payloadProduto = `{
  "request_id": "3f1c9a52-7b4e-4c1d-9a8e-2b6f0d4e8a11",
  "categoria": "fones", "tipo": "PRODUTO",
  "sku": "FON-BT-001", "nome": "Fone TWS", "locacao": "Prateleira A2 (Fones)",
  "preco_centavos": 3990, "quantidade": 2, "estado": "NOVO",
  "fotos": ["https://fotos.aipcell.test/captures/a.jpg"]
}`

var regrasTeste = Regras{HostsBlobPermitidos: []string{"fotos.aipcell.test"}}

func TestCatalogo_TemAsSeteCategoriasNaOrdemDasAbas(t *testing.T) {
	// Arrange
	esperadas := []string{
		"Fones de Ouvido", "Carregadores & Fontes", "Carregadores Wireless", "Capas & Proteção",
		"Adaptadores & Conectividade", "Acessórios Gerais", "Assistência Técnica (OS Básica)",
	}

	// Act
	cats := Categorias()

	// Assert
	if len(cats) != len(esperadas) {
		t.Fatalf("esperadas %d categorias, obtidas %d", len(esperadas), len(cats))
	}
	for i, c := range cats {
		if c.Aba != esperadas[i] {
			t.Errorf("posicao %d: esperado %q, obtido %q", i, esperadas[i], c.Aba)
		}
	}
}

func TestCatalogo_SoAssistenciaTecnicaEOS(t *testing.T) {
	// Arrange
	cats := Categorias()

	// Act
	var os []string
	for _, c := range cats {
		if c.Tipo == TipoOS {
			os = append(os, c.Slug)
		}
	}

	// Assert
	if len(os) != 1 || os[0] != "assistencia_tecnica" {
		t.Errorf("esperado so assistencia_tecnica como OS, obtido %v", os)
	}
}

func TestCarregarCatalogo_RejeitaCategoriaRepetida(t *testing.T) {
	// Arrange
	doc := []byte(`{"categorias":[
	  {"slug":"fones","aba":"A","tipo":"PRODUTO","ordem":1},
	  {"slug":"fones","aba":"B","tipo":"PRODUTO","ordem":2}]}`)

	// Act
	_, err := CarregarCatalogo(doc)

	// Assert
	if err == nil {
		t.Fatal("deveria rejeitar slug repetido")
	}
}

func TestCarregarCatalogo_RejeitaTipoDesconhecido(t *testing.T) {
	// Arrange
	doc := []byte(`{"categorias":[{"slug":"x","aba":"X","tipo":"SERVICO","ordem":1}]}`)

	// Act
	_, err := CarregarCatalogo(doc)

	// Assert
	if err == nil {
		t.Fatal("deveria rejeitar tipo SERVICO")
	}
}

func TestProcessarCaptura_RetornaAbaEFotoPrincipal(t *testing.T) {
	// Arrange
	payload := []byte(payloadProduto)

	// Act
	c, err := ProcessarCaptura(payload, regrasTeste)

	// Assert
	if err != nil {
		t.Fatal(err)
	}
	if c.Aba() != "Fones de Ouvido" {
		t.Errorf("aba: %q", c.Aba())
	}
	if c.FotoPrincipal() != "https://fotos.aipcell.test/captures/a.jpg" {
		t.Errorf("foto principal: %q", c.FotoPrincipal())
	}
}

func TestProcessarCaptura_JSONQuebradoViraErroDeRaiz(t *testing.T) {
	// Arrange
	payloads := []string{`{`, `[]`, `null`, `"texto"`}

	for _, p := range payloads {
		// Act
		_, err := ProcessarCaptura([]byte(p), regrasTeste)

		// Assert
		var erros ErrosValidacao
		if !errors.As(err, &erros) || erros[0].Codigo != CodigoJSON {
			t.Errorf("%s: esperado json_invalido, obtido %v", p, err)
		}
	}
}

func TestProcessarCaptura_SemHostsConfiguradosRejeitaTodaFoto(t *testing.T) {
	// Arrange
	payload := []byte(payloadProduto)

	// Act
	_, err := ProcessarCaptura(payload, Regras{})

	// Assert
	var erros ErrosValidacao
	if !errors.As(err, &erros) || erros.Campos()[0] != "fotos.0" {
		t.Fatalf("sem ALLOWED_BLOB_HOSTS a foto deveria ser recusada, obtido %v", err)
	}
}

func TestProcessarCaptura_NumeroEmNotacaoCientificaEhRecusado(t *testing.T) {
	// Arrange
	payload := []byte(strings.Replace(payloadProduto, `"preco_centavos": 3990`, `"preco_centavos": 1e3`, 1))

	// Act
	_, err := ProcessarCaptura(payload, regrasTeste)

	// Assert
	var erros ErrosValidacao
	if !errors.As(err, &erros) || erros.Campos()[0] != "preco_centavos" {
		t.Fatalf("esperado erro em preco_centavos, obtido %v", err)
	}
}

func TestNormalizarEValidar_NaoAlteraOValorDoChamador(t *testing.T) {
	// Arrange
	c, err := ProcessarCaptura([]byte(payloadProduto), regrasTeste)
	if err != nil {
		t.Fatal(err)
	}
	c.Categoria, c.Tipo, c.Quantidade, c.Estado = "assistencia_tecnica", TipoOS, nil, ""
	c.OS = &DadosOS{Servico: "ORCAMENTO", Defeito: "Nao liga", AparelhoModelo: "Moto G60",
		ClienteNome: "Ana", ClienteTelefone: "(11) 3333-4444"}

	// Act
	saida, err := NormalizarEValidar(c, regrasTeste)

	// Assert
	if err != nil {
		t.Fatal(err)
	}
	if saida.OS.ClienteTelefone != "1133334444" {
		t.Errorf("telefone normalizado: %q", saida.OS.ClienteTelefone)
	}
	if c.OS.ClienteTelefone != "(11) 3333-4444" {
		t.Errorf("o original foi alterado: %q", c.OS.ClienteTelefone)
	}
}

func TestErrosValidacao_MensagemListaOsCampos(t *testing.T) {
	// Arrange
	erros := ErrosValidacao{{Campo: "sku", Codigo: CodigoObrigatorio}, {Campo: "fotos.0", Codigo: CodigoNaoPermitido}}

	// Act
	msg := erros.Error()

	// Assert
	if msg != "captura invalida: sku: obrigatorio; fotos.0: nao_permitido" {
		t.Errorf("mensagem: %q", msg)
	}
}

func TestHostPermitido(t *testing.T) {
	casos := []struct {
		host  string
		hosts []string
		ok    bool
	}{
		{"fotos.aipcell.test", []string{"FOTOS.aipcell.test"}, true},
		{"a.blob.upstash.io", []string{"*.blob.upstash.io"}, true},
		{"blob.upstash.io", []string{"*.blob.upstash.io"}, false},
		{"evilblob.upstash.io", []string{"*.blob.upstash.io"}, false},
		{"qualquer.com", []string{" ", ""}, false},
	}
	for _, c := range casos {
		// Arrange / Act
		obtido := HostPermitido(c.host, c.hosts)

		// Assert
		if obtido != c.ok {
			t.Errorf("HostPermitido(%q, %v) = %v", c.host, c.hosts, obtido)
		}
	}
}

func TestURLBlobValida(t *testing.T) {
	hosts := []string{"fotos.aipcell.test"}
	casos := []struct {
		url   string
		hosts []string
		ok    bool
	}{
		{"https://fotos.aipcell.test/captures/x/a.jpg", hosts, true},
		{"https://fotos.aipcell.test/captures/x/a.jpg", nil, false},
		{"https://fotos.aipcell.test", hosts, false},
		{"https://fotos.aipcell.test/captures/", hosts, false},
		{"https://fotos.aipcell.test/captures/a/", hosts, false},
		{"https://fotos.aipcell.test/captures/./a.jpg", hosts, false},
		{"https://fotos.aipcell.test/captures/a.jpg?x", hosts, false},
	}
	for _, c := range casos {
		// Arrange / Act
		ok := urlBlobValida(c.url, 512, CatalogoPadrao().PrefixoBlob, c.hosts)
		// Assert
		if ok != c.ok {
			t.Errorf("urlBlobValida(%q, %v) = %v, esperado %v", c.url, c.hosts, ok, c.ok)
		}
	}
}

func TestCarregarCatalogo_RecusaPrefixoBlobInvalido(t *testing.T) {
	for _, prefixo := range []string{"", "/", "captures/", "/captures"} {
		// Arrange
		doc := strings.Replace(string(contracts.CategoriasJSON), `"prefixo_blob": "/captures/"`, `"prefixo_blob": "`+prefixo+`"`, 1)
		// Act
		_, err := CarregarCatalogo([]byte(doc))
		// Assert
		if err == nil {
			t.Errorf("prefixo %q deveria ser recusado", prefixo)
		}
	}
}

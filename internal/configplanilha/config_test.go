package configplanilha

import (
	"bytes"
	"strings"
	"testing"
)

var segredo = []byte("segredo-de-teste-com-mais-de-32-bytes!!")

func configValida() Google {
	return Google{
		SpreadsheetID:   "1AbCdEfGh_ijk-LMN",
		CredenciaisJSON: `{"client_email":"cell@proj.iam.gserviceaccount.com","private_key":"-----BEGIN PRIVATE KEY-----\nabc\n-----END PRIVATE KEY-----\n"}`,
	}
}

func TestCifrarDecifrar_IdaEVolta(t *testing.T) {
	// Arrange
	c := configValida()
	// Act
	cifrado, err := Cifrar(segredo, c)
	if err != nil {
		t.Fatal(err)
	}
	aberto, err := Decifrar(segredo, cifrado, c.SpreadsheetID, VersaoChave)
	// Assert
	if err != nil || aberto != c {
		t.Fatalf("%+v %v", aberto, err)
	}
	if bytes.Contains(cifrado, []byte("PRIVATE KEY")) || bytes.Contains(cifrado, []byte("client_email")) {
		t.Error("credencial apareceu em claro")
	}
}

func TestCifrar_NonceNovoACadaVez(t *testing.T) {
	// Arrange
	c := configValida()
	// Act
	a, _ := Cifrar(segredo, c)
	b, _ := Cifrar(segredo, c)
	// Assert
	if bytes.Equal(a, b) {
		t.Error("mesmo texto cifrado duas vezes")
	}
}

func TestDecifrar_Recusas(t *testing.T) {
	// Arrange
	c := configValida()
	cifrado, _ := Cifrar(segredo, c)
	adulterado := append([]byte(nil), cifrado...)
	adulterado[len(adulterado)-1] ^= 1
	outroSegredo := []byte(strings.Repeat("z", 40))
	casos := map[string]func() error{
		"segredo errado":  func() error { _, err := Decifrar(outroSegredo, cifrado, c.SpreadsheetID, 1); return err },
		"outra planilha":  func() error { _, err := Decifrar(segredo, cifrado, "outra", 1); return err },
		"adulterado":      func() error { _, err := Decifrar(segredo, adulterado, c.SpreadsheetID, 1); return err },
		"curto":           func() error { _, err := Decifrar(segredo, cifrado[:5], c.SpreadsheetID, 1); return err },
		"versao":          func() error { _, err := Decifrar(segredo, cifrado, c.SpreadsheetID, 2); return err },
		"segredo pequeno": func() error { _, err := Decifrar([]byte("curto"), cifrado, c.SpreadsheetID, 1); return err },
		"cifrar pequeno":  func() error { _, err := Cifrar([]byte("curto"), c); return err },
	}
	for nome, f := range casos {
		// Act + Assert
		if err := f(); err == nil {
			t.Errorf("%s: esperava erro", nome)
		}
	}
}

func TestValidar(t *testing.T) {
	ruins := map[string]Google{
		"sem id":        {CredenciaisJSON: configValida().CredenciaisJSON},
		"url no id":     {SpreadsheetID: "https://docs.google.com/spreadsheets/d/abc/edit", CredenciaisJSON: configValida().CredenciaisJSON},
		"sem chave":     {SpreadsheetID: "abc", CredenciaisJSON: `{"client_email":"a@b"}`},
		"json quebrado": {SpreadsheetID: "abc", CredenciaisJSON: `{`},
	}
	for nome, c := range ruins {
		// Arrange + Act + Assert
		if Validar(c) == nil {
			t.Errorf("%s: aceito", nome)
		}
	}
	if err := Validar(configValida()); err != nil {
		t.Error(err)
	}
}

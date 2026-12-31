// Package configplanilha encrypts the Google Sheets configuration stored in
// google_sheet_config.ciphertext (AES-256-GCM), as in AIP-CASCADE: the key is
// derived from JWT_SECRET, so the service-account JSON never sits in the
// database in clear text. key_version records which derivation was used.
package configplanilha

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"

	"aipcell/captura/internal/sheets"
)

// VersaoChave is the key derivation of this code.
const VersaoChave = 1

// MinSegredo is the minimum JWT_SECRET size.
const MinSegredo = 32

// Google is the decrypted configuration.
type Google struct {
	SpreadsheetID   string `json:"spreadsheet_id"`
	CredenciaisJSON string `json:"service_account_json"`
}

// Validar checks the configuration without contacting Google.
func Validar(c Google) error {
	id := strings.TrimSpace(c.SpreadsheetID)
	if id == "" {
		return errors.New("spreadsheet_id obrigatorio")
	}
	if len(id) > 200 || strings.ContainsAny(id, "/?#& \t\r\n") {
		return errors.New("spreadsheet_id invalido (use so o ID, nao a URL inteira)")
	}
	_, err := sheets.LerContaServico([]byte(c.CredenciaisJSON))
	return err
}

// Cifrar encrypts a configuration; the spreadsheet ID is authenticated (AAD),
// so a ciphertext cannot be paired with another spreadsheet_id.
func Cifrar(segredo []byte, c Google) ([]byte, error) {
	if err := Validar(c); err != nil {
		return nil, err
	}
	texto, err := json.Marshal(c)
	if err != nil {
		return nil, fmt.Errorf("codificando a configuracao: %w", err)
	}
	gcm, err := novoGCM(segredo)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return nil, fmt.Errorf("gerando nonce: %w", err)
	}
	return gcm.Seal(nonce, nonce, texto, []byte(c.SpreadsheetID)), nil
}

// ErrChaveErrada means the stored configuration was encrypted with another
// JWT_SECRET: it cannot be opened with the current one.
var ErrChaveErrada = errors.New("nao foi possivel decifrar a configuracao do Google Sheets (JWT_SECRET mudou?)")

// Decifrar opens a stored configuration.
func Decifrar(segredo, cifrado []byte, spreadsheetID string, versao int) (Google, error) {
	if versao != VersaoChave {
		return Google{}, fmt.Errorf("versao de chave %d nao suportada", versao)
	}
	gcm, err := novoGCM(segredo)
	if err != nil {
		return Google{}, err
	}
	if len(cifrado) < gcm.NonceSize()+gcm.Overhead() {
		return Google{}, errors.New("configuracao cifrada invalida")
	}
	nonce, corpo := cifrado[:gcm.NonceSize()], cifrado[gcm.NonceSize():]
	texto, err := gcm.Open(nil, nonce, corpo, []byte(spreadsheetID))
	if err != nil {
		return Google{}, ErrChaveErrada
	}
	var c Google
	if err := json.Unmarshal(texto, &c); err != nil {
		return Google{}, fmt.Errorf("decodificando a configuracao: %w", err)
	}
	if c.SpreadsheetID != spreadsheetID {
		return Google{}, errors.New("configuracao cifrada nao corresponde a planilha")
	}
	return c, Validar(c)
}

func novoGCM(segredo []byte) (cipher.AEAD, error) {
	if len(segredo) < MinSegredo {
		return nil, fmt.Errorf("JWT_SECRET precisa de pelo menos %d bytes para cifrar a configuracao", MinSegredo)
	}
	chave := sha256.Sum256(append([]byte("aipcell/google-sheet-config/v1:"), segredo...))
	bloco, err := aes.NewCipher(chave[:])
	if err != nil {
		return nil, fmt.Errorf("criando a cifra: %w", err)
	}
	return cipher.NewGCM(bloco)
}

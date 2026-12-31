// Package contracts embeds the language-neutral contract files so the Go
// services read the same categorias.json that Python and TypeScript read.
package contracts

import _ "embed"

//go:embed categorias.json
var CategoriasJSON []byte

//go:embed fixtures/capturas_validas.json
var FixtureCapturasValidas []byte

//go:embed fixtures/capturas_invalidas.json
var FixtureCapturasInvalidas []byte

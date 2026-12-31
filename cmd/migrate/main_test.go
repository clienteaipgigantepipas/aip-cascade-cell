package main

import "testing"

func TestRun_SemDatabaseURLFalha(t *testing.T) {
	// Arrange
	url := ""

	// Act
	err := run(url)

	// Assert
	if err == nil || err.Error() != "DATABASE_URL nao definida" {
		t.Fatalf("esperado erro de DATABASE_URL, obtido %v", err)
	}
}

func TestRun_URLInvalidaFalha(t *testing.T) {
	// Arrange
	url := "isto nao e uma url"

	// Act
	err := run(url)

	// Assert
	if err == nil {
		t.Fatal("esperado erro de URL invalida")
	}
}

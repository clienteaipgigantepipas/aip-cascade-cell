# Sobe o worker (drena a fila para a planilha) lendo .env. Use -Once para uma passada so.
param([switch]$Once)
$ErrorActionPreference = "Stop"
$raiz = Split-Path -Parent $PSScriptRoot
& (Join-Path $PSScriptRoot "carregar-env.ps1") (Join-Path $raiz ".env")
Push-Location $raiz
try {
    if ($Once) { go run ./cmd/worker -once } else { go run ./cmd/worker }
} finally {
    Pop-Location
}

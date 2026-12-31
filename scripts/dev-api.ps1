# Aplica as migrations e sobe a API Go lendo .env (copie de .env.example).
$ErrorActionPreference = "Stop"
$raiz = Split-Path -Parent $PSScriptRoot
& (Join-Path $PSScriptRoot "carregar-env.ps1") (Join-Path $raiz ".env")
Push-Location $raiz
try {
    go run ./cmd/migrate
    if ($LASTEXITCODE -ne 0) { throw "migrate falhou" }
    go run ./cmd/api
} finally {
    Pop-Location
}

# Testes de ponta a ponta (Playwright) com a stack REAL:
# Postgres de teste + API Go + worker (planilha .xlsx local) + qr-service (Pillow) + PWA Next (build de producao).
# Uso: .\scripts\e2e.ps1            (celular e desktop)
#      .\scripts\e2e.ps1 -Projeto mobile-chromium
param([string]$Projeto = "")
# Continue: no Windows PowerShell 5.1 o log em stderr (go, psql, next) viraria erro. Cada passo confere $LASTEXITCODE.
$ErrorActionPreference = "Continue"
$raiz = Split-Path -Parent $PSScriptRoot
$e2e = Join-Path $raiz "tmp\e2e"
$bin = Join-Path $e2e "bin"

& (Join-Path $PSScriptRoot "test-db.ps1") start | Out-Null
if (-not $?) { throw "Postgres de teste nao subiu" }

# estado limpo a cada rodada
if (Test-Path $e2e) { Remove-Item -Recurse -Force $e2e }
New-Item -ItemType Directory -Force $bin | Out-Null
psql -h localhost -p 55432 -U postgres -q -v ON_ERROR_STOP=1 -c "SET client_min_messages = warning" -c "DROP DATABASE IF EXISTS aipcell_e2e WITH (FORCE)" -c "CREATE DATABASE aipcell_e2e"
if ($LASTEXITCODE -ne 0) { throw "nao consegui recriar o banco aipcell_e2e" }

$env:E2E_DIR = $e2e
$env:DATABASE_URL = "postgres://postgres@localhost:55432/aipcell_e2e?sslmode=disable"
$env:JWT_SECRET = "e2e-segredo-de-teste-com-mais-de-32-bytes-0123456789"
$env:NEXT_DIST_DIR = ".next-e2e"
$env:NEXT_PUBLIC_UPLOAD_PROVIDER = "presign"
$env:NEXT_PUBLIC_STORE_NAME = "AIP CASCADE CELL"
$env:API_PROXY_TARGET = "http://127.0.0.1:18080"
$env:QR_PROXY_TARGET = "http://127.0.0.1:18090"
$env:NEXT_TELEMETRY_DISABLED = "1"

Push-Location $raiz
try {
    Write-Output "== build dos binarios Go"
    foreach ($c in "api", "worker", "migrate", "mint-token", "gerar-planilha") {
        go build -o (Join-Path $bin "$c.exe") "./cmd/$c"
        if ($LASTEXITCODE -ne 0) { throw "go build $c falhou" }
    }
    & (Join-Path $bin "migrate.exe")
    if ($LASTEXITCODE -ne 0) { throw "migrate falhou" }
    # a planilha usada pelo worker e a MESMA planilha modelo entregue ao cliente
    & (Join-Path $bin "gerar-planilha.exe") -saida (Join-Path $e2e "planilha.xlsx")
    if ($LASTEXITCODE -ne 0) { throw "gerar-planilha falhou" }
} finally { Pop-Location }

Push-Location (Join-Path $raiz "web")
try {
    Write-Output "== build do PWA (.next-e2e)"
    npx next build | Out-Null
    if ($LASTEXITCODE -ne 0) { throw "next build falhou" }
    Write-Output "== Playwright"
    $argumentos = @("playwright", "test")
    if ($Projeto) { $argumentos += @("--project", $Projeto) }
    npx @argumentos
    if ($LASTEXITCODE -ne 0) { throw "playwright falhou (relatorio: web\playwright-report)" }
} finally { Pop-Location }
Write-Output "E2E OK"

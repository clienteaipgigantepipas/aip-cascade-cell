# Roda os testes das tres linguagens contra os mesmos contratos.
# Sobe o Postgres de teste se precisar e FALHA se algum teste de banco for pulado.
$ErrorActionPreference = "Stop"
$raiz = Split-Path -Parent $PSScriptRoot
Set-Location $raiz

& (Join-Path $PSScriptRoot "test-db.ps1") start | Out-Null
$env:TEST_DATABASE_URL = "postgres://postgres@localhost:55432/postgres?sslmode=disable"

Write-Output "== Go (go test -race ./...)"
$saidaGo = go test -race -count=1 -v ./... 2>&1
$saidaGo | Select-String -Pattern "^(ok|FAIL|---\s+FAIL|panic)" | ForEach-Object { $_.Line }
if ($LASTEXITCODE -ne 0) { throw "go test falhou" }
$pulados = $saidaGo | Select-String -Pattern "^\s*--- SKIP"
if ($pulados) { $pulados | ForEach-Object { $_.Line }; throw "testes de Go pulados: confira TEST_DATABASE_URL" }

Write-Output "== Python (pytest)"
Push-Location qr-service
& .\.venv\Scripts\python.exe -m pytest --cov=app --cov-fail-under=80
$codigo = $LASTEXITCODE
Pop-Location
if ($codigo -ne 0) { throw "pytest falhou" }

Write-Output "== TypeScript (tsc + vitest com cobertura >= 80%)"
Push-Location web
npx tsc --noEmit
if ($LASTEXITCODE -ne 0) { Pop-Location; throw "tsc falhou" }
npx vitest run --coverage
$codigo = $LASTEXITCODE
Pop-Location
if ($codigo -ne 0) { throw "vitest falhou" }

Write-Output "TUDO OK"

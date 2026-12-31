# Prepara o ambiente de desenvolvimento (uma vez): venv do qr-service e node_modules do web.
$ErrorActionPreference = "Stop"
$raiz = Split-Path -Parent $PSScriptRoot
Push-Location (Join-Path $raiz "qr-service")
if (-not (Test-Path .venv)) { uv venv --python 3.13 .venv }
uv pip install --python .\.venv\Scripts\python.exe -e ".[dev]"
Pop-Location
Push-Location (Join-Path $raiz "web")
npm install --no-audit --no-fund
Pop-Location
go mod download
Write-Output "Ambiente pronto. Rode .\scripts\test-all.ps1"

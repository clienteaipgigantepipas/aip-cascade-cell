# Sobe o qr-service em http://127.0.0.1:8090 lendo qr-service/.env (copie de .env.example).
$ErrorActionPreference = "Stop"
$raiz = Split-Path -Parent $PSScriptRoot
$servico = Join-Path $raiz "qr-service"
$envArquivo = Join-Path $servico ".env"
if (-not (Test-Path $envArquivo)) { throw "Crie qr-service/.env a partir de qr-service/.env.example" }
foreach ($linha in Get-Content $envArquivo -Encoding UTF8) {
    if ($linha -match '^\s*([A-Z_][A-Z0-9_]*)\s*=\s*(.*)\s*$') {
        [Environment]::SetEnvironmentVariable($Matches[1], $Matches[2].Trim('"'), "Process")
    }
}
Push-Location $servico
try {
    & (Join-Path $servico ".venv\Scripts\python.exe") -m uvicorn app.main:criar_app_do_ambiente --factory --host 127.0.0.1 --port 8090
} finally {
    Pop-Location
}

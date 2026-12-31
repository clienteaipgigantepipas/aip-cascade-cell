# Sobe a stack INTEIRA em localhost para testar antes do deploy:
#   Postgres (.pgtest, porta 55432, banco aipcell_dev) + API Go :8080 + worker + qr-service :8090 + PWA :3000
# Na primeira vez cria .env, qr-service/.env e web/.env.local com um JWT_SECRET aleatorio (o mesmo nos tres).
# A planilha local fica em planilha-local.xlsx e as fotos em tmp/local-uploads.
#
# Uso:  .\scripts\dev.ps1            sobe tudo (uma janela por servico) e abre o navegador
#       .\scripts\dev.ps1 -Parar     derruba os servicos e o Postgres
#       .\scripts\dev.ps1 -Recriar   apaga o banco aipcell_dev, a planilha local e as fotos e comeca do zero
param([switch]$Parar, [switch]$Recriar, [switch]$SemNavegador)
$ErrorActionPreference = "Continue"
$raiz = Split-Path -Parent $PSScriptRoot
$portas = 8080, 8090, 3000

function Stop-Servicos {
    foreach ($p in $portas) {
        Get-NetTCPConnection -State Listen -LocalPort $p -ErrorAction SilentlyContinue |
            ForEach-Object { Stop-Process -Id $_.OwningProcess -Force -ErrorAction SilentlyContinue }
    }
    # o worker nao tem porta: procura pelo binario do go run
    Get-CimInstance Win32_Process -Filter "Name = 'worker.exe'" -ErrorAction SilentlyContinue |
        Where-Object { $_.ExecutablePath -like "*go-build*" } |
        ForEach-Object { Stop-Process -Id $_.ProcessId -Force -ErrorAction SilentlyContinue }
}

if ($Parar) {
    Stop-Servicos
    & (Join-Path $PSScriptRoot "test-db.ps1") stop
    Write-Output "Stack local parada."
    exit 0
}

function New-Segredo { -join ((1..64) | ForEach-Object { '{0:x}' -f (Get-Random -Maximum 16) }) }

# Fotos: o contrato exige URL https sem porta num host de ALLOWED_BLOB_HOSTS. Em localhost
# a URL publica usa um host ficticio; o arquivo fica em tmp/local-uploads e abre em
# http://localhost:3000/captures/<...> (o Next repassa para a API).
$hostFotos = "fotos.aipcell.local"

# ---------- arquivos .env (so cria se nao existirem) ----------
$envRaiz = Join-Path $raiz ".env"
$envQr = Join-Path $raiz "qr-service\.env"
$envWeb = Join-Path $raiz "web\.env.local"
if (-not (Test-Path $envRaiz) -or -not (Test-Path $envQr) -or -not (Test-Path $envWeb)) {
    $segredo = $null
    if (Test-Path $envRaiz) {
        $l = Select-String -Path $envRaiz -Pattern '^JWT_SECRET=(.+)$' | Select-Object -First 1
        if ($l) { $segredo = $l.Matches[0].Groups[1].Value.Trim() }
    }
    if (-not $segredo) { $segredo = New-Segredo }

    if (-not (Test-Path $envRaiz)) {
        @"
# Gerado por scripts/dev.ps1 (so desenvolvimento local). Fora do git.
DATABASE_URL=postgres://postgres@localhost:55432/aipcell_dev?sslmode=disable
JWT_SECRET=$segredo
SPREADSHEET_MODE=local
SHEET_PATH=planilha-local.xlsx
API_HOST=127.0.0.1
PORT=8080
CORS_ALLOWED_ORIGINS=http://localhost:3000,http://127.0.0.1:3000
ALLOWED_BLOB_HOSTS=$hostFotos,*.public.blob.vercel-storage.com,*.blob.upstash.io
RATE_LIMIT_PER_MINUTE=6000
TRUSTED_PROXIES=
CRON_SECRET=$(New-Segredo)
GOOGLE_SPREADSHEET_ID=
GOOGLE_SA_JSON_B64=
DEV_MODE=true
LOCAL_UPLOAD_DIR=tmp/local-uploads
LOCAL_UPLOAD_BASE_URL=http://localhost:3000/api/v1/local-uploads
PHOTO_PUBLIC_BASE_URL=https://$hostFotos
WORKER_POLL_INTERVAL=1s
WORKER_BATCH=10
"@ | Out-File -Encoding ascii $envRaiz
        Write-Output "criado .env"
    }
    if (-not (Test-Path $envQr)) {
        @"
# Gerado por scripts/dev.ps1. Mesmo JWT_SECRET do .env da raiz.
JWT_SECRET=$segredo
CORS_ALLOWED_ORIGINS=http://localhost:3000,http://127.0.0.1:3000
ALLOWED_BLOB_HOSTS=$hostFotos,*.public.blob.vercel-storage.com,*.blob.upstash.io
QR_RATE_LIMIT_PER_MINUTE=6000
QR_DOWNLOAD_TIMEOUT_SECONDS=5
"@ | Out-File -Encoding ascii $envQr
        Write-Output "criado qr-service/.env"
    }
    if (-not (Test-Path $envWeb)) {
        @"
# Gerado por scripts/dev.ps1. Mesmo JWT_SECRET do .env da raiz.
NEXT_PUBLIC_STORE_NAME=AIP CASCADE CELL
NEXT_PUBLIC_API_BASE_URL=
NEXT_PUBLIC_QR_BASE_URL=
NEXT_PUBLIC_UPLOAD_PROVIDER=presign
API_PROXY_TARGET=http://127.0.0.1:8080
QR_PROXY_TARGET=http://127.0.0.1:8090
JWT_SECRET=$segredo
UPSTASH_BLOB_TOKEN=
NEXT_TELEMETRY_DISABLED=1
"@ | Out-File -Encoding ascii $envWeb
        Write-Output "criado web/.env.local"
    }
}

# ---------- dependencias (so se faltarem) ----------
if (-not (Test-Path (Join-Path $raiz "qr-service\.venv\Scripts\python.exe")) -or
    -not (Test-Path (Join-Path $raiz "web\node_modules\next"))) {
    & (Join-Path $PSScriptRoot "setup.ps1")
}

# ---------- Postgres + banco aipcell_dev ----------
Stop-Servicos
& (Join-Path $PSScriptRoot "test-db.ps1") start | Out-Null
if (-not $?) { throw "Postgres nao subiu (veja .pgtest\log.txt)" }
if ($Recriar) {
    psql -h localhost -p 55432 -U postgres -q -c "DROP DATABASE IF EXISTS aipcell_dev WITH (FORCE)" | Out-Null
    Remove-Item -Force (Join-Path $raiz "planilha-local.xlsx") -ErrorAction SilentlyContinue
    Remove-Item -Recurse -Force (Join-Path $raiz "tmp\local-uploads") -ErrorAction SilentlyContinue
}
$existe = psql -h localhost -p 55432 -U postgres -tAc "SELECT 1 FROM pg_database WHERE datname = 'aipcell_dev'"
if ("$existe".Trim() -ne "1") {
    psql -h localhost -p 55432 -U postgres -q -c "CREATE DATABASE aipcell_dev" | Out-Null
    if ($LASTEXITCODE -ne 0) { throw "nao consegui criar o banco aipcell_dev" }
    Write-Output "banco aipcell_dev criado"
}

# ---------- planilha local (mesmo modelo entregue a loja) ----------
if (-not (Test-Path (Join-Path $raiz "planilha-local.xlsx"))) {
    & (Join-Path $PSScriptRoot "gerar-planilha.ps1") -Saida "planilha-local.xlsx"
}
New-Item -ItemType Directory -Force (Join-Path $raiz "tmp\local-uploads") | Out-Null

# ---------- servicos, um por janela ----------
function Start-Janela([string]$titulo, [string]$script) {
    $cmd = "`$Host.UI.RawUI.WindowTitle = '$titulo'; & '$(Join-Path $PSScriptRoot $script)'; Read-Host 'Servico parou. Enter para fechar'"
    Start-Process powershell -ArgumentList "-NoExit", "-ExecutionPolicy", "Bypass", "-Command", $cmd -WorkingDirectory $raiz | Out-Null
}

function Wait-Url([string]$nome, [string]$url, [int]$segundos = 180) {
    $fim = (Get-Date).AddSeconds($segundos)
    while ((Get-Date) -lt $fim) {
        try {
            $r = Invoke-WebRequest -UseBasicParsing -TimeoutSec 5 $url
            if ($r.StatusCode -lt 500) { Write-Host "  ok  $nome"; return $true }
        } catch {}
        Start-Sleep -Seconds 2
    }
    Write-Host "  ERRO  $nome nao respondeu em $url (veja a janela dele)"
    return $false
}

Write-Output "== subindo servicos"
Start-Janela "AIPCELL api :8080" "dev-api.ps1"
Start-Janela "AIPCELL qr :8090" "dev-qr.ps1"
Start-Janela "AIPCELL web :3000" "dev-web.ps1"
$okApi = Wait-Url "api" "http://127.0.0.1:8080/health"
# o worker so depois da API (ela aplica as migrations)
Start-Janela "AIPCELL worker" "dev-worker.ps1"
$okQr = Wait-Url "qr-service" "http://127.0.0.1:8090/health"
$okWeb = Wait-Url "web" "http://localhost:3000/"

if ($okApi -and $okQr -and $okWeb) {
    Write-Output ""
    Write-Output "Tudo no ar:  http://localhost:3000"
    Write-Output "  planilha:  $(Join-Path $raiz 'planilha-local.xlsx')  (feche no Excel enquanto testa: o worker precisa gravar)"
    Write-Output "  fotos:     $(Join-Path $raiz 'tmp\local-uploads')"
    Write-Output "  parar:     .\scripts\dev.ps1 -Parar"
    if (-not $SemNavegador) { Start-Process "http://localhost:3000" }
}

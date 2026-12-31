# Sobe o PWA (Next.js) em http://localhost:3000. Configure web/.env.local (copie de web/.env.example).
$ErrorActionPreference = "Stop"
$raiz = Split-Path -Parent $PSScriptRoot
Push-Location (Join-Path $raiz "web")
try { npm run dev } finally { Pop-Location }

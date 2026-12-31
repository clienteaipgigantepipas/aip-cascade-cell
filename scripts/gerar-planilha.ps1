# Gera a planilha modelo compativel com a aplicacao (7 abas + LEIA-ME).
# Uso: .\scripts\gerar-planilha.ps1 [-Saida planilha-aipcell.xlsx] [-Sobrescrever]
param([string]$Saida = "planilha-aipcell.xlsx", [switch]$Sobrescrever)
$ErrorActionPreference = "Stop"
Push-Location (Split-Path -Parent $PSScriptRoot)
try {
    $args2 = @("-saida", $Saida)
    if ($Sobrescrever) { $args2 += "-sobrescrever" }
    go run ./cmd/gerar-planilha @args2
    if ($LASTEXITCODE -ne 0) { throw "gerar-planilha falhou" }
} finally { Pop-Location }

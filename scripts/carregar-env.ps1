# Le KEY=VALUE de um arquivo .env para o processo atual (linhas # e vazias ignoradas).
param([Parameter(Mandatory)][string]$Arquivo)
if (-not (Test-Path $Arquivo)) { throw "Crie $Arquivo a partir de .env.example" }
foreach ($linha in Get-Content $Arquivo -Encoding UTF8) {
    if ($linha -match '^\s*([A-Z_][A-Z0-9_]*)\s*=\s*(.*?)\s*$') {
        [Environment]::SetEnvironmentVariable($Matches[1], $Matches[2].Trim('"'), "Process")
    }
}

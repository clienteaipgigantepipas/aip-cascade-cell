# Postgres descartavel para os testes, dentro do projeto (.pgtest/), porta 55432.
# Uso:  .\scripts\test-db.ps1 start   |   .\scripts\test-db.ps1 stop   |   .\scripts\test-db.ps1 reset
param([ValidateSet("start", "stop", "reset")][string]$Acao = "start")
$ErrorActionPreference = "Stop"
$raiz = Split-Path -Parent $PSScriptRoot
$dados = Join-Path $raiz ".pgtest"
$porta = 55432

function Get-PgBin([string]$nome) {
    $cmd = Get-Command $nome -ErrorAction SilentlyContinue
    if (-not $cmd) { throw "$nome nao encontrado no PATH (instale o PostgreSQL)" }
    return $cmd.Source
}

if ($Acao -eq "stop" -or $Acao -eq "reset") {
    if (Test-Path (Join-Path $dados "postmaster.pid")) {
        & (Get-PgBin "pg_ctl") -D $dados stop -m fast | Out-Null
    }
    if ($Acao -eq "reset" -and (Test-Path $dados)) { Remove-Item -Recurse -Force $dados }
    if ($Acao -eq "stop") { Write-Output "Postgres de teste parado."; exit 0 }
}

if (-not (Test-Path (Join-Path $dados "PG_VERSION"))) {
    & (Get-PgBin "initdb") -D $dados -U postgres -A trust -E UTF8 --locale=C | Out-Null
}
# pg_ctl status (e nao so o postmaster.pid): depois de desligar o PC sem parar o Postgres o .pid fica velho.
$rodando = $false
if (Test-Path (Join-Path $dados "postmaster.pid")) {
    $ErrorActionPreference = "Continue"
    & (Get-PgBin "pg_ctl") -D $dados status *> $null
    $rodando = ($LASTEXITCODE -eq 0)
    $ErrorActionPreference = "Stop"
}
if (-not $rodando) {
    # UseShellExecute evita que o servidor herde o stdout deste script (senao o script nunca termina).
    $info = New-Object System.Diagnostics.ProcessStartInfo (Get-PgBin "pg_ctl")
    $info.Arguments = "-D `"$dados`" -o `"-p $porta -c listen_addresses=localhost`" -l `"$(Join-Path $dados 'log.txt')`" -w start"
    $info.UseShellExecute = $true
    $info.WindowStyle = "Hidden"
    $proc = [System.Diagnostics.Process]::Start($info)
    $proc.WaitForExit()
    if ($proc.ExitCode -ne 0) { throw "pg_ctl start falhou (veja .pgtest\log.txt)" }
}
$url = "postgres://postgres@localhost:$porta/postgres?sslmode=disable"
Write-Output "Postgres de teste no ar. Rode os testes com:"
Write-Output "  `$env:TEST_DATABASE_URL = '$url'"

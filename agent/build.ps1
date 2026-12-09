# Builds agent/dist/PocketLauncher.exe (windows/amd64).
# Optional env: RELAY_URL, WEB_APP_URL, REPO_URL, VERSION
$ErrorActionPreference = 'Stop'
Set-Location $PSScriptRoot
$env:GOOS = 'windows'
$env:GOARCH = 'amd64'
$env:CGO_ENABLED = '0'

$flags = @()
if ($env:VERSION)     { $flags += "-X main.version=$($env:VERSION)" }
if ($env:RELAY_URL)   { $flags += "-X main.defaultRelay=$($env:RELAY_URL)" }
if ($env:WEB_APP_URL) { $flags += "-X main.webAppURL=$($env:WEB_APP_URL)" }
if ($env:REPO_URL)    { $flags += "-X main.repoURL=$($env:REPO_URL)" }
$ld = (@('-H windowsgui', '-s', '-w') + $flags) -join ' '

New-Item -ItemType Directory -Force dist | Out-Null
go build -trimpath -ldflags $ld -o dist/PocketLauncher.exe .
if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
Write-Host "Built dist/PocketLauncher.exe"

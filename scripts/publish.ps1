# Publishes PocketLauncher: deploys the relay to Cloudflare, creates the GitHub repo,
# enables GitHub Pages for the phone app, and tags the first release (which builds the .exe).
# Requirements: `gh auth login` and `npx wrangler login` already done.
param(
  [string]$RepoName = "pocket-launcher",
  [string]$Version = "v0.1.0",
  [ValidateSet("public", "private")][string]$Visibility = "public"
)
$ErrorActionPreference = "Stop"
$root = Split-Path -Parent $PSScriptRoot
Set-Location $root

Write-Host "1/6 Deploying relay to Cloudflare..." -ForegroundColor Cyan
Push-Location relay
npm install --silent | Out-Null
$deployOut = (npx wrangler deploy 2>&1 | Out-String)
Pop-Location
Write-Host $deployOut
$m = [regex]::Match($deployOut, "https://[a-z0-9.-]+\.workers\.dev")
if (-not $m.Success) { throw "Could not find the workers.dev URL in the deploy output." }
$relayUrl = $m.Value -replace "^https://", "wss://"
Write-Host "Relay: $relayUrl"

Write-Host "2/6 Creating GitHub repo..." -ForegroundColor Cyan
$owner = (gh api user -q .login).Trim()
$webUrl = "https://$($owner.ToLower()).github.io/$RepoName/"
$readme = Get-Content README.md -Raw -Encoding UTF8
$readme = $readme -replace "OWNER\.github\.io/REPO", "$($owner.ToLower()).github.io/$RepoName" -replace "OWNER/REPO", "$owner/$RepoName"
Set-Content README.md $readme -NoNewline -Encoding utf8
git add README.md
git commit -q -m "Point README links at the published repo" 2>$null
gh repo create $RepoName "--$Visibility" --source . --remote origin --push --description "Open apps on your Windows PC from your phone, from anywhere."

Write-Host "3/6 Enabling GitHub Pages (Actions)..." -ForegroundColor Cyan
gh api -X POST "repos/$owner/$RepoName/pages" -f build_type=workflow 2>$null | Out-Null

Write-Host "4/6 Setting repo variables..." -ForegroundColor Cyan
gh variable set RELAY_URL --repo "$owner/$RepoName" --body $relayUrl
gh variable set WEB_APP_URL --repo "$owner/$RepoName" --body $webUrl

Write-Host "5/6 Deploying phone app..." -ForegroundColor Cyan
gh workflow run pages.yml --repo "$owner/$RepoName"

Write-Host "6/6 Tagging $Version (builds the .exe)..." -ForegroundColor Cyan
git tag $Version
git push origin $Version

Write-Host ""
Write-Host "Done. In ~3 minutes:" -ForegroundColor Green
Write-Host "  PC:    https://github.com/$owner/$RepoName/releases/latest/download/PocketLauncher.exe"
Write-Host "  Phone: $webUrl"
Write-Host "  Watch: https://github.com/$owner/$RepoName/actions"

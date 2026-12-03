param(
    [string]$Version = "0.2.0",
    [string]$ApiUrl = "https://snipwise.onrender.com"
)
$ErrorActionPreference = 'Stop'
$repoRoot = (Resolve-Path "$PSScriptRoot\..\..").Path
Set-Location $repoRoot

Write-Host "==================================================" -ForegroundColor Cyan
Write-Host "  SnipWise Windows Installer Build Pipeline" -ForegroundColor Cyan
Write-Host "==================================================" -ForegroundColor Cyan
Write-Host "Version: $Version"
Write-Host "API URL: $ApiUrl"

# 1. Locate ISCC.exe (Inno Setup)
$isccCandidates = @(
    "$env:LOCALAPPDATA\Programs\Inno Setup 6\ISCC.exe",
    "C:\Program Files (x86)\Inno Setup 6\ISCC.exe",
    "C:\Program Files\Inno Setup 6\ISCC.exe"
)
$isccPath = $isccCandidates | Where-Object { Test-Path $_ } | Select-Object -First 1
if (-not $isccPath) {
    throw "Inno Setup compiler (ISCC.exe) not found. Run: winget install JRSoftware.InnoSetup"
}
Write-Host "[OK] Inno Setup compiler found: $isccPath" -ForegroundColor Green

# 2. Check WebView2 Bootstrapper
$bootstrapperPath = Join-Path $repoRoot "downloads\MicrosoftEdgeWebView2Setup.exe"
if (-not (Test-Path $bootstrapperPath)) {
    Write-Host "Downloading Microsoft WebView2 bootstrapper..." -ForegroundColor Yellow
    New-Item -ItemType Directory -Path (Split-Path $bootstrapperPath) -Force | Out-Null
    Invoke-WebRequest -Uri "https://go.microsoft.com/fwlink/p/?LinkID=2124703" -OutFile $bootstrapperPath
}
Write-Host "[OK] WebView2 Bootstrapper: $bootstrapperPath" -ForegroundColor Green

# 3. Read Google OAuth Credentials from saved config
$configPath = Join-Path $env:APPDATA 'SnipWise-Test\launcher-config.json'
if (-not (Test-Path $configPath)) {
    throw "Google credentials not found in $configPath. Please run Start-SnipWise-Test.ps1 first."
}
Add-Type -AssemblyName System.Security
function Unprotect-ProfileString([string]$value) {
    $protected = [Convert]::FromBase64String($value)
    $plain = [Security.Cryptography.ProtectedData]::Unprotect($protected, $null, [Security.Cryptography.DataProtectionScope]::CurrentUser)
    try { return [Text.Encoding]::UTF8.GetString($plain) }
    finally { [Array]::Clear($plain, 0, $plain.Length) }
}
$config = Get-Content $configPath -Raw | ConvertFrom-Json
$googleClientId = $config.googleClientId
if (-not $googleClientId) {
    throw "googleClientId is missing from launcher-config.json"
}
$googleClientSecret = if ($config.googleClientSecretProtected) {
    Unprotect-ProfileString $config.googleClientSecretProtected
} else {
    $config.googleClientSecret
}
if (-not $googleClientSecret) {
    throw "googleClientSecret is missing from launcher-config.json"
}
Write-Host "[OK] Google OAuth Client: $googleClientId" -ForegroundColor Green

# 4. Build Agent UI
Write-Host "`nBuilding UI (apps/agent-ui)..." -ForegroundColor Yellow
$bunCmd = if (Get-Command bun -ErrorAction SilentlyContinue) { "bun" } else { "bun.exe" }
& $bunCmd run --cwd apps/agent-ui build
if ($LASTEXITCODE -ne 0) {
    throw "UI build failed"
}
Write-Host "[OK] UI build completed." -ForegroundColor Green

# 5. Prepare Release Bundle Directory
$bundleDir = Join-Path $repoRoot "dist\SnipWise-$Version"
if (Test-Path $bundleDir) {
    Remove-Item -Recurse -Force $bundleDir
}
New-Item -ItemType Directory -Path (Join-Path $bundleDir "www") -Force | Out-Null
Copy-Item -Path "apps\agent-ui\dist\*" -Destination (Join-Path $bundleDir "www") -Recurse -Force

# 6. Compile SnipWise.exe with baked release variables
Write-Host "`nCompiling SnipWise.exe (releaseBuild=true, hosted API baked in)..." -ForegroundColor Yellow
$outputExe = Join-Path $bundleDir "SnipWise.exe"
$ldflags = "-s -w -H windowsgui " +
    "-X github.com/snipwise/agent/internal/app.Version=$Version " +
    "-X main.releaseAPIURL=$ApiUrl " +
    "-X main.releaseGoogleClientID=$googleClientId " +
    "-X main.releaseGoogleClientSecret=$googleClientSecret"

$env:GOOS = "windows"
$env:GOARCH = "amd64"
$env:CGO_ENABLED = "0"

go build -tags snipwise_release -trimpath -ldflags $ldflags -o $outputExe ./agent/cmd/snipwise-agent
if ($LASTEXITCODE -ne 0 -or -not (Test-Path $outputExe)) {
    throw "Go build failed"
}
Write-Host "[OK] SnipWise.exe compiled successfully ($((Get-Item $outputExe).Length / 1MB) MB)" -ForegroundColor Green

# 7. Safety check: Ensure no DB credentials leaked into binary
$rawBytes = [IO.File]::ReadAllBytes($outputExe)
$rawString = [Text.Encoding]::ASCII.GetString($rawBytes)
if ($rawString -match "postgres(ql)?://" -or $rawString -match "neon\.tech") {
    throw "CRITICAL SECURITY WARNING: Database URL leaked into release binary!"
}
$rawBytes = $null
$rawString = $null
Write-Host "[OK] Security scan passed: No database credentials in binary." -ForegroundColor Green

# 8. Compile Installer with Inno Setup
Write-Host "`nCompiling Windows Installer with Inno Setup..." -ForegroundColor Yellow
$installerOutputDir = Join-Path $repoRoot "dist\installer"
New-Item -ItemType Directory -Path $installerOutputDir -Force | Out-Null

$issScript = Join-Path $repoRoot "installer\SnipWise.iss"
& $isccPath `
    "/DMyVersion=$Version" `
    "/DBundleDir=$bundleDir" `
    "/DWebView2Bootstrapper=$bootstrapperPath" `
    "/DOutputDir=$installerOutputDir" `
    $issScript

$installerExe = Join-Path $installerOutputDir "SnipWise-Setup-$Version-x64.exe"
if (-not (Test-Path $installerExe)) {
    throw "Inno Setup failed to generate $installerExe"
}
Write-Host "[OK] Installer generated: $installerExe" -ForegroundColor Green

# 9. Generate SHA256 Checksum
$hash = (Get-FileHash -Path $installerExe -Algorithm SHA256).Hash.ToLower()
$hashFile = "$installerExe.sha256"
"$hash  $(Split-Path $installerExe -Leaf)" | Set-Content -Path $hashFile -NoNewline -Encoding UTF8
Write-Host "[OK] Checksum created: $hashFile" -ForegroundColor Green

Write-Host "`n==================================================" -ForegroundColor Cyan
Write-Host "  BUILD COMPLETE!" -ForegroundColor Green
Write-Host "==================================================" -ForegroundColor Cyan
Write-Host "Installer: $installerExe ($([math]::Round((Get-Item $installerExe).Length / 1MB, 2)) MB)"
Write-Host "SHA-256  : $hash"
Write-Host "Checksum : $hashFile"

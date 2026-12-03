param([switch]$ResetConfig)
$ErrorActionPreference = 'Stop'
Add-Type -AssemblyName System.Security
function Protect-ProfileString([string]$value) {
    $plain = [Text.Encoding]::UTF8.GetBytes($value)
    try {
        $protected = [Security.Cryptography.ProtectedData]::Protect($plain, $null, [Security.Cryptography.DataProtectionScope]::CurrentUser)
        return [Convert]::ToBase64String($protected)
    } finally { [Array]::Clear($plain, 0, $plain.Length) }
}
function Unprotect-ProfileString([string]$value) {
    $protected = [Convert]::FromBase64String($value)
    $plain = [Security.Cryptography.ProtectedData]::Unprotect($protected, $null, [Security.Cryptography.DataProtectionScope]::CurrentUser)
    try { return [Text.Encoding]::UTF8.GetString($plain) }
    finally { [Array]::Clear($plain, 0, $plain.Length) }
}
$root = Split-Path -Parent $MyInvocation.MyCommand.Path
$profileDir = Join-Path $env:APPDATA 'SnipWise-Test'
$configPath = Join-Path $profileDir 'launcher-config.json'
New-Item -ItemType Directory -Path $profileDir -Force | Out-Null
if ($ResetConfig) {
    foreach ($name in @('SnipWise', 'SnipWise-API')) {
        $expectedPath = Join-Path $root ($name + '.exe')
        Get-Process -Name $name -ErrorAction SilentlyContinue | Where-Object { $_.Path -ieq $expectedPath } | Stop-Process -Force -ErrorAction SilentlyContinue
    }
    if (Test-Path -LiteralPath $configPath) { Remove-Item -LiteralPath $configPath }
    Write-Host 'This test bundle was stopped and its saved Neon connection was cleared.'
}

$config = if (Test-Path $configPath) { Get-Content -LiteralPath $configPath -Raw | ConvertFrom-Json } else { $null }
if ($null -eq $config) {
    Write-Host 'SnipWise Windows test setup'
    Write-Host 'In Neon Connect, select the development branch (not the default branch), then copy its pooled connection string.'
    $secureDatabase = Read-Host 'Neon PostgreSQL connection string' -AsSecureString
    if ($secureDatabase.Length -eq 0) { throw 'A Neon connection string is required for the local account API.' }
    $pointer = [Runtime.InteropServices.Marshal]::SecureStringToBSTR($secureDatabase)
    try { $databaseInput = [Runtime.InteropServices.Marshal]::PtrToStringBSTR($pointer) }
    finally { [Runtime.InteropServices.Marshal]::ZeroFreeBSTR($pointer) }
    $databaseProtected = Protect-ProfileString $databaseInput
    $databaseInput = $null
    $defaultClientId = '832606444234-4eqpbll57rd1hdldnu95b28ni11cv2sh.apps.googleusercontent.com'
    $clientId = Read-Host "Google OAuth Desktop client ID (Enter for $defaultClientId)"
    if ([string]::IsNullOrWhiteSpace($clientId)) { $clientId = $defaultClientId }
    $secureClientSecret = Read-Host 'Google OAuth Desktop client secret' -AsSecureString
    if ($secureClientSecret.Length -eq 0) { throw 'The Google OAuth Desktop client secret is required for this test build.' }
    $pointer = [Runtime.InteropServices.Marshal]::SecureStringToBSTR($secureClientSecret)
    try { $clientSecretInput = [Runtime.InteropServices.Marshal]::PtrToStringBSTR($pointer) }
    finally { [Runtime.InteropServices.Marshal]::ZeroFreeBSTR($pointer) }
    $clientSecretProtected = Protect-ProfileString $clientSecretInput
    $clientSecretInput = $null
    $config = [pscustomobject]@{
        databaseProtected = $databaseProtected
        googleClientId = $clientId.Trim()
        googleClientSecretProtected = $clientSecretProtected
    }
    [IO.File]::WriteAllText($configPath, ($config | ConvertTo-Json), [Text.UTF8Encoding]::new($false))
}

if (-not [string]::IsNullOrWhiteSpace($config.googleClientSecret) -and [string]::IsNullOrWhiteSpace($config.googleClientSecretProtected)) {
    $protectedLegacySecret = Protect-ProfileString ([string]$config.googleClientSecret)
    $config | Add-Member -NotePropertyName googleClientSecretProtected -NotePropertyValue $protectedLegacySecret -Force
    $config.PSObject.Properties.Remove('googleClientSecret')
    [IO.File]::WriteAllText($configPath, ($config | ConvertTo-Json), [Text.UTF8Encoding]::new($false))
}
if ([string]::IsNullOrWhiteSpace($config.googleClientId) -or [string]::IsNullOrWhiteSpace($config.googleClientSecretProtected)) {
    throw 'Google OAuth setup is incomplete. Run Reset-SnipWise-Test.cmd to enter the Desktop client credentials.'
}

$databaseURL = Unprotect-ProfileString ([string]$config.databaseProtected)
$clientSecret = Unprotect-ProfileString ([string]$config.googleClientSecretProtected)
if (-not ($databaseURL.StartsWith('postgres://') -or $databaseURL.StartsWith('postgresql://'))) { throw 'The stored Neon connection string is invalid. Run this script with -ResetConfig.' }

$apiReady = $false
try {
    $version = Invoke-RestMethod -Uri 'http://127.0.0.1:8080/version' -TimeoutSec 2
} catch { $version = $null }
if ($version) {
    $apiReady = $version.version -eq '0.2.2-test'
    if (-not $apiReady) {
        if ($version.version -notin @('0.2.0-test', '0.2.1-test')) { throw 'Port 8080 is occupied by a different API. Close it before launching this bundle.' }
        $oldApi = Get-Process -Name 'SnipWise-API' -ErrorAction SilentlyContinue | Where-Object { $_.Path -like '*\SnipWise-API.exe' }
        if (-not $oldApi) { throw 'The previous SnipWise API could not be found. Close the process using port 8080 first.' }
        $oldApi | Stop-Process -Force
        Start-Sleep -Milliseconds 500
    }
}
if (-not $apiReady) {
    $env:SNIPWISE_DATABASE_URL = $databaseURL
    $env:SNIPWISE_BETA_MAX_DEVICES = '2'
    $env:SNIPWISE_ADDR = '127.0.0.1:8080'
    $env:SNIPWISE_GOOGLE_CLIENT_ID = [string]$config.googleClientId
    $api = Start-Process -FilePath (Join-Path $root 'SnipWise-API.exe') -WorkingDirectory $root -WindowStyle Hidden -RedirectStandardOutput (Join-Path $profileDir 'api.log') -RedirectStandardError (Join-Path $profileDir 'api-errors.log') -PassThru
    Remove-Item Env:\SNIPWISE_DATABASE_URL
    $databaseURL = $null
    $notReady = ''
    for ($i = 0; $i -lt 30; $i++) {
        Start-Sleep -Milliseconds 500
        if ($api.HasExited) { Write-Warning "The local API stopped. See $profileDir\api-errors.log"; break }
        try {
            $ready = Invoke-RestMethod -Uri 'http://127.0.0.1:8080/readyz' -TimeoutSec 2
            if ($ready.status -eq 'ready') { $apiReady = $true; break }
        } catch {
            try { $notReady = ($_.ErrorDetails.Message | ConvertFrom-Json).reason } catch { }
        }
    }
    # Capture, search, drag and paste work offline, so SnipWise still starts;
    # only sign-in and sync wait for the account API.
    if (-not $apiReady) {
        if ($notReady) {
            Write-Warning "Sign-in and sync are unavailable: $notReady"
            Write-Warning "If this is the wrong Neon branch, run Reset-SnipWise-Test.cmd and paste the development branch connection string."
        } else {
            Write-Warning "The local account API did not become ready. See $profileDir\api-errors.log. SnipWise still starts; sign-in and sync wait for the API."
        }
    }
}

$env:SNIPWISE_API_URL = 'http://127.0.0.1:8080'
$env:SNIPWISE_GOOGLE_CLIENT_ID = [string]$config.googleClientId
$env:SNIPWISE_GOOGLE_CLIENT_SECRET = $clientSecret
$clientSecret = $null
$agentPath = Join-Path $root 'SnipWise.exe'
$runningAgent = Get-Process -Name 'SnipWise' -ErrorAction SilentlyContinue | Where-Object { $_.Path -ieq $agentPath }
if ($runningAgent) {
    Write-Host 'SnipWise is already running from this folder. Use its tray icon to open Dashboard.'
} else {
    Start-Process -FilePath $agentPath -WorkingDirectory $root
    Write-Host 'SnipWise started. Use the tray icon or open Dashboard > Settings.'
}

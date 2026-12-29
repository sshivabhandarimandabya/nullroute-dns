# NullRoute DNS installer for Windows 10+ (run PowerShell as Administrator)
#
# Served form:
#   & ([scriptblock]::Create((irm https://your-domain/install.ps1))) -ProfileId <profile-id>
#
# Optional: -AccountToken <key> -Version <tag> -Server <doh-base> -ApiServer <api-base>
param(
    [Parameter(Mandatory = $true, Position = 0)]
    [string]$ProfileId,

    [Parameter(Mandatory = $false, Position = 1)]
    [string]$AccountToken,

    [Parameter(Mandatory = $false)]
    [string]$Version = "__LATEST_VERSION__",

    [Parameter(Mandatory = $false)]
    [string]$Server = "__DOH_BASE__",

    [Parameter(Mandatory = $false)]
    [string]$ApiServer = "__API_BASE__",

    [Parameter(Mandatory = $false)]
    [string]$Repo = "__RELEASE_REPO__",

    [Parameter(Mandatory = $false)]
    [switch]$NoDnsCheck
)

$ErrorActionPreference = "Stop"
$Binary = "nullroutedns"
$InstallDir = Join-Path $env:ProgramFiles "NullRouteDNS"
$ExePath = Join-Path $InstallDir "$Binary.exe"

function Test-Admin {
    $identity = [Security.Principal.WindowsIdentity]::GetCurrent()
    $principal = New-Object Security.Principal.WindowsPrincipal($identity)
    return $principal.IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)
}

if (-not (Test-Admin)) {
    throw "Run this installer from an elevated PowerShell session (Run as Administrator)."
}
if ([System.Environment]::OSVersion.Version.Major -lt 10) {
    throw "Windows 10 or later is required."
}
# Standalone template run: fall back to resolving the latest release tag.
if ($Version -match '^__') { $Version = "" }
if ($ProfileId -notmatch '^[A-Za-z0-9_-]+$') {
    throw "Invalid profile id: $ProfileId"
}
if (-not $Server -or -not $ApiServer -or $Repo -match '^__') {
    throw "Installer is not configured. Use the install command from your NullRoute DNS dashboard."
}

try { [Net.ServicePointManager]::SecurityProtocol = [Net.ServicePointManager]::SecurityProtocol -bor [Net.SecurityProtocolType]::Tls12 } catch {}

$arch = switch ($env:PROCESSOR_ARCHITECTURE.ToLowerInvariant()) {
    "amd64" { "amd64" }
    "x86"   { "amd64" }
    "arm64" { "arm64" }
    default { throw "Unsupported architecture: $env:PROCESSOR_ARCHITECTURE" }
}

if (-not $Version) {
    $request = [System.Net.HttpWebRequest]::Create("https://github.com/$Repo/releases/latest")
    $request.Method = "HEAD"
    $request.AllowAutoRedirect = $true
    $request.UserAgent = "NullRouteDNS-Installer"
    try {
        $response = $request.GetResponse()
        $segments = $response.ResponseUri.AbsolutePath.TrimEnd('/').Split('/')
        $Version = $segments[$segments.Length - 1]
        $response.Close()
    } catch {
        $Version = "latest"
    }
}
if (-not $Version) { $Version = "latest" }

if ($Version -eq "latest") {
    $baseUrl = "https://github.com/$Repo/releases/latest/download"
} else {
    $baseUrl = "https://github.com/$Repo/releases/download/$Version"
}
$asset = "$Binary-windows-$arch.exe"
$tmpDir = Join-Path $env:TEMP "nullroutedns-$([Guid]::NewGuid().ToString('N'))"
New-Item -ItemType Directory -Path $tmpDir -Force | Out-Null
$tmpExe = Join-Path $tmpDir $asset
$tmpSums = Join-Path $tmpDir "SHA256SUMS"

Write-Host ""
Write-Host "NullRoute DNS Installer"
Write-Host "  Version   $Version"
Write-Host "  Platform  windows/$arch"
Write-Host "  Profile   $ProfileId"
Write-Host "  DoH       $Server"
Write-Host "  API       $ApiServer"
Write-Host ""

function Get-File($Uri, $OutFile, $Label) {
    for ($attempt = 1; $attempt -le 3; $attempt++) {
        try {
            Write-Host "Downloading $Label ..."
            Invoke-WebRequest -Uri $Uri -OutFile $OutFile -UseBasicParsing -TimeoutSec 300
            return
        } catch {
            if ($attempt -eq 3) { throw "Download failed: $Uri ($($_.Exception.Message))" }
            Start-Sleep -Seconds 2
        }
    }
}

Get-File "$baseUrl/$asset" $tmpExe $asset
Get-File "$baseUrl/SHA256SUMS" $tmpSums "SHA256SUMS"

$expected = $null
foreach ($line in Get-Content -Path $tmpSums) {
    if ($line -match '^([0-9a-fA-F]{64})\s+\*?(.+)$' -and $Matches[2] -eq $asset) {
        $expected = $Matches[1].ToLowerInvariant()
        break
    }
}
if (-not $expected) { throw "No checksum for $asset in SHA256SUMS" }
$actual = (Get-FileHash -Path $tmpExe -Algorithm SHA256).Hash.ToLowerInvariant()
if ($actual -ne $expected) { throw "Checksum mismatch for $asset (expected $expected, got $actual)" }
Write-Host "Checksum verified for $asset."

if (Test-Path $ExePath) {
    Write-Host "Stopping existing installation ..."
    try { & $ExePath uninstall | Out-Null } catch {}
    Get-Process -Name $Binary -ErrorAction SilentlyContinue | Stop-Process -Force -ErrorAction SilentlyContinue
    Start-Sleep -Milliseconds 500
}

New-Item -ItemType Directory -Path $InstallDir -Force | Out-Null
Copy-Item -Path $tmpExe -Destination $ExePath -Force
Remove-Item -Path $tmpDir -Recurse -Force -ErrorAction SilentlyContinue

$installArgs = @("install", "-profile", $ProfileId, "-server", $Server, "-api-server", $ApiServer)
$previousToken = $env:NULLROUTE_ACCOUNT_TOKEN
try {
    if ($AccountToken) { $env:NULLROUTE_ACCOUNT_TOKEN = $AccountToken }
    & $ExePath @installArgs
    if ($LASTEXITCODE -ne 0) { throw "Service installation failed with exit code $LASTEXITCODE" }
} finally {
    $env:NULLROUTE_ACCOUNT_TOKEN = $previousToken
}

if (-not $NoDnsCheck) {
    Write-Host "Waiting for NullRoute DNS to become ready ..."
    & $ExePath wait-ready -timeout 45s -json | Out-Null
    if ($LASTEXITCODE -ne 0) {
        Write-Warning "The service is installed but has not reported ready yet. Run: & `"$ExePath`" status"
    } else {
        Write-Host "Local DNS is responding."
    }
}

Write-Host ""
Write-Host "Done. NullRoute DNS is active on this device."
Write-Host ("  Status:    & `"{0}`" status" -f $ExePath)
Write-Host ("  Uninstall: & `"{0}`" uninstall" -f $ExePath)
Write-Host ""

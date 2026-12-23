#Requires -Version 5.1
<#
.SYNOPSIS
    Build a self-contained, portable Windows x64 CineLoom one-click launch package.

.OUTPUTS
    <OutputDir>\CineLoom.exe
    <OutputDir>\cli\cineloom.exe
    <OutputDir>\agent-host\... (Node runtime, bundled-plugins, media-runtime\ffmpeg.exe)
    <OutputDir>\plugin-packages\*.beeftv-plugin
    <OutputDir>\local-plugins\...
    <OutputDir>\services\muse2api\...
    <OutputDir>\双击启动-CineLoom.bat
    Optionally <ZipOutput> (CineLoom-Windows-x64-Portable.zip)
#>
[CmdletBinding()]
param(
    [string]$OutputDir = "",
    [string]$ZipOutput = "",
    [switch]$Commercial = $true
)

$ErrorActionPreference = "Stop"
$PSNativeCommandUseErrorActionPreference = $false

if ($env:OS -ne "Windows_NT") {
    throw "scripts/build-cineloom-windows-portable.ps1 must run on Windows."
}

$repoRoot = (Resolve-Path (Join-Path $PSScriptRoot "..")).Path
if ([string]::IsNullOrWhiteSpace($OutputDir)) {
    $OutputDir = Join-Path $repoRoot "dist\CineLoom-Windows-x64-Portable"
}

$desktopDir = Join-Path $repoRoot "backend\cmd\desktop"
$webDir = Join-Path $repoRoot "web"
$frontendDist = Join-Path $desktopDir "frontend\dist"
$versionValue = (Get-Content -LiteralPath (Join-Path $repoRoot "VERSION") -Raw).Trim()
if ([string]::IsNullOrWhiteSpace($versionValue)) { $versionValue = "v1.1.0" }

$commitValue = "unknown"
try {
    $sha = (& git -C $repoRoot rev-parse --short HEAD 2>$null).Trim()
    if ($sha) { $commitValue = $sha }
} catch {}

$buildTime = [DateTime]::UtcNow.ToString("yyyy-MM-ddTHH:mm:ssZ")
$updateTag = if ($versionValue -match '-beta[.][1-9][0-9]*$') { 'updates-beta-windows-amd64' } else { 'updates-windows-amd64' }
$env:CANVAS_BUILD_VERSION = $versionValue
$ldflags = "-s -w -H windowsgui -X infinite-canvas/backend/internal/buildinfo.Version=$versionValue -X infinite-canvas/backend/internal/buildinfo.Commit=$commitValue -X infinite-canvas/backend/internal/buildinfo.BuildTime=$buildTime"
# Only the verification key is distributed; signing is a separate release step.
if (-not $env:BEEFTV_UPDATER_PUBLIC_KEY) {
    $env:BEEFTV_UPDATER_PUBLIC_KEY = (Get-Content -LiteralPath (Join-Path $repoRoot "desktop-update.pub") -Raw).Trim()
}
if ($env:BEEFTV_UPDATER_PUBLIC_KEY) {
    if ($env:BEEFTV_UPDATER_PUBLIC_KEY -cnotmatch '^[a-zA-Z0-9+/]{43}=$') { throw "Invalid updater public key" }
    $feedUrl = if ($Commercial) {
        "https://jiying.work/cl-license/updates/windows-amd64/desktop-update.json"
    } else {
        "https://github.com/zhangwei1763-oss/cineloom/releases/download/$updateTag/desktop-update.json"
    }
    $ldflags += " -X infinite-canvas/backend/internal/desktopupdate.FeedURL=$feedUrl -X infinite-canvas/backend/internal/desktopupdate.PublicKey=$env:BEEFTV_UPDATER_PUBLIC_KEY"
}
$buildTags = if ($Commercial) { "desktop,production,commercial" } else { "desktop,production" }
if ($Commercial) {
    Write-Host "Build mode: COMMERCIAL (-tags $buildTags)" -ForegroundColor Yellow
}

Write-Host "[1/7] Checking toolchain (go, bun, gcc)..." -ForegroundColor Cyan
foreach ($cmd in @("go", "bun", "gcc")) {
    if (-not (Get-Command $cmd -ErrorAction SilentlyContinue)) {
        throw "Required tool '$cmd' not found in PATH."
    }
}
$env:CGO_ENABLED = "1"
$env:GOOS = "windows"
$env:GOARCH = "amd64"
$env:BEEFTV_DIST_PLATFORM = "windows-amd64"

Write-Host "[2/7] Building frontend (web/dist -> backend/cmd/desktop/frontend/dist)..." -ForegroundColor Cyan
Push-Location $webDir
try {
    & bun install --frozen-lockfile
    if ($LASTEXITCODE -ne 0) { throw "bun install failed" }
    & bun run build:desktop
    if ($LASTEXITCODE -ne 0) { throw "bun run build:desktop failed" }
} finally {
    Pop-Location
}
if (Test-Path -LiteralPath $frontendDist) {
    Remove-Item -LiteralPath $frontendDist -Recurse -Force
}
New-Item -ItemType Directory -Force -Path $frontendDist | Out-Null
Copy-Item -Path (Join-Path $webDir "dist\*") -Destination $frontendDist -Recurse -Force

Write-Host "[3/7] Preparing output directory: $OutputDir" -ForegroundColor Cyan
if (Test-Path -LiteralPath $OutputDir) {
    Remove-Item -LiteralPath $OutputDir -Recurse -Force
}
New-Item -ItemType Directory -Force -Path $OutputDir | Out-Null

Write-Host "[4/7] Embedding Windows app icon and building CineLoom.exe and cli/cineloom.exe..." -ForegroundColor Cyan
$exePath = Join-Path $OutputDir "CineLoom.exe"
$cliDir = Join-Path $OutputDir "cli"
New-Item -ItemType Directory -Force -Path $cliDir | Out-Null
$cliPath = Join-Path $cliDir "cineloom.exe"

$icoPath = Join-Path $repoRoot "assets\app-icon.ico"
$rcPath = Join-Path $desktopDir "cineloom_windows_icon.rc"
$sysoPath = Join-Path $desktopDir "cineloom_windows_amd64.syso"
if (Test-Path -LiteralPath $icoPath -PathType Leaf) {
    $windresCmd = Get-Command "windres" -ErrorAction SilentlyContinue
    if (-not $windresCmd) {
        $windresCmd = Get-Command "x86_64-w64-mingw32-windres" -ErrorAction SilentlyContinue
    }
    if (-not $windresCmd) {
        throw "Required tool 'windres' not found in PATH to embed Windows app icon."
    }
    $icoEscaped = $icoPath.Replace("\", "\\")
    $cleanVer = ($versionValue -replace '^v', '' -replace '-.*$', '')
    $verParts = @($cleanVer.Split('.') | ForEach-Object { if ($_ -match '^\d+$') { [int]$_ } else { 0 } })
    while ($verParts.Count -lt 4) { $verParts += 0 }
    $verComma = "$($verParts[0]),$($verParts[1]),$($verParts[2]),$($verParts[3])"
    $verDot = "$($verParts[0]).$($verParts[1]).$($verParts[2]).$($verParts[3])"
    $rcContent = @"
3 ICON "$icoEscaped"

1 VERSIONINFO
FILEVERSION $verComma
PRODUCTVERSION $verComma
FILEOS 0x40004
FILETYPE 0x1
BEGIN
    BLOCK "StringFileInfo"
    BEGIN
        BLOCK "040904b0"
        BEGIN
            VALUE "CompanyName", "CineLoom"
            VALUE "FileDescription", "CineLoom"
            VALUE "FileVersion", "$verDot"
            VALUE "InternalName", "CineLoom"
            VALUE "OriginalFilename", "CineLoom.exe"
            VALUE "ProductName", "CineLoom"
            VALUE "ProductVersion", "$versionValue"
        END
    END
    BLOCK "VarFileInfo"
    BEGIN
        VALUE "Translation", 0x0409, 1200
    END
END
"@
    Set-Content -LiteralPath $rcPath -Value $rcContent -Encoding ASCII
    & $windresCmd.Source -F pe-x86-64 -i $rcPath -o $sysoPath
    if ($LASTEXITCODE -ne 0 -or -not (Test-Path -LiteralPath $sysoPath -PathType Leaf)) {
        throw "Failed to compile Windows icon resource ($sysoPath)"
    }
    Write-Host "Embedded Windows app icon resource: $sysoPath" -ForegroundColor Green
} else {
    Write-Warning "Windows icon not found at $icoPath; CineLoom.exe will use default executable icon."
}

Push-Location (Join-Path $repoRoot "backend")
try {
    & go build -trimpath -tags $buildTags -ldflags $ldflags -o $exePath ./cmd/desktop
    if ($LASTEXITCODE -ne 0 -or -not (Test-Path -LiteralPath $exePath -PathType Leaf)) {
        throw "Failed to build CineLoom.exe"
    }
    $cliLdflags = "-s -w -X infinite-canvas/backend/internal/buildinfo.Version=$versionValue -X infinite-canvas/backend/internal/buildinfo.Commit=$commitValue -X infinite-canvas/backend/internal/buildinfo.BuildTime=$buildTime"
    & go build -trimpath -ldflags $cliLdflags -o $cliPath ./cmd/beeftv
    if ($LASTEXITCODE -ne 0 -or -not (Test-Path -LiteralPath $cliPath -PathType Leaf)) {
        throw "Failed to build cli/cineloom.exe"
    }
} finally {
    Pop-Location
    if (Test-Path -LiteralPath $rcPath) { Remove-Item -LiteralPath $rcPath -Force -ErrorAction SilentlyContinue }
    if (Test-Path -LiteralPath $sysoPath) { Remove-Item -LiteralPath $sysoPath -Force -ErrorAction SilentlyContinue }
}

Write-Host "[5/7] Packaging agent-host (windows/amd64 Node runtime + bundled plugins)..." -ForegroundColor Cyan
$packageAgentHostScript = Join-Path $repoRoot "scripts\package-agent-host.mjs"
if ([string]::IsNullOrWhiteSpace($env:BEEFTV_NODE_RUNTIME)) {
    $scriptText = Get-Content -LiteralPath $packageAgentHostScript -Raw
    $verMatch = [regex]::Match($scriptText, "NODE_VERSION\s*=\s*'([^']+)'")
    $nodeVersion = if ($verMatch.Success) { $verMatch.Groups[1].Value } else { "24.22.1" }
    $nodeCacheRoot = Join-Path ([IO.Path]::GetTempPath()) "cineloom-node-runtime"
    $nodeDir = Join-Path $nodeCacheRoot "node-v$nodeVersion-win-x64"
    if (-not (Test-Path -LiteralPath (Join-Path $nodeDir "node.exe") -PathType Leaf)) {
        New-Item -ItemType Directory -Force -Path $nodeCacheRoot | Out-Null
        $nodeZip = Join-Path $nodeCacheRoot "node-v$nodeVersion-win-x64.zip"
        $nodeUrl = "https://nodejs.org/dist/v$nodeVersion/node-v$nodeVersion-win-x64.zip"
        Write-Host "Downloading bundled Node.js v$nodeVersion ($nodeUrl)..."
        $prevProgress = $ProgressPreference
        $ProgressPreference = "SilentlyContinue"
        try {
            Invoke-WebRequest -Uri $nodeUrl -OutFile $nodeZip -UseBasicParsing
            Expand-Archive -LiteralPath $nodeZip -DestinationPath $nodeCacheRoot -Force
        } finally {
            $ProgressPreference = $prevProgress
            if (Test-Path -LiteralPath $nodeZip) { Remove-Item -LiteralPath $nodeZip -Force -ErrorAction SilentlyContinue }
        }
    }
    $env:BEEFTV_NODE_RUNTIME = $nodeDir
}
$agentHostDest = Join-Path $OutputDir "agent-host"
& bun $packageAgentHostScript "windows/amd64" $agentHostDest
if ($LASTEXITCODE -ne 0) { throw "package-agent-host.mjs failed" }

$bundledManifest = Join-Path $repoRoot "plugin-packages\bundled-plugin-dirs.txt"
if (Test-Path -LiteralPath $bundledManifest -PathType Leaf) {
    $bundledDest = Join-Path $agentHostDest "bundled-plugins"
    New-Item -ItemType Directory -Force -Path $bundledDest | Out-Null
    Get-Content -LiteralPath $bundledManifest | ForEach-Object {
        $name = ($_.Split("#")[0]).Trim()
        if (-not [string]::IsNullOrWhiteSpace($name)) {
            $src = Join-Path $repoRoot "plugin-packages\$name"
            if (Test-Path -LiteralPath $src -PathType Container) {
                Copy-Item -LiteralPath $src -Destination (Join-Path $bundledDest $name) -Recurse -Force
            }
        }
    }
}

Write-Host "[6/7] Packaging Windows FFmpeg media runtime, official .beeftv-plugin archives, and Muse2API..." -ForegroundColor Cyan
& (Join-Path $repoRoot "scripts\package-media-runtime-windows.ps1") -Destination (Join-Path $agentHostDest "media-runtime")

function New-OfficialPluginZip([string]$PackageDir, [string]$OutputFile) {
    Add-Type -AssemblyName System.IO.Compression
    Add-Type -AssemblyName System.IO.Compression.FileSystem
    $roots = @("manifest.json", "README.md", "docs", "assets", "web", "backend", "LICENSE")
    $files = New-Object System.Collections.Generic.List[object]
    foreach ($rootName in $roots) {
        $full = Join-Path $PackageDir $rootName
        if (Test-Path -LiteralPath $full -PathType Leaf) {
            $files.Add((Get-Item -LiteralPath $full))
        } elseif (Test-Path -LiteralPath $full -PathType Container) {
            Get-ChildItem -LiteralPath $full -Recurse -File | ForEach-Object { $files.Add($_) }
        }
    }
    if ($files.Count -eq 0) { throw "Plugin source $PackageDir has no packable files" }
    $prefixLength = $PackageDir.TrimEnd("\", "/").Length
    $entries = New-Object System.Collections.Generic.List[object]
    foreach ($file in $files) {
        $relative = $file.FullName.Substring($prefixLength).TrimStart("\", "/")
        $entries.Add([pscustomobject]@{ Path = $file.FullName; Name = $relative.Replace("\", "/") })
    }
    $sorted = $entries.ToArray()
    [Array]::Sort($sorted, [System.Comparison[object]] { param($l, $r) [System.StringComparer]::Ordinal.Compare($l.Name, $r.Name) })
    $tmp = "$OutputFile.tmp"
    if (Test-Path -LiteralPath $tmp) { Remove-Item -LiteralPath $tmp -Force }
    $stream = [System.IO.File]::Open($tmp, [System.IO.FileMode]::Create)
    $archive = New-Object System.IO.Compression.ZipArchive($stream, [System.IO.Compression.ZipArchiveMode]::Create)
    try {
        foreach ($entry in $sorted) {
            $zipEntry = $archive.CreateEntry($entry.Name, [System.IO.Compression.CompressionLevel]::Optimal)
            $entryStream = $zipEntry.Open()
            try {
                $inputStream = [System.IO.File]::OpenRead($entry.Path)
                try { $inputStream.CopyTo($entryStream) } finally { $inputStream.Dispose() }
            } finally { $entryStream.Dispose() }
        }
    } finally {
        $archive.Dispose()
        $stream.Dispose()
    }
    Move-Item -LiteralPath $tmp -Destination $OutputFile -Force
}

$pluginPkgSrc = Join-Path $repoRoot "plugin-packages"
$pluginPkgDst = Join-Path $OutputDir "plugin-packages"
New-Item -ItemType Directory -Force -Path $pluginPkgDst | Out-Null

$embedDocScript = Join-Path $pluginPkgSrc "embed-documentation.mjs"
if (Test-Path -LiteralPath $embedDocScript -PathType Leaf) {
    & bun $embedDocScript
    if ($LASTEXITCODE -ne 0) { throw "plugin-packages/embed-documentation.mjs failed" }
}

$sourcePluginDirs = @(Get-ChildItem -LiteralPath $pluginPkgSrc -Directory | Where-Object {
    Test-Path -LiteralPath (Join-Path $_.FullName "manifest.json") -PathType Leaf
})
foreach ($dir in $sourcePluginDirs) {
    $outArchive = Join-Path $pluginPkgDst ($dir.Name + ".beeftv-plugin")
    New-OfficialPluginZip -PackageDir $dir.FullName -OutputFile $outArchive
}
$packagedCount = @(Get-ChildItem -LiteralPath $pluginPkgDst -File -Filter "*.beeftv-plugin").Count
if ($packagedCount -eq 0) {
    throw "No official *.beeftv-plugin archives were packaged into $pluginPkgDst"
}
Write-Host "Packaged $packagedCount official *.beeftv-plugin archives into $pluginPkgDst" -ForegroundColor Green

foreach ($rel in @("local-plugins", "services\muse2api")) {
    $src = Join-Path $repoRoot $rel
    if (Test-Path -LiteralPath $src -PathType Container) {
        $dst = Join-Path $OutputDir $rel
        New-Item -ItemType Directory -Force -Path (Split-Path -Parent $dst) | Out-Null
        Copy-Item -LiteralPath $src -Destination $dst -Recurse -Force
    }
}

# Include one-click launcher inside the portable zip as well
$portableScripts = Join-Path $OutputDir "scripts"
New-Item -ItemType Directory -Force -Path $portableScripts | Out-Null
Copy-Item -LiteralPath (Join-Path $repoRoot "scripts\windows-oneclick-start.ps1") -Destination (Join-Path $portableScripts "windows-oneclick-start.ps1") -Force
Copy-Item -LiteralPath (Join-Path $repoRoot "双击启动-CineLoom.bat") -Destination (Join-Path $OutputDir "双击启动-CineLoom.bat") -Force
Copy-Item -LiteralPath (Join-Path $repoRoot "WINDOWS-README.md") -Destination (Join-Path $OutputDir "WINDOWS-README.md") -Force

Write-Host "[7/7] Finalizing portable package..." -ForegroundColor Cyan
if (-not [string]::IsNullOrWhiteSpace($ZipOutput)) {
    $zipParent = Split-Path -Parent $ZipOutput
    if ($zipParent) { New-Item -ItemType Directory -Force -Path $zipParent | Out-Null }
    if (Test-Path -LiteralPath $ZipOutput) { Remove-Item -LiteralPath $ZipOutput -Force }
    Compress-Archive -Path (Join-Path $OutputDir "*") -DestinationPath $ZipOutput -CompressionLevel Optimal
    Write-Host "Portable ZIP ready: $ZipOutput" -ForegroundColor Green
}

Write-Host "Portable folder ready: $OutputDir" -ForegroundColor Green

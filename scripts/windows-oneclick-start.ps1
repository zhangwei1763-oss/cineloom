#Requires -Version 5.1
[CmdletBinding()]
param(
    [switch]$ForceDownload,
    [switch]$BuildLocally,
    [string]$ReleaseUrl = "https://github.com/zhangwei1763-oss/cineloom/releases/download/windows-latest/CineLoom-Windows-x64-Portable.zip"
)

$ErrorActionPreference = "Stop"
[Net.ServicePointManager]::SecurityProtocol = [Net.SecurityProtocolType]::Tls12

$scriptDir = Split-Path -Parent $MyInvocation.MyCommand.Path
$repoRoot = (Resolve-Path (Join-Path $scriptDir "..")).Path

# 支持两种布局：
# 1) 用户直接解压了 CineLoom-Windows-x64-Portable.zip（CineLoom.exe 在根目录）
# 2) 用户 git clone 了 windows 分支（便携运行时解压在 CineLoom-Windows-Portable\ 子目录）
$portableDir = if (Test-Path -LiteralPath (Join-Path $repoRoot "CineLoom.exe") -PathType Leaf) {
    $repoRoot
} else {
    Join-Path $repoRoot "CineLoom-Windows-Portable"
}
$exePath = Join-Path $portableDir "CineLoom.exe"

function Start-CineLoomPortable([string]$RootDir) {
    $bin = Join-Path $RootDir "CineLoom.exe"
    if (-not (Test-Path -LiteralPath $bin -PathType Leaf)) {
        throw "未找到 CineLoom.exe：$bin"
    }

    $dataDir = Join-Path $RootDir "data"
    New-Item -ItemType Directory -Force -Path $dataDir | Out-Null

    $ffmpeg = Join-Path $RootDir "agent-host\media-runtime\ffmpeg.exe"
    $ffprobe = Join-Path $RootDir "agent-host\media-runtime\ffprobe.exe"
    $museDir = Join-Path $repoRoot "services\muse2api"
    if (-not (Test-Path -LiteralPath $museDir -PathType Container)) {
        $museDir = Join-Path $RootDir "services\muse2api"
    }

    $env:CANVAS_DESKTOP_DATA_DIR = $dataDir
    if (Test-Path -LiteralPath $ffmpeg -PathType Leaf) {
        $env:CANVAS_FFMPEG_PATH = $ffmpeg
    }
    if (Test-Path -LiteralPath $ffprobe -PathType Leaf) {
        $env:CANVAS_FFPROBE_PATH = $ffprobe
    }
    if (Test-Path -LiteralPath $museDir -PathType Container) {
        $env:CINELOOM_MUSE2API_DIR = $museDir
    }

    Write-Host "[CineLoom] 正在启动 Windows 便携版..." -ForegroundColor Cyan
    Write-Host "[CineLoom] 数据目录：$dataDir"
    Start-Process -FilePath $bin -WorkingDirectory $RootDir
    Write-Host "[CineLoom] 已启动，可关闭本窗口。" -ForegroundColor Green
}

if ($BuildLocally) {
    $buildScript = Join-Path $repoRoot "scripts\build-cineloom-windows-portable.ps1"
    & $buildScript -OutputDir $portableDir
    Start-CineLoomPortable -RootDir $portableDir
    exit 0
}

if (-not $ForceDownload -and (Test-Path -LiteralPath $exePath -PathType Leaf)) {
    Start-CineLoomPortable -RootDir $portableDir
    exit 0
}

Write-Host "[CineLoom] 首次启动，正在自动获取 Windows 绿色免安装包..." -ForegroundColor Cyan
Write-Host "[CineLoom] 下载地址：$ReleaseUrl"

$zipPath = Join-Path ([IO.Path]::GetTempPath()) ("cineloom-win-" + [guid]::NewGuid().ToString("N") + ".zip")
$stageDir = Join-Path ([IO.Path]::GetTempPath()) ("cineloom-win-unpack-" + [guid]::NewGuid().ToString("N"))

try {
    $ProgressPreference = "Continue"
    Invoke-WebRequest -Uri $ReleaseUrl -OutFile $zipPath -UseBasicParsing
    Write-Host "[CineLoom] 下载完成，正在解压到 $portableDir ..." -ForegroundColor Cyan
    Expand-Archive -LiteralPath $zipPath -DestinationPath $stageDir -Force

    $unpackedRoot = if (Test-Path -LiteralPath (Join-Path $stageDir "CineLoom.exe") -PathType Leaf) {
        $stageDir
    } else {
        $sub = Get-ChildItem -LiteralPath $stageDir -Directory | Select-Object -First 1
        if ($sub -and (Test-Path -LiteralPath (Join-Path $sub.FullName "CineLoom.exe") -PathType Leaf)) {
            $sub.FullName
        } else {
            throw "下载的压缩包内未找到 CineLoom.exe。"
        }
    }

    New-Item -ItemType Directory -Force -Path $portableDir | Out-Null
    Copy-Item -Path (Join-Path $unpackedRoot "*") -Destination $portableDir -Recurse -Force
    Write-Host "[CineLoom] Windows 运行包已就绪！" -ForegroundColor Green
}
catch {
    Write-Warning "自动下载预编译包失败：$($_.Exception.Message)"
    Write-Host ""
    Write-Host "可能原因：" -ForegroundColor Yellow
    Write-Host "  1. 仓库的 GitHub Actions 还在构建 windows-latest 发布包（可到 Actions 页面查看进度）。"
    Write-Host "  2. 本机访问 GitHub Releases 受限，请开启代理后重试。"
    Write-Host "  3. 若本机已安装 Go 1.26 + Bun + MinGW-w64 (gcc)，也可直接执行本机一键编译："
    Write-Host "     powershell -ExecutionPolicy Bypass -File scripts\windows-oneclick-start.ps1 -BuildLocally" -ForegroundColor Cyan
    exit 1
}
finally {
    if (Test-Path -LiteralPath $zipPath) { Remove-Item -LiteralPath $zipPath -Force -ErrorAction SilentlyContinue }
    if (Test-Path -LiteralPath $stageDir) { Remove-Item -LiteralPath $stageDir -Recurse -Force -ErrorAction SilentlyContinue }
}

Start-CineLoomPortable -RootDir $portableDir

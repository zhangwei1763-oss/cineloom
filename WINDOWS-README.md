# CineLoom Windows x64 一键启动指南

本分支（`windows`）包含 CineLoom 最新版本完整源码、Windows 一键启动器以及 GitHub Actions 云端自动构建流水线，支持 **零环境依赖直接启动**。

## 方式一：拉取分支后一键启动（推荐）

```bash
git clone -b windows https://github.com/zhangwei1763-oss/cineloom.git
cd cineloom
```

直接双击根目录的 **`双击启动-CineLoom.bat`**：
- 首次运行会自动从本仓库 GitHub Releases（`windows-latest`）拉取已原生编译好的 Windows 绿色运行包（含 `CineLoom.exe`、`agent-host`、`ffmpeg.exe`、`cli\cineloom.exe` 与插件），解压到 `CineLoom-Windows-Portable\` 并自动启动。
- 之后每次双击都会 **1 秒直接启动**，数据默认隔离保存在 `CineLoom-Windows-Portable\data\`。

## 方式二：直接下载绿色免安装包

打开仓库的 **Releases → `windows-latest`**，下载 `CineLoom-Windows-x64-Portable.zip`，解压后双击里面的 `双击启动-CineLoom.bat` 即可直接运行（无需安装 Git / Go / Node / FFmpeg）。

## 方式三：Windows 本机从源码一键编译打包

如果本机已安装 Go 1.26+、Bun、MinGW-w64（`gcc`），可以直接运行：

```powershell
powershell -ExecutionPolicy Bypass -File scripts\windows-oneclick-start.ps1 -BuildLocally
```

## 内置本机服务说明

- **Muse2API**：打开 **设置 → 本地服务与音色**，已自动指向 `services\muse2api`；首次使用前在 `services\muse2api` 目录执行一次 `pip install -r requirements.txt` 即可一键启停与弹窗登录。
- **IndexTTS2**：打开 **设置 → 本地服务与音色**，点击 **「一键下载并启动」** 即可自动拉取运行环境与模型权重。
- **运行环境要求**：Windows 10 / 11 x64（需 Microsoft Edge WebView2 运行时，Windows 11 默认自带）。

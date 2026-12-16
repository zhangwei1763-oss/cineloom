# IndexTTS2 Windows x64 整合包发行说明

## 制作（仅发行者）

在 Windows x64 机器安装 Python 3.10 或以上并打开源码根目录。选择空间充足的短路径，例如 D 盘。准备足够容纳 Python、依赖、模型、下载缓存和最终 ZIP 的空间。首次构建需联网，普通使用者不用安装 Python 或 uv。

```powershell
py -3 scripts/build-indextts2-portable.py D:\TTS-build
```

脚本使用仓库中的运行时与模型清单，校验 uv、引擎和权重，准备独立运行时和依赖，执行导入检查后输出 IndexTTS-2.5-Windows-x64.zip 与 .zip.sha256。同名 ZIP 已存在时请先移走。只分发 ZIP 和校验值，不上传缓存、个人服务目录、音色库、令牌或本机配置。发布前核对软件、模型、依赖的再分发许可。

## 验收与发布

1. 在没有开发机 Python 环境的另一台 Windows 电脑，核对 Get-FileHash 的 SHA256。完整解压到与构建目录不同的磁盘，再断网。
2. 打开新版 CineLoom → 本地服务与音色，粘贴包含 engine、runtime、checkpoints 的目录，一键启动并接入。检查模型列表，使用本人录音实际生成一条旁白并播放；重启再试。仅服务健康检查成功不等于合成成功。
3. 软件已内置 [IndexTTS 2.5 网盘地址](https://pan.baidu.com/s/1ze-qalwjQsorGo_CEKovzQ?pwd=kq2v)（提取码 kq2v）。需要替换时，把一行 HTTPS 百度网盘分享链接（建议包含提取码，不带“链接：”等文字）以 UTF-8 保存为 IndexTTS2-download.txt，与实际运行的 CineLoom.exe 放在同一目录，一并放进 Windows 发行包。重开设置或刷新服务状态，无需重新编译。
4. 文件不存在时使用内置地址。覆盖文件存在但链接无效时显示「网盘链接待发布」。已下载的用户仍可直接填写本地路径。更新 CineLoom 前请妥善保留解压目录。

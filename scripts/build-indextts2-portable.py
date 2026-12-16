"""Windows x64 release builder. Run: py -3 scripts/build-indextts2-portable.py D:\\TTS-build
Use a dedicated scratch directory on a large disk. Only publish after licensing
review and a synthesis test on a second, disconnected Windows machine.
"""
import argparse
import hashlib
import json
import os
from pathlib import Path
import platform
import shutil
import subprocess
import tempfile
from urllib.request import urlopen
import zipfile

BASE = Path(__file__).resolve().parents[1] / "backend/internal/localservices"


def sha(path):
    h = hashlib.sha256()
    with path.open("rb") as stream:
        for block in iter(lambda: stream.read(4 << 20), b""):
            h.update(block)
    return h.hexdigest()


def fetch(spec, cache):
    path = cache / spec["sha256"]
    def valid(p):
        return p.is_file() and p.stat().st_size == spec["size"] and sha(p) == spec["sha256"]
    if valid(path):
        return path
    for url in (spec.get("mirror"), spec["url"]):
        if not url:
            continue
        try:
            temp = path.with_suffix(".part")
            with urlopen(url, timeout=300) as src, temp.open("wb") as dst:
                shutil.copyfileobj(src, dst, 4 << 20)
            if valid(temp):
                temp.replace(path)
                return path
        except OSError as error:
            print("Download failed:", type(error).__name__)
    raise RuntimeError("Download or SHA256 check failed: " + spec.get("path", path.name))


def build(disk):
    disk.mkdir(parents=True, exist_ok=True)
    out = disk / "IndexTTS-2.5-Windows-x64.zip"
    if out.exists():
        raise FileExistsError("Move the previous ZIP first: " + str(out))
    artifacts = json.loads((BASE / "indextts_runtime.json").read_text())
    weights = json.loads((BASE / "indextts_weights.json").read_text())
    cache = disk / "cache"
    cache.mkdir(exist_ok=True)
    with tempfile.TemporaryDirectory(dir=disk) as work:
        work = Path(work)
        root = work / "IndexTTS2"
        root.mkdir()
        uv = work / "uv.exe"
        with zipfile.ZipFile(fetch(artifacts["windows/amd64"], cache)) as wheel:
            uv.write_bytes(wheel.read(next(n for n in wheel.namelist() if n.endswith("/uv.exe"))))
        with zipfile.ZipFile(fetch(artifacts["engine"], cache)) as src:
            src.extractall(work / "src")
        engine = root / "engine"
        next((work / "src").glob("*/pyproject.toml")).parent.rename(engine)
        if not (engine / "indextts/infer_v2_5.py").is_file():
            raise RuntimeError("Unexpected engine layout")
        env = dict(os.environ)
        for key in ("VIRTUAL_ENV","PYTHONHOME","PYTHONPATH","UV_PROJECT_ENVIRONMENT","CONDA_PREFIX"):
            env.pop(key, None)
        env.update(UV_CACHE_DIR=str(cache / "uv"), UV_PYTHON_INSTALL_DIR=str(work / "python"),
                   UV_LINK_MODE="copy", UV_PYTHON_PREFERENCE="only-managed", UV_HTTP_TIMEOUT="300",
                   TMP=str(work), TEMP=str(work), PYTHONNOUSERSITE="1", PYTHONDONTWRITEBYTECODE="1")
        def run(*args):
            subprocess.run(args, cwd=engine, env=env, check=True)
        run(uv, "python", "install", "3.10", "--no-bin")
        run(uv, "sync", "--no-dev", "--no-install-project", "--python", "3.10")
        venv = engine / ".venv"
        py = venv / "Scripts/python.exe"
        run(uv, "pip", "install", "--python", py, "fastapi", "uvicorn", "python-multipart")
        base = Path(subprocess.check_output([py, "-c", "import sys;print(sys.base_prefix)"],
                    cwd=engine, env=env, text=True).strip()).resolve()
        base.relative_to((work / "python").resolve())
        runtime = root / "runtime"
        shutil.copytree(base, runtime)
        shutil.copytree(venv / "Lib/site-packages", runtime / "Lib/site-packages", dirs_exist_ok=True)
        shutil.rmtree(venv)
        for item in weights:
            path = root / "checkpoints" / item["path"]
            path.resolve().relative_to((root / "checkpoints").resolve())
            path.parent.mkdir(parents=True, exist_ok=True)
            print("Checking", item["path"], flush=True)
            shutil.copyfile(fetch(item, cache), path)
        env.update(PYTHONHOME=str(runtime), PYTHONPATH=str(engine), HF_HUB_OFFLINE="1",
                   TRANSFORMERS_OFFLINE="1", INDEXTTS_MODEL_DIR=str(root / "checkpoints"))
        run(runtime / "python.exe", "-c", "import torch,fastapi,uvicorn,multipart; from indextts.infer_v2_5 import IndexTTS2")
        temp = work / "package.zip"
        with zipfile.ZipFile(temp, "w", zipfile.ZIP_DEFLATED, allowZip64=True, compresslevel=1) as z:
            for file in sorted(root.rglob("*")):
                if file.is_file() and "__pycache__" not in file.parts:
                    z.write(file, file.relative_to(work))
        with zipfile.ZipFile(temp) as z:
            bad = z.testzip()
            if bad:
                raise RuntimeError("Corrupt archive: " + bad)
        temp.rename(out)
        out.with_suffix(".zip.sha256").write_text(sha(out) + "  " + out.name + "\n")
        print(out)


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("build_dir", type=Path)
    args = parser.parse_args()
    if os.name != "nt" or platform.machine().lower() not in ("amd64", "x86_64"):
        parser.error("Requires Windows x64; do not bundle a macOS virtual environment.")
    build(args.build_dir.resolve())

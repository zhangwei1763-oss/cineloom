"""Managed loopback-only Muse2API launcher for CineLoom desktop runtime."""
import os
import signal
import sys
from pathlib import Path

home = Path(os.environ.get("MUSE2API_HOME", "")).expanduser().resolve()
if not home.is_dir():
    raise SystemExit(f"MUSE2API_HOME not found: {home}")
if str(home) not in sys.path:
    sys.path.insert(0, str(home))
os.chdir(str(home))

if not os.environ.get("MUSE2API_KEY", "").strip():
    raise SystemExit("MUSE2API_KEY must be set in managed mode")

os.environ.setdefault("MUSE2API_HOST", "127.0.0.1")
os.environ.setdefault("MUSE2API_PORT", "18620")
os.environ.setdefault("MUSE2API_CDP_PORT", "19220")
os.environ.setdefault("MUSE2API_BUSY_RETRIES", "2")
os.environ.setdefault("MUSE2API_VIDEO_HEDGE", "0")
os.environ.setdefault("PYTHONDONTWRITEBYTECODE", "1")

import uvicorn
from fastapi.responses import JSONResponse
import app as muse_app

INSTANCE_NONCE = os.environ.get("CINELOOM_INSTANCE_NONCE", "").strip()
PORT = int(os.environ.get("MUSE2API_PORT", "18620"))
CDP_PORT = int(os.environ.get("MUSE2API_CDP_PORT", "19220"))
PROFILE_ROOT = os.environ.get("MUSE2API_PROFILE_ROOT", "")


@muse_app.app.get("/_cineloom/identity")
def _cineloom_identity():
    return JSONResponse(
        {
            "service": "muse2api",
            "nonce": INSTANCE_NONCE,
            "port": PORT,
            "cdp_port": CDP_PORT,
            "profile_root": PROFILE_ROOT,
        }
    )


def _fail_orphaned_tasks():
    """Mark in-flight tasks left over from a previous process as failed so callers never poll forever."""
    try:
        st = getattr(muse_app, "store", None)
        tasks = getattr(st, "tasks", None)
        if not st or not isinstance(tasks, dict):
            return
        orphan_ids = [
            tid
            for tid, task in list(tasks.items())
            if isinstance(task, dict) and task.get("status") in ("queued", "processing")
        ]
        for tid in orphan_ids:
            st.update_task(
                tid,
                status="failed",
                error="Muse2API 服务在生成过程中被重启，后台等待已中断；若 Muse 网页后台已有成片可直接下载导入，或重新发起生成。",
            )
        if orphan_ids:
            print(f"[cineloom] marked {len(orphan_ids)} orphaned Muse2API task(s) as failed: {orphan_ids}", flush=True)
    except Exception as exc:
        print(f"[cineloom] failed to reconcile orphaned Muse2API tasks: {exc}", flush=True)


def _graceful_stop(*_args):
    try:
        eng = getattr(muse_app, "engine", None)
        if eng is not None and hasattr(eng, "stop"):
            eng.stop()
    except Exception:
        pass
    raise SystemExit(0)


signal.signal(signal.SIGTERM, _graceful_stop)
signal.signal(signal.SIGINT, _graceful_stop)

if __name__ == "__main__":
    _fail_orphaned_tasks()
    try:
        uvicorn.run(
            muse_app.app,
            host="127.0.0.1",
            port=PORT,
            lifespan="off",
            log_level="info",
        )
    finally:
        try:
            eng = getattr(muse_app, "engine", None)
            if eng is not None and hasattr(eng, "stop"):
                eng.stop()
        except Exception:
            pass

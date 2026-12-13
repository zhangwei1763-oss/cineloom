"""Bounded ACP workers. Reuse processes, never an earlier request's conversation."""
import atexit
import json
import os
import signal
import subprocess
import tempfile
import threading
import time
from pathlib import Path

from visual_review import ACP, VisualError

AGENT = "cineloom-pooled-reasoner"
PROFILE = "cineloom-antigravity-pooled-agent"


class Worker:
    def __init__(self, agy, model, env, manifest, settings):
        self.model = model
        self.busy = True
        self.born = self.used = time.monotonic()
        self.turns = 0
        self.temp = tempfile.TemporaryDirectory(prefix="cineloom-acp-worker-")
        self.root = Path(self.temp.name)
        self.workspace = self.root / "workspace"
        custom = self.workspace / ".agents/agents" / (AGENT + ".md")
        custom.parent.mkdir(parents=True)
        custom.write_text(manifest, encoding="utf-8")
        # The private profile disables tools and paid credits before ACP starts.
        profile = Path(env.get("HOME") or str(Path.home())) / ".gemini" / PROFILE
        profile.mkdir(mode=0o700, parents=True, exist_ok=True)
        if profile.is_symlink():
            self.temp.cleanup()
            raise VisualError("acp_unavailable", "Antigravity 隔离配置不可用。")
        self.p = self.rpc = None
        fd, pending = tempfile.mkstemp(dir=profile, prefix=".settings-")
        try:
            with os.fdopen(fd, "w") as f:
                json.dump(settings, f)
            os.replace(pending, profile / "settings.json")
            self.p = subprocess.Popen(
                [agy, "acp", "--sandbox", "--include-default-customizations=false",
                 "--app-data-dir", PROFILE, "--agent", AGENT,
                 "--log-file", str(self.root / "acp.log")],
                stdin=subprocess.PIPE, stdout=subprocess.PIPE, stderr=subprocess.DEVNULL,
                cwd=self.workspace, env=env, start_new_session=True,
            )
            self.rpc = ACP(self.p, time.monotonic())
        except Exception:
            self.close()
            raise VisualError("acp_unavailable", "本机 Antigravity ACP 无法启动。") from None
        finally:
            if os.path.exists(pending):
                os.unlink(pending)
        self.capabilities = None

    def stop(self):
        if self.p is not None and self.p.poll() is None:
            try:
                os.killpg(self.p.pid, signal.SIGKILL)
            except ProcessLookupError:
                pass

    def close(self):
        self.stop()
        if self.rpc is not None:
            self.rpc.selector.close()
        if self.p is not None:
            self.p.wait(timeout=5)
            self.p.stdin.close()
            self.p.stdout.close()
        self.temp.cleanup()

    def run(self, parts, deadline, init_timeout, progress, cancelled):
        rpc = self.rpc
        rpc.deadline = min(deadline, time.monotonic() + init_timeout)
        rpc.on_progress, rpc.cancelled = progress, cancelled
        rpc.active_session = ""  # Ignore queued notifications from retired sessions.
        rpc.answer, rpc.answer_size = [], 0
        if self.capabilities is None:
            self.capabilities = rpc.request("initialize", {
                "protocolVersion": 1, "clientCapabilities": {},
                "clientInfo": {"name": "CineLoom", "version": "1.0"},
            })
        if any(p.get("type") == "image" for p in parts):
            caps = self.capabilities.get("agentCapabilities", {}).get("promptCapabilities", {})
            if caps.get("image") is not True:
                raise VisualError("acp_unavailable", "当前 ACP 未公开图片输入能力。")
        # A new session prevents cross-canvas/history contamination even on the same PID.
        new = rpc.request("session/new", {"cwd": str(self.workspace), "mcpServers": []})
        session = new.get("sessionId")
        available = new.get("models", {}).get("availableModels", [])
        if not isinstance(session, str) or not session or self.model not in {
            m.get("modelId") for m in available if isinstance(m, dict)
        }:
            raise VisualError("acp_unavailable", "当前 ACP 会话不支持指定模型。")
        rpc.active_session = session
        rpc.request("session/set_model", {"sessionId": session, "modelId": self.model})
        rpc.request("session/set_mode", {"sessionId": session, "modeId": "plan"})
        rpc.deadline = deadline
        result = rpc.request("session/prompt", {"sessionId": session, "prompt": parts})
        text = "".join(rpc.answer).strip()
        if text.startswith("⚠") and any(s in text.lower() for s in ("quota", "rate limit", "resource_exhausted")):
            raise VisualError("antigravity_quota", "Antigravity 额度不可用，未切换模型或额外积分。")
        if result.get("stopReason") != "end_turn" or not text:
            raise VisualError("acp_incomplete", "Antigravity 未返回完整答复。")
        self.turns += 1
        return text

    def clear_request(self):
        self.rpc.answer, self.rpc.answer_size = [], 0
        self.rpc.on_progress = self.rpc.cancelled = None
        self.rpc.active_session = ""


class Pool:
    def __init__(self, limit=2, idle_seconds=120, lifetime_seconds=600, max_turns=32):
        self.limit, self.idle = limit, idle_seconds
        self.lifetime, self.max_turns = lifetime_seconds, max_turns
        self.workers = []
        self.lock = threading.Lock()
        self.stopped = threading.Event()
        self.reaper = None

    def expired(self, worker):
        now = time.monotonic()
        return (worker.p.poll() is not None or now - worker.used >= self.idle
                or now - worker.born >= self.lifetime or worker.turns >= self.max_turns)

    def prune(self):
        for worker in list(self.workers):
            if not worker.busy and self.expired(worker):
                self.workers.remove(worker)
                worker.close()

    def sweep(self):
        while not self.stopped.wait(10):
            with self.lock:
                self.prune()

    def run(self, agy, model, parts, env, manifest, settings, *, deadline,
            init_timeout=45, progress=None, cancelled=None):
        with self.lock:
            if self.stopped.is_set():
                raise VisualError("acp_unavailable", "ACP 服务正在退出。")
            self.prune()
            worker = next((w for w in self.workers if not w.busy and w.model == model), None)
            reused = worker is not None
            if worker is None:
                if len(self.workers) >= self.limit:
                    idle = next((w for w in self.workers if not w.busy), None)
                    if idle is None:
                        raise VisualError("acp_busy", "ACP 工作进程正在处理其他请求。")
                    self.workers.remove(idle)
                    idle.close()
                worker = Worker(agy, model, env, manifest, settings)
                self.workers.append(worker)
            worker.busy = True
            if self.reaper is None:
                self.reaper = threading.Thread(target=self.sweep, daemon=True)
                self.reaper.start()
        good = False
        try:
            text = worker.run(parts, deadline, init_timeout, progress, cancelled)
            good = True
            return text, reused
        finally:
            worker.clear_request()
            with self.lock:
                worker.used = time.monotonic()
                worker.busy = False
                if not good or self.expired(worker) or self.stopped.is_set():
                    if worker in self.workers:
                        self.workers.remove(worker)
                    worker.close()

    def close(self):
        self.stopped.set()
        with self.lock:
            for worker in list(self.workers):
                if worker.busy:
                    # Wake the owning request; it alone closes pipes/selectors.
                    worker.stop()
                else:
                    self.workers.remove(worker)
                    worker.close()


pool = Pool()
atexit.register(pool.close)

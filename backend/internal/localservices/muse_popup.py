"""Interactive login in a new, disposable Chrome profile; no existing profile is accessed."""
import json
import os
from pathlib import Path
import shutil
import sys
import threading
import subprocess
import tempfile
import time
import urllib.request


def emit(status, **fields):
    print(json.dumps(dict(status=status, **fields)), flush=True)


def chrome_path():
    candidates = [
        os.environ.get("MUSE2API_CHROME_PATH"),
        "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome",
        *[os.path.join(os.environ.get(root, ""), "Google", "Chrome", "Application", "chrome.exe")
          for root in ("PROGRAMFILES", "PROGRAMFILES(X86)", "LOCALAPPDATA") if os.environ.get(root)],
        *[shutil.which(name) for name in ("google-chrome", "chromium", "chromium-browser")],
    ]
    return next((p for p in candidates if p and os.path.isfile(p)), None)


stopped = threading.Event()


def wait_for_cancel():
    sys.stdin.buffer.read()
    stopped.set()


def run():
    from websocket import create_connection

    chrome = chrome_path()
    if not chrome:
        emit("failed", reason="chrome_missing")
        return
    opener = urllib.request.build_opener(urllib.request.ProxyHandler({}))
    with tempfile.TemporaryDirectory(prefix="cineloom-muse-") as profile:
        child = subprocess.Popen([
            chrome, "--user-data-dir=" + profile, "--remote-debugging-port=0",
            "--remote-debugging-address=127.0.0.1", "--remote-allow-origins=*",
            "--disable-blink-features=AutomationControlled",
            "--no-first-run", "--no-default-browser-check",
            "--new-window", "https://muse.ai/",
        ], stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
        try:
            port_file = Path(profile) / "DevToolsActivePort"
            deadline = time.monotonic() + 20
            while not port_file.is_file():
                if child.poll() is not None or time.monotonic() >= deadline:
                    raise RuntimeError()
                if stopped.wait(0.25):
                    return
            port = int(port_file.read_text().splitlines()[0])
            emit("waiting_login")
            deadline = time.monotonic() + 300
            seen_page = False
            while time.monotonic() < deadline and child.poll() is None and not stopped.is_set():
                with opener.open(f"http://127.0.0.1:{port}/json/list", timeout=3) as response:
                    pages = [p for p in json.load(response) if p.get("type") == "page"]
                if seen_page and not pages:
                    break
                seen_page |= bool(pages)
                page = next((p for p in pages if p.get("url", "").startswith(
                    ("https://muse.ai/", "https://www.muse.ai/"))), None)
                if page and page.get("id", "").isalnum():
                    ws = create_connection(f"ws://127.0.0.1:{port}/devtools/page/{page['id']}",
                                           timeout=3, suppress_origin=True)
                    try:
                        def read_hatch_cookies(req_id):
                            ws.send(json.dumps({"id": req_id, "method": "Network.getCookies",
                                                "params": {"urls": ["https://muse.ai/", "https://www.muse.ai/"]}}))
                            while True:
                                msg = json.loads(ws.recv())
                                if msg.get("id") == req_id:
                                    break
                            found = {c["name"]: c["value"] for c in msg.get("result", {}).get("cookies", [])
                                     if c["domain"].lstrip(".") in ("muse.ai", "www.muse.ai")
                                     and c["name"].startswith("hatch_")}
                            exp = {c["name"]: int(c["expires"])
                                   for c in msg.get("result", {}).get("cookies", [])
                                   if c["name"] in found and c.get("expires", 0) > 0}
                            return found, exp

                        cookies, expires = read_hatch_cookies(1)
                        if cookies.get("hatch_sess"):
                            # Wait briefly so companion cookies (e.g. hatch_vml / hatch_native_auth_device) settle.
                            if not stopped.wait(2.5):
                                try:
                                    settled_cookies, settled_expires = read_hatch_cookies(2)
                                    if settled_cookies.get("hatch_sess"):
                                        cookies, expires = settled_cookies, settled_expires
                                except Exception:
                                    pass
                            emit("uploading", cookies=cookies, expires=expires)
                            return
                    finally:
                        ws.close()
                stopped.wait(1)
            emit("failed", reason="window_closed_or_expired")
        finally:
            if child.poll() is None:
                child.terminate()
                try:
                    child.wait(timeout=4)
                except subprocess.TimeoutExpired:
                    child.kill()
                    child.wait()


threading.Thread(target=wait_for_cancel, daemon=True).start()
try:
    run()
except KeyboardInterrupt:
    pass
except ImportError:
    emit("failed", reason="dependency_missing")
except Exception:
    emit("failed")

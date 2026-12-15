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
        os.environ.get("MUSE2API_CHROMIUM"),
        "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome",
        "/Applications/Microsoft Edge.app/Contents/MacOS/Microsoft Edge",
        "/Applications/Chromium.app/Contents/MacOS/Chromium",
        *[os.path.join(os.environ.get(root, ""), "Google", "Chrome", "Application", "chrome.exe")
          for root in ("PROGRAMFILES", "PROGRAMFILES(X86)", "LOCALAPPDATA") if os.environ.get(root)],
        *[os.path.join(os.environ.get(root, ""), "Microsoft", "Edge", "Application", "msedge.exe")
          for root in ("PROGRAMFILES", "PROGRAMFILES(X86)", "LOCALAPPDATA") if os.environ.get(root)],
        *[shutil.which(name) for name in ("google-chrome", "chromium", "chromium-browser", "microsoft-edge")],
    ]
    return next((p for p in candidates if p and os.path.isfile(p)), None)


stopped = threading.Event()


def wait_for_cancel():
    sys.stdin.buffer.read()
    stopped.set()


def extract_hatch_cookies(raw_cookies):
    found = {}
    exp = {}
    for c in raw_cookies or []:
        domain = (c.get("domain") or "").lstrip(".").lower()
        name = c.get("name") or ""
        if (domain == "muse.ai" or domain.endswith(".muse.ai")) and name.startswith("hatch_"):
            found[name] = c.get("value", "")
            expires = c.get("expires", 0) or 0
            if expires > 0:
                exp[name] = int(expires)
    return found, exp


def cdp_call(ws, req_id, method, params=None):
    payload = {"id": req_id, "method": method}
    if params is not None:
        payload["params"] = params
    ws.send(json.dumps(payload))
    deadline = time.monotonic() + 5
    while time.monotonic() < deadline:
        msg = json.loads(ws.recv())
        if msg.get("id") == req_id:
            if "error" in msg:
                raise RuntimeError(msg["error"].get("message", "cdp error"))
            return msg.get("result", {})
    raise TimeoutError(f"CDP timeout: {method}")


def read_cookies_browser(create_connection, port, browser_ws_path):
    ws = create_connection(f"ws://127.0.0.1:{port}{browser_ws_path}", timeout=4, suppress_origin=True)
    try:
        res = cdp_call(ws, 1, "Storage.getCookies")
        return extract_hatch_cookies(res.get("cookies", []))
    finally:
        ws.close()


def read_cookies_page(create_connection, opener, port):
    with opener.open(f"http://127.0.0.1:{port}/json/list", timeout=3) as response:
        pages = [p for p in json.load(response) if p.get("type") == "page"]
    page = next((p for p in pages if "muse.ai" in (p.get("url") or "").lower()), None) or (pages[0] if pages else None)
    if not page or not page.get("id"):
        return {}, {}, bool(pages)
    ws = create_connection(f"ws://127.0.0.1:{port}/devtools/page/{page['id']}", timeout=4, suppress_origin=True)
    try:
        try:
            res = cdp_call(ws, 1, "Network.getAllCookies")
        except Exception:
            res = cdp_call(ws, 2, "Network.getCookies", {"urls": ["https://muse.ai/", "https://www.muse.ai/", "https://app.muse.ai/"]})
        found, exp = extract_hatch_cookies(res.get("cookies", []))
        return found, exp, True
    finally:
        ws.close()


def run():
    from websocket import create_connection

    chrome = chrome_path()
    if not chrome:
        emit("failed", reason="chrome_missing")
        return
    opener = urllib.request.build_opener(urllib.request.ProxyHandler({}))
    uploaded = False
    with tempfile.TemporaryDirectory(prefix="cineloom-muse-", ignore_cleanup_errors=True) as profile:
        child = subprocess.Popen([
            chrome, "--user-data-dir=" + profile, "--remote-debugging-port=0",
            "--remote-debugging-address=127.0.0.1", "--remote-allow-origins=*",
            "--disable-blink-features=AutomationControlled",
            "--no-first-run", "--no-default-browser-check",
            "--new-window", "https://muse.ai/",
        ], stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
        try:
            port_file = Path(profile) / "DevToolsActivePort"
            deadline = time.monotonic() + 25
            while not port_file.is_file():
                if child.poll() is not None or time.monotonic() >= deadline:
                    emit("failed", reason="devtools_unavailable")
                    return
                if stopped.wait(0.25):
                    return
            lines = port_file.read_text().splitlines()
            port = int(lines[0])
            browser_ws_path = lines[1].strip() if len(lines) > 1 else ""
            emit("waiting_login")
            deadline = time.monotonic() + 300
            seen_page = False
            while time.monotonic() < deadline and child.poll() is None and not stopped.is_set():
                try:
                    with opener.open(f"http://127.0.0.1:{port}/json/list", timeout=3) as response:
                        pages = [p for p in json.load(response) if p.get("type") == "page"]
                    if seen_page and not pages:
                        break
                    seen_page |= bool(pages)

                    cookies, expires = {}, {}
                    if browser_ws_path:
                        try:
                            cookies, expires = read_cookies_browser(create_connection, port, browser_ws_path)
                        except Exception:
                            cookies, expires, _ = read_cookies_page(create_connection, opener, port)
                    else:
                        cookies, expires, _ = read_cookies_page(create_connection, opener, port)

                    if cookies.get("hatch_sess"):
                        # Wait briefly so companion cookies (e.g. hatch_vml / hatch_native_auth_device) settle.
                        if not stopped.wait(2.5):
                            try:
                                if browser_ws_path:
                                    settled_cookies, settled_expires = read_cookies_browser(create_connection, port, browser_ws_path)
                                else:
                                    settled_cookies, settled_expires, _ = read_cookies_page(create_connection, opener, port)
                                if settled_cookies.get("hatch_sess"):
                                    cookies, expires = settled_cookies, settled_expires
                            except Exception:
                                pass
                        uploaded = True
                        emit("uploading", cookies=cookies, expires=expires)
                        return
                except Exception:
                    # Transient CDP / WebSocket disconnects during OAuth redirects must not abort login.
                    pass
                stopped.wait(1)
            if not uploaded:
                emit("failed", reason="window_closed_or_expired")
        finally:
            if child.poll() is None:
                child.terminate()
                try:
                    child.wait(timeout=4)
                except subprocess.TimeoutExpired:
                    child.kill()
                    try:
                        child.wait(timeout=2)
                    except Exception:
                        pass


threading.Thread(target=wait_for_cancel, daemon=True).start()
try:
    run()
except KeyboardInterrupt:
    pass
except ImportError:
    emit("failed", reason="dependency_missing")
except Exception as exc:
    emit("failed", reason="error", detail=str(exc))

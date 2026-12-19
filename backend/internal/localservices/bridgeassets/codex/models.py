"""Discover CLI models, constrained to inputs this bridge can transport."""
import json
import os
from pathlib import Path
import re
import shutil
import subprocess
import threading
import time
import urllib.parse
import urllib.request

_STORE_CACHE = {"root": "", "until": 0.0}
_STORE_LOCK = threading.Lock()


def _is_regular_file(path):
    if not path:
        return False
    try:
        p = Path(path)
        return p.is_absolute() and p.is_file() and p.stat().st_size > 0
    except OSError:
        return False


def _is_windows_versioned_codex(path):
    norm = os.path.normcase(os.path.normpath(str(path)))
    return (
        os.path.normcase(os.path.join("openai", "codex", "bin")) in norm
        or os.path.normcase(os.path.join("windowsapps", "openai.codex")) in norm
    )


def _query_windows_store_root():
    with _STORE_LOCK:
        now = time.monotonic()
        cached = _STORE_CACHE["root"]
        if now < _STORE_CACHE["until"] and (not cached or os.path.isdir(cached)):
            return cached
        root = ""
        sys_root = os.environ.get("SystemRoot") or ""
        ps = os.path.join(sys_root, "System32", "WindowsPowerShell", "v1.0", "powershell.exe") if sys_root else ""
        if ps and os.path.isfile(ps):
            try:
                out = subprocess.check_output(
                    [
                        ps, "-NoLogo", "-NoProfile", "-NonInteractive", "-Command",
                        "[Console]::OutputEncoding=[System.Text.UTF8Encoding]::new($false); "
                        "Get-AppxPackage -Name OpenAI.Codex | Select-Object -First 1 -ExpandProperty InstallLocation",
                    ],
                    stderr=subprocess.DEVNULL,
                    text=True,
                    encoding="utf-8",
                    timeout=4,
                    creationflags=getattr(subprocess, "CREATE_NO_WINDOW", 0),
                )
                root = out.strip()
            except Exception:
                root = ""
        _STORE_CACHE["root"] = root
        _STORE_CACHE["until"] = time.monotonic() + 15.0
        return root


def _find_codex_windows(home, roaming, local, which_path, store_root_fn=_query_windows_store_root):
    if local and os.path.isabs(local):
        bin_root = os.path.join(local, "OpenAI", "Codex", "bin")
        latest = ""
        latest_mtime = -1.0
        try:
            with os.scandir(bin_root) as it:
                for entry in it:
                    if not entry.is_dir():
                        continue
                    candidate = os.path.join(entry.path, "codex.exe")
                    try:
                        st = os.lstat(candidate)
                        if os.path.isfile(candidate) and st.st_size > 0 and st.st_mtime > latest_mtime:
                            latest, latest_mtime = candidate, st.st_mtime
                    except OSError:
                        continue
        except OSError:
            pass
        if latest:
            return latest
        direct = os.path.join(bin_root, "codex.exe")
        if _is_regular_file(direct):
            return direct

    if which_path and _is_regular_file(which_path):
        parent = os.path.dirname(which_path)
        if (
            os.path.basename(parent).lower() != "windowsapps"
            and not _is_regular_file(os.path.join(parent, "resources", "app.asar"))
        ):
            return which_path

    dirs = []
    if roaming:
        dirs.append(os.path.join(roaming, "npm"))
    if home:
        dirs.extend([
            os.path.join(home, ".local", "bin"),
            os.path.join(home, "scoop", "shims"),
            os.path.join(home, ".bun", "bin"),
            os.path.join(home, ".npm-global", "bin"),
        ])
    for d in dirs:
        for name in ("codex.exe", "codex.cmd", "codex.bat"):
            candidate = os.path.join(d, name)
            if _is_regular_file(candidate):
                return candidate

    def check_desktop_dir(d):
        if not d or not os.path.isabs(d):
            return ""
        for rel in (os.path.join("resources", "codex.exe"), os.path.join("resources", "bin", "codex.exe")):
            candidate = os.path.join(d, rel)
            if _is_regular_file(candidate):
                return candidate
        return ""

    if local:
        found = check_desktop_dir(os.path.join(local, "Programs", "Codex"))
        if found:
            return found

    store_root = store_root_fn()
    if store_root and os.path.isabs(store_root):
        found = check_desktop_dir(os.path.join(store_root, "app")) or check_desktop_dir(store_root)
        if found:
            return found
    return ""


def resolve_codex():
    """Resolve the active Codex CLI path dynamically so Codex updates never break a running bridge."""
    env_bin = (os.environ.get("BEEFTV_CODEX_BIN") or "").strip()
    if os.name == "nt":
        if env_bin and _is_regular_file(env_bin) and not _is_windows_versioned_codex(env_bin):
            return env_bin
        found = _find_codex_windows(
            str(Path.home()),
            os.environ.get("APPDATA") or "",
            os.environ.get("LOCALAPPDATA") or "",
            shutil.which("codex") or "",
        )
        if found:
            return found
        if env_bin and _is_regular_file(env_bin):
            return env_bin
        return ""

    if env_bin and _is_regular_file(env_bin):
        return env_bin
    which_bin = shutil.which("codex")
    if which_bin and _is_regular_file(which_bin):
        return which_bin
    home = str(Path.home())
    for candidate in (
        os.path.join(home, ".local", "bin", "codex"),
        "/opt/homebrew/bin/codex",
        "/usr/local/bin/codex",
        "/Applications/Codex.app/Contents/Resources/codex",
        "/Applications/ChatGPT.app/Contents/Resources/codex-cli/CodexCLI.app/Contents/MacOS/codex",
    ):
        if _is_regular_file(candidate):
            return candidate
    return ""


CODEX = resolve_codex()


class _NoRedirect(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, *args, **kwargs):
        return None


def valid_id(value):
    return isinstance(value, str) and "::" not in value and re.fullmatch(
        r"[A-Za-z0-9][A-Za-z0-9._:/+-]{0,199}", value)


def _read_codex_config_model():
    codex_home = os.environ.get("CODEX_HOME") or os.path.join(str(Path.home()), ".codex")
    cfg_path = os.path.join(codex_home, "config.toml")
    try:
        text = Path(cfg_path).read_text(encoding="utf-8", errors="ignore")
        m = re.search(r'(?m)^\s*model\s*=\s*["\']([^"\'\r\n]+)["\']', text)
        if m:
            mid = m.group(1).strip()
            if valid_id(mid):
                return mid
    except Exception:
        pass
    return ""


def _ensure_selected_model(rows, selected_model):
    if not selected_model:
        return rows
    out = [dict(r) for r in rows]
    found = False
    for r in out:
        if r.get("id") == selected_model:
            r["is_default"] = True
            found = True
        else:
            r["is_default"] = False
    if not found:
        out.insert(0, {
            "id": selected_model,
            "object": "model",
            "owned_by": "local-codex",
            "display_name": selected_model,
            "input_modalities": ["text", "image"],
            "is_default": True,
        })
    return out


def _read_codex_auth_api_key():
    codex_home = os.environ.get("CODEX_HOME") or os.path.join(str(Path.home()), ".codex")
    auth_path = os.path.join(codex_home, "auth.json")
    try:
        with open(auth_path, "r", encoding="utf-8") as f:
            data = json.load(f)
        if isinstance(data, dict):
            key = data.get("OPENAI_API_KEY") or data.get("openai_api_key") or ""
            if isinstance(key, str) and key.strip():
                return key.strip()
    except Exception:
        pass
    return ""


def gateway_models(summary, native):
    # The CLI may return its bundled picker even for an offline gateway.
    # Only use the active CLI gateway, never a URL supplied by a chat request.
    base = summary.get("baseUrl") or ""
    url = urllib.parse.urlsplit(base)
    if (not url.hostname or url.username is not None or url.query or url.fragment
            or not (url.scheme == "https" or (url.scheme == "http" and
                    url.hostname in ("localhost", "127.0.0.1", "::1")))):
        raise RuntimeError("Unsupported Codex gateway URL")
    req = urllib.request.Request(
        base.rstrip("/") + "/models",
        headers={
            "Accept": "application/json",
            "User-Agent": "CineLoom-Codex-Bridge/1.0",
        },
    )
    auth = summary.get("settings", {}).get("auth") or {}
    auth_mode = auth.get("mode")
    env_key = None
    if auth_mode == "environmentVariable":
        env_key = auth.get("envKey")
        if not env_key or not os.environ.get(env_key):
            raise RuntimeError("Gateway authentication unavailable")
        req.add_unredirected_header("Authorization", "Bearer " + os.environ[env_key])
    elif auth_mode != "none":
        api_key = (os.environ.get("OPENAI_API_KEY") or "").strip() or _read_codex_auth_api_key()
        if api_key:
            req.add_unredirected_header("Authorization", "Bearer " + api_key)
    with urllib.request.build_opener(_NoRedirect()).open(req, timeout=8) as response:
        raw = response.read(2 * 1024 * 1024 + 1)
        if len(raw) > 2 * 1024 * 1024:
            raise RuntimeError("Oversized gateway catalog")
        data = json.loads(raw)
    if data.get("has_more") or data.get("nextCursor") or data.get("next_cursor"):
        raise RuntimeError("Incomplete gateway catalog")
    result = {}
    for item in data["data"]:
        mid = item.get("id")
        if not valid_id(mid) or item.get("hidden") or item.get("enabled") is False:
            continue
        previous = native.get(mid, {})
        inputs = item.get("input_modalities", item.get("inputModalities", previous.get("input_modalities", ["text"])))
        result[mid] = {
            "id": mid, "object": "model", "owned_by": "local-codex",
            "display_name": item.get("display_name") or previous.get("display_name") or mid,
            "input_modalities": [kind for kind in ("text", "image") if isinstance(inputs, list) and kind in inputs],
            "is_default": bool(item.get("is_default", previous.get("is_default", False))),
        }
    if not result:
        raise RuntimeError("Empty gateway catalog")
    return list(result.values()), env_key


def provider_catalog():
    codex_bin = resolve_codex()
    if not codex_bin:
        raise RuntimeError("Codex CLI executable not found")
    process = subprocess.Popen(
        [codex_bin, "app-server"], stdin=subprocess.PIPE,
        stdout=subprocess.PIPE, stderr=subprocess.DEVNULL, text=True, encoding="utf-8",
        creationflags=getattr(subprocess, "CREATE_NO_WINDOW", 0),
    )
    timer = threading.Timer(22, process.kill)
    timer.start()
    try:
        def send(message):
            process.stdin.write(json.dumps(message) + "\n")
            process.stdin.flush()

        def receive(request_id):
            for line in process.stdout:
                try:
                    message = json.loads(line)
                except json.JSONDecodeError:
                    continue
                if not isinstance(message, dict):
                    continue
                if message.get("id") == request_id:
                    if "error" in message:
                        if request_id == 2 and message["error"].get("code") == -32601:
                            return {}  # Older CLIs resolve the active provider implicitly.
                        raise RuntimeError("Codex provider or model discovery failed")
                    return message["result"]
            raise RuntimeError("Codex model/list unavailable")

        send({"id": 1, "method": "initialize", "params": {
            "clientInfo": {"name": "beeftv-local", "version": "1"},
            "capabilities": {"experimentalApi": True},
        }})
        receive(1)
        send({"method": "initialized", "params": {}})
        send({"id": 2, "method": "modelProvider/list", "params": {}})
        providers = receive(2)
        provider = providers.get("defaultProviderId")
        summary = next((row for row in providers.get("data", []) if row.get("id") == provider), {})
        params = {"limit": 100}
        if provider:
            if not re.fullmatch(r"[A-Za-z0-9_.-]{1,128}", provider):
                raise RuntimeError("Unsupported provider ID")
            params["modelProvider"] = provider
        cursors = set()
        request_id = 2
        catalog = {}
        while True:
            request_id += 1
            send({"id": request_id, "method": "model/list", "params": params})
            page = receive(request_id)
            for model in page["data"]:
                if model.get("hidden"):
                    continue
                model_id = (model.get("model") or model.get("id") or "").strip()
                if not valid_id(model_id):
                    continue
                declared = model.get("inputModalities") or []
                catalog[model_id] = {
                    "id": model_id, "object": "model", "owned_by": "local-codex",
                    "display_name": model.get("displayName") or model_id,
                    "is_default": bool(model.get("isDefault")),
                    # exec --image is wired; native audio/video are not.
                    "input_modalities": [kind for kind in ("text", "image") if kind in declared],
                }
            if not page.get("nextCursor"):
                selected_model = _read_codex_config_model()
                if summary.get("settings", {}).get("type") == "customGateway":
                    try:
                        rows, env_key = gateway_models(summary, catalog)
                        return provider, _ensure_selected_model(rows, selected_model), env_key
                    except Exception as exc:
                        print(
                            "gateway_models fallback to local Codex config/app-server catalog:",
                            type(exc).__name__,
                            str(exc)[:200],
                            flush=True,
                        )
                        env_key = None
                        auth = summary.get("settings", {}).get("auth") or {}
                        if auth.get("mode") == "environmentVariable" and auth.get("envKey") and os.environ.get(auth["envKey"]):
                            env_key = auth["envKey"]
                        fallback_rows = _ensure_selected_model(list(catalog.values()), selected_model)
                        if fallback_rows:
                            return provider, fallback_rows, env_key
                        raise
                return provider, _ensure_selected_model(list(catalog.values()), selected_model), None
            if page["nextCursor"] in cursors or len(cursors) >= 99:
                raise RuntimeError("Invalid Codex model pagination")
            cursors.add(page["nextCursor"])
            params["cursor"] = page["nextCursor"]
    finally:
        timer.cancel()
        process.kill()
        process.wait()
        process.stdin.close()
        process.stdout.close()


def model_catalog():
    return provider_catalog()[1]


def models():
    return {model["id"]: model["display_name"] for model in model_catalog()}


if __name__ == "__main__":
    print(json.dumps(models(), ensure_ascii=False))

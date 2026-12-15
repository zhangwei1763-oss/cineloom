"""Discover CLI models, constrained to inputs this bridge can transport."""
import json
import os
import re
import shutil
import subprocess
import threading
import urllib.parse
import urllib.request

CODEX = os.environ.get("BEEFTV_CODEX_BIN") or shutil.which("codex")


class _NoRedirect(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, *args, **kwargs):
        return None


def valid_id(value):
    return isinstance(value, str) and "::" not in value and re.fullmatch(
        r"[A-Za-z0-9][A-Za-z0-9._:/+-]{0,199}", value)


def desktop_api_key(summary):
    """Only honor the active, user-configured HTTPS endpoint, never workspace overrides."""
    from pathlib import Path
    try:
        import tomllib
    except ImportError:  # Python 3.10: preserve unauthenticated catalog discovery.
        return None
    base = summary.get("baseUrl") or ""
    provider = summary.get("id")
    if not provider or not base.startswith("https://"):
        return None
    home = Path(os.environ.get("CODEX_HOME") or Path.home() / ".codex")
    if not home.is_absolute():
        return None
    try:
        config = tomllib.loads((home / "config.toml").read_text("utf-8-sig"))
        active = config.get("model_providers", {}).get(provider, {})
        if (config.get("model_provider") != provider
                or active.get("requires_openai_auth") is not True
                or active.get("base_url", "").rstrip("/") != base.rstrip("/")):
            return None
        auth = json.loads((home / "auth.json").read_text("utf-8-sig"))
    except (OSError, ValueError, AttributeError):
        return None
    key = auth.get("OPENAI_API_KEY") if isinstance(auth, dict) else None
    return key if isinstance(key, str) and key.strip() else None


def gateway_models(summary, native):
    # The CLI may return its bundled picker even for an offline gateway.
    # Only use the active CLI gateway, never a URL supplied by a chat request.
    base = summary.get("baseUrl") or ""
    url = urllib.parse.urlsplit(base)
    if (not url.hostname or url.username is not None or url.query or url.fragment
            or not (url.scheme == "https" or (url.scheme == "http" and
                    url.hostname in ("localhost", "127.0.0.1", "::1")))):
        raise RuntimeError("Unsupported Codex gateway URL")
    req = urllib.request.Request(base.rstrip("/") + "/models", headers={"Accept": "application/json"})
    auth = summary["settings"].get("auth") or {}
    env_key = None
    if auth.get("mode") == "environmentVariable":
        env_key = auth.get("envKey")
        if not env_key or not os.environ.get(env_key):
            raise RuntimeError("Gateway authentication unavailable")
        req.add_unredirected_header("Authorization", "Bearer " + os.environ[env_key])
    elif auth.get("mode") == "externallyConfigured" and os.name == "nt":
        key = desktop_api_key(summary)
        if key:
            req.add_unredirected_header("Authorization", "Bearer " + key)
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
    process = subprocess.Popen(
        [CODEX, "app-server"], stdin=subprocess.PIPE,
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
                if summary.get("settings", {}).get("type") == "customGateway":
                    rows, env_key = gateway_models(summary, catalog)
                    return provider, rows, env_key
                return provider, list(catalog.values()), None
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

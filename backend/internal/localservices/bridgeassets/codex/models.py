"""Discover CLI models, constrained to inputs this bridge can transport."""
import json
import os
import shutil
import subprocess
import threading

CODEX = os.environ.get("BEEFTV_CODEX_BIN") or shutil.which("codex")


def model_catalog():
    process = subprocess.Popen(
        [CODEX, "app-server", "--stdio"], stdin=subprocess.PIPE,
        stdout=subprocess.PIPE, stderr=subprocess.DEVNULL, text=True,
    )
    timer = threading.Timer(25, process.kill)
    timer.start()
    try:
        def send(message):
            process.stdin.write(json.dumps(message) + "\n")
            process.stdin.flush()

        def receive(request_id):
            for line in process.stdout:
                message = json.loads(line)
                if message.get("id") == request_id:
                    if "error" in message:
                        raise RuntimeError("Codex model/list failed")
                    return message["result"]
            raise RuntimeError("Codex model/list unavailable")

        send({"id": 1, "method": "initialize", "params": {
            "clientInfo": {"name": "beeftv-local", "version": "1"},
            "capabilities": {"experimentalApi": True},
        }})
        receive(1)
        send({"method": "initialized", "params": {}})
        params = {"limit": 100}
        catalog = {}
        while True:
            send({"id": 2, "method": "model/list", "params": params})
            page = receive(2)
            for model in page["data"]:
                if model.get("hidden"):
                    continue
                model_id = model["model"]
                declared = model.get("inputModalities") or []
                catalog[model_id] = {
                    "id": model_id, "object": "model", "owned_by": "local-codex",
                    "display_name": model.get("displayName") or model_id,
                    # exec --image is wired; native audio/video are not.
                    "input_modalities": [kind for kind in ("text", "image") if kind in declared],
                }
            if not page.get("nextCursor"):
                return list(catalog.values())
            params["cursor"] = page["nextCursor"]
    finally:
        timer.cancel()
        process.kill()
        process.wait()
        process.stdin.close()
        process.stdout.close()


def models():
    return {model["id"]: model["display_name"] for model in model_catalog()}


if __name__ == "__main__":
    print(json.dumps(models(), ensure_ascii=False))

"""No-quota tests: run the real bridge against a fake CLI in an isolated HOME."""
import json
import os
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest
import urllib.request

BRIDGE = Path(__file__).resolve().parents[1] / "codex"
FAKE_CLI = r'''
import json, sys
from pathlib import Path
if sys.argv[1] == "exec":
    args = sys.argv
    if "--json" in args:
        path = str(Path.cwd() / "source.mp4")
        assert path in sys.stdin.read() and Path(path).read_bytes() == b"0000ftypisom"
        meta = {"source_ref":"sediment://file_test","duration_seconds":12}
        print(json.dumps({"type":"item.completed","item":{"type":"mcp_tool_call","status":"completed",
              "server":"codex_apps","tool":"video_understanding.get_metadata","arguments":{"path":path},
              "result":{"content":[{"type":"text","text":json.dumps(meta)}]}}}))
        view = dict(type="mcp_tool_call",server="codex_apps",tool="video_understanding.video_view",
                    arguments={"source_ref":meta["source_ref"]},status="completed",
                    result=dict(structured_content=dict(window_seconds=[0,12]),content=[dict(type="image",data="abc")]))
        print(json.dumps(dict(type="item.started",item=view)))
        print(json.dumps(dict(type="item.completed",item=view)))
        print(json.dumps(dict(type="item.completed",item=dict(type="agent_message",text="image-attached"))))
        print(json.dumps(dict(type="turn.completed")))
        sys.exit()
    image = Path(args[args.index("--image") + 1])
    assert image.read_bytes() == b"test-image-bytes"
    assert args[args.index("--model") + 1] in ("fixture-vision","gpt-6.3-astra")
    assert args[args.index("--sandbox") + 1] == "read-only"
    transcript = sys.stdin.read()
    assert "data:image" not in transcript
    assert 'model_provider="fixture-provider"' in args
    assert '--ignore-user-config' not in args
    Path(args[args.index("-o") + 1]).write_text(json.dumps({"text":"image-attached", "calls":[]}))
else:
    for line in sys.stdin:
        request = json.loads(line)
        if request["method"] == "initialize":
            result = {}
        elif request["method"] == "thread/start":
            result = {"model":request["params"]["model"],"thread":{"id":"mock"}}
        elif request["method"] == "mcpServerStatus/list":
            result = {"data":[{"name":"codex_apps","tools":{"video_understanding.get_metadata":{},"video_understanding.video_view":{}}}]}
        elif request["method"] == "mcpServer/tool/call":
            params = request["params"]
            if params["tool"] == "video_understanding.get_metadata":
                raise AssertionError("raw MCP cannot upload local paths")
            else:
                assert params["tool"] == "video_understanding.video_view"
                assert params["arguments"]["source_ref"] == "sediment://file_test"
                result = {"content":[{"type":"image","data":"dGVzdC1pbWFnZS1ieXRlcw=="}]}
        elif request["method"] == "modelProvider/list":
            result = {"defaultProviderId":"fixture-provider"}
        elif request["method"] == "model/list":
            assert request["params"]["modelProvider"] == "fixture-provider"
            if request["params"].get("cursor"):
                assert request["params"]["cursor"] == "page-two"
                result = {"data":[{"model":"fixture-plain"}], "nextCursor":None}
            else:
                result = {"data":[
                    {"model":"fixture-vision", "displayName":"Fixture Vision", "inputModalities":["text","image","audio","video"]},
                    {"model":"hidden-vision", "hidden":True, "inputModalities":["image"]},
                    {"model":"fixture-text", "inputModalities":["text"]}
                ], "nextCursor":"page-two"}
        else:
            continue
        print(json.dumps({"id":request["id"], "result":result}), flush=True)
'''


class CodexCatalogTests(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        self.addCleanup(self.tmp.cleanup)
        root = Path(self.tmp.name)
        cli = root / "codex"
        cli.write_text("#!" + sys.executable + "\n" + FAKE_CLI)
        cli.chmod(0o700)
        state = root / "Library/Application Support/BeefTV-Codex-Bridge"
        state.mkdir(parents=True)
        (state / "local.key").write_text("test-key")
        startup = '''
import sys
from http.server import ThreadingHTTPServer
sys.path.insert(0, sys.argv[1])
import server
httpd = ThreadingHTTPServer(('127.0.0.1',0),server.H)
server.PORT = httpd.server_port
print(httpd.server_port,flush=True)
httpd.serve_forever()
'''
        self.process = subprocess.Popen(
            [sys.executable, "-u", "-c", startup, str(BRIDGE)],
            env={**os.environ, "HOME":str(root), "BEEFTV_CODEX_BIN":str(cli)},
            stdout=subprocess.PIPE, stderr=subprocess.DEVNULL, text=True,
        )
        self.addCleanup(self.stop)
        self.port = int(self.process.stdout.readline())

    def stop(self):
        self.process.terminate()
        self.process.wait(timeout=5)
        self.process.stdout.close()

    def request(self, path, data=None):
        req = urllib.request.Request(
            f"http://127.0.0.1:{self.port}" + path,
            data=json.dumps(data).encode() if data is not None else None,
            headers={"Authorization":"Bearer test-key", "Content-Type":"application/json"},
        )
        with urllib.request.urlopen(req, timeout=5) as response:
            return json.load(response)

    def test_catalog_preserves_image_capability_and_filters_unwired_inputs(self):
        rows = self.request("/v1/models")["data"]
        self.assertEqual([row["id"] for row in rows], ["fixture-vision", "fixture-text", "fixture-plain"])
        self.assertEqual(rows[0]["display_name"], "Fixture Vision")
        self.assertEqual(rows[0]["input_modalities"], ["text", "image"])
        self.assertEqual(rows[1]["input_modalities"], ["text"])
        self.assertEqual(rows[2]["input_modalities"], [])
        self.assertGreaterEqual(self.request("/health")["bridgeVersion"], 2)

    def test_original_video_bridge_streams_and_attaches_frames(self):
        req = urllib.request.Request(
            f"http://127.0.0.1:{self.port}/v1/native-video-review",
            data=b"0000ftypisom",
            headers={"Authorization":"Bearer test-key","Content-Type":"video/mp4",
                     "X-Cineloom-Review-Model":"gpt-6.3-astra","X-Cineloom-Review-Question":"dGVzdA==",
                     "X-Cineloom-Scope":"fixture"})
        with urllib.request.urlopen(req, timeout=8) as response:
            events = [json.loads(line) for line in response]
        self.assertEqual([e["stage"] for e in events[:-1]],["preparing","view:1","analysis"])
        self.assertEqual(events[-1]["result"]["windows"],[[0,12,1]])
        self.assertEqual(events[-1]["result"]["observations"],"image-attached")

    def test_multimodal_chat_attaches_image_to_cli(self):
        import base64
        reply = self.request("/v1/chat/completions", {
            "model":"fixture-vision", "messages":[{"role":"user", "content":[
                {"type":"text", "text":"Inspect this product"},
                {"type":"image_url", "image_url":{"url":"data:image/png;base64," + base64.b64encode(b"test-image-bytes").decode()}}
            ]}]
        })
        self.assertEqual(reply["choices"][0]["message"]["content"], "image-attached")


if __name__ == "__main__":
    unittest.main()

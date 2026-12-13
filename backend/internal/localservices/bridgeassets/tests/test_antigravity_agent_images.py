"""Loopback contract regression for picture tool results in Agent conversations."""
import base64
import json
import os
import pathlib
import sys
import tempfile
import threading
import unittest
import urllib.error
import urllib.request
from unittest.mock import patch

sys.path.insert(0, str(pathlib.Path(__file__).resolve().parents[1] / "antigravity"))
import server

IMAGE = {"type": "image_url", "image_url": {"url": "data:image/png;base64,YWJj"}}
TOOLS = [{"type": "function", "function": {"name": "script_prepare", "parameters": {"type": "object"}}}]
TOOL_CALL = {"name": "script_prepare", "arguments": "{}"}


class VisualAgentTest(unittest.TestCase):
    def setUp(self):
        env_patch = patch.dict(os.environ, {"CINELOOM_AGY_PERSISTENT": "0"})
        env_patch.start()
        self.addCleanup(env_patch.stop)
        self.http = server.ThreadingHTTPServer(("127.0.0.1", 0), server.Handler)
        self.port = self.http.server_port
        self.thread = threading.Thread(target=self.http.serve_forever, daemon=True)
        self.thread.start()
        self.tmp = tempfile.TemporaryDirectory()
        self.addCleanup(self.tmp.cleanup)
        self.addCleanup(self.http.server_close)
        self.addCleanup(self.http.shutdown)
        for mock in (patch.object(server, "PORT", self.port),
                     patch.object(server, "secret", "test-bridge-token"),
                     patch.object(server, "models", lambda: {"gemini-test": "Test"}),
                     patch.object(server.Path, "home", lambda: pathlib.Path(self.tmp.name))):
            mock.start()
            self.addCleanup(mock.stop)

    def send(self, **data):
        req = urllib.request.Request(
            f"http://127.0.0.1:{self.port}/v1/chat/completions",
            data=json.dumps({"model": "gemini-test", **data}).encode(),
            headers={"Authorization": "Bearer test-bridge-token", "Content-Type": "application/json"})
        with urllib.request.urlopen(req, timeout=3) as res:
            return res.read()

    def test_streaming_tool_result_picture_preserves_roles_and_tool_schema(self):
        user = {"role": "user", "content": "Read product image"}
        tool = {"role": "tool", "tool_call_id": "call_picture", "content": [
            {"type": "text", "text": "Canvas preview"}, IMAGE]}
        # pi-ai can attach tool images in a synthetic user message too.
        evidence = {"role": "user", "content": [{"type":"text","text":server.visual_review.TOOL_IMAGE_MARKER}, IMAGE]}
        with patch.object(server.visual_review, "run_acp", return_value="```json\n" +
                          json.dumps({"text": "", "calls": [TOOL_CALL]}) + "\n```") as run:
            raw = self.send(messages=[user, tool, evidence], stream=True, tools=TOOLS)
        parts = run.call_args.args[2]
        self.assertIn("arguments is a native JSON object", parts[0]["text"].split("\nTRANSCRIPT\n", 1)[0])
        transcript = json.loads(parts[0]["text"].split("\nTRANSCRIPT\n", 1)[1])
        self.assertEqual(transcript["tools"], TOOLS)
        self.assertEqual(transcript["messages"][1]["role"], "tool")
        self.assertEqual(transcript["messages"][1]["tool_call_id"], "call_picture")
        self.assertEqual(transcript["messages"][1]["content"][1]["text"], "[CineLoom visual attachment 1]")
        self.assertEqual(sum(p["type"] == "image" for p in parts), 1)
        self.assertIn(b'"name": "script_prepare"', raw)
        self.assertIn(b'"finish_reason": "tool_calls"', raw)
        self.assertIn(b"data: [DONE]", raw)

    def test_rejects_remote_and_does_not_accept_video_through_agent_chat(self):
        for media in ({"type":"image_url","image_url":{"url":"https://invalid.example/file.png"}},
                      {"type":"image_url","image_url":{"url":"file:///etc/passwd"}},
                      {"type":"video_url","video_url":{"url":"data:video/mp4;base64,YWJj"}}):
            with self.subTest(media=media), patch.object(server.visual_review, "run_acp") as run:
                with self.assertRaises(urllib.error.HTTPError) as error:
                    self.send(messages=[{"role":"user","content":[media]}], stream=True, tools=TOOLS)
                self.assertEqual(error.exception.code, 400)
                error.exception.close()
                run.assert_not_called()

    def test_older_five_do_not_overflow_the_current_six(self):
        def tool_images(labels):
            imgs = [
                {"type":"image_url","image_url":{"url":"data:image/png;base64," + base64.b64encode(label.encode()).decode()}}
                for label in labels
            ]
            return {"role":"user","content":[{"type":"text","text":server.visual_review.TOOL_IMAGE_MARKER}, *imgs]}
        history = [{"role":"user","content":"old job"},
                   tool_images([f"old-{i}" for i in range(5)]),
                   {"role":"user","content":"inspect new job"}]
        current = tool_images([f"new-{i}" for i in range(6)])
        with patch.object(server.visual_review, "run_acp", return_value=json.dumps({"text":"review","calls":[]})) as vision:
            self.send(messages=history+[current], stream=True, tools=TOOLS)
        parts = vision.call_args.args[2]
        self.assertEqual([base64.b64decode(it["data"]).decode() for it in parts if it["type"]=="image"],
                         [f"new-{i}" for i in range(6)])
        transcript = json.loads(parts[0]["text"].split("\nTRANSCRIPT\n",1)[1])
        self.assertIn("未再次发送", transcript["messages"][1]["content"][1]["text"])
        with patch.object(server, "run_cli", return_value=({"text":"continue","calls":[]},{})) as text_only:
            self.send(messages=history+[current,{"role":"user","content":"continue without inspection"}], stream=True, tools=TOOLS)
            self.assertIn("未再次发送", text_only.call_args.args[1])
        with patch.object(server.visual_review, "run_acp") as vision:
            with self.assertRaises(urllib.error.HTTPError) as caught:
                self.send(messages=history+[tool_images([str(i) for i in range(9)])], stream=True, tools=TOOLS)
            self.assertEqual(caught.exception.code,400)
            caught.exception.close()
            vision.assert_not_called()

    def test_standalone_review_and_text_agent_keep_existing_paths(self):
        with patch.object(server.visual_review, "review", return_value="one orange bottle") as review, \
                patch.object(server, "run_cli", return_value=({"text":"ok","calls":[]}, {})) as cli, \
                patch.object(server.visual_review, "run_acp") as visual:
            out = self.send(messages=[{"role":"user","content":[{"type":"text","text":"color?"},IMAGE]}])
            self.assertIn(b"one orange bottle", out)
            out = self.send(messages=[{"role":"user","content":"hi"}], stream=True, tools=TOOLS)
            self.assertIn(b'"content": "ok"', out)
            review.assert_called_once()
            cli.assert_called_once()
            visual.assert_not_called()


if __name__ == "__main__":
    unittest.main()

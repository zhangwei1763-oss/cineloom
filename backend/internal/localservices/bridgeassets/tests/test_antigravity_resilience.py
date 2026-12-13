"""Behavioral regressions for bridge budgets, repair and default early SSE."""
import contextlib
import io
import json
import os
from pathlib import Path
import tempfile
import time
import unittest
import urllib.error
from unittest.mock import patch

import test_antigravity_agent_images as image_tests
import server


class ReplyTest(unittest.TestCase):
    def test_reply_shapes(self):
        for answer in ({"text": "ok"}, '{"text":"ok"}', '```json\n{"text":"ok"}\n```', "plain reply"):
            self.assertEqual(server.assistant_message(answer, set(), "auto")["content"], "ok" if answer != "plain reply" else answer)
        for arguments in ({"x": 1}, '{"x":1}'):
            msg = server.assistant_message({"calls": [{"name": "f", "arguments": arguments}]}, {"f"}, "required")
            self.assertIsNone(msg["content"])
            self.assertEqual(json.loads(msg["tool_calls"][0]["function"]["arguments"]), {"x": 1})
        for choice in ("required", {"type": "function", "function": {"name": "f"}}):
            with self.assertRaises(server.BridgeError):
                server.assistant_message("plain reply", {"f"}, choice)
        with self.assertRaises(server.BridgeError):
            server.assistant_message('{"text": broken', set(), "auto")

    def test_native_object_arguments_preserve_long_code_quotes(self):
        code = ('const line = `voice says: "Okay, hold on—look at this bottle."`;\n'
                'const path = "C:\\\\work"; // JSON-like {"x":1}\n') * 250
        answer = {"text": "", "calls": [
            {"name": "plan_update", "arguments": {"goal": "fixture"}},
            {"name": "codemode", "arguments": {"code": code}},
        ]}
        message = server.assistant_message(json.dumps(answer), {"plan_update", "codemode"}, "required")
        self.assertEqual(len(message["tool_calls"]), 2)
        self.assertEqual(json.loads(message["tool_calls"][1]["function"]["arguments"]), {"code": code})

    def test_malformed_nested_arguments_reject_entire_group_without_replay(self):
        # Mirrors the incident: a valid first call and bad quotes in the second.
        answer = {"text": "", "calls": [
            {"name": "plan_update", "arguments": '{"goal":"fixture"}'},
            {"name": "codemode", "arguments": '{"code":"voice says: "Okay, hold on""}'},
        ]}
        output = io.StringIO()
        with patch.object(server, "run_cli", return_value=(answer, {})) as run, contextlib.redirect_stdout(output):
            with self.assertRaises(server.BridgeError) as err:
                server.agent_turn("gemini-test", '{"messages":[]}', [], {"plan_update", "codemode"}, "required")
        self.assertEqual(err.exception.code, "invalid_tool_call")
        self.assertEqual(run.call_count, 1)
        row = json.loads(output.getvalue())
        self.assertEqual(row["phase"], "reply_rejected")
        self.assertEqual(row["code"], "invalid_tool_call")
        self.assertNotIn("voice says", output.getvalue())

    def test_result_fallbacks(self):
        for key in ("response", "text", "output", "structured_output"):
            self.assertEqual(server.result_answer({key: '{"text":"ok"}'}), '{"text":"ok"}')
        self.assertEqual(server.result_answer({"structured_output": {}, "text": "unused"}), {})

    def test_timeout_configuration(self):
        with patch.dict(os.environ, {}, clear=True):
            self.assertEqual(server.timeout_seconds("CINELOOM_AGY_INIT_TIMEOUT", 45), 45)
            self.assertEqual(server.timeout_seconds("CINELOOM_AGY_TURN_TIMEOUT", 240), 240)
        for raw, expected in (("0.3", .3), ("nan", 45), ("inf", 45), ("-1", 45), ("bad", 45)):
            with patch.dict(os.environ, {"CINELOOM_AGY_INIT_TIMEOUT": raw}):
                self.assertEqual(server.timeout_seconds("CINELOOM_AGY_INIT_TIMEOUT", 45), expected)

    def test_repair_once_and_not_for_policy_errors(self):
        for first in ((None, {}), ('{"text":broken', {}), server.BridgeError(502, "agy_no_result", "empty")):
            with patch.object(server, "run_cli", side_effect=[first, ({"text": "repaired"}, {})]) as run:
                self.assertEqual(server.agent_turn("gemini-test", json.dumps({"messages": []}), [], set(), "auto")[0]["content"], "repaired")
                self.assertEqual(run.call_count, 2)
                self.assertIn("Return only valid JSON", run.call_args.args[1])
        for status, code in ((429, "antigravity_quota"), (503, "antigravity_login"), (502, "agy_native_tool"), (502, "agy_unsafe_session")):
            with patch.object(server, "run_cli", side_effect=server.BridgeError(status, code, "blocked")) as run:
                with self.assertRaises(server.BridgeError):
                    server.agent_turn("gemini-test", json.dumps({"messages": []}), [], set(), "auto")
                self.assertEqual(run.call_count, 1)
        with patch.object(server, "run_cli", return_value=(None, {})) as run:
            with self.assertRaises(server.BridgeError):
                server.agent_turn("gemini-test", json.dumps({"messages": []}), [], set(), "auto")
            self.assertEqual(run.call_count, 2)
        with patch.dict(os.environ, {"CINELOOM_AGY_TURN_TIMEOUT": "29"}), patch.object(server, "run_cli", return_value=(None, {})) as run:
            with self.assertRaises(server.BridgeError):
                server.agent_turn("gemini-test", json.dumps({"messages": []}), [], set(), "auto")
            self.assertEqual(run.call_count, 1)


class CLITest(unittest.TestCase):
    def setUp(self):
        env_patch = patch.dict(os.environ, {"CINELOOM_AGY_PERSISTENT": "0"})
        env_patch.start()
        self.addCleanup(env_patch.stop)
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.root = Path(tmp.name)
        self.cli = self.root / "agy"
        self.count = self.root / "count"
        # Actual pipes/selectors/process cleanup; no model/network calls.
        self.cli.write_text('''#!/usr/bin/env python3
import json, sys, time
from pathlib import Path
count=Path(COUNT)
n=int(count.read_text())+1 if count.exists() else 1
count.write_text(str(n))
SCENARIO
'''.replace("COUNT", repr(str(self.count))))

    def run_fixture(self, scenario, **env):
        self.cli.write_text(self.cli.read_text().replace("SCENARIO", scenario))
        self.cli.chmod(0o700)
        out = io.StringIO()
        with patch.object(server, "AGY", str(self.cli)), patch.dict(os.environ, env), contextlib.redirect_stdout(out):
            result = server.run_cli("gemini-test", "SECRET TRANSCRIPT")
        return result, [json.loads(line) for line in out.getvalue().splitlines()]

    def test_real_init_retry_and_log_allowlist(self):
        scenario = '''if n == 1: time.sleep(4)
print(json.dumps({'event':'init','init':{'model':'gemini-test','agent':'cineloom-reasoner','permission_mode':'strict'}}),flush=True)
sys.stdin.readline()
assert sys.argv[sys.argv.index('--print-timeout')+1] == '210s'
print(json.dumps({'event':'result','result':{'status':'SUCCESS','response':'```json\\n{"text":"ok"}\\n```'}}),flush=True)'''
        result, logs = self.run_fixture(scenario, CINELOOM_AGY_INIT_TIMEOUT="1", CINELOOM_AGY_TURN_TIMEOUT="8")
        self.assertEqual(server.assistant_message(result[0], set(), "auto")["content"], "ok")
        self.assertEqual(self.count.read_text(), "2")
        self.assertEqual(logs[0]["code"], "agy_init_timeout")
        for entry in logs:
            self.assertEqual(set(entry), {"phase", "init_ms", "first_event_ms", "total_ms", "model", "status", "code", "transcript_chars", "at", "response_id"})
            self.assertNotIn("SECRET", json.dumps(entry))

    def test_init_timeout_is_absolute_despite_noise_and_bounded(self):
        self.cli.write_text(self.cli.read_text().replace("SCENARIO", "while True:\n print('{}',flush=True); time.sleep(.01)"))
        self.cli.chmod(0o700)
        start = time.monotonic()
        with patch.object(server, "AGY", str(self.cli)), patch.dict(os.environ, {"CINELOOM_AGY_INIT_TIMEOUT": "1", "CINELOOM_AGY_TURN_TIMEOUT": "8"}):
            with self.assertRaises(server.BridgeError) as caught:
                server.run_cli("gemini-test", "t")
        self.assertEqual(caught.exception.code, "agy_init_timeout")
        self.assertEqual(self.count.read_text(), "2")
        self.assertLess(time.monotonic()-start, 5)

    def test_real_step_delta(self):
        seen = []
        server.turn_context.progress = seen.append
        self.addCleanup(lambda: setattr(server.turn_context, "progress", None))
        scenario = '''print(json.dumps({'event':'init','init':{'model':'gemini-test','agent':'cineloom-reasoner','permission_mode':'strict'}}),flush=True)
sys.stdin.readline()
print(json.dumps({'event':'step_update','step_update':{'step_type':'thinking','text_delta':'considering'}}),flush=True)
print(json.dumps({'event':'result','result':{'status':'SUCCESS','structured_output':{'text':'ok'}}}),flush=True)'''
        self.run_fixture(scenario)
        self.assertEqual(seen, ["considering"])


class StreamTest(unittest.TestCase):
    setUp = image_tests.VisualAgentTest.setUp
    send = image_tests.VisualAgentTest.send
    def test_opt_out_stream_retains_http_error_status(self):
        for status, code in ((429, "antigravity_quota"), (503, "antigravity_login"), (502, "invalid_model_reply")):
            with patch.object(server, "run_cli", side_effect=server.BridgeError(status, code, "failure")):
                with self.assertRaises(urllib.error.HTTPError) as caught:
                    self.send(messages=[{"role": "user", "content": "hi"}], stream=True, stream_options={"bridge_progress": False})
                self.assertEqual(caught.exception.code, status)
                caught.exception.close()

    def test_default_progress_precedes_finish(self):
        def cli(*args):
            server.turn_context.progress("thinking increment")
            return {"text": "answer"}, {}
        with patch.object(server, "run_cli", side_effect=cli):
            raw = self.send(messages=[{"role": "user", "content": "hi"}], stream=True)
        self.assertLess(raw.index(b"thinking increment"), raw.index(b'"content": "answer"'))
        self.assertIn(b'"reasoning_content"', raw)
        self.assertIn(b"[DONE]", raw)

    def test_invalid_late_arguments_log_response_id_and_never_emit_partial_tools(self):
        def cli(*args):
            server.turn_context.progress("fixture progress")
            return {"text": "", "calls": [
                {"name": "script_prepare", "arguments": {}},
                {"name": "script_prepare", "arguments": '{"bad":"unescaped "quotes""}'},
            ]}, {}
        output = io.StringIO()
        with patch.object(server, "run_cli", side_effect=cli) as run, contextlib.redirect_stdout(output):
            raw = self.send(messages=[{"role":"user","content":"fixture"}], stream=True, tools=image_tests.TOOLS)
        chunks = [json.loads(line[6:]) for line in raw.splitlines() if line.startswith(b'data: {')]
        self.assertIn(b'"code": "invalid_tool_call"', raw)
        self.assertNotIn(b'"tool_calls"', raw)
        self.assertNotIn(b'[DONE]', raw)
        self.assertEqual(run.call_count, 1)
        logs = [json.loads(line) for line in output.getvalue().splitlines()]
        rejected = next(row for row in logs if row['phase']=='reply_rejected')
        self.assertEqual(rejected['response_id'], chunks[0]['id'])
        self.assertTrue(rejected['at'].endswith('Z'))
        self.assertNotIn('unescaped', output.getvalue())

    def test_default_keepalive_while_waiting(self):
        def cli(*args):
            time.sleep(.08)
            return {"text": "answer"}, {}
        with patch.object(server, "run_cli", side_effect=cli), patch.object(server, "SSE_KEEPALIVE", .02):
            raw = self.send(messages=[{"role": "user", "content": "hi"}], stream=True)
        self.assertIn(b": keepalive\n\n", raw)

    def test_default_late_quota_is_error_not_success(self):
        def cli(*args):
            server.turn_context.progress("thinking increment")
            raise server.BridgeError(429, "antigravity_quota", "quota")
        with patch.object(server, "run_cli", side_effect=cli) as run:
            raw = self.send(messages=[{"role": "user", "content": "hi"}], stream=True)
        self.assertIn(b'"error"', raw)
        self.assertIn(b"antigravity_quota", raw)
        self.assertNotIn(b"[DONE]", raw)
        self.assertEqual(run.call_count, 1)


if __name__ == "__main__":
    unittest.main()

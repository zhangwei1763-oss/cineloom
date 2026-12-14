import json
import sys
import unittest
from pathlib import Path

BRIDGE_DIR = Path(__file__).resolve().parents[1] / "antigravity"
if str(BRIDGE_DIR) not in sys.path:
    sys.path.insert(0, str(BRIDGE_DIR))

import server  # noqa: E402


class TestAntigravityTranscriptCompaction(unittest.TestCase):
    def test_short_transcript_unchanged(self):
        msgs = [
            {"role": "system", "content": "sys instructions"},
            {"role": "user", "content": "复刻这条视频"},
            {"role": "assistant", "content": "好的"},
        ]
        encoded = server.compact_messages_for_budget(msgs, [], "auto", budget=10_000)
        parsed = json.loads(encoded)
        self.assertEqual(parsed["messages"], msgs)

    def test_folds_old_tool_results_and_preserves_recent_tail_verbatim(self):
        tools = [{"type": "function", "function": {"name": "codemode", "parameters": {"type": "object"}}}]
        msgs = [
            {"role": "system", "content": "SYSTEM_PROMPT_KEEP"},
            {"role": "user", "content": "USER_INTENT_KEEP"},
        ]
        # 12 earlier rounds with 18KB tool outputs each (~216KB total)
        for i in range(12):
            msgs.append({
                "role": "assistant",
                "content": None,
                "tool_calls": [{"id": f"c{i}", "type": "function", "function": {"name": "codemode", "arguments": "x" * 2000}}],
            })
            msgs.append({"role": "tool", "tool_call_id": f"c{i}", "content": f"OLD_TOOL_{i}_" + ("A" * 18_000)})
        # Latest round (must be preserved 100% verbatim!)
        latest_tail_result = '{"shot1TailFrameId":"node-tail-frame-999","status":"ready","revision":58}'
        msgs.append({
            "role": "assistant",
            "content": None,
            "tool_calls": [{"id": "c_latest", "type": "function", "function": {"name": "codemode", "arguments": '{"step":"check_tail"}'}}],
        })
        msgs.append({"role": "tool", "tool_call_id": "c_latest", "content": latest_tail_result})

        encoded, names, choice = server.normalized_input({"messages": msgs, "tools": tools, "tool_choice": "auto"})
        self.assertEqual(names, {"codemode"})
        self.assertEqual(choice, "auto")
        self.assertLessEqual(len(encoded), server.SAFE_ACP_TRANSCRIPT)
        parsed = json.loads(encoded)
        self.assertEqual(parsed["messages"][0]["content"], "SYSTEM_PROMPT_KEEP")
        self.assertEqual(parsed["messages"][1]["content"], "USER_INTENT_KEEP")
        self.assertEqual(parsed["messages"][-1]["content"], latest_tail_result)
        self.assertIn("早期工具输出已折叠", parsed["messages"][3]["content"])

    def test_extreme_history_never_413_and_preserves_tail(self):
        msgs = [
            {"role": "system", "content": "SYS"},
            {"role": "user", "content": "FIRST_USER_GOAL"},
        ]
        for i in range(45):
            msgs.append({"role": "assistant", "content": f"TURN_{i}_" + ("B" * 4000)})
            msgs.append({"role": "tool", "tool_call_id": f"t{i}", "content": f"TOOL_{i}_" + ("C" * 10_000)})
        final_tool = '{"latest":"TAIL_FRAME_OK"}'
        msgs.append({"role": "tool", "tool_call_id": "t_final", "content": final_tool})

        encoded, _, _ = server.normalized_input({"messages": msgs, "tools": [], "tool_choice": "auto"})
        self.assertLessEqual(len(encoded), server.SAFE_ACP_TRANSCRIPT)
        parsed = json.loads(encoded)
        self.assertEqual(parsed["messages"][0]["content"], "SYS")
        self.assertEqual(parsed["messages"][-1]["content"], final_tool)


if __name__ == "__main__":
    unittest.main()

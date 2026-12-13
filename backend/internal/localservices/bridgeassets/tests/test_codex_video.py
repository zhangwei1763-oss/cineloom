import sys
import socket
import time
import unittest
from pathlib import Path
from types import SimpleNamespace

sys.path.insert(0, str(Path(__file__).resolve().parents[1]/"codex"))
import video_review as v
sys.path.pop(0)


def call(name,args,meta,*blocks):
    return dict(type="item.completed",item=dict(type="mcp_tool_call",server="codex_apps",
        tool=v.PREFIX+name,status="completed",arguments=args,
        result=dict(structured_content=meta,content=[dict(type=t,data="test") for t in blocks])))


class NativeTest(unittest.TestCase):
    def run_case(self, blocks, count=1, ref="sediment://file_sample", done=True):
        events = [call("get_metadata",dict(path="/test.mp4"),dict(source_ref="sediment://file_sample"))]
        events.extend(call("video_view",dict(source_ref=ref),dict(window_seconds=[0,2]),*blocks) for _ in range(count))
        events.append(dict(type="item.completed",item=dict(type="agent_message",text="ok")))
        if done:
            events.append(dict(type="turn.completed"))
        return v.review(events,"gpt-6.3-astra",Path("/test.mp4"),lambda _:None)

    def test_turn_failure_redacted(self):
        for message, code in [("429 rate limit","rate_limit"),("stream disconnected","network"),
                              ("context length exceeded","oversize"),("unknown","inference")]:
            event = dict(type="turn.failed",error={"message":message+" private fixture"})
            with self.assertRaises(v.Failure) as err:
                v.review([event],"gpt-6.3-astra",Path("/test.mp4"),lambda _:None)
            self.assertEqual(str(err.exception),code)

    def test_missing_window_and_text_envelope(self):
        result = {"structured_content":{"other":True},
                  "content":[{"type":"text"},{"type":"text","text":"not json"},
                             {"type":"text","text":'{"window_seconds":[2,4]}'}]}
        self.assertEqual(v.window(result,{},15),[2,4])
        self.assertEqual(v.window({},{"start":11,"end":15},15),[11,15])
        self.assertEqual(v.window({}, {},15),[0,15])
        for bounds in ([], [0], [9,3], [0,True], [0,float("nan")]):
            with self.assertRaises(v.Failure):
                v.window({"structured_content":{"window_seconds":bounds}}, {},15)

    def test_text_error_then_real_media(self):
        ref="sediment://file_sample"
        start=call("get_metadata",dict(path="/test.mp4"),dict(source_ref=ref,duration_seconds=15))
        bad=call("video_view",dict(source_ref=ref),dict(error="bad params"),"text")
        good=call("video_view",dict(source_ref=ref,start=12,end=15),{}, "audio","image")
        final=[dict(type="item.completed",item=dict(type="agent_message",text="ok")),dict(type="turn.completed")]
        def run(items):
            return v.review([start]+items+final,"gpt-6.3-astra",Path("/test.mp4"),lambda _:None)
        with self.assertRaisesRegex(v.Failure,"video_view"):
            run([bad])
        result=run([bad,good])
        self.assertEqual(result["windows"],[[12,15,1]])
        self.assertEqual(result["audioWindows"],[[12,15]])

    def test_multiple(self):
        result=self.run_case(["audio","image"],4)
        self.assertEqual(len(result["windows"]),4)
        self.assertEqual(len(result["audioWindows"]),4)

    def test_no_audio(self):
        self.assertEqual(self.run_case(["image"])["audioWindows"],[])

    def test_audio_only(self):
        self.assertEqual(self.run_case(["audio"])["windows"],[])

    def test_invalid(self):
        for opts in (dict(count=13),dict(ref="wrong"),dict(done=False),dict(count=0)):
            with self.assertRaises(v.Failure):
                self.run_case(["image"],**opts)

    def test_disconnect(self):
        conn,peer=socket.socketpair()
        peer.close()
        with conn:
            with socket.socket() as stdout:
                with self.assertRaisesRegex(v.Failure,"cancelled"):
                    next(v.events(SimpleNamespace(stdout=stdout),conn,time.monotonic()+1))

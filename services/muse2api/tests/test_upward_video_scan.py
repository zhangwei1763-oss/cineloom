"""Verify _wait_attachment sweeps upward and recovers a video card buried above multi-bubble review text."""
import json
import sys
import time
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
sys.path.insert(0, str(ROOT))

import engine as eng  # noqa: E402


class FakeVirtualizedPage:
    """Simulates muse.ai's virtualized chat scroll where the video card is unmounted at scrollBottom."""

    def __init__(self):
        self.scroll_top = 1800
        self.scroll_height = 2400
        self.client_height = 600

    def js(self, code: str, **kwargs):
        if "scrollTop=els[0].scrollHeight" in code or "scrollTop = els[0].scrollHeight" in code:
            self.scroll_top = self.scroll_height - self.client_height
            return 1
        if "el.scrollTop = top" in code:
            # Extract integer argument from ...)(1234)
            arg = code.rsplit("(", 1)[-1].rstrip(")")
            self.scroll_top = int(arg)
            return 1
        if "e.scrollHeight > e.clientHeight + 80" in code and "top:" in code:
            return json.dumps({"h": self.scroll_height, "ch": self.client_height, "top": self.scroll_top})
        if "allTxt" in code:
            # At scroll_bottom, only the review bubbles are visible; the video card is unmounted.
            return json.dumps({
                "cnt": 4,
                "txt": "重做方案备好了：锁死第1帧就是图1构图。要按这个重做吗？ 按锁开场重做一版 就用现版，不改了。",
                "allTxt": "boss，生成好了：第 1/2 镜\n复查：四宫格铁律这次守住了\n重做方案备好了：要按这个重做吗？",
                "stop": False,
                "tail": "重做方案备好了",
                "attCardCnt": 1 if self.scroll_top <= 1200 else 0,
                "videoCardCnt": 1 if self.scroll_top <= 1200 else 0,
                "path": "/thread/test",
                "href": "https://muse.ai/thread/test",
            })
        if "hatch-chat-attachment-presentation-video" in code and ".length" in code:
            return 1 if self.scroll_top <= 1200 else 0
        if "scrollIntoView" in code:
            return 1
        return None


def main():
    m = object.__new__(eng.MuseEngine)
    m.page = FakeVirtualizedPage()

    def fake_attachments():
        # Video card only mounts in DOM once scrolled up past the 3 review bubbles!
        if m.page.scroll_top <= 1200:
            return [{
                "tid": "hatch-chat-attachment-presentation-video",
                "hasVideo": True,
                "hasImg": True,
                "src": "https://muse.ai/media/final-shot-1.mp4",
                "vSrc": "https://muse.ai/media/final-shot-1.mp4",
                "iSrc": "https://muse.ai/media/cover.jpg",
                "w": 1248,
                "h": 704,
            }]
        return []

    m.attachments = fake_attachments
    m._scroll_bottom = lambda: setattr(m.page, "scroll_top", m.page.scroll_height - m.page.client_height)
    m._send = lambda text: "clicked"

    orig_sleep = time.sleep
    time.sleep = lambda _s: None
    try:
        # 1. Verify review-bubble status detection recognizes multi-bubble review text.
        assert eng.MuseEngine._media_status_pending("重做方案备好了：锁死第1帧。就用现版，不改了。")
        # 2. Verify _wait_attachment sweeps upward and returns the real video instead of raising refusal.
        att = m._wait_attachment(
            baseline_src="",
            timeout=30,
            expect="video",
            base_agent_cnt=0,
            base_att_cnt=0,
            baseline_sources=set(),
            base_video_card_cnt=0,
        )
        assert att is not None, "expected upward scan to recover video card"
        assert att["vSrc"] == "https://muse.ai/media/final-shot-1.mp4", att
    finally:
        time.sleep = orig_sleep

    print("PASS: upward virtualized-list sweep recovers video buried above review bubbles")


if __name__ == "__main__":
    main()

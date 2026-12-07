"""Regression tests for Muse video card viewer extraction, download fallback, and /v1/videos/{id}/content."""
import json
import os
import tempfile
from pathlib import Path
from types import SimpleNamespace
import sys

ROOT = Path(__file__).resolve().parents[1]
if str(ROOT) not in sys.path:
    sys.path.insert(0, str(ROOT))

import engine as eng_mod


def _make_engine():
    tmp = tempfile.mkdtemp(prefix="muse-test-")
    return eng_mod.MuseEngine(SimpleNamespace(profile_dir=tmp, download_dir=tmp))


def test_cover_only_video_card_opens_viewer_and_blocks_refusal():
    """When Muse renders a cover-only video card (hasVideo=False, hasImg=True) plus review text,
    _wait_attachment must NOT fail with refusal; it must open the video viewer and return the real video."""
    e = _make_engine()
    ticks = {"n": 0, "viewer_calls": 0}
    e._scroll_bottom = lambda: None

    def fake_js(script):
        if "videoCardCnt" in script:
            ticks["n"] += 1
            return json.dumps({
                "cnt": 1,
                "txt": "复查：猫眼平视单镜已按要求生成。",
                "stop": False,
                "tail": "复查：猫眼平视单镜已按要求生成。",
                "attCardCnt": 1,
                "videoCardCnt": 1,
                "path": "/thread/123",
                "href": "https://muse.ai/thread/123",
            })
        return None

    e.page = SimpleNamespace(js=fake_js)
    e.attachments = lambda: [{
        "tid": "hatch-chat-attachment-presentation-video",
        "hasVideo": False,
        "hasImg": True,
        "src": "blob:https://muse.ai/cover-only",
        "vSrc": "",
        "iSrc": "blob:https://muse.ai/cover-only",
        "w": 720,
        "h": 1280,
    }]

    def fake_viewer(baseline):
        ticks["viewer_calls"] += 1
        return {
            "tid": "video-viewer",
            "hasVideo": True,
            "hasImg": False,
            "src": "blob:https://muse.ai/real-video",
            "vSrc": "blob:https://muse.ai/real-video",
            "iSrc": "",
            "w": 720,
            "h": 1280,
            "fromViewer": True,
        }

    e._open_video_viewer_src = fake_viewer
    e._video_card_has_download_button = lambda: False

    orig_sleep = eng_mod.time.sleep
    now = [0.0]
    orig_time = eng_mod.time.time
    eng_mod.time.sleep = lambda s: now.__setitem__(0, now[0] + s)
    eng_mod.time.time = lambda: now[0]
    try:
        att = e._wait_attachment("", 60, "video", base_agent_cnt=0, base_att_cnt=0, base_video_card_cnt=0)
    finally:
        eng_mod.time.sleep = orig_sleep
        eng_mod.time.time = orig_time

    assert att is not None, "expected viewer video attachment"
    assert att["vSrc"] == "blob:https://muse.ai/real-video", att
    assert att.get("fromViewer") is True
    assert ticks["viewer_calls"] == 1


def test_unhydrated_video_card_falls_back_to_card_download_button():
    """If clicking the video card viewer yields no <video src>, fall back to downloadOnly when Download button exists."""
    e = _make_engine()
    e._scroll_bottom = lambda: None
    e.page = SimpleNamespace(js=lambda s: json.dumps({
        "cnt": 1,
        "txt": "boss，生成好了。",
        "stop": False,
        "tail": "boss，生成好了。",
        "attCardCnt": 1,
        "videoCardCnt": 1,
        "path": "/thread/456",
        "href": "https://muse.ai/thread/456",
    }) if "videoCardCnt" in s else None)
    e.attachments = lambda: []
    e._open_video_viewer_src = lambda baseline: None
    e._video_card_has_download_button = lambda: True

    orig_sleep = eng_mod.time.sleep
    now = [0.0]
    orig_time = eng_mod.time.time
    eng_mod.time.sleep = lambda s: now.__setitem__(0, now[0] + s)
    eng_mod.time.time = lambda: now[0]
    try:
        att = e._wait_attachment("", 60, "video", base_agent_cnt=0, base_att_cnt=0, base_video_card_cnt=0)
    finally:
        eng_mod.time.sleep = orig_sleep
        eng_mod.time.time = orig_time

    assert att is not None and att.get("downloadOnly") is True, att


def test_video_content_endpoint_streams_mp4():
    """GET /v1/videos/{task_id}/content streams the generated MP4 binary."""
    os.environ.setdefault("MUSE2API_KEY", "test-key")
    import app as muse_app

    with tempfile.TemporaryDirectory() as tmp:
        orig_base = muse_app.CFG.base_dir
        orig_key = muse_app.CFG.api_key
        muse_app.CFG.base_dir = tmp
        muse_app.CFG.api_key = "test-key"
        media_dir = Path(muse_app.CFG.media_dir)
        media_dir.mkdir(parents=True, exist_ok=True)
        sample = media_dir / "clip123.mp4"
        sample.write_bytes(b"\x00\x00\x00\x18ftypmp42FAKEVIDEO")
        muse_app.store.tasks["task_content_test"] = {
            "id": "task_content_test",
            "status": "completed",
            "result": {"filename": "clip123.mp4", "url": "http://127.0.0.1:18620/v1/media/clip123.mp4"},
        }
        try:
            resp = muse_app.get_video_content("task_content_test", _=None)
            assert Path(resp.path) == sample
            assert resp.media_type == "video/mp4"
        finally:
            muse_app.store.tasks.pop("task_content_test", None)
            muse_app.CFG.base_dir = orig_base
            muse_app.CFG.api_key = orig_key


if __name__ == "__main__":
    test_cover_only_video_card_opens_viewer_and_blocks_refusal()
    test_unhydrated_video_card_falls_back_to_card_download_button()
    test_video_content_endpoint_streams_mp4()
    print("PASS: video viewer extraction, card download fallback, and /v1/videos/{id}/content")

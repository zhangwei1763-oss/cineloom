"""Offline tests for recovery, diagnostics and non-resubmission."""
import json
import sys
import tempfile
from pathlib import Path
from types import SimpleNamespace
from unittest.mock import Mock, patch
from concurrent.futures import ThreadPoolExecutor

sys.path.insert(0, str(Path(__file__).resolve().parents[1]))
import engine

with tempfile.TemporaryDirectory() as root:
    e = engine.MuseEngine(SimpleNamespace(profile_dir=root, data_dir=root, media_dir=root))
    e.ensure_page = Mock()
    e._clear_attachments = e.reset_thread = e._scroll_bottom = Mock()
    e._agent_count = lambda: 0
    e._send = Mock(return_value="clicked")
    e.attachments = lambda: []
    e.page = SimpleNamespace(js=lambda js: json.dumps({"stop": True, "cnt": 1, "path": "/thread/test"})
                             if "videoCardCnt" in js else 0)
    video = {"vSrc": "blob:movie", "hasVideo": True, "fromViewer": True}
    e._scan_thread_for_media = Mock(return_value=video)
    e._close_viewer = Mock()
    e.extract_bytes = Mock(side_effect=[ValueError(), (b"0000ftypisom", "video/mp4", "")])
    clock = [0]
    def sleep(n):
        clock[0] += n
    def progress(n):
        pass
    progress.task_id = "task_recovery"
    with patch.object(engine, "time", SimpleNamespace(time=lambda: clock[0], monotonic=lambda: clock[0], sleep=sleep)):
        result = e.generate({}, "offline", expect="video", timeout=40, on_progress=progress)
    assert result["kind"] == "video" and e.extract_bytes.call_count == 2
    assert e._scan_thread_for_media.call_count == 1 and e._send.call_count == 1

    e._wait_attachment = Mock(return_value=video)
    e.extract_bytes = Mock(return_value=(b"\x89PNG\r\n\x1a\n", "video/mp4", "fake.mp4"))
    e._download_video_card_fallback = Mock(return_value=None)
    try:
        e.generate({}, "never log this", expect="video", on_progress=progress)
        raise AssertionError("accepted a poster")
    except engine.VideoDeliveryError as exc:
        assert exc.stage == "retrieval_failed", exc
    assert e._send.call_count == 2

    def snapshot(i):
        e._video_snapshot(SimpleNamespace(task_id=f"task_{i}"), {"card": True}, "card_unresolved")
    with ThreadPoolExecutor(max_workers=4) as workers:
        list(workers.map(snapshot, range(4)))
    files = list((Path(root) / "video-diagnostics").glob("*.json"))
    assert len(files) == 5 and all("never log this" not in f.read_text() for f in files)
    assert len({json.loads(f.read_text())["task"] for f in files}) == 5
print("PASS: final scan, retry reading only, reject PNG, isolated snapshots")

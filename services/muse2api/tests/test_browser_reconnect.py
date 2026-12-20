import sys
import unittest
from pathlib import Path
from unittest.mock import MagicMock, patch

ROOT = Path(__file__).resolve().parents[1]
if str(ROOT) not in sys.path:
    sys.path.insert(0, str(ROOT))

import cdp
import engine


class _DeadWS:
    connected = False

    def send(self, _data):
        raise cdp.websocket.WebSocketConnectionClosedException("socket is already closed")

    def recv(self):
        return ""

    def close(self):
        pass


class _FakeBrowser:
    def __init__(self, connected=True, fail_first=False):
        self._connected = connected
        self._fail_first = fail_first
        self.closed = False
        self.calls = []

    def is_connected(self):
        return self._connected

    def send(self, method, params=None, timeout=None):
        self.calls.append((method, params))
        if self._fail_first:
            self._fail_first = False
            self._connected = False
            raise cdp.CDPError("CDP 连接已断开")
        if method == "Target.createBrowserContext":
            return {"result": {"browserContextId": "ctx-reconnected"}}
        if method == "Target.createTarget":
            return {"result": {"targetId": "tgt-reconnected"}}
        return {"result": {}}

    def close(self):
        self.closed = True
        self._connected = False


class _FakePage:
    def __init__(self, ws_url, timeout=180):
        self.ws_url = ws_url
        self.calls = []
        self.closed = False

    def send(self, method, params=None, timeout=None):
        self.calls.append((method, params))
        return {"result": {}}

    def close(self):
        self.closed = True


class TestBrowserReconnect(unittest.TestCase):
    def test_cdp_send_fails_fast_on_closed_ws(self):
        client = cdp.CDP.__new__(cdp.CDP)
        client.ws = _DeadWS()
        client.timeout = 10.0
        client._id = 0
        client._lock = cdp.threading.Lock()
        self.assertFalse(client.is_connected())
        with self.assertRaises(cdp.CDPError):
            client.send("Target.createBrowserContext")

    def test_open_page_reconnects_dead_browser_websocket(self):
        cfg = MagicMock()
        cfg.cdp_port = 19220
        cfg.download_dir = "/tmp/muse-test-dl"
        eng = engine.MuseEngine(cfg)
        dead_browser = _FakeBrowser(connected=False)
        fresh_browser = _FakeBrowser(connected=True)
        eng.browser = dead_browser

        with patch.object(engine, "http_json", return_value={"webSocketDebuggerUrl": "ws://127.0.0.1:19220/devtools/browser/fresh"}), \
             patch.object(engine, "CDP", side_effect=[fresh_browser, _FakePage("ws://page")]), \
             patch.object(eng, "_new_download_dir", return_value="/tmp/muse-test-dl/ctx"):
            page = eng._open_page()

        self.assertIsInstance(page, _FakePage)
        self.assertTrue(dead_browser.closed)
        self.assertIs(eng.browser, fresh_browser)
        self.assertEqual(eng.current_context_id, "ctx-reconnected")

    def test_open_page_retries_once_when_browser_drops_mid_call(self):
        cfg = MagicMock()
        cfg.cdp_port = 19220
        cfg.download_dir = "/tmp/muse-test-dl"
        eng = engine.MuseEngine(cfg)
        flaky_browser = _FakeBrowser(connected=True, fail_first=True)
        fresh_browser = _FakeBrowser(connected=True)
        eng.browser = flaky_browser

        with patch.object(engine, "http_json", return_value={"webSocketDebuggerUrl": "ws://127.0.0.1:19220/devtools/browser/fresh"}), \
             patch.object(engine, "CDP", side_effect=[fresh_browser, _FakePage("ws://page")]), \
             patch.object(eng, "_new_download_dir", return_value="/tmp/muse-test-dl/ctx"):
            page = eng._open_page()

        self.assertIsInstance(page, _FakePage)
        self.assertTrue(flaky_browser.closed)
        self.assertIs(eng.browser, fresh_browser)

    def test_start_reconnects_when_proc_alive_but_ws_closed(self):
        cfg = MagicMock()
        cfg.cdp_port = 19220
        eng = engine.MuseEngine(cfg)
        proc = MagicMock()
        proc.poll.return_value = None
        eng.proc = proc
        dead_browser = _FakeBrowser(connected=False)
        fresh_browser = _FakeBrowser(connected=True)
        eng.browser = dead_browser

        with patch.object(engine, "http_json", return_value={"webSocketDebuggerUrl": "ws://127.0.0.1:19220/devtools/browser/fresh"}), \
             patch.object(engine, "CDP", return_value=fresh_browser):
            eng.start()

        self.assertTrue(dead_browser.closed)
        self.assertIs(eng.browser, fresh_browser)

    def test_media_status_pending_matches_chengpian_phrases(self):
        self.assertTrue(engine.MuseEngine._media_status_pending(
            "成片好了：16:9 横屏、720p、24 秒，含中文对白、音效与配乐，按节拍完成。"
        ))
        self.assertTrue(engine.MuseEngine._media_status_pending("成片已完成，请查收。"))
        self.assertTrue(engine.MuseEngine._media_status_pending("这段成片已经生成好了"))
        self.assertFalse(engine.MuseEngine._media_status_pending("抱歉，无法生成成片，请修改提示词。"))
        self.assertFalse(engine.MuseEngine._media_status_pending("近7天视频生成额度已达上限"))


if __name__ == "__main__":
    unittest.main()

"""No-network regressions for a live Chrome process with a dead CDP socket."""
import json
import sys
import tempfile
from pathlib import Path
from types import SimpleNamespace
from unittest.mock import MagicMock, patch

ROOT = Path(__file__).resolve().parents[1]
sys.path.insert(0, str(ROOT))

import websocket
import cdp
import engine


def test_closed_socket_surfaces_without_spinning():
    socket = MagicMock()
    socket.gettimeout.return_value = 180
    socket.recv.return_value = ""
    with patch.object(cdp.websocket, "create_connection", return_value=socket):
        client = cdp.CDP("ws://unused", timeout=180)
        try:
            client.send("Browser.getVersion", timeout=2)
        except websocket.WebSocketConnectionClosedException:
            pass
        else:
            raise AssertionError("a closed socket must fail immediately")
    socket.recv.assert_called_once()
    assert 0 < socket.settimeout.call_args_list[0].args[0] <= 2
    assert socket.settimeout.call_args_list[-1].args == (180,)


def test_short_timeout_and_unrelated_events():
    socket = MagicMock()
    socket.gettimeout.return_value = 180
    socket.recv.side_effect = [
        json.dumps({"method": "Target.targetCreated"}),
        websocket.WebSocketTimeoutException(),
    ]
    with patch.object(cdp.websocket, "create_connection", return_value=socket):
        client = cdp.CDP("ws://unused", timeout=180)
        try:
            client.send("Browser.getVersion", timeout=2)
        except TimeoutError:
            pass
        else:
            raise AssertionError("unrelated CDP events must not satisfy the command")
    assert socket.recv.call_count == 2
    assert socket.settimeout.call_args_list[-1].args == (180,)


def test_live_browser_reconnects_without_restarting_or_losing_contexts():
    for owned in (True, False):
        with tempfile.TemporaryDirectory() as profile:
            e = engine.MuseEngine(SimpleNamespace(profile_dir=profile, cdp_port=19220))
            running = MagicMock()
            running.poll.return_value = None
            e.proc = running if owned else None
            stale, fresh = MagicMock(), MagicMock()
            stale.send.side_effect = websocket.WebSocketConnectionClosedException()
            e.browser = stale
            e._active_contexts.add("other-account")
            with patch.object(engine, "http_json", return_value={"webSocketDebuggerUrl": "ws://unused"}), \
                 patch.object(engine, "CDP", return_value=fresh), \
                 patch.object(engine.subprocess, "Popen") as spawn:
                e.start()
                e.start()
                spawn.assert_not_called()
            stale.close.assert_called_once()
            assert e.browser is fresh and fresh.send.call_count == 2
            assert e._active_contexts == {"other-account"}
            running.terminate.assert_not_called()


def test_unavailable_owned_browser_does_not_get_killed_or_replaced():
    with tempfile.TemporaryDirectory() as profile:
        e = engine.MuseEngine(SimpleNamespace(profile_dir=profile, cdp_port=19220))
        e.proc = MagicMock()
        e.proc.poll.return_value = None
        with patch.object(engine, "http_json", side_effect=TimeoutError), \
             patch.object(engine.subprocess, "Popen") as spawn:
            try:
                e.start()
            except engine.MuseGenerationError as exc:
                assert "未回退" in str(exc)
            else:
                raise AssertionError("unreachable owned CDP must fail closed")
            spawn.assert_not_called()
            e.proc.terminate.assert_not_called()


if __name__ == "__main__":
    test_closed_socket_surfaces_without_spinning()
    test_short_timeout_and_unrelated_events()
    test_live_browser_reconnects_without_restarting_or_losing_contexts()
    test_unavailable_owned_browser_does_not_get_killed_or_replaced()
    print("PASS: bounded CDP calls and in-place reconnect without losing account isolation")

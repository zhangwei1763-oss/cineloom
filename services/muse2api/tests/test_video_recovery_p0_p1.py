import sys
import unittest
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
if str(ROOT) not in sys.path:
    sys.path.insert(0, str(ROOT))

from account_pool import AccountPoolManager  # noqa: E402
from engine import MuseAuthError  # noqa: E402


class _FakeStore:
    def __init__(self, accounts):
        self.accounts = accounts

    def get_account(self, aid):
        for a in self.accounts:
            if a["id"] == aid:
                return a
        return None

    def pick_account(self, preferred_id=None, rotate=True, force_rotate=False, exclude_ids=None, record_use=True):
        exclude_ids = set(exclude_ids or ())
        for a in self.accounts:
            if a.get("enabled", True) and a.get("cookies") and a.get("ok") is not False and a["id"] not in exclude_ids:
                return a
        return None


class TestMuseP0P1(unittest.TestCase):
    def test_quarantines_auth_failed_account(self):
        store = _FakeStore([
            {"id": "bad", "enabled": True, "cookies": {"hatch_vml": "x"}, "ok": False},
            {"id": "good", "enabled": True, "cookies": {"hatch_vml": "y"}, "ok": True},
        ])
        pool = AccountPoolManager(store, per_account_limit=4)
        acc = pool.acquire(timeout=1.0)
        self.assertEqual(acc["id"], "good")
        pool.release("good")

    def test_all_auth_failed_raises_clear_auth_error(self):
        store = _FakeStore([
            {"id": "bad1", "enabled": True, "cookies": {"hatch_vml": "x"}, "ok": False},
        ])
        pool = AccountPoolManager(store, per_account_limit=4)
        with self.assertRaises(MuseAuthError) as ctx:
            pool.acquire(timeout=1.0)
        self.assertIn("已暂停调度", str(ctx.exception))

    def test_explicit_auth_failed_account_rejected(self):
        store = _FakeStore([
            {"id": "bad1", "enabled": True, "cookies": {"hatch_vml": "x"}, "ok": False},
        ])
        pool = AccountPoolManager(store, per_account_limit=4)
        with self.assertRaises(MuseAuthError):
            pool.acquire(account_id="bad1", timeout=1.0)


if __name__ == "__main__":
    unittest.main()

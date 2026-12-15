"""Bounded per-account generation leases and exclusive maintenance leases."""
import copy
import threading
import time
from collections import Counter

from engine import MuseAuthError, MuseGenerationError


class AccountPoolManager:
    def __init__(self, store_instance, per_account_limit=4):
        self.store = store_instance
        self.per_account_limit = max(1, int(per_account_limit))
        self.cond = threading.Condition()
        self._active = Counter()
        self._exclusive = set()
        self._local = threading.local()

    @property
    def busy_accounts(self):
        with self.cond:
            return set(self._active) | self._exclusive

    def snapshot(self):
        with self.cond:
            return {"per_account_limit": self.per_account_limit,
                    "active": sum(self._active.values()),
                    "active_by_account": dict(self._active),
                    "maintenance_accounts": len(self._exclusive)}

    def _owned(self):
        if not hasattr(self._local, "owned"):
            self._local.owned = Counter()
        return self._local.owned

    def reserve_exclusive(self, aid):
        with self.cond:
            if aid in self.busy_accounts:
                return False
            self._exclusive.add(aid)
            return True

    def release_exclusive(self, aid):
        with self.cond:
            self._exclusive.discard(aid)
            self.cond.notify_all()

    def acquire(self, account_id=None, preferred_id=None, rotate=True,
                force_rotate=False, timeout=60.0, record_use=True):
        deadline = None if timeout is None else time.monotonic() + timeout
        with self.cond:
            while True:
                remaining = None if deadline is None else deadline - time.monotonic()
                if remaining is not None and remaining <= 0:
                    raise MuseGenerationError("等待空闲账号槽位超时")
                full = {a for a, n in self._active.items() if n >= self.per_account_limit} | self._exclusive
                if account_id:
                    acc = self.store.get_account(account_id)
                    if not acc or not acc.get("enabled", True) or not acc.get("cookies"):
                        raise MuseAuthError("指定账号不存在、已禁用或无有效凭据")
                    if acc.get("ok") is False:
                        raise MuseAuthError("指定账号会话已失效，已暂停调度，请重新登录导入 Cookie")
                    if account_id in full:
                        acc = None
                else:
                    # Prefer idle/less loaded accounts before filling remaining slots;
                    # skip accounts quarantined by a prior auth failure (ok is False).
                    live = [
                        a for a in self.store.accounts
                        if a.get("enabled", True) and a.get("cookies") and a.get("ok") is not False and a["id"] not in full
                    ]
                    if live:
                        minimum = min(self._active[a["id"]] for a in live)
                        excluded = full | {a["id"] for a in live if self._active[a["id"]] > minimum}
                        acc = self.store.pick_account(preferred_id=preferred_id if preferred_id not in excluded else None,
                                                      rotate=rotate, force_rotate=force_rotate,
                                                      exclude_ids=excluded, record_use=record_use)
                    else:
                        acc = None
                if acc:
                    self._active[acc["id"]] += 1
                    self._owned()[acc["id"]] += 1
                    return copy.deepcopy(acc)
                enabled_with_cookies = [a for a in self.store.accounts if a.get("enabled", True) and a.get("cookies")]
                if not enabled_with_cookies:
                    raise MuseAuthError("没有可用账号，请先导入有效会话")
                if not any(a.get("ok") is not False for a in enabled_with_cookies):
                    raise MuseAuthError("所有已启用账号会话均已失效（认证失败），已暂停调度，请重新登录导入 Cookie")
                self.cond.wait(timeout=.5 if remaining is None else min(remaining, .5))

    def release(self, aid):
        if not aid:
            return
        with self.cond:
            owned = self._owned()
            # A failed retry may reach cleanup after releasing its old lease.
            # Never decrement another thread's lease for that same account.
            if owned[aid] <= 0:
                return
            owned[aid] -= 1
            self._active[aid] -= 1
            if self._active[aid] <= 0:
                del self._active[aid]
            if owned[aid] <= 0:
                del owned[aid]
            self.cond.notify_all()

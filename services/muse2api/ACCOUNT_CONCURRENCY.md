# Per-account independent generation sessions

`MUSE2API_ACCOUNT_CONCURRENCY=4` enables up to four concurrent generation/chat leases per stored account. The supported range is 1–4. The global `MUSE2API_CONCURRENCY` remains an independent upper bound; two accounts need a global limit of 8 to run four tasks each at once.

Each running task owns a separate Chromium BrowserContext, target/page, CDP connection, thread-local route and temporary download directory. Tasks do not share a conversation tab. Closing or failing one context does not close the other three. Generation holds an account lease until its context cleanup finishes. Duplicate cleanup cannot decrement another thread's lease.

Cookie renewal and synchronization are short per-account critical sections, not locks held for the duration of generation. Credential snapshots are copied; a completed old page cannot overwrite shared credentials rotated since that context started. Account maintenance, credential replacement, proxy changes and deletion remain exclusive while any context is active.

Read-only diagnostics:

- `/readyz` → `concurrency.global_limit`, `per_account_limit`, `active`.
- Authenticated `/admin/status` → `generation_concurrency` also includes active lease counts per stored account.

When the four slots are full, a fifth request queues; it does not steal an existing page or lease. Scheduling still obeys the independent queue timeout. Do not restart to change configuration while accepted tasks are queued/processing.

This is a local concurrency and isolation guarantee, not a promise that the upstream service accepts or successfully completes four simultaneous generations. Upstream account quotas, safety decisions and service capacity still apply. Do not increase beyond the upstream service's allowed use.

Offline tests:

```sh
PYTHONDONTWRITEBYTECODE=1 python -m unittest discover -s tests -p 'test_account_four.py' -v
PYTHONDONTWRITEBYTECODE=1 python tests/test_four_context_browser.py
```

The browser test uses a temporary profile and local fixture only, with four concurrent requests on the same synthetic account; it never contacts Muse or consumes generation quota.

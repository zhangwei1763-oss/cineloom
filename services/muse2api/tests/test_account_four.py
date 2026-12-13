"""Four slots on one account, independent cleanup and serialized credential sync."""
from concurrent.futures import ThreadPoolExecutor
import copy
import os
from pathlib import Path
import sys
import tempfile
import threading
import time
import unittest
from unittest.mock import patch

ROOT=Path(__file__).resolve().parents[1]
sys.path.insert(0,str(ROOT))
HOME=tempfile.TemporaryDirectory(prefix='muse-four-test-')
os.environ.update(MUSE2API_HOME=HOME.name,MUSE2API_PROFILE_ROOT=HOME.name,
                  MUSE2API_KEY='fixture-only',MUSE2API_AUTO_UPDATE='0')
import app
from store import Store

class FourSlotTest(unittest.TestCase):
    def setUp(self):
        self.store=Store(app.CFG);self.store.accounts=[];self.store.tasks={}
        self.acc=self.store.add_account({'hatch_sess':'fixture'},'fixture')
        self.aid=self.acc['id']
        self.pool=app.AccountPoolManager(self.store,per_account_limit=4)
        for p in [patch.object(app,'store',self.store),patch.object(app,'ACCOUNT_POOL',self.pool),
                  patch.object(app,'GEN_LOCK',app.ConcurrencyLock(8)),patch.object(app,'VIDEO_HEDGE',False)]:
            p.start();self.addCleanup(p.stop)

    def test_four_generations_enter_and_fifth_waits_until_one_finishes(self):
        entered=[];lock=threading.Lock();four=threading.Event();fifth=threading.Event()
        release=[threading.Event() for _ in range(5)]
        def generate(_cookies,prompt,**kw):
            index=int(prompt)
            with lock:
                entered.append(index)
                if len(entered)==4:four.set()
                if index==4:fifth.set()
            if not release[index].wait(5):raise RuntimeError('fixture deadlock')
            return {'filename':f'{index}.mp4','kind':'video','size':1}
        with patch.object(app,'_renew_and_persist',return_value=None),patch.object(app,'_sync_cookies'), \
             patch.object(app.engine,'start'),patch.object(app.engine,'close_current_page'), \
             patch.object(app.engine,'generate',side_effect=generate),ThreadPoolExecutor(max_workers=5) as ex:
            futures=[ex.submit(app._run_generation,str(i),'video',10,self.aid) for i in range(4)]
            try:
                self.assertTrue(four.wait(3));self.assertEqual(self.pool.snapshot()['active'],4)
                futures.append(ex.submit(app._run_generation,'4','video',10,self.aid))
                self.assertFalse(fifth.wait(.15));release[0].set()
                self.assertTrue(fifth.wait(3));self.assertEqual(self.pool.snapshot()['active'],4)
            finally:
                for event in release:event.set()
            for future in futures:self.assertEqual(future.result(timeout=3)[1],self.aid)
        self.assertFalse(self.pool.busy_accounts);self.assertFalse(app.GEN_LOCK.locked())

    def test_two_accounts_run_four_each_and_expose_actual_counts(self):
        other=self.store.add_account({'hatch_sess':'fixture-2'},'second')['id']
        ready=threading.Barrier(9,timeout=4);finish=threading.Event()
        def generate(*args,**kwargs):
            ready.wait()
            if not finish.wait(5):raise RuntimeError('fixture deadlock')
            return {'filename':'fixture.mp4'}
        with patch.object(app,'_renew_and_persist',return_value=None),patch.object(app,'_sync_cookies'), \
             patch.object(app.engine,'start'),patch.object(app.engine,'close_current_page'), \
             patch.object(app.engine,'generate',side_effect=generate),ThreadPoolExecutor(max_workers=8) as ex:
            fs=[ex.submit(app._run_generation,str(i),'video',10) for i in range(8)]
            try:
                ready.wait();self.assertEqual(self.pool.snapshot()['active_by_account'],{self.aid:4,other:4})
                self.assertEqual(app.readyz()['concurrency'],{'global_limit':8,'per_account_limit':4,'active':8})
                self.assertEqual(app.admin_status()['generation_concurrency']['active'],8)
            finally:finish.set()
            for f in fs:f.result(timeout=3)
        self.assertFalse(self.pool.busy_accounts)

    def test_release_is_owned_and_cannot_steal_other_contexts(self):
        ready=threading.Event();stop=threading.Event()
        def other():
            self.pool.acquire(account_id=self.aid);ready.set();stop.wait(3);self.pool.release(self.aid)
        t=threading.Thread(target=other);t.start()
        try:
            self.assertTrue(ready.wait(2));self.pool.acquire(account_id=self.aid)
            self.pool.release(self.aid);self.pool.release(self.aid)
            self.assertEqual(self.pool.snapshot()['active_by_account'],{self.aid:1})
            self.assertFalse(self.pool.reserve_exclusive(self.aid))
        finally:stop.set();t.join(3)
        self.assertFalse(self.pool.busy_accounts)

    def test_maintenance_and_proxy_cookie_delete_edits_are_exclusive(self):
        self.pool.acquire(account_id=self.aid)
        try:
            for fn in [lambda:app._account_operation(self.aid).__enter__(),
                       lambda:app.patch_account(self.aid,app.AccountPatch(proxy=None)),
                       lambda:app.update_cookies(self.aid,{'cookies':{'hatch_sess':'new'}}),
                       lambda:app.del_account(self.aid)]:
                with self.assertRaises(app.HTTPException) as caught:fn()
                self.assertEqual(caught.exception.status_code,409)
        finally:self.pool.release(self.aid)
        with app._account_operation(self.aid):
            with self.assertRaises(app.MuseGenerationError):self.pool.acquire(account_id=self.aid,timeout=.05)
        self.assertFalse(self.pool.busy_accounts)

    def test_lease_copies_credentials_and_routes(self):
        self.acc['proxy']={'server':'http://fixture.invalid:80'}
        leased=self.pool.acquire(account_id=self.aid)
        try:
            leased['cookies']['hatch_sess']='changed';leased['proxy']['server']='changed'
            self.assertEqual(self.acc['cookies']['hatch_sess'],'fixture')
            self.assertEqual(self.acc['proxy']['server'],'http://fixture.invalid:80')
        finally:self.pool.release(self.aid)

    def test_four_simultaneous_renewals_are_single_flight(self):
        calls=[]
        def renew(cookies,expires,**kw):
            calls.append(1);time.sleep(.04)
            return {'cookies':{'hatch_sess':'rotated'},'ok':True,'vm_state':'RUNNING'}
        with patch.object(app.engine,'renew_session_http',side_effect=renew),ThreadPoolExecutor(max_workers=4) as ex:
            results=list(ex.map(lambda _:app._renew_and_persist(self.aid),range(4)))
        self.assertEqual(len(calls),1)
        self.assertTrue(all(r['cookies']['hatch_sess']=='rotated' for r in results))
        results[0]['cookies']['hatch_sess']='private-change'
        self.assertEqual(self.acc['cookies']['hatch_sess'],'rotated')

    def test_completed_stale_page_cannot_restore_old_credentials(self):
        app.engine._ensure_local().cookie_baseline={'hatch_sess':'fixture'}
        self.addCleanup(lambda:app.engine._ensure_local().__dict__.pop('cookie_baseline',None))
        self.acc['cookies']['hatch_sess']='newer'
        with patch.object(app.engine,'read_cookies',return_value={
            'hatch_sess':{'value':'fixture','expires':-1},'test_cookie':{'value':'ok','expires':-1}}):
            app._sync_cookies(self.aid)
        self.assertEqual(self.acc['cookies']['hatch_sess'],'newer')
        self.assertEqual(self.acc['cookies']['test_cookie'],'ok')

    def test_generation_cleanup_error_releases_only_its_lease(self):
        with patch.object(app,'_renew_and_persist',return_value=None),patch.object(app,'_sync_cookies'), \
             patch.object(app.engine,'start'),patch.object(app.engine,'generate',return_value={'filename':'x'}), \
             patch.object(app.engine,'close_current_page',side_effect=RuntimeError('cleanup')):
            with self.assertRaises(RuntimeError):app._run_generation('x','video',2,self.aid)
        self.assertFalse(self.pool.busy_accounts);self.assertFalse(app.GEN_LOCK.locked())
        self.assertFalse(hasattr(app.engine._ensure_local(),'proxy_snapshot'))

if __name__=='__main__':unittest.main()

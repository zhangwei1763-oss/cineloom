"""Actual Chrome: four same-account tasks with isolated storage/pages/downloads."""
from concurrent.futures import ThreadPoolExecutor
from http.server import BaseHTTPRequestHandler,ThreadingHTTPServer
import json,os,socket,sys,tempfile,threading,time
from pathlib import Path
from unittest.mock import patch
ROOT=Path(__file__).resolve().parents[1];sys.path.insert(0,str(ROOT))
HOME=tempfile.TemporaryDirectory(prefix='muse-four-browser-')
os.environ.update(MUSE2API_HOME=HOME.name,MUSE2API_PROFILE_ROOT=HOME.name,
                  MUSE2API_KEY='fixture',MUSE2API_AUTO_UPDATE='0')
import app
from config import Config
from engine import MuseEngine
from store import Store
class Handler(BaseHTTPRequestHandler):
 def do_GET(self):
  body=b'<html><body>local session isolation fixture</body></html>'
  self.send_response(200);self.send_header('Content-Length',str(len(body)));self.end_headers();self.wfile.write(body)
 def log_message(self,*args):pass

def main():
 with socket.socket() as sock:
  sock.bind(('127.0.0.1',0));cdp_port=sock.getsockname()[1]
 http=ThreadingHTTPServer(('127.0.0.1',0),Handler);threading.Thread(target=http.serve_forever,daemon=True).start()
 cfg=Config(base_dir=HOME.name,profile_root=HOME.name,cdp_port=cdp_port)
 eng=MuseEngine(cfg);store=Store(cfg);store.accounts=[];store.tasks={}
 aid=store.add_account({'hatch_sess':'same-synthetic-account'})['id']
 pool=app.AccountPoolManager(store,per_account_limit=4)
 ready=threading.Barrier(5,timeout=30);close_first=threading.Event();first_closed=threading.Event();finish=threading.Event();checked=threading.Event()
 opening=threading.Barrier(4,timeout=20)
 seen={};verified=set();lock=threading.Lock();url=f'http://127.0.0.1:{http.server_port}/'
 original_open=eng._open_page
 def open_fixture(proxy=None):
  page=original_open(proxy);send=page.send
  def local_send(method,params=None,timeout=None):
   if method=='Page.navigate':params={**params,'url':url}
   return send(method,params,timeout)
  page.send=local_send
  # This would deadlock if account renewal guards serialized page creation.
  opening.wait()
  return page
 def generate(cookies,prompt,**kwargs):
  slot=int(prompt);page=eng.ensure_page(cookies,account_id=aid)
  page.send('Network.setCookie',{'url':url,'name':'task_slot','value':str(slot)})
  page.send('Page.navigate',{'url':url})
  until=time.monotonic()+10
  while time.monotonic()<until:
   if page.js('document.readyState')=='complete':break
   time.sleep(.05)
  page.js(f'localStorage.setItem("task_slot",{json.dumps(str(slot))}); true')
  directory=eng.download_dir;Path(directory,'marker').write_text(str(slot))
  with lock:seen[slot]=(eng.current_context_id,directory)
  ready.wait()
  if slot==0:
   assert close_first.wait(15)
   page.send('Network.clearBrowserCookies')
   eng.close_current_page();assert not Path(directory).exists();first_closed.set()
  else:
   assert first_closed.wait(15)
   assert page.js('document.cookie')=='task_slot='+str(slot)
   assert page.js('localStorage.getItem("task_slot")')==str(slot)
   assert Path(directory,'marker').read_text()==str(slot)
   with lock:
    verified.add(slot)
    if len(verified)==3:checked.set()
   assert finish.wait(15)
  return {'filename':f'fixture-{slot}.mp4','size':1,'kind':'video'}
 clean_proxy={k:'' for k in ['HTTP_PROXY','HTTPS_PROXY','ALL_PROXY','http_proxy','https_proxy','all_proxy']}
 try:
  with patch.dict(os.environ,clean_proxy),patch.object(app,'engine',eng),patch.object(app,'store',store), \
       patch.object(app,'ACCOUNT_POOL',pool),patch.object(app,'GEN_LOCK',app.ConcurrencyLock(8)), \
       patch.object(app,'VIDEO_HEDGE',False),patch.object(app,'_renew_and_persist',return_value=None), \
       patch.object(app,'_sync_cookies'),patch.object(eng,'generate',side_effect=generate), \
       patch.object(eng,'_open_page',side_effect=open_fixture),patch.object(eng,'_wait_ws_ready',return_value=True), \
       patch.object(eng,'renew_session_http',return_value={'cookies':{'hatch_sess':'same-synthetic-account'}}), \
       ThreadPoolExecutor(max_workers=4) as ex:
   futures=[ex.submit(app._run_generation,str(i),'video',60,aid) for i in range(4)]
   try:
    ready.wait();assert pool.snapshot()['active']==4
    assert len(eng._active_contexts)==4 and len(eng._download_dirs)==4
    assert len({x[0] for x in seen.values()})==4 and len({x[1] for x in seen.values()})==4
    close_first.set();assert checked.wait(10)
    assert len(eng._active_contexts)==3 and len(eng._download_dirs)==3
   finally:close_first.set();finish.set()
   for f in futures:assert f.result(timeout=20)[1]==aid
   assert not pool.busy_accounts and not eng._active_contexts and not eng._download_dirs
  print(json.dumps({'ok':True,'sameAccount':True,'simultaneousContexts':4,'distinctDownloadDirectories':4,
                    'survivingContextsAfterClosingOne':3,'crossContextStorageLeak':False,'resourceLeaks':False,
                    'museGenerationRequests':0}),flush=True)
 finally:
  eng.stop();http.shutdown();http.server_close();HOME.cleanup()
if __name__=='__main__':main()

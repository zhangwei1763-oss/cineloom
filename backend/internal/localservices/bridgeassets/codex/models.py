import json, subprocess, shutil, os
from pathlib import Path
CODEX=os.environ.get("BEEFTV_CODEX_BIN") or shutil.which("codex")
def models():
    lines=[{"id":1,"method":"initialize","params":{"clientInfo":{"name":"beeftv-local","version":"1"},"capabilities":{"experimentalApi":True}}},{"method":"initialized","params":{}},{"id":2,"method":"model/list","params":{"limit":100}}]
    p=subprocess.Popen([CODEX,"app-server","--stdio"],stdin=subprocess.PIPE,stdout=subprocess.PIPE,stderr=subprocess.DEVNULL,text=True)
    import threading
    timer=threading.Timer(25,p.kill);timer.start()
    try:
        def send(m):p.stdin.write(json.dumps(m)+'\n');p.stdin.flush()
        def recv(i):
            for line in p.stdout:
                m=json.loads(line)
                if m.get("id")==i:return m["result"]
            raise RuntimeError("Codex model/list unavailable")
        send(lines[0]);recv(1);send(lines[1]);send(lines[2]);d=recv(2);result=[]
        while True:
            result.extend(d['data'])
            if not d.get('nextCursor'):break
            lines[2]['params']['cursor']=d['nextCursor'];send(lines[2]);d=recv(2)
        return {m['model']:m.get('displayName') or m['model'] for m in result if not m.get('hidden')}
    finally:
        timer.cancel();p.kill();p.wait()
if __name__=='__main__':print(json.dumps(models(),ensure_ascii=False))

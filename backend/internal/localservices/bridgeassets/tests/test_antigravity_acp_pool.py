"""Real pipe/process fixtures for persistent ACP; never calls a model."""
import json
import os
from pathlib import Path
import signal
import sys
import tempfile
import threading
import time
import unittest
from unittest.mock import patch

sys.path.insert(0, str(Path(__file__).resolve().parents[1] / 'antigravity'))
import acp_pool
from visual_review import VisualError
import server

FAKE = r'''#!/usr/bin/env python3
import json, os, sys, time
pid = os.getpid()
sessions = {}
serial = 0
model = None
def emit(msg):
    print(json.dumps(dict(jsonrpc='2.0', **msg)), flush=True)
def update(sid, kind, text):
    emit({'method':'session/update','params':{'sessionId':sid,'update':{
        'sessionUpdate':kind,'content':{'type':'text','text':text}}}})
for raw in sys.stdin:
    msg = json.loads(raw)
    method, p = msg.get('method'), msg.get('params', {})
    if not method: continue
    with open(os.environ['FAKE_LOG'], 'a') as f:
        f.write(json.dumps({'pid':pid,'method':method,'session':p.get('sessionId')})+'\n')
    if method == 'initialize':
        result = {'agentCapabilities':{'promptCapabilities':{'image':True}}}
    elif method == 'session/new':
        serial += 1
        sid = f'{pid}-{serial}'
        sessions[sid] = []
        result = {'sessionId':sid,'models':{'availableModels':[
            {'modelId':'model-a'}, {'modelId':'model-b'}]}}
    elif method == 'session/set_model':
        model = p['modelId']; result = {}
    elif method == 'session/set_mode':
        assert p['modeId'] == 'plan'; result = {}
    elif method == 'session/prompt':
        sid = p['sessionId']
        token = p['prompt'][0]['text']
        sessions[sid].append(token)
        if token == 'crash': sys.exit(1)
        if token == 'hang': time.sleep(60)
        if token == 'tool':
            emit({'method':'session/update','params':{'sessionId':sid,'update':{
                'sessionUpdate':'tool_call','toolCallId':'forbidden','kind':'read'}}})
        if token == 'permission':
            emit({'id':900,'method':'session/request_permission','params':{'sessionId':sid,'toolCall':{}}})
        if token == 'quota':
            emit({'id':msg['id'],'error':{'code':429,'message':'quota'}}); continue
        if token == 'flood':
            while True:
                update('old-session', 'agent_thought_chunk', 'noise'); time.sleep(.001)
        # Late events from previous sessions must never leak into current output.
        update('old-session', 'agent_message_chunk', 'LEAKED_ANSWER')
        update('old-session', 'agent_thought_chunk', 'LEAKED_THOUGHT')
        update(sid, 'agent_thought_chunk', 'working')
        answer = {'text':'ok','calls':[], 'pid':pid,'session':sid,
                  'seen':len(sessions[sid]),'model':model,
                  'images':sum(part['type']=='image' for part in p['prompt'])}
        update(sid, 'agent_message_chunk', json.dumps(answer))
        result = {'stopReason':'end_turn'}
    else: result = {}
    emit({'id':msg['id'], 'result':result})
'''


class PoolTest(unittest.TestCase):
    def setUp(self):
        self.temp = tempfile.TemporaryDirectory()
        self.addCleanup(self.temp.cleanup)
        self.root = Path(self.temp.name)
        self.log = self.root / 'events'
        self.cli = self.root / 'agy'
        self.cli.write_text(FAKE)
        self.cli.chmod(0o700)
        self.env = {**os.environ, 'HOME': str(self.root), 'FAKE_LOG': str(self.log)}
        self.pool = acp_pool.Pool()
        self.addCleanup(self.pool.close)

    def run_pool(self, token='ok', model='model-a', timeout=3, **kw):
        parts = [{'type':'text','text':token}]
        return self.pool.run(str(self.cli), model, parts, self.env, 'tools: []', {},
                             deadline=time.monotonic()+timeout, **kw)

    def events(self):
        return [json.loads(s) for s in self.log.read_text().splitlines()] if self.log.exists() else []

    def wait_prompt(self):
        deadline = time.monotonic()+3
        while time.monotonic()<deadline:
            if any(e['method']=='session/prompt' for e in self.events()): return
            time.sleep(.01)
        self.fail('fixture never received prompt')

    def test_reuses_pid_but_new_session_and_clean_output(self):
        progress = []
        a, reused_a = self.run_pool('first', progress=progress.append)
        b, reused_b = self.run_pool('second', progress=progress.append)
        a, b = json.loads(a), json.loads(b)
        self.assertFalse(reused_a)
        self.assertTrue(reused_b)
        self.assertEqual(a['pid'], b['pid'])
        self.assertNotEqual(a['session'], b['session'])
        self.assertEqual((a['seen'], b['seen']), (1, 1))
        self.assertEqual(progress, ['working', 'working'])
        self.assertEqual(sum(e['method']=='initialize' for e in self.events()), 1)
        self.assertEqual(sum(e['method']=='session/new' for e in self.events()), 2)
        self.assertEqual(self.pool.workers[0].rpc.answer, [])
        self.assertIsNone(self.pool.workers[0].rpc.on_progress)

    def test_model_isolation_and_bounded_eviction(self):
        self.pool.limit = 1
        a = json.loads(self.run_pool()[0])
        b, reused = self.run_pool(model='model-b')
        b = json.loads(b)
        self.assertFalse(reused)
        self.assertEqual(b['model'], 'model-b')
        self.assertNotEqual(a['pid'], b['pid'])
        self.assertEqual(len(self.pool.workers), 1)

    def test_fail_closed_and_no_transport_replay(self):
        for token, code in [('tool','acp_tool_requested'), ('permission','acp_tool_requested'),
                            ('quota','antigravity_quota'), ('crash','acp_unavailable')]:
            with self.subTest(token=token):
                before = len([e for e in self.events() if e['method']=='session/prompt'])
                with self.assertRaises(VisualError) as err:
                    self.run_pool(token)
                self.assertEqual(err.exception.code, code)
                self.assertEqual(self.pool.workers, [])
                self.assertEqual(len([e for e in self.events() if e['method']=='session/prompt']), before+1)
        self.assertFalse(self.run_pool()[1])

    def test_timeout_including_flood_retires_worker(self):
        for token in ('hang', 'flood'):
            start = time.monotonic()
            with self.assertRaises(VisualError) as err:
                self.run_pool(token, timeout=.7)
            self.assertEqual(err.exception.code, 'acp_timeout')
            self.assertLess(time.monotonic()-start, 2)
            self.assertEqual(self.pool.workers, [])

    def test_cancel_busy_and_shutdown(self):
        errors = []
        cancel = threading.Event()
        def work():
            try: self.run_pool('hang', cancelled=cancel)
            except VisualError as e: errors.append(e.code)
        task = threading.Thread(target=work)
        task.start(); self.wait_prompt()
        self.pool.limit = 1
        with self.assertRaises(VisualError) as err:
            self.run_pool()
        self.assertEqual(err.exception.code, 'acp_busy')
        cancel.set(); task.join(2)
        self.assertFalse(task.is_alive())
        self.assertEqual(errors, ['acp_cancelled'])
        self.assertEqual(self.pool.workers, [])
        # Shutdown must also kill busy subprocesses, not orphan them.
        self.log.unlink(); cancel.clear(); errors.clear()
        task = threading.Thread(target=work)
        task.start(); self.wait_prompt()
        self.pool.close(); task.join(2)
        self.assertFalse(task.is_alive())
        self.assertEqual(errors, ['acp_unavailable'])
        self.assertEqual(self.pool.workers, [])

    def test_concurrent_requests_use_exclusive_workers(self):
        cancel, errors = threading.Event(), []
        def work():
            try: self.run_pool('hang', cancelled=cancel)
            except VisualError as e: errors.append(e.code)
        task = threading.Thread(target=work)
        task.start(); self.wait_prompt()
        try:
            busy = self.pool.workers[0]
            answer, reused = self.run_pool('parallel')
            self.assertFalse(reused)
            self.assertNotEqual(json.loads(answer)['pid'], busy.p.pid)
            self.assertEqual(len(self.pool.workers), 2)
            self.assertTrue(busy.busy)
            self.assertTrue(self.run_pool('reuse-free-worker')[1])
        finally:
            cancel.set(); task.join(2)
        self.assertFalse(task.is_alive())
        self.assertEqual(errors, ['acp_cancelled'])

    def test_retire_idle_max_turn_and_dead_workers(self):
        self.run_pool()
        self.pool.workers[0].used -= 121
        self.assertFalse(self.run_pool()[1])
        self.pool.workers[0].born -= 601
        self.assertFalse(self.run_pool()[1])
        self.pool.max_turns = 1
        self.run_pool()
        self.assertEqual(self.pool.workers, [])
        self.pool.max_turns = 32
        self.run_pool()
        worker = self.pool.workers[0]
        worker.p.kill(); worker.p.wait()
        self.assertFalse(self.run_pool()[1])

    def test_nonreading_stdin_does_not_block_deadline(self):
        self.cli.write_text('#!/usr/bin/env python3\nimport time\ntime.sleep(60)\n')
        from visual_review import ACP
        import subprocess
        p = subprocess.Popen([str(self.cli)], stdin=subprocess.PIPE, stdout=subprocess.PIPE,
                             env=self.env, start_new_session=True)
        rpc = ACP(p, time.monotonic()+.3)
        try:
            start = time.monotonic()
            with self.assertRaises(VisualError) as err:
                rpc.request('large', {'text':'x'*1024**2})
            self.assertEqual(err.exception.code, 'acp_timeout')
            self.assertLess(time.monotonic()-start, 1)
        finally:
            os.killpg(p.pid, signal.SIGKILL); p.wait()
            rpc.selector.close(); p.stdin.close(); p.stdout.close()

    def test_acp_prompt_contract_uses_native_object_arguments(self):
        with patch.object(acp_pool.pool, 'run', return_value=('{"text":"ok","calls":[]}', False)) as run:
            server.run_pooled_agent('model-a', '{"messages":[]}', [])
        instruction = run.call_args.args[2][0]['text'].split('\nTRANSCRIPT\n', 1)[0]
        example, _ = json.JSONDecoder().raw_decode(instruction.split('Example: ', 1)[1])
        self.assertIsInstance(example['calls'][0]['arguments'], dict)
        self.assertNotIn('arguments encoded as a string', instruction)

    def test_default_server_text_and_image_routes_use_same_pool(self):
        with patch.dict(os.environ, {'CINELOOM_AGY_PERSISTENT':'1'}), \
             patch.object(server, 'AGY', str(self.cli)), \
             patch.object(server, 'cli_env', return_value=self.env), \
             patch.object(acp_pool, 'pool', self.pool):
            a = json.loads(server.run_cli('model-a', 'first')[0])
            b = json.loads(server.run_visual_agent('model-a', 'second', [('image/png',b'x')])[0])
        self.assertEqual(a['pid'], b['pid'])
        self.assertEqual(b['images'], 1)
        self.assertEqual(a['images'], 0)
        self.assertNotEqual(a['session'], b['session'])
        with patch.dict(os.environ, {}, clear=True):
            self.assertTrue(server.persistent_enabled())


if __name__ == '__main__':
    unittest.main()

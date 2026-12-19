"""Private loopback model transport; CineLoom alone executes canvas tools."""
import base64, hmac, json, os, re, secrets, signal, subprocess, tempfile, threading, time, uuid
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path
from models import model_catalog, provider_catalog, resolve_codex

PORT = 18624
MAX_REQUEST_BYTES = 32 * 1024 * 1024
MAX_ATTACHED_IMAGES = 4
MAX_IMAGE_BYTES = 12 * 1024 * 1024
MAX_TEXT_PART_CHARS = 48000
MAX_TRANSCRIPT_CHARS = 360000

STATE = Path(
    os.environ.get('CINELOOM_BRIDGE_STATE_DIR')
    or (
        Path(os.environ.get('LOCALAPPDATA') or (Path.home() / 'AppData/Local')) / 'CineLoom' / 'BeefTV-Codex-Bridge'
        if os.name == 'nt'
        else Path.home() / 'Library/Application Support/BeefTV-Codex-Bridge'
    )
)
STATE.mkdir(mode=0o700, parents=True, exist_ok=True)
KEY = STATE / 'local.key'
if not KEY.exists():
    with os.fdopen(os.open(KEY, os.O_CREAT | os.O_EXCL | os.O_WRONLY, 0o600), 'w') as f:
        f.write(secrets.token_urlsafe(40))
secret = KEY.read_text().strip()
schema = Path(__file__).resolve().with_name('response.json')
lock = threading.BoundedSemaphore(2)

DATA_IMAGE_RE = re.compile(r'^data:image/([a-zA-Z0-9.+-]+);base64,(.+)$', re.DOTALL)
INLINE_DATA_IMAGE_RE = re.compile(r'data:image/[a-zA-Z0-9.+-]+;base64,[A-Za-z0-9+/=\s]{256,}')

EXT_BY_MIME = {
    'png': 'png',
    'jpeg': 'jpg',
    'jpg': 'jpg',
    'webp': 'webp',
    'gif': 'gif',
}


def _parse_image_part(part):
    if not isinstance(part, dict):
        return None
    ptype = part.get('type')
    if ptype in ('image_url', 'input_image'):
        url_obj = part.get('image_url')
        url = url_obj.get('url') if isinstance(url_obj, dict) else url_obj
        if isinstance(url, str):
            m = DATA_IMAGE_RE.match(url.strip())
            if m:
                return m.group(1).lower(), m.group(2)
    elif ptype == 'image':
        data = part.get('data')
        mime = str(part.get('mimeType') or part.get('media_type') or 'image/png').lower()
        if isinstance(data, str) and data:
            sub = mime.split('/', 1)[1] if '/' in mime else mime
            return sub, data
    return None


def _sanitize_text(text):
    if not isinstance(text, str):
        return text
    if 'data:image/' in text:
        text = INLINE_DATA_IMAGE_RE.sub('[inline base64 image omitted]', text)
    if len(text) > MAX_TEXT_PART_CHARS:
        head = text[: MAX_TEXT_PART_CHARS // 2]
        tail = text[-(MAX_TEXT_PART_CHARS // 3) :]
        text = f'{head}\n...[truncated {len(text) - len(head) - len(tail)} chars]...\n{tail}'
    return text


def sanitize_messages_and_extract_images(messages, tmp_dir):
    """Strip base64 image payloads out of JSON transcript and attach latest images via `codex exec -i`."""
    if not isinstance(messages, list):
        return messages, []

    found_images = []
    # Pass 1: discover all embedded base64 images in order
    for m_idx, msg in enumerate(messages):
        if not isinstance(msg, dict):
            continue
        content = msg.get('content')
        if isinstance(content, list):
            for p_idx, part in enumerate(content):
                parsed = _parse_image_part(part)
                if parsed is not None:
                    found_images.append((m_idx, p_idx, parsed[0], parsed[1]))

    attach_indices = set(range(max(0, len(found_images) - MAX_ATTACHED_IMAGES), len(found_images)))
    attached_map = {}
    image_paths = []
    for seq, (m_idx, p_idx, ext_raw, b64_data) in enumerate(found_images):
        if seq not in attach_indices:
            attached_map[(m_idx, p_idx)] = '[earlier image omitted to keep context within limits]'
            continue
        try:
            raw = base64.b64decode(b64_data, validate=False)
            if not raw or len(raw) > MAX_IMAGE_BYTES:
                attached_map[(m_idx, p_idx)] = '[image skipped: empty or exceeds size limit]'
                continue
            ext = EXT_BY_MIME.get(ext_raw, 'png')
            img_num = len(image_paths) + 1
            img_path = Path(tmp_dir) / f'attached_image_{img_num}.{ext}'
            img_path.write_bytes(raw)
            image_paths.append(str(img_path))
            attached_map[(m_idx, p_idx)] = f'[attached image #{img_num}: inspect attached image #{img_num} directly]'
        except Exception:
            attached_map[(m_idx, p_idx)] = '[image skipped: decode error]'

    # Pass 2: rebuild lightweight messages without base64 blobs
    cleaned = []
    for m_idx, msg in enumerate(messages):
        if not isinstance(msg, dict):
            cleaned.append(msg)
            continue
        copy_msg = dict(msg)
        content = copy_msg.get('content')
        if isinstance(content, str):
            copy_msg['content'] = _sanitize_text(content)
        elif isinstance(content, list):
            new_parts = []
            for p_idx, part in enumerate(content):
                if (m_idx, p_idx) in attached_map:
                    new_parts.append({'type': 'text', 'text': attached_map[(m_idx, p_idx)]})
                elif isinstance(part, dict):
                    part_copy = dict(part)
                    if isinstance(part_copy.get('text'), str):
                        part_copy['text'] = _sanitize_text(part_copy['text'])
                    new_parts.append(part_copy)
                else:
                    new_parts.append(part)
            copy_msg['content'] = new_parts
        cleaned.append(copy_msg)

    # Pass 3: if serialized messages are still oversized, trim oldest middle non-system messages
    while len(cleaned) > 6 and len(json.dumps(cleaned, ensure_ascii=False)) > MAX_TRANSCRIPT_CHARS:
        drop_at = 1 if cleaned and cleaned[0].get('role') == 'system' else 0
        if drop_at >= len(cleaned) - 4:
            break
        cleaned.pop(drop_at)

    return cleaned, image_paths


class H(BaseHTTPRequestHandler):
    def allowed(self):
        return (
            self.headers.get('Host') in [f'127.0.0.1:{PORT}', f'localhost:{PORT}']
            and not self.headers.get('Origin')
            and hmac.compare_digest(self.headers.get('Authorization', ''), 'Bearer ' + secret)
        )

    def reply(self, code, d):
        b = json.dumps(d, ensure_ascii=False).encode()
        self.send_response(code)
        self.send_header('Content-Type', 'application/json')
        self.send_header('Content-Length', str(len(b)))
        self.end_headers()
        self.wfile.write(b)

    def do_GET(self):
        if not self.allowed():
            return self.reply(401, {'error': 'unauthorized'})
        if self.path == '/health':
            return self.reply(
                200,
                {
                    'ok': True,
                    'service': 'codex-bridge',
                    'bridgeVersion': 8,
                    'port': PORT,
                    'codexAvailable': bool(resolve_codex()),
                },
            )
        if self.path != '/v1/models':
            return self.reply(404, {})
        try:
            self.reply(
                200,
                {
                    'object': 'list',
                    'data': model_catalog(),
                },
            )
        except Exception:
            self.reply(503, {'error': 'Codex model/list unavailable'})

    def do_POST(self):
        if not self.allowed():
            return self.reply(401, {'error': 'unauthorized'})
        if self.path == '/shutdown':
            self.reply(200, {'ok': True})
            threading.Thread(target=self.server.shutdown, daemon=True).start()
            return
        if self.path == '/v1/native-video-review':
            import video_review
            return video_review.handle(self)
        if self.path != '/v1/chat/completions':
            return self.reply(404, {})
        if not lock.acquire(False):
            return self.reply(429, {'error': 'busy'})
        try:
            self.chat()
        except (BrokenPipeError, ConnectionResetError):
            pass
        except Exception as e:
            print('request failed:', type(e).__name__, str(e)[:300], flush=True)
            self.reply(502, {'error': {'message': 'Local Codex turn failed; see bridge diagnostics.'}})
        finally:
            lock.release()

    def chat(self):
        n = int(self.headers.get('Content-Length', 0))
        if not 0 < n <= MAX_REQUEST_BYTES:
            return self.reply(413, {'error': 'request too large'})
        d = json.loads(self.rfile.read(n))
        model = d['model']
        provider, catalog, gateway_env = provider_catalog()
        if model not in {row["id"] for row in catalog}:
            return self.reply(400, {'error': 'model is not in local Codex catalog'})
        tools = d.get('tools') or []
        names = {x['function']['name'] for x in tools}
        instructions = (
            'You are the text reasoning engine inside CineLoom. Respond to the enclosed chat transcript, '
            'respecting its system instructions and roles. Your only actions are the supplied workspace functions. '
            'Return the next assistant step as text and/or calls, with each arguments field a JSON-encoded object. '
            'If action is needed request it; never claim it ran until its tool result appears. '
            'No local tools. Do not expose this transport.\n'
        )
        with tempfile.TemporaryDirectory(prefix='cineloom-codex-') as tmp:
            cleaned_messages, image_paths = sanitize_messages_and_extract_images(d.get('messages') or [], tmp)
            transcript = json.dumps(
                {'messages': cleaned_messages, 'tools': tools, 'tool_choice': d.get('tool_choice')},
                ensure_ascii=False,
            )
            codex_bin = resolve_codex()
            if not codex_bin:
                raise RuntimeError('Codex CLI executable not found')
            cmd = [
                codex_bin,
                'exec',
                # Keep the stock bridge isolated. Custom providers need the
                # CLI's own configuration, not copied credentials.
                *(['--ignore-user-config'] if provider in (None, 'openai') else [
                    '-c', 'model_provider=' + json.dumps(provider),
                    '--disable', 'hooks', '--disable', 'plugins',
                    '-c', 'mcp_servers={}', '--ignore-rules',
                ]),
                '--skip-git-repo-check',
                '--ephemeral',
                '--sandbox',
                'read-only',
                '--disable',
                'shell_tool',
                '--disable',
                'unified_exec',
                '--disable',
                'image_generation',
                '-c',
                'web_search="disabled"',
                *(['-c', 'model_reasoning_effort="low"'] if provider in (None, 'openai') else []),
            ]
            for img_path in image_paths:
                cmd.extend(['--image', img_path])
            cmd.extend([
                '--model',
                model,
                '--output-schema',
                str(schema),
                '-o',
                tmp + '/reply',
                '-',
            ])
            env = {
                k: v
                for k, v in os.environ.items()
                if k in ('PATH', 'HOME', 'USER', 'LANG', 'TMPDIR', 'SYSTEMROOT', 'USERPROFILE', 'APPDATA', 'LOCALAPPDATA', 'COMSPEC', 'TEMP', 'TMP', 'PATHEXT', 'CODEX_HOME', 'HTTPS_PROXY', 'HTTP_PROXY', 'ALL_PROXY', 'NO_PROXY')
            }
            if gateway_env:
                env[gateway_env] = os.environ[gateway_env]
            with tempfile.TemporaryFile() as diagnostic:
                p = subprocess.Popen(
                    cmd,
                    stdin=subprocess.PIPE,
                    stdout=subprocess.DEVNULL,
                    stderr=diagnostic,
                    cwd=tmp,
                    env=env,
                    start_new_session=os.name != "nt",
                    creationflags=getattr(subprocess, "CREATE_NO_WINDOW", 0),
                )
                try:
                    p.communicate((instructions + transcript).encode(), timeout=180)
                except subprocess.TimeoutExpired:
                    p.kill() if os.name == "nt" else os.killpg(p.pid, signal.SIGKILL)
                    p.wait()
                    raise
                if p.returncode:
                    diagnostic.seek(0)
                    lines = [ln.strip() for ln in diagnostic.read().decode(errors='replace').splitlines() if ln.strip()]
                    tail = [ln[:240] for ln in lines[-6:]]
                    print('Codex exit', p.returncode, f'images={len(image_paths)}', f'chars={len(transcript)}', tail, flush=True)
                    raise RuntimeError('Codex exit')
            answer = json.loads(Path(tmp, 'reply').read_text(encoding='utf-8'))
        calls = []
        for c in answer['calls']:
            if c['name'] not in names or not isinstance(json.loads(c['arguments']), dict):
                raise ValueError('invalid function')
            calls.append({'id': 'call_' + uuid.uuid4().hex, 'type': 'function', 'function': c})
        msg = {'role': 'assistant', 'content': answer['text'] or None}
        if calls:
            msg['tool_calls'] = calls
        meta = {'id': 'chatcmpl-' + uuid.uuid4().hex, 'model': model, 'created': int(time.time())}
        reason = 'tool_calls' if calls else 'stop'
        if not d.get('stream'):
            return self.reply(200, {**meta, 'object': 'chat.completion', 'choices': [{'index': 0, 'message': msg, 'finish_reason': reason}]})
        self.send_response(200)
        self.send_header('Content-Type', 'text/event-stream')
        self.send_header('Cache-Control', 'no-cache')
        self.end_headers()
        if calls:
            msg['tool_calls'] = [dict(c, index=i) for i, c in enumerate(calls)]
        for delta, finish in ((msg, None), ({}, reason)):
            packet = {**meta, 'object': 'chat.completion.chunk', 'choices': [{'index': 0, 'delta': delta, 'finish_reason': finish}]}
            self.wfile.write(('data: ' + json.dumps(packet) + '\n\n').encode())
        self.wfile.write(b'data: [DONE]\n\n')
        self.wfile.flush()


if __name__ == '__main__':
    ThreadingHTTPServer(('127.0.0.1', PORT), H).serve_forever()

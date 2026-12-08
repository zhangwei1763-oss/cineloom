"""Managed loopback-only IndexTTS2 inference launcher for CineLoom desktop runtime."""
import asyncio
import hmac
import importlib.util
import logging
import os
import re
import shutil
import sys
import tempfile
import threading
import wave
from pathlib import Path
from typing import Optional

os.environ.setdefault("PYTORCH_ENABLE_MPS_FALLBACK", "1")
os.environ["HF_HUB_OFFLINE"] = "1"
os.environ["TRANSFORMERS_OFFLINE"] = "1"

ROOT = Path(os.environ.get("INDEXTTS_ROOT", "")).expanduser().resolve()
VOICES = Path(os.environ.get("INDEXTTS_VOICES_DIR", "")).expanduser().resolve()
CHECKPOINTS_DIR = Path(os.environ.get("INDEXTTS_MODEL_DIR") or (ROOT / "checkpoints")).expanduser().resolve()
PORT = int(os.environ.get("INDEXTTS_PORT", "18631"))
INSTANCE_NONCE = os.environ.get("INDEXTTS_INSTANCE_NONCE", "").strip()
SECRET = os.environ.get("INDEXTTS_API_KEY", "").strip()
NAME = "indextts-voice-clone"
VOICE_ID = re.compile(r"[\w -]{1,40}")

if not ROOT.is_dir():
    raise SystemExit(f"INDEXTTS_ROOT not found: {ROOT}")
if not SECRET:
    raise SystemExit("INDEXTTS_API_KEY must be set in managed mode")

os.environ["INDEXTTS_MODEL_DIR"] = str(CHECKPOINTS_DIR)
if str(ROOT) not in sys.path:
    sys.path.insert(0, str(ROOT))

from fastapi import FastAPI, File, Form, HTTPException, UploadFile
from fastapi.responses import FileResponse, JSONResponse
from pydantic import BaseModel, Field
from starlette.background import BackgroundTask

VOICES.mkdir(mode=0o700, parents=True, exist_ok=True)

app = FastAPI(docs_url=None, redoc_url=None, openapi_url=None)
slot = threading.Lock()
engine_lock = threading.Lock()
_engine = None
_loading = False
_load_error: Optional[str] = None
_device = "uninitialized"

WHISPER_MODEL = os.environ.get("CINELOOM_WHISPER_MODEL", "base").strip() or "base"
WHISPER_MAX_UPLOAD_BYTES = 50 * 1024 * 1024
WHISPER_TIMEOUT_SECONDS = 180.0
whisper_lock = threading.Lock()
whisper_slot = threading.Lock()
_whisper_model = None
_whisper_error: Optional[str] = None


def whisper_available() -> bool:
    return (
        importlib.util.find_spec("whisper") is not None
        and importlib.util.find_spec("numpy") is not None
    )


def get_whisper_model():
    global _whisper_model, _whisper_error
    if _whisper_model is not None:
        return _whisper_model
    with whisper_lock:
        if _whisper_model is not None:
            return _whisper_model
        try:
            import whisper

            _whisper_model = whisper.load_model(WHISPER_MODEL, device="cpu")
            _whisper_error = None
            return _whisper_model
        except Exception as exc:
            _whisper_error = str(exc)
            raise


def _load_pcm16_wav_16k(wav_path: str):
    import numpy as np

    with wave.open(wav_path, "rb") as wf:
        if wf.getcomptype() != "NONE":
            raise ValueError("仅支持未压缩 PCM WAV 音频")
        channels = wf.getnchannels()
        sampwidth = wf.getsampwidth()
        framerate = wf.getframerate()
        if channels != 1 or sampwidth != 2 or framerate != 16000:
            raise ValueError(f"仅支持 16kHz 单声道 16-bit PCM WAV（收到 {framerate}Hz/{channels}ch/{sampwidth*8}bit）")
        raw = wf.readframes(wf.getnframes())
    if not raw:
        raise ValueError("WAV 音频内容为空")
    return np.frombuffer(raw, dtype=np.int16).astype(np.float32) / 32768.0


def _transcribe_wav_sync(wav_path: str, lang: Optional[str]) -> dict:
    audio = _load_pcm16_wav_16k(wav_path)
    model = get_whisper_model()
    result = model.transcribe(
        audio,
        language=lang,
        word_timestamps=True,
        fp16=False,
        verbose=False,
    )
    segments = []
    for seg in result.get("segments") or []:
        text = (seg.get("text") or "").strip()
        if not text:
            continue
        words = []
        for w in seg.get("words") or []:
            w_text = (w.get("word") or "").strip()
            if not w_text:
                continue
            words.append({
                "word": w_text,
                "start": round(float(w.get("start", seg.get("start", 0.0))), 3),
                "end": round(float(w.get("end", seg.get("end", 0.0))), 3),
            })
        entry = {
            "start": round(float(seg.get("start", 0.0)), 3),
            "end": round(float(seg.get("end", 0.0)), 3),
            "text": text,
        }
        if words:
            entry["words"] = words
        segments.append(entry)
    return {
        "language": str(result.get("language") or lang or ""),
        "segments": segments,
    }


def weights_ready() -> bool:
    cfg = CHECKPOINTS_DIR / "config.yaml"
    if not cfg.is_file():
        return False
    has_gpt = (CHECKPOINTS_DIR / "gpt.pth").is_file() or (CHECKPOINTS_DIR / "model.safetensors").is_file()
    has_s2mel = (CHECKPOINTS_DIR / "s2mel.pth").is_file()
    has_bpe = (CHECKPOINTS_DIR / "bpe.model").is_file()
    return has_gpt and (has_s2mel or has_bpe)


def get_engine():
    global _engine, _loading, _load_error, _device
    if _engine is not None:
        return _engine
    with engine_lock:
        if _engine is not None:
            return _engine
        if not weights_ready():
            raise RuntimeError(f"IndexTTS2 模型权重不完整，请检查目录: {CHECKPOINTS_DIR}")
        _loading = True
        _load_error = None
        try:
            from indextts.infer_v2_5 import IndexTTS2

            eng = IndexTTS2(
                cfg_path=str(CHECKPOINTS_DIR / "config.yaml"),
                model_dir=str(CHECKPOINTS_DIR),
                use_bf16=False,
                use_deepspeed=False,
                use_accel=False,
                use_torch_compile=False,
                use_qwen_emo=False,
            )
            _engine = eng
            _device = str(getattr(eng, "device", "unknown"))
            return _engine
        except Exception as exc:
            _load_error = str(exc)
            raise
        finally:
            _loading = False


def list_voices():
    if not VOICES.is_dir():
        return []
    return sorted(
        p.stem
        for p in VOICES.glob("*.wav")
        if not p.is_symlink() and p.is_file() and VOICE_ID.fullmatch(p.stem)
    )


def resolve_voice_path(voice_id: str) -> Optional[Path]:
    if not VOICE_ID.fullmatch(voice_id):
        return None
    candidate = VOICES / f"{voice_id}.wav"
    try:
        resolved = candidate.resolve(strict=True)
    except OSError:
        return None
    if resolved.parent != VOICES or candidate.is_symlink() or not candidate.is_file():
        return None
    return candidate


@app.middleware("http")
async def private(request, call_next):
    if (
        request.headers.get("host") != f"127.0.0.1:{PORT}"
        or "origin" in request.headers
        or not hmac.compare_digest(
            request.headers.get("authorization", "").encode(),
            ("Bearer " + SECRET).encode(),
        )
    ):
        return JSONResponse(status_code=401, content={"error": {"message": "Unauthorized"}})
    if request.method == "POST":
        max_bytes = 50 * 1024 * 1024 if request.url.path == "/inference" else 20000
        size = request.headers.get("content-length", "")
        if not size.isascii() or not size.isdigit() or not 0 < int(size) <= max_bytes:
            return JSONResponse(status_code=413, content={"error": {"message": "Request too large"}})
    return await call_next(request)


@app.get("/health")
def health():
    return {
        "ok": True,
        "nonce": INSTANCE_NONCE,
        "voices_dir": str(VOICES),
        "model_dir": str(CHECKPOINTS_DIR),
        "weights_ready": weights_ready(),
        "whisper_ready": whisper_available(),
        "whisper_loaded": _whisper_model is not None,
        "loaded": _engine is not None,
        "loading": _loading,
        "device": _device,
        "error": _load_error,
        "voices": list_voices(),
    }


@app.get("/v1/models")
def models():
    return {"object": "list", "data": [{"id": NAME, "object": "model", "owned_by": "local"}]}


class Speech(BaseModel):
    model: str
    input: str = Field(min_length=1, max_length=1500)
    voice: str = Field(max_length=40)
    speed: float = Field(default=1, ge=0.75, le=1.5)


def _detect_speech_language(text: str) -> str:
    # infer_v2_5 uses uppercase language tags. Kana identifies Japanese even
    # when the sentence also contains kanji; Han without kana defaults to Chinese.
    if re.search(r"[\u3041-\u3096\u30a1-\u30fa\uff66-\uff9d]", text):
        return "JA"
    has_han = bool(re.search(r"[\u3400-\u9fff\U00020000-\U000323af]", text))
    has_latin = bool(re.search(r"[A-Za-z]{2,}", text))
    if has_han:
        return "ZHEN" if has_latin else "ZH"
    return "EN" if has_latin else "ZH"


def _synthesize_to_file(text: str, spk_path: Path, speed: float) -> tuple[str, str]:
    tmp_dir = tempfile.mkdtemp(prefix="cineloom-tts-")
    spk_copy = os.path.join(tmp_dir, "ref.wav")
    out_wav = os.path.join(tmp_dir, "out.wav")
    try:
        shutil.copyfile(spk_path, spk_copy)
    except FileNotFoundError:
        shutil.rmtree(tmp_dir, ignore_errors=True)
        raise HTTPException(422, "参考音色已被删除，请重新选择本地音色")
    try:
        eng = get_engine()
        kwargs = {
            "spk_audio_prompt": spk_copy,
            "text": text,
            "output_path": out_wav,
            "lang": _detect_speech_language(text),
            "emo_alpha": 0.65,
            "verbose": False,
        }
        eng.infer(**kwargs, duration_factor=1.0 / speed)
        if not os.path.isfile(out_wav) or os.path.getsize(out_wav) == 0:
            raise RuntimeError("IndexTTS2 未生成有效音频文件")
        return tmp_dir, out_wav
    except HTTPException:
        shutil.rmtree(tmp_dir, ignore_errors=True)
        raise
    except Exception:
        shutil.rmtree(tmp_dir, ignore_errors=True)
        raise


@app.post("/v1/audio/speech")
def speech(d: Speech):
    if d.model != NAME:
        raise HTTPException(400, "请选择 IndexTTS 本机音频模型")
    voice_path = resolve_voice_path(d.voice)
    if voice_path is None:
        raise HTTPException(422, "参考音色不存在或已被删除，请在音频设置中导入或重新选择本地音色")
    if not slot.acquire(blocking=False):
        raise HTTPException(429, "本机正在生成音频，请等待当前任务完成")
    try:
        tmp_dir, out_wav = _synthesize_to_file(d.input, voice_path, d.speed)
        return FileResponse(
            out_wav,
            media_type="audio/wav",
            filename="speech.wav",
            background=BackgroundTask(shutil.rmtree, tmp_dir, ignore_errors=True),
        )
    except HTTPException:
        raise
    except Exception:
        logging.exception("IndexTTS local synthesis failed")
        raise HTTPException(500, "IndexTTS 合成失败，请查看本机服务日志") from None
    finally:
        slot.release()


@app.post("/inference")
async def transcribe_inference(
    file: UploadFile = File(...),
    language: Optional[str] = Form(default=None),
    response_format: Optional[str] = Form(default="verbose_json"),
):
    _ = response_format
    if not whisper_available():
        raise HTTPException(503, "当前本地运行环境未安装 openai-whisper 依赖")
    if not whisper_slot.acquire(blocking=False):
        raise HTTPException(429, "本机正在执行语音转写，请稍候重试")
    try:
        with tempfile.TemporaryDirectory(prefix="cineloom-whisper-") as tmp_dir:
            media_path = os.path.join(tmp_dir, "input.wav")
            total = 0
            header = bytearray()
            with open(media_path, "wb") as out_f:
                while True:
                    chunk = await file.read(1024 * 1024)
                    if not chunk:
                        break
                    total += len(chunk)
                    if total > WHISPER_MAX_UPLOAD_BYTES:
                        raise HTTPException(413, "音频文件超过 50 MiB 限制")
                    if len(header) < 12:
                        header.extend(chunk[: 12 - len(header)])
                    out_f.write(chunk)
            if total < 44 or header[:4] != b"RIFF" or header[8:12] != b"WAVE":
                raise HTTPException(400, "仅支持有效的 16kHz 单声道 PCM WAV 音频文件")

            lang = (language or "").strip()
            if lang.lower() in ("", "auto"):
                lang = None
            if lang and len(lang) > 32:
                raise HTTPException(400, "语言参数无效")

            try:
                return await asyncio.wait_for(
                    asyncio.to_thread(_transcribe_wav_sync, media_path, lang),
                    timeout=WHISPER_TIMEOUT_SECONDS,
                )
            except asyncio.TimeoutError:
                raise HTTPException(504, "本机 Whisper 语音转写超时") from None
            except ValueError as exc:
                raise HTTPException(400, str(exc)) from None
    except HTTPException:
        raise
    except Exception:
        logging.exception("Local Whisper transcription failed")
        raise HTTPException(500, "本机 Whisper 转写失败，请查看本地服务日志") from None
    finally:
        whisper_slot.release()


if __name__ == "__main__":
    import uvicorn

    uvicorn.run(app, host="127.0.0.1", port=PORT)

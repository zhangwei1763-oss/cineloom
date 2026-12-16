"""Run with the IndexTTS2 service's Python environment; no weights required."""
import os
from pathlib import Path
import shutil
import tempfile
import unittest
from unittest.mock import patch
import wave


class IndexTTSSpeechTest(unittest.TestCase):
    def test_language_reaches_engine_with_requested_speed(self):
        calls = []

        class FakeEngine:
            def infer(self, spk_audio_prompt, text, output_path, lang, emo_alpha, verbose, duration_factor):
                calls.append((text, lang, duration_factor))
                assert Path(spk_audio_prompt).is_file()
                with wave.open(output_path, "wb") as audio:
                    audio.setparams((1, 2, 22050, 0, "NONE", "not compressed"))
                    audio.writeframes(b"\x01\x00" * 2205)

        with tempfile.TemporaryDirectory() as root, patch.dict(os.environ, {
            "INDEXTTS_ROOT": root, "INDEXTTS_VOICES_DIR": root, "INDEXTTS_API_KEY": "test-key",
        }):
            import indextts_entry as entry

            voice = Path(root) / "fixture.wav"
            voice.write_bytes(b"fake reference")
            cases = [("欢迎使用 CineLoom", "ZHEN"), ("黄油・椰子棒", "ZH"),
                     ("Hola amigos", "ES"), ("مرحبا", "AR"), ("This is a test.", "EN"), ("今日は晴れです。", "JA")]
            with patch.object(entry, "get_engine", return_value=FakeEngine()):
                for text, _ in cases:
                    directory, wav = entry._synthesize_to_file(text, voice, 1.25, entry.Controls())
                    try:
                        with wave.open(wav, "rb") as audio:
                            self.assertEqual(audio.getnframes(), 2205)
                    finally:
                        shutil.rmtree(directory)
            self.assertEqual(calls, [(text, lang, 0.8) for text, lang in cases])


if __name__ == "__main__":
    unittest.main()

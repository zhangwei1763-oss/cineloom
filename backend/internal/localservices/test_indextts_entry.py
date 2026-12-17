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

    def test_align_audio_deadzone_skips_time_stretch(self):
        with tempfile.TemporaryDirectory() as root, patch.dict(os.environ, {
            "INDEXTTS_ROOT": root, "INDEXTTS_VOICES_DIR": root, "INDEXTTS_API_KEY": "test-key",
        }):
            import importlib
            import indextts_entry as entry
            entry = importlib.reload(entry)

            wav_path = Path(root) / "sample.wav"
            with wave.open(str(wav_path), "wb") as audio:
                audio.setparams((1, 2, 22050, 0, "NONE", "not compressed"))
                audio.writeframes(b"\x10\x00" * 22050)  # 1.000s

            with patch.object(entry, "_resolve_ffmpeg", side_effect=AssertionError("should not stretch inside deadzone")):
                entry.align_audio(str(wav_path), 1.02)  # rate=0.9804 (within 2.5%)

            with wave.open(str(wav_path), "rb") as audio:
                self.assertEqual(audio.getnframes(), round(1.02 * 22050))

    def test_align_audio_uses_ffmpeg_atempo_outside_deadzone(self):
        ffmpeg_bin = shutil.which("ffmpeg")
        if not ffmpeg_bin:
            self.skipTest("ffmpeg not installed")
        with tempfile.TemporaryDirectory() as root, patch.dict(os.environ, {
            "INDEXTTS_ROOT": root, "INDEXTTS_VOICES_DIR": root, "INDEXTTS_API_KEY": "test-key",
            "CINELOOM_FFMPEG_PATH": ffmpeg_bin,
        }):
            import importlib
            import indextts_entry as entry
            entry = importlib.reload(entry)

            wav_path = Path(root) / "sample.wav"
            with wave.open(str(wav_path), "wb") as audio:
                audio.setparams((1, 2, 22050, 0, "NONE", "not compressed"))
                audio.writeframes(b"\x20\x01" * 26460)  # 1.200s

            import subprocess
            seen_cmds = []
            orig_run = subprocess.run

            def spy_run(cmd, *args, **kwargs):
                seen_cmds.append(cmd)
                return orig_run(cmd, *args, **kwargs)

            with patch("subprocess.run", side_effect=spy_run):
                entry.align_audio(str(wav_path), 1.0)  # rate=1.20

            self.assertEqual(len(seen_cmds), 1)
            self.assertIn("-af", seen_cmds[0])
            af_val = seen_cmds[0][seen_cmds[0].index("-af") + 1]
            self.assertIn("atempo=1.200000", af_val)
            with wave.open(str(wav_path), "rb") as audio:
                self.assertEqual(audio.getnframes(), 22050)


if __name__ == "__main__":
    unittest.main()

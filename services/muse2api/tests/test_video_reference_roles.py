"""Exercise CineLoom's typed reference route against the real ASGI app, offline."""
import os
import sys
import tempfile
import unittest
from pathlib import Path
from types import SimpleNamespace
from unittest.mock import patch

sys.path.insert(0, str(Path(__file__).resolve().parents[1]))
from test_media_delete import Client

PNG = "data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+aGioAAAAASUVORK5CYII="
AUDIO = "data:audio/mpeg;base64,SUQz"
VIDEO = "data:video/mp4;base64,AAAA"
ROUTE = "/v1/videos/role-aware"


class InlineThread:
    def __init__(self, target, daemon):
        self.target = target

    def start(self):
        self.target()


class VideoReferenceRoleTests(unittest.IsolatedAsyncioTestCase):
    async def asyncSetUp(self):
        self.home = self.enterContext(tempfile.TemporaryDirectory())
        self.enterContext(patch.dict(os.environ, {
            "MUSE2API_HOME": self.home, "MUSE2API_PROFILE_ROOT": self.home,
            "MUSE2API_KEY": "fixture-only",
        }))
        import app
        from store import Store
        self.app = app
        self.enterContext(patch.object(app, "store", Store(SimpleNamespace(
            accounts_file=os.path.join(self.home, "accounts.json"),
            tasks_file=os.path.join(self.home, "tasks.json"),
        ))))
        self.enterContext(patch.dict(app.app.dependency_overrides, {app.auth: lambda: None}))
        self.client = Client(app.app, {})
        self.generate = self.enterContext(patch.object(
            app, "_run_generation", return_value=({"filename": "fixture.mp4", "size": 10, "kind": "video"}, "fixture")
        ))
        self.enterContext(patch.object(app, "threading", SimpleNamespace(Thread=InlineThread)))

    async def test_nonfirst_attachment_keeps_its_role_and_number(self):
        other_png = "data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAIAAACQd1PeAAAADElEQVR4nGP4z8AAAAMBAQDJ/pLvAAAAAElFTkSuQmCC"
        reply = await self.client.post(ROUTE, {
            "prompt": "@图片1只提供外观，@图2延续站位", "images": [PNG, other_png],
            "image_roles": ["reference_image", "first_frame"], "reference_mode": "start_and_references",
        })
        self.assertEqual(reply.status_code, 200, reply.json())
        self.assertEqual(reply.json()["reference_mode"], "start_and_references")
        prompt = self.generate.call_args.args[0]
        self.assertIn("[图1] 是第 1 个附件", prompt)
        self.assertIn("以 [图2] 作为开场画面", prompt)
        self.assertIn("[图1]只提供外观，[图2]延续站位", prompt)
        self.assertEqual(self.generate.call_args.kwargs["reference_images"], [PNG, other_png])

    async def test_single_reference_does_not_become_start_frame(self):
        reply = await self.client.post(ROUTE, {
            "prompt": "保持人物外观", "images": [PNG], "image_roles": ["reference_image"],
        })
        self.assertEqual(reply.status_code, 200, reply.json())
        self.assertEqual(reply.json()["reference_mode"], "reference_only")
        self.assertIn("不将任何图片指定为开场帧", self.generate.call_args.args[0])

    async def test_single_start_and_text_only_are_distinct(self):
        for extra, want in [
            ({"images": [PNG], "image_roles": ["first_frame"]}, "start_frame"),
            ({"image_roles": []}, "none"),
        ]:
            reply = await self.client.post(ROUTE, {"prompt": "走向窗边", **extra})
            self.assertEqual(reply.status_code, 200, reply.json())
            self.assertEqual(reply.json()["reference_mode"], want)
            self.assertEqual(bool(self.generate.call_args.kwargs["reference_images"]), want != "none")

    async def test_image_and_motion_reference_are_allowed_without_start(self):
        with patch.object(self.app, "_prepare_reference_images", return_value=[PNG, VIDEO]):
            reply = await self.client.post(ROUTE, {
                "prompt": "@图片1的主体模仿@视频1的运镜", "images": [PNG], "videos": [VIDEO],
                "image_roles": ["reference_image"],
            })
        self.assertEqual(reply.status_code, 200, reply.json())
        self.assertIn("[视频1] 是第 2 个附件", self.generate.call_args.args[0])
        self.assertEqual(reply.json()["reference_mode"], "reference_only")

    async def test_conflicts_fail_before_creating_a_task(self):
        cases = [
            {},
            {"images": [PNG], "image_roles": []},
            {"images": [PNG, PNG], "image_roles": ["first_frame", "first_frame"]},
            {"images": [PNG], "image_roles": ["last_frame"]},
            {"images": [PNG], "image_roles": ["first_frame"], "videos": [VIDEO]},
            {"images": [PNG], "image_roles": ["reference_image"], "reference_mode": "start_frame"},
            {"image": PNG, "image_roles": ["first_frame"]},
        ]
        with patch.object(self.app, "_prepare_reference_images") as prep, patch.object(self.app.store, "create_task") as create:
            for payload in cases:
                with self.subTest(fields=tuple(payload)):
                    reply = await self.client.post(ROUTE, {"prompt": "接着拍", **payload})
                    self.assertEqual(reply.status_code, 400, reply.json())
            prep.assert_not_called()
            create.assert_not_called()
        self.generate.assert_not_called()

    async def test_mistyped_media_and_missing_mentions_fail_before_creating_a_task(self):
        with patch.object(self.app.store, "create_task") as create:
            with patch.object(self.app, "_prepare_reference_images", return_value=[AUDIO]):
                reply = await self.client.post(ROUTE, {
                    "prompt": "接着拍", "images": [AUDIO], "image_roles": ["first_frame"],
                })
                self.assertEqual(reply.status_code, 400, reply.json())
            reply = await self.client.post(ROUTE, {
                "prompt": "参考@视频1", "images": [PNG], "image_roles": ["reference_image"],
            })
            self.assertEqual(reply.status_code, 400, reply.json())
            create.assert_not_called()
        self.generate.assert_not_called()

    async def test_legacy_video_create_keeps_original_single_image_behavior(self):
        reply = await self.client.post("/v1/videos", {"prompt": "走向窗边", "images": [PNG]})
        self.assertEqual(reply.status_code, 200, reply.json())
        self.assertNotIn("reference_mode", reply.json())
        self.assertIn("作为第一帧参考图", self.generate.call_args.args[0])


if __name__ == "__main__":
    unittest.main()

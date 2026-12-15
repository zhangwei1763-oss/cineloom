import importlib.util
from pathlib import Path
from unittest.mock import patch
import io
import unittest
import test_antigravity_agent_images as fixture


spec = importlib.util.spec_from_file_location("codex_catalog", Path(__file__).resolve().parents[1] / "codex/models.py")
catalog = importlib.util.module_from_spec(spec)
spec.loader.exec_module(catalog)


class CatalogTest(unittest.TestCase):
    def test_gateway_replaces_builtin_picker(self):
        summary = {"baseUrl": "https://example.invalid/v1", "settings": {"auth": {"mode": "none"}}}
        with patch.object(catalog.urllib.request, "build_opener") as opener:
            call = opener.return_value.open
            call.return_value = io.BytesIO(b'{"data":[{"id":"vendor/new"},{"id":"vendor/new"},{"id":"old","hidden":true}]}')
            rows, key = catalog.gateway_models(summary, {"unavailable": {}})
            self.assertIsNone(key)
            self.assertEqual([row["id"] for row in rows], ["vendor/new"])
            self.assertEqual(call.call_args.args[0].full_url, "https://example.invalid/v1/models")
            for raw in (b'{"data":[]}', b'{"data":[{"id":"x"}],"has_more":true}'):
                call.return_value = io.BytesIO(raw)
                with self.assertRaises(RuntimeError):
                    catalog.gateway_models(summary, {"unavailable": {}})


    def test_new_providers_without_headers_or_internal_models(self):
        rows = fixture.server.read_catalog(
            "MODEL\tNAME\n\033[32mprovider/new:3\033[0m  新模型\no3\tFast\n"
            "gemini-pro-orchestrator\tInternal\nwrong::key\tBad\n"
        )
        self.assertEqual(rows, {"provider/new:3": "新模型", "o3": "Fast"})

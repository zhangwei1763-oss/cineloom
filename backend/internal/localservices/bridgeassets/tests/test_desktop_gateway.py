"""Windows desktop gateway regression tests; no network or user data."""
import importlib.util
import io
import json
import os
from pathlib import Path
import tempfile
import unittest
from unittest.mock import patch

spec = importlib.util.spec_from_file_location("desktop_catalog", Path(__file__).resolve().parents[1] / "codex/models.py")
catalog = importlib.util.module_from_spec(spec)
spec.loader.exec_module(catalog)


@unittest.skipUnless(os.name == "nt", "Windows desktop integration")
class DesktopGatewayTest(unittest.TestCase):
    def test_only_active_gateway_receives_api_key(self):
        with tempfile.TemporaryDirectory() as folder, patch.dict(os.environ, {"CODEX_HOME": folder}):
            root = Path(folder)
            base = "https://example.invalid/v1"
            config = ('model_provider="demo"\n[model_providers.demo]\n'
                      'requires_openai_auth=true\nbase_url="' + base + '"')
            (root / "config.toml").write_text(config)
            auth = root / "auth.json"
            auth.write_text(json.dumps({"OPENAI_API_KEY": "fixture"}))
            summary = {"id": "demo", "baseUrl": base, "settings": {"auth": {"mode": "externallyConfigured"}}}
            with patch.object(catalog.urllib.request, "build_opener") as opener:
                call = opener.return_value.open
                call.return_value = io.BytesIO(b'{"data":[{"id":"vendor/new"}]}')
                rows, env = catalog.gateway_models(summary, {})
                self.assertEqual(rows[0]["id"], "vendor/new")
                self.assertIsNone(env)
                req = call.call_args.args[0]
                self.assertEqual(req.unredirected_hdrs.get("Authorization"), "Bearer fixture")
                self.assertNotIn("Authorization", req.headers)
            for change in ({"id": "other"}, {"baseUrl": base + "/other"}, {"baseUrl": "http://localhost"}):
                self.assertIsNone(catalog.desktop_api_key({**summary, **change}))
            auth.write_text('{"tokens":{"access_token":"not-an-api-key"}}')
            self.assertIsNone(catalog.desktop_api_key(summary))

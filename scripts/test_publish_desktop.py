"""Offline release rehearsal. No credentials or network access needed."""
import base64
import hashlib
import importlib.util
import json
from pathlib import Path
import tempfile
import unittest
from unittest.mock import patch

spec = importlib.util.spec_from_file_location("release", Path(__file__).with_name("publish-desktop.py"))
release = importlib.util.module_from_spec(spec)
spec.loader.exec_module(release)


def envelope(version):
    raw = json.dumps({"version": version}).encode()
    return json.dumps({"payload": base64.b64encode(raw).decode()}).encode()


class ReleaseTest(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.root = Path(tmp.name)
        self.remote = {}
        self.events = []
        self.fail = None
        mock = patch.object(release, "gh", self.gh)
        mock.start()
        self.addCleanup(mock.stop)

    def gh(self, *args):
        if args[:2] == ("api", "--paginate"):
            return chr(10).join(self.remote)
        if args[0] == "api":
            files = self.remote[args[1].split("/")[-1]]
            return json.dumps({"assets": [{"name": k, "digest": "sha256:" + hashlib.sha256(v).hexdigest()}
                                          for k, v in files.items()]})
        _, op, tag = args[:3]
        if op == "download":
            (args[-1] / release.MANIFEST).write_bytes(self.remote[tag][release.MANIFEST])
            return
        if op == "create":
            self.remote[tag] = {}
        elif op == "upload":
            file = args[3]
            self.events.append((tag, file.name))
            self.remote[tag][file.name] = file.read_bytes()
            if self.fail == (tag, file.name):
                self.fail = None
                raise RuntimeError("simulated disconnect after upload")
        elif op == "delete-asset":
            del self.remote[tag][args[3]]
        elif op != "edit":
            raise AssertionError(args)

    def stage(self, version="v1.3.0", old="v1.2.0"):
        feeds, packages = {}, []
        for platform, full in release.FULL.items():
            tag = ("updates-beta-" if "-beta." in version else "updates-") + platform
            folder = self.root / platform
            folder.mkdir()
            manifest = folder / release.MANIFEST
            manifest.write_bytes(envelope(version))
            archive = folder / (platform + ".zip")
            archive.write_bytes(b"package")
            feeds[tag] = archive, manifest
            packages.append(folder / full)
            packages[-1].write_bytes(b"full")
            self.remote[tag] = {release.MANIFEST: envelope(old)} if old else {}
        return feeds, packages, version, "a" * 40

    def test_order_and_retry(self):
        args = self.stage()
        release.publish(*args)
        self.assertEqual([x[1] for x in self.events[:4]],
                         [p + ".zip" for p in release.FULL] + list(release.FULL.values()))
        self.assertEqual(self.events[4:6], [(t, release.MANIFEST) for t in args[0]])
        release.publish(*args)
        self.assertEqual(len(self.events), 7)

    def test_failure_on_second_platform(self):
        args = self.stage()
        self.fail = (list(args[0])[1], release.MANIFEST)
        with self.assertRaisesRegex(RuntimeError, "simulated"):
            release.publish(*args)
        for tag in args[0]:
            self.assertEqual(self.remote[tag][release.MANIFEST], envelope("v1.2.0"))
        self.assertNotIn("windows-latest", self.remote)

    def test_first_release_failure(self):
        args = self.stage(old=None)
        self.fail = (list(args[0])[1], release.MANIFEST)
        with self.assertRaisesRegex(RuntimeError, "simulated"):
            release.publish(*args)
        for tag in args[0]:
            self.assertNotIn(release.MANIFEST, self.remote[tag])

    def test_refuse_downgrade(self):
        args = self.stage(old="v1.10.0")
        with self.assertRaisesRegex(RuntimeError, "downgrade"):
            release.publish(*args)
        self.assertFalse(self.events)

    def test_beta_isolation(self):
        args = self.stage("v1.3.0-beta.10", "v1.3.0-beta.2")
        release.publish(*args)
        self.assertTrue(all("beta" in tag for tag in self.remote))


if __name__ == "__main__":
    unittest.main()

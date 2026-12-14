"""Verify official or header-normalized Qwen WAV samples."""
import argparse
import csv
import hashlib
from pathlib import Path


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("directory", type=Path)
    root = parser.parse_args().directory
    if not root.is_dir():
        parser.error("expected an existing directory")
    with Path(__file__).with_name("catalog.csv").open(encoding="utf-8-sig") as src:
        rows = list(csv.reader(src))[1:]
    hashes = set()
    for path in root.rglob("*"):
        if path.is_file() and not path.is_symlink() and path.suffix.lower() == ".wav":
            digest = hashlib.sha256()
            with path.open("rb") as audio:
                for chunk in iter(lambda: audio.read(1024 * 1024), b""):
                    digest.update(chunk)
            hashes.add(digest.hexdigest())
    missing = [r for r in rows if hashes.isdisjoint(r[4:6])]
    print(f"匹配 {len(rows) - len(missing)} / {len(rows)}，缺少 {len(missing)}")
    for row in missing[:20]:
        print("缺少:", *row[:3])
    return int(bool(missing))


if __name__ == "__main__":
    raise SystemExit(main())

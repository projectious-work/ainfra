"""Download the pinned programs for the container tests.

Usage: download.py ARCH DIRECTORY NAME...
"""

import hashlib
import json
import sys
import urllib.request
from pathlib import Path


def main():
    architecture, directory, *names = sys.argv[1:]
    versions = json.loads(Path(__file__).with_name("versions.json").read_text())
    for name in names:
        url = versions[name]["url"].format(arch=architecture)
        with urllib.request.urlopen(url, timeout=600) as response:
            contents = response.read()
        digest = hashlib.sha256(contents).hexdigest()
        if digest != versions[name][architecture]:
            raise SystemExit(f"{url}: unexpected digest {digest}")
        target = Path(directory) / url.rsplit("/", 1)[1]
        target.parent.mkdir(parents=True, exist_ok=True)
        target.write_bytes(contents)


if __name__ == "__main__":
    main()

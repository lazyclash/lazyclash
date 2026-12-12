"""Prepare release metadata and digests for first-use TUN installation."""

import hashlib
from pathlib import Path
import re
import sys


output = Path("bin/release-meta")
output.mkdir(parents=True, exist_ok=True)
if sys.argv[1:2] == ["--digest"]:
    _, _, arch, binary = sys.argv
    if arch not in ("amd64", "arm64"):
        raise SystemExit("Unsupported release architecture")
    digest = hashlib.sha256(Path(binary).read_bytes()).hexdigest()
    (output / f"lazyclash_linux_{arch}.sha256").write_text(digest + "\n", encoding="ascii")
    raise SystemExit(0)

_, version = sys.argv
if not re.fullmatch(r"[A-Za-z0-9][A-Za-z0-9._-]*", version):
    raise SystemExit("Invalid package version")

ref = version if re.fullmatch(r"v\d+\.\d+\.\d+(?:-.*)?", version) else "HEAD"
readme = Path("README.md").read_text(encoding="utf-8")
raw = f"https://raw.githubusercontent.com/nelvko/lazyclash/{ref}"
for folder in ("docs/images/", "website/src/assets/"):
    for prefix in ("](", 'src="'):
        readme = readme.replace(prefix + folder, f"{prefix}{raw}/{folder}")
repo = f"https://github.com/nelvko/lazyclash/blob/{ref}"
readme = readme.replace("](docs/", f"]({repo}/docs/")
readme = readme.replace('href="README.zh-CN.md"', f'href="{repo}/README.zh-CN.md"')

(output / "README.md").write_text(readme, encoding="utf-8")
(output / "version.txt").write_text(version + "\n", encoding="ascii")

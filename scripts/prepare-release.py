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

(output / "version.txt").write_text(version + "\n", encoding="ascii")

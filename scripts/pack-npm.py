"""Pack two verified release archives, without rebuilding or running lifecycle scripts."""
import hashlib
import json
from pathlib import Path
import re
import subprocess
import sys
import tarfile
import tempfile

template = Path(__file__).resolve().parents[1] / "packaging/npm"


def pack(tag, assets, dest):
    if not re.fullmatch(r"v(?:0|[1-9][0-9]*)(?:\.(?:0|[1-9][0-9]*)){2}", tag):
        raise ValueError("expected a stable vX.Y.Z tag")
    with tempfile.TemporaryDirectory() as tmp:
        root = Path(tmp)
        manifest = json.loads((template / "package.json").read_text())
        manifest["version"] = tag[1:]
        files = {"package.json": json.dumps(manifest, indent=2).encode(),
                 "README.md": (template / "README.md").read_bytes(),
                 "bin/lazyclash": (template / "lazyclash").read_bytes()}
        for arch, cpu in (("amd64", "x64"), ("arm64", "arm64")):
            with tarfile.open(assets / f"lazyclash_{tag}_linux_{arch}.tar.gz") as archive:
                binary = archive.extractfile("lazyclash").read()
                digest = (assets / f"lazyclash_linux_{arch}.sha256").read_text().strip()
                if hashlib.sha256(binary).hexdigest() != digest:
                    raise ValueError(f"{arch} binary digest mismatch")
                files[f"linux-{cpu}/lazyclash"] = binary
                for name in ("LICENSE", "THIRD_PARTY_NOTICES.txt"):
                    data = archive.extractfile(name).read()
                    if files.setdefault(name, data) != data:
                        raise ValueError(f"inconsistent {name}")
        for name, data in files.items():
            path = root / name
            path.parent.mkdir(exist_ok=True)
            path.write_bytes(data)
            if path.name == "lazyclash":
                path.chmod(0o755)
        subprocess.run(["npm", "pack", "--ignore-scripts", "--pack-destination", str(dest.resolve())],
                       cwd=root, check=True)
        with tarfile.open(dest / f"lazyclash-{tag[1:]}.tgz") as artifact:
            if sorted(artifact.getnames()) != sorted("package/" + name for name in files):
                raise ValueError("unexpected npm package contents")
            for name, data in files.items():
                member = artifact.getmember("package/" + name)
                if name.endswith("/lazyclash") and not member.mode & 0o111:
                    raise ValueError(f"{name} is not executable")
                if artifact.extractfile(member).read() != data:
                    raise ValueError(f"packaging changed {name}")


if __name__ == "__main__":
    pack(sys.argv[1], Path(sys.argv[2]), Path(sys.argv[3]))

"""Pack a launcher and two platform packages from verified release archives."""
import gzip
import hashlib
import json
from pathlib import Path
import re
import subprocess
import sys
import tarfile
import tempfile

template = Path(__file__).resolve().parents[1] / "packaging/npm"
platforms = {"amd64": "x64", "arm64": "arm64"}


def pack_one(dest, manifest, files):
    files = {**files, "package.json": json.dumps(manifest, indent=2).encode()}
    with tempfile.TemporaryDirectory() as tmp:
        root = Path(tmp)
        for name, data in files.items():
            path = root / name
            path.parent.mkdir(exist_ok=True)
            path.write_bytes(data)
            if name == "bin/lazyclash":
                path.chmod(0o755)
        subprocess.run(["npm", "pack", "--ignore-scripts", "--pack-destination", str(dest.resolve())],
                       cwd=root, check=True)
    name = manifest["name"].lstrip("@").replace("/", "-")
    with tarfile.open(dest / f"{name}-{manifest['version']}.tgz") as artifact:
        if sorted(artifact.getnames()) != sorted("package/" + name for name in files):
            raise ValueError("unexpected npm package contents")
        for name, data in files.items():
            member = artifact.getmember("package/" + name)
            if name == "bin/lazyclash" and not member.mode & 0o111:
                raise ValueError(f"{name} is not executable")
            if artifact.extractfile(member).read() != data:
                raise ValueError(f"packaging changed {name}")


def pack(tag, assets, dest):
    if not re.fullmatch(r"v(?:0|[1-9][0-9]*)(?:\.(?:0|[1-9][0-9]*)){2}", tag):
        raise ValueError("expected a stable vX.Y.Z tag")
    launcher = json.loads((template / "package.json").read_text())
    launcher["version"] = tag[1:]
    binaries = {}
    for arch, cpu in platforms.items():
        with gzip.open(assets / f"lazyclash_{tag}_linux_{arch}.gz", "rb") as archive:
            binary = archive.read((128 << 20) + 1)
        digest = (assets / f"lazyclash_linux_{arch}.sha256").read_text().strip()
        if not 0 < len(binary) <= 128 << 20 or hashlib.sha256(binary).hexdigest() != digest:
            raise ValueError(f"{arch} binary digest mismatch")
        binaries[cpu] = binary

    project_license = (assets / "LICENSE").read_bytes()
    if not project_license.strip():
        raise ValueError("missing license text")

    dependencies = {}
    for cpu, binary in binaries.items():
        name = f"@nelvko/lazyclash-linux-{cpu}"
        dependencies[name] = launcher["version"]
        manifest = {**launcher, "name": name, "cpu": [cpu],
                    "description": f"Linux {cpu} binary for lazyclash",
                    "files": ["bin/lazyclash"]}
        del manifest["bin"]  # Only the launcher should create a command on PATH.
        pack_one(dest, manifest, {"bin/lazyclash": binary})

    launcher["optionalDependencies"] = dependencies
    # Limit the read-only check to the launcher, never the CPU packages.
    launcher["files"].append("preflight.sh")
    launcher["scripts"] = {"preinstall": "sh ./preflight.sh npm"}
    pack_one(dest, launcher, {"LICENSE": project_license,
                              "preflight.sh": (template.parent / "preflight.sh").read_bytes(),
                              "README.md": (template / "README.md").read_bytes(),
                              "bin/lazyclash": (template / "lazyclash").read_bytes()})


if __name__ == "__main__":
    pack(sys.argv[1], Path(sys.argv[2]), Path(sys.argv[3]))

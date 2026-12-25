"""Render a Linux Cask from gzip releases and verify it before updating the tap."""
import hashlib
from pathlib import Path
import re
import sys
from textwrap import indent


PACKAGING = Path(__file__).resolve().parents[1] / "packaging"
# The exact published v0.2.0 Cask, before switching from tarballs to gzip.
LAST_TARBALL_CASK = "e24cd2232675cba8a66218b5a8539102e98d6244f52cf0aab05cf886249cee2e"


def render(tag, assets):
    if not re.fullmatch(r"v(?:0|[1-9][0-9]*)(?:\.(?:0|[1-9][0-9]*)){2}", tag):
        raise ValueError("expected a stable vX.Y.Z tag")
    template = (PACKAGING / "lazyclash.rb.in").read_text()
    preflight = (PACKAGING / "preflight.sh").read_text().strip()
    text = template.replace("@VERSION@", tag[1:]).replace("@PREFLIGHT@", indent(preflight, "      "))
    for arch in ("arm64", "amd64"):
        archive = assets / f"lazyclash_{tag}_linux_{arch}.gz"
        digest = hashlib.sha256(archive.read_bytes()).hexdigest()
        text = text.replace(f"@{arch.upper()}@", digest)
    return text


def check(tag, assets, current, candidate):
    expected = render(tag, assets)
    if candidate.read_bytes() != expected.encode():
        raise ValueError("unexpected Cask code, download URL, version or archive digest")
    old = current.read_bytes().decode()
    version = re.search(r'^  version "([0-9]+\.[0-9]+\.[0-9]+)"$', old, re.M)
    if not version or tuple(map(int, tag[1:].split("."))) < tuple(map(int, version[1].split("."))):
        raise ValueError("refusing to downgrade the tap")
    if tag != "v0.2.0" and hashlib.sha256(old.encode()).hexdigest() == LAST_TARBALL_CASK:
        return
    # After the one reviewed migration, only allow version and digest changes.
    def without_digests(body):
        return re.sub(r'^    sha256 "[a-f0-9]{64}"$', '    sha256 ""', body, flags=re.M)

    updated = old.replace(version[0], f'  version "{tag[1:]}"', 1)
    if without_digests(updated) != without_digests(expected):
        raise ValueError("Cask changed beyond version and verified digests, review manually")


if __name__ == "__main__":
    if sys.argv[1] == "--generate":
        _, _, tag, assets, output = sys.argv
        Path(output).write_text(render(tag, Path(assets)))
    else:
        check(sys.argv[1], *(Path(p) for p in sys.argv[2:]))

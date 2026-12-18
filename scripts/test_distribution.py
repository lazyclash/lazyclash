from hashlib import sha256
import io
from pathlib import Path
import runpy
import tarfile
from tempfile import TemporaryDirectory
import unittest


def load(filename):
    return runpy.run_path(str(Path(__file__).with_name(filename)))


check = load("check-cask.py")["check"]
pack = load("pack-npm.py")["pack"]


class DistributionTests(unittest.TestCase):
    def setUp(self):
        temp = TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.base = Path(temp.name)
        self.current = self.base / "tap.rb"
        self.candidate = self.base / "generated.rb"
        self.current.write_text(self.cask("0.1.0"))
        self.candidate.write_text(self.cask("0.2.0"))
        for arch in ("amd64", "arm64"):
            with tarfile.open(self.base / f"lazyclash_v0.2.0_linux_{arch}.tar.gz", "w:gz") as tar:
                for name, data in (("lazyclash", arch.encode()), ("LICENSE", b"MIT"),
                                   ("THIRD_PARTY_NOTICES.txt", b"notices")):
                    member = tarfile.TarInfo(name)
                    member.size = len(data)
                    tar.addfile(member, io.BytesIO(data))
            digest = sha256((self.base / f"lazyclash_v0.2.0_linux_{arch}.tar.gz").read_bytes())
            text = self.candidate.read_text().replace(f"${arch}@", digest.hexdigest())
            self.candidate.write_text(text)
            (self.base / f"lazyclash_linux_{arch}.sha256").write_text(sha256(arch.encode()).hexdigest())

    @staticmethod
    def cask(version):
        lines = [f'  version "{version}"']
        for arch, block in (("arm64", "arm"), ("amd64", "intel")):
            digest = "0" * 64 if version == "0.1.0" else f"${arch}@"
            lines += [f"on_{block} do", f'sha256 "{digest}"',
                      'url "https://github.com/nelvko/lazyclash/releases/download/v#{version}/'
                      'lazyclash_v#{version}_linux_' + arch + '.tar.gz"', "end"]
        return "\n".join(lines)

    def test_cask_permits_only_version_and_matching_archive_hashes(self):
        check("v0.2.0", self.base, self.current, self.candidate)
        generated = self.candidate.read_text()
        for invalid in (generated + "\nextra", generated.replace("github.com", "example.org"),
                        generated.replace("amd64", "arm64"), generated.replace("0.2.0", "0.3.0"),
                        generated.replace('sha256 "', 'sha256 "0')):
            self.candidate.write_text(invalid)
            with self.assertRaises(ValueError):
                check("v0.2.0", self.base, self.current, self.candidate)
        with self.assertRaisesRegex(ValueError, "downgrade"):
            check("v0.0.1", self.base, self.current, self.candidate)

    def test_npm_rejects_prereleases_and_mismatched_binary_before_pack(self):
        with self.assertRaisesRegex(ValueError, "stable"):
            pack("v0.2.0-rc.1", self.base, self.base)
        (self.base / "lazyclash_linux_arm64.sha256").write_text("0" * 64)
        with self.assertRaisesRegex(ValueError, "arm64 binary digest mismatch"):
            pack("v0.2.0", self.base, self.base)

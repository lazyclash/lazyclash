"""Exercise the piped installer and the real offline installer without a network."""

import errno
import hashlib
import io
import os
from pathlib import Path
import pty
import shutil
import subprocess
import sys
import tarfile
import tempfile
import threading
import unittest


ROOT = Path(__file__).resolve().parents[1]
ONLINE = ROOT / "website/public/install.sh"
OFFLINE = ROOT / "scripts/install.sh"
RELEASES = "https://github.com/nelvko/lazyclash/releases"
VERSION = "v1.2.3"


class InstallTest(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.root = Path(tmp.name)
        self.home = self.root / "user home"
        self.binary = self.home / ".local/bin/lazyclash"
        self.binary.parent.mkdir(parents=True)
        self.binary.write_text("old version")
        self.tools = self.root / "tools"
        self.tools.mkdir()
        self.log = self.root / "requests"
        self.log.touch()
        self.release = self.root / "release"
        self.release.mkdir()
        self.marker = self.release / "version.txt"
        self.marker.write_text(VERSION + "\n")
        self.sums = self.release / f"lazyclash_{VERSION}_SHA256SUMS"
        self.env = {
            "HOME": str(self.home),
            "PATH": str(self.tools) + os.pathsep + os.environ["PATH"],
            "RELEASE": str(self.release),
            "LOG": str(self.log),
        }
        self.tool("uname", """
case "$1" in
    -s) echo "${OS:-Linux}" ;;
    -m) echo "${ARCH:-x86_64}" ;;
    *) exit 2 ;;
esac""")
        self.tool("curl", """
while [ "$#" -gt 0 ] && [ "$1" != --output ]; do shift; done
test "$#" = 3
printf '%s\\n' "$3" >> "$LOG"
if [ "$(wc -l < "$LOG")" -eq "${FAIL_AT:-0}" ]; then
    printf '%s' "${HTTP_STATUS:-000}"
    exit "${CURL_ERROR:-28}"
fi
cp "$RELEASE/${3##*/}" "$2"
""")
        if sys.platform == "darwin":
            # macOS mv lacks GNU -T. Exercise the same replacement on a file.
            self.tool("mv", 'test "$1" = -fT; /bin/mv -f "$3" "$4"')
        if not shutil.which("sha256sum"):
            self.tool("sha256sum", 'exec shasum -a 256 "$@"')
        self.package()

    def tool(self, name, body):
        path = self.tools / name
        path.write_text("#!/bin/sh\nset -eu\n" + body + "\n")
        path.chmod(0o755)

    def package(self, arch="amd64", binary=None):
        if binary is None:
            binary = f'#!/bin/sh\ncase "$1" in --version) echo {VERSION} ;; --help) exit 0 ;; *) exit 1 ;; esac\n'.encode()
        self.archive = self.release / f"lazyclash_{VERSION}_linux_{arch}.tar.gz"
        with tarfile.open(self.archive, "w:gz") as bundle:
            bundle.add(OFFLINE, arcname="install.sh")
            entry = tarfile.TarInfo("lazyclash")
            entry.mode = 0o755
            entry.size = len(binary)
            bundle.addfile(entry, io.BytesIO(binary))
        digest = hashlib.sha256(self.archive.read_bytes()).hexdigest()
        self.sums.write_text("0" * 64 + "  other.tar.gz\n" + digest + "  " + self.archive.name + "\n")

    def install(self, *args, success=True, answers=None, **env):
        # Keep these fixtures unprivileged even in a root-run CI container.
        # The separate VM test covers system installs in a private mount namespace.
        credentials = {}
        if os.geteuid() == 0:
            credentials = dict(user=65534, group=65534, extra_groups=[])
            for path in [self.root, *self.root.rglob("*")]:
                os.chown(path, 65534, 65534, follow_symlinks=False)
        argv = ["sh", "-s", "--", *args]
        stderr = subprocess.PIPE
        if answers is not None:
            # Keep stdin piped while /dev/tty supplies the answers, like curl | sh.
            master, stderr = pty.openpty()
            self.addCleanup(os.close, master)
            # Drain while the child runs. macOS waits for pending terminal
            # output before the session leader can exit.
            transcript = bytearray()

            def drain():
                while True:
                    try:
                        data = os.read(master, 4096)
                    except OSError as err:
                        if err.errno != errno.EIO:
                            raise
                        return
                    if not data:
                        return
                    transcript.extend(data)

            reader = threading.Thread(target=drain, daemon=True)
            reader.start()
            os.write(master, answers)
            argv = [sys.executable, "-c", """
import fcntl, os, sys, termios
fcntl.ioctl(2, termios.TIOCSCTTY, 0)
os.execvp("sh", sys.argv[1:])
""", *argv]
        try:
            result = subprocess.run(argv, input=ONLINE.read_bytes(), **credentials, start_new_session=True,
                                    stdout=subprocess.PIPE, stderr=stderr, env={**self.env, **env},
                                    cwd=self.root, timeout=10)
        finally:
            if answers is not None:
                os.close(stderr)
                reader.join(timeout=2)
        if answers is not None:
            result.stderr = bytes(transcript)
        self.assertEqual(result.returncode == 0, success, result.stderr)
        self.assertEqual(list(self.home.glob(".lazyclash-install.*")), [])
        self.assertEqual(list(self.binary.parent.glob(".lazyclash.*")), [])
        if success:
            self.assertTrue(os.access(self.binary, os.X_OK))
            self.assertIn(b"No interactive shell", result.stdout)
        else:
            self.assertEqual(self.binary.read_text(), "old version")
        return result

    def test_path_suggestions_and_scope_follow_effective_user(self):
        # Inherited sudo metadata alone must never grant system scope.
        first = self.install(SUDO_UID="501")
        self.assertIn(b'export PATH="$PATH:$HOME/.local/bin"', first.stdout)
        self.assertIn(b'fish_add_path --path --append', first.stdout)
        second = self.install(PATH=str(self.binary.parent) + os.pathsep + self.env["PATH"])
        self.assertIn(b"Run lazyclash to get started.", second.stdout)
        self.assertNotIn(b'export PATH=', second.stdout)
        self.tool("lazyclash", "exit 99")
        shadowed = self.install()
        self.assertIn(b'Another lazyclash', shadowed.stdout)
        self.assertNotIn(b'export PATH=', shadowed.stdout)

    def test_first_install_leaves_shell_startup_files_alone(self):
        self.binary.unlink()
        self.binary.parent.rmdir()
        startup = self.home / ".bashrc"
        startup.write_text("# existing\n")
        self.install()
        self.assertEqual(startup.read_text(), "# existing\n")
        self.assertEqual(sorted(p.name for p in self.home.iterdir()), [".bashrc", ".local"])

    def test_latest_pins_both_downloads_and_ignores_current_directory(self):
        (self.root / "lazyclash").write_text("not the package")
        self.install()
        self.assertEqual(self.log.read_text().splitlines(), [
            RELEASES + "/latest/download/version.txt",
            f"{RELEASES}/download/{VERSION}/{self.sums.name}",
            f"{RELEASES}/download/{VERSION}/{self.archive.name}",
        ])

    def test_pinned_arm64_does_not_request_latest(self):
        self.marker.unlink()
        self.package("arm64")
        self.install(VERSION, ARCH="aarch64")
        self.assertEqual(len(self.log.read_text().splitlines()), 2)

    def test_network_failure_prompts_on_tty_and_remembers_choice(self):
        result = self.install(answers=b"2\n", FAIL_AT="1")
        self.assertIn(b"ghproxy.net", result.stderr)
        marker = RELEASES + "/latest/download/version.txt"
        self.assertEqual(self.log.read_text().splitlines(), [
            marker, "https://gh-proxy.org/" + marker,
            f"{RELEASES}/download/{VERSION}/{self.sums.name}",
            f"https://gh-proxy.org/{RELEASES}/download/{VERSION}/{self.archive.name}",
        ])

    def test_retry_custom_and_cancel(self):
        self.install(answers=b"\n", FAIL_AT="1")
        self.assertTrue(all(s.startswith(RELEASES) for s in self.log.read_text().splitlines()))
        self.log.write_text("")
        self.install(answers=b"4\nhttp://invalid/\n4\nhttps://example.org/gh\n", FAIL_AT="1")
        self.assertTrue(self.log.read_text().splitlines()[-1].startswith("https://example.org/gh/" + RELEASES))
        self.log.write_text("")
        self.binary.write_text("old version")
        self.install(answers=b"5\n", FAIL_AT="1", success=False)
        self.assertEqual(len(self.log.read_text().splitlines()), 1)

    def test_archive_retry_keeps_the_official_checksum_and_pinned_version(self):
        self.install(answers=b"3\n", FAIL_AT="3")
        asset = f"{RELEASES}/download/{VERSION}/{self.archive.name}"
        self.assertEqual(self.log.read_text().splitlines(), [
            RELEASES + "/latest/download/version.txt",
            f"{RELEASES}/download/{VERSION}/{self.sums.name}",
            asset, "https://ghproxy.net/" + asset,
        ])

    def test_offline_github_and_explicit_mirror(self):
        self.install(answers=b"3\n", FAIL_AT="1", CURL_ERROR="22", HTTP_STATUS="503")
        self.assertIn("https://ghproxy.net/" + RELEASES, self.log.read_text())
        self.log.write_text("")
        self.install("--mirror", "https://example.org", VERSION, FAIL_AT="1")
        self.assertEqual(self.log.read_text().splitlines(), [
            f"{RELEASES}/download/{VERSION}/{self.sums.name}",
            f"https://example.org/{RELEASES}/download/{VERSION}/{self.sums.name}",
            f"https://example.org/{RELEASES}/download/{VERSION}/{self.archive.name}",
        ])

    def test_no_unrequested_mirror_or_prompt(self):
        for prefix in ("", "http://example.org", "https://user@host", "https://host/?a", "https://x\ny"):
            self.install("--mirror", prefix, success=False)
        self.assertEqual(self.log.read_text(), "")
        for args, answers, error in [((), None, "28"), (("--non-interactive",), b"2\n", "28"),
                                     ((), b"2\n", "60"), ((), b"2\n", "22")]:
            self.log.write_text("")
            result = self.install(*args, answers=answers, FAIL_AT="1", CURL_ERROR=error,
                                  HTTP_STATUS="404", success=False)
            self.assertNotIn(b"Choice", result.stderr)
            self.assertEqual(len(self.log.read_text().splitlines()), 1)

    def test_bad_checksum_never_offers_a_mirror(self):
        self.archive.write_bytes(b"bad archive")
        result = self.install(answers=b"2\n", success=False)
        self.assertIn(b"SHA256 verification failed", result.stderr)
        self.assertNotIn(b"Choice", result.stderr)
        self.assertEqual(len(self.log.read_text().splitlines()), 3)

    def test_unsupported_host_and_invalid_arguments_fail_before_download(self):
        for env in ({"OS": "Darwin"}, {"ARCH": "i686"}, {"HOME": "relative"}):
            self.install(success=False, **env)
        for args in [("",), ("v1.2.3/other",), ("v01.2.3",), (VERSION, VERSION)]:
            self.install(*args, success=False)
        self.assertEqual(self.log.read_text(), "")

    def test_no_stable_release_or_invalid_marker(self):
        self.marker.unlink()
        self.install(success=False)
        for marker in ("v1.0.0-rc.1", "v1.0.0\nother", "<html>404</html>"):
            self.marker.write_text(marker)
            self.install(success=False)
        self.assertNotIn("/releases/download/", self.log.read_text())

    def test_missing_or_ambiguous_checksum(self):
        valid = self.sums.read_text()
        for sums in ("", valid + valid, valid.replace(self.archive.name, "other.tar.gz")):
            self.sums.write_text(sums)
            self.install(success=False)

    def test_corrupted_or_missing_archive(self):
        with self.archive.open("ab") as f:
            f.write(b"corrupt")
        self.install(success=False)
        self.archive.unlink()
        self.install(success=False)

    def test_broken_binary_preserves_installed_client(self):
        self.package(binary=b"#!/bin/sh\nexit 1\n")
        self.install(success=False)

    def test_wrong_version_preserves_installed_client(self):
        self.package(binary=b"#!/bin/sh\necho v1.2.2\n")
        self.install(success=False)

    def test_failing_package_self_check_preserves_installed_client(self):
        self.package(binary=f'#!/bin/sh\ntest "$1" = --version && echo {VERSION}\n'.encode())
        self.install(success=False)

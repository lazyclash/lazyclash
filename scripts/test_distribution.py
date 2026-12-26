from hashlib import sha256
import gzip
import json
import os
import platform
import pty
from pathlib import Path
import runpy
import shutil
import subprocess
import sys
import tarfile
from tempfile import TemporaryDirectory
import unittest


def load(filename):
    return runpy.run_path(str(Path(__file__).with_name(filename)))


casks = load("check-cask.py")
check = casks["check"]
pack = load("pack-npm.py")["pack"]
project = Path(__file__).resolve().parents[1]
launcher = project / "packaging/npm/lazyclash"
guard = project / "packaging/preflight.sh"
ruby = shutil.which("ruby")


class DistributionTests(unittest.TestCase):
    def setUp(self):
        temp = TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.base = Path(temp.name)
        self.current = self.base / "tap.rb"
        self.candidate = self.base / "generated.rb"
        for arch in ("amd64", "arm64"):
            data = arch.encode()
            asset = self.base / f"lazyclash_v0.3.0_linux_{arch}.gz"
            asset.write_bytes(gzip.compress(data))
            (self.base / f"lazyclash_linux_{arch}.sha256").write_text(sha256(data).hexdigest())
        shutil.copyfile(project / "LICENSE", self.base / "LICENSE")
        generated = casks["render"]("v0.3.0", self.base)
        self.candidate.write_text(generated)
        self.current.write_text(generated.replace('version "0.3.0"', 'version "0.2.1"'))

    def test_release_metadata_contains_only_version_and_binary_digests(self):
        prepare = [sys.executable, project / "scripts/prepare-release.py"]
        subprocess.run([*prepare, "v0.3.0"], cwd=self.base, check=True)
        expected = {"version.txt": "v0.3.0\n"}
        for arch in ("amd64", "arm64"):
            binary = self.base / arch
            binary.write_bytes(arch.encode())
            subprocess.run([*prepare, "--digest", arch, binary], cwd=self.base, check=True)
            expected[f"lazyclash_linux_{arch}.sha256"] = sha256(arch.encode()).hexdigest() + "\n"
        metadata = self.base / "bin/release-meta"
        self.assertEqual({p.name: p.read_text() for p in metadata.iterdir()}, expected)

    def test_cask_permits_only_version_and_matching_archive_hashes(self):
        check("v0.3.0", self.base, self.current, self.candidate)
        generated = self.candidate.read_text()
        for arch in ("arm64", "amd64"):
            asset = self.base / f"lazyclash_v0.3.0_linux_{arch}.gz"
            self.assertIn(f'sha256 "{sha256(asset.read_bytes()).hexdigest()}"', generated)
            self.assertIn("https://github.com/lazyclash/lazyclash/releases/download/v#{version}/"
                          "lazyclash_v#{version}_linux_" + arch + '.gz"', generated)
        self.assertNotIn("install.sh", generated)
        self.assertNotIn("tar.gz", generated)
        for invalid in (generated + "\nextra", generated.replace("github.com", "example.org"),
                        generated.replace("github.com/lazyclash/", "github.com/nelvko/", 1),
                        generated.replace("Homebrew", "npm"), generated.replace("set -eu", "exit 0"),
                        generated.replace("amd64", "arm64"), generated.replace("0.3.0", "0.4.0"),
                        generated.replace('sha256 "', 'sha256 "0')):
            self.candidate.write_text(invalid)
            with self.assertRaises(ValueError):
                check("v0.3.0", self.base, self.current, self.candidate)

    def test_cask_rechecks_are_idempotent_and_reject_unreviewed_migrations(self):
        check("v0.3.0", self.base, self.candidate, self.candidate)
        self.current.write_text(self.candidate.read_text().replace("0.3.0", "0.4.0"))
        with self.assertRaisesRegex(ValueError, "downgrade"):
            check("v0.3.0", self.base, self.current, self.candidate)
        self.current.write_text('  version "0.2.0"\n  preflight do\n    unexpected\n  end\n')
        with self.assertRaisesRegex(ValueError, "review"):
            check("v0.3.0", self.base, self.current, self.candidate)

    @unittest.skipUnless(ruby, "requires Ruby")
    def test_cask_executes_the_exact_read_only_guard(self):
        previous, env = self.conflicting_install()
        # Exercise Ruby heredoc quoting and the actual sh -c argument positions.
        block = self.candidate.read_text().split("  preflight_steps do\n")[1].split("\n  end\n")[0]
        stub = """
def run(cmd, args:)
  abort unless args[1] == File.read(ARGV[0]) && args.last == "{{HOMEBREW_PREFIX}}"
  args[-1] = ENV.fetch("HOME") + "/brew"
  exec cmd, *args
end
"""
        # The guard runs with a restricted PATH, which may exclude the detected Ruby.
        result = subprocess.run([ruby, "-e", stub + block, guard], env=env, capture_output=True)
        self.assertEqual(result.returncode, 1, result.stderr)
        self.assertIn(str(previous).encode(), result.stderr)

    def test_npm_rejects_prereleases_and_mismatched_binary_before_pack(self):
        with self.assertRaisesRegex(ValueError, "stable"):
            pack("v0.3.0-rc.1", self.base, self.base)
        (self.base / "lazyclash_linux_arm64.sha256").write_text("0" * 64)
        with self.assertRaisesRegex(ValueError, "arm64 binary digest mismatch"):
            pack("v0.3.0", self.base, self.base)

    def test_npm_rejects_empty_project_license_before_pack(self):
        (self.base / "LICENSE").write_bytes(b" \n")
        with self.assertRaisesRegex(ValueError, "missing license text"):
            pack("v0.3.0", self.base, self.base)
        self.assertFalse(list(self.base.glob("*.tgz")))

    @unittest.skipUnless(shutil.which("npm"), "requires npm")
    def test_npm_packages_pin_one_binary_per_platform(self):
        pack("v0.3.0", self.base, self.base)
        self.assertEqual(len(list(self.base.glob("*.tgz"))), 3)
        dependencies = {}
        for cpu, arch in (("x64", "amd64"), ("arm64", "arm64")):
            name = f"@nelvko/lazyclash-linux-{cpu}"
            dependencies[name] = "0.3.0"
            with tarfile.open(self.base / f"nelvko-lazyclash-linux-{cpu}-0.3.0.tgz") as tar:
                manifest = json.load(tar.extractfile("package/package.json"))
                self.assertEqual(manifest["name"], name)
                self.assertEqual(manifest["repository"]["url"], "git+https://github.com/lazyclash/lazyclash.git")
                self.assertEqual(manifest["version"], "0.3.0")
                self.assertEqual(manifest["license"], "MIT")
                self.assertEqual(manifest["os"], ["linux"])
                self.assertEqual(manifest["cpu"], [cpu])
                self.assertNotIn("bin", manifest)
                self.assertNotIn("scripts", manifest)
                self.assertCountEqual(tar.getnames(), ["package/package.json", "package/bin/lazyclash"])
                self.assertEqual(manifest["files"], ["bin/lazyclash"])
                self.assertEqual(tar.extractfile("package/bin/lazyclash").read(), arch.encode())
        with tarfile.open(self.base / "lazyclash-0.3.0.tgz") as tar:
            manifest = json.load(tar.extractfile("package/package.json"))
            self.assertCountEqual(tar.getnames(), [
                "package/package.json", "package/LICENSE", "package/README.md",
                "package/bin/lazyclash", "package/preflight.sh",
            ])
            self.assertEqual(tar.extractfile("package/LICENSE").read(), (self.base / "LICENSE").read_bytes())
            self.assertEqual(manifest["license"], "MIT")
            self.assertEqual(manifest["optionalDependencies"], dependencies)
            self.assertEqual(manifest["repository"]["url"], "git+https://github.com/lazyclash/lazyclash.git")
            self.assertEqual(manifest["bin"], {"lazyclash": "bin/lazyclash"})
            self.assertEqual(manifest["scripts"], {"preinstall": "sh ./preflight.sh npm"})
            preflight = tar.extractfile("package/preflight.sh").read()
            self.assertEqual(preflight, guard.read_bytes())
            for unrelated in (b"protected()", b"install -m", b"__shell", b"curl "):
                self.assertNotIn(unrelated, preflight)
            self.assertEqual(tar.extractfile("package/bin/lazyclash").read(), launcher.read_bytes())

        (self.base / "preflight.sh").write_bytes(preflight)
        previous, env = self.conflicting_install()
        env["npm_config_global_prefix"] = str(self.base)
        command = ["sh", "-c", manifest["scripts"]["preinstall"]]
        subprocess.run(command, cwd=self.base, env=env, check=True)
        result = subprocess.run(command, cwd=self.base, env=dict(env, npm_config_global="true"),
                                capture_output=True)
        self.assertEqual(result.returncode, 1)
        self.assertIn(str(previous).encode(), result.stderr)

    def conflicting_install(self):
        previous = self.base / ".local/bin/lazyclash"
        previous.parent.mkdir(parents=True)
        previous.write_text("#!/bin/sh\nexit 99\n")
        previous.chmod(0o755)
        return previous, {"HOME": str(self.base), "PATH": "/usr/bin:/bin"}

    def test_preflight_checks_common_paths_without_running_an_existing_client(self):
        previous, env = self.conflicting_install()
        previous.write_text('#!/bin/sh\ntouch "$HOME/invoked"\n')
        prefix = self.base / "prefix [1]"
        env["npm_config_global_prefix"] = str(prefix)
        subprocess.run(["sh", guard, "npm"], env=env, check=True)  # Local npm install.
        env["npm_config_global"] = "true"
        for args in (["npm"], ["Homebrew", prefix]):
            command = ["sh", guard, *args]
            result = subprocess.run(command, capture_output=True, env=env)
            self.assertEqual(result.returncode, 1)
            self.assertIn(str(previous).encode(), result.stderr)
            subprocess.run(command, env=dict(env, LAZYCLASH_ALLOW_MULTIPLE="1"), check=True)
        self.assertFalse((self.base / "invoked").exists())

    def test_preflight_allows_updates_but_rejects_a_different_channel_in_the_same_prefix(self):
        prefix = self.base / "test prefix"
        entry = prefix / "bin/lazyclash"
        entry.parent.mkdir(parents=True)
        env = dict(HOME=str(self.base), PATH="/usr/bin:/bin", npm_config_global="true",
                   npm_config_global_prefix=str(prefix))
        npm = ["sh", guard, "npm"]
        brew = ["sh", guard, "Homebrew", prefix]
        for package, channel, upgrade, other in (
            ("lib/node_modules/lazyclash/bin", "npm", npm, brew),
            ("Caskroom/lazyclash/0.3.0", "Homebrew", brew, npm),
        ):
            binary = prefix / package / "lazyclash"
            binary.parent.mkdir(parents=True)
            binary.write_text("#!/bin/sh\nexit 99\n")
            binary.chmod(0o755)
            entry.symlink_to(binary)
            subprocess.run(upgrade, env=env, check=True)
            result = subprocess.run(other, capture_output=True, env=env)
            self.assertEqual(result.returncode, 1)
            self.assertIn(f"Found lazyclash ({channel})".encode(), result.stderr)
            self.assertTrue(entry.is_symlink())
            entry.unlink()

    @unittest.skipUnless(shutil.which("npm") and platform.system() == "Linux", "requires Linux and npm")
    def test_npm_downloads_only_the_native_binary(self):
        cpu = {"x86_64": "x64", "aarch64": "arm64"}.get(platform.machine())
        if not cpu:
            self.skipTest("unsupported Linux architecture")
        pack("v0.3.0", self.base, self.base)
        load("npm-local.py")["install"](self.base, "0.3.0", cpu, self.base / "npm prefix")

    def test_global_launcher_warns_interactively_when_install_scripts_were_skipped(self):
        root = self.base / "prefix/lib/node_modules/lazyclash"
        command = root / "bin/lazyclash"
        command.parent.mkdir(parents=True)
        shutil.copy(launcher, command)
        shutil.copy(guard, root / "preflight.sh")
        previous, env = self.conflicting_install()
        master, slave = pty.openpty()
        self.addCleanup(os.close, master)
        self.addCleanup(os.close, slave)
        result = subprocess.run([command], env=env, stdin=slave, stderr=slave)
        self.assertNotEqual(result.returncode, 0)  # No platform package in this fixture.
        self.assertIn(str(previous).encode(), os.read(master, 4096))
        result = subprocess.run([command, "--version"], env=env, capture_output=True)
        self.assertNotIn(str(previous).encode(), result.stderr)

    def test_launcher_handles_global_and_hoisted_dependencies(self):
        modules = self.base / "npm prefix/lib/node_modules"
        root = modules / "lazyclash"
        (root / "bin").mkdir(parents=True)
        shutil.copy(launcher, root / "bin/lazyclash")
        command = self.base / "lazyclash"
        command.symlink_to(root / "bin/lazyclash")
        env = dict(os.environ, PATH=str(self.base) + os.pathsep + os.environ["PATH"])
        for machine, cpu, parent in (("x86_64", "x64", root / "node_modules"),
                                     ("aarch64", "arm64", modules)):
            uname = self.base / "uname"
            uname.write_text(f"#!/bin/sh\necho {machine}\n")
            uname.chmod(0o755)
            missing = subprocess.run([command], capture_output=True, env=env)
            self.assertNotEqual(missing.returncode, 0)
            self.assertIn(b"--include=optional", missing.stderr)
            binary = parent / f"@nelvko/lazyclash-linux-{cpu}/bin/lazyclash"
            binary.parent.mkdir(parents=True)
            binary.write_text('#!/bin/sh\nprintf "%s\\n" "$@"\nexit 42\n')
            binary.chmod(0o755)
            result = subprocess.run([command, "--arg", "with spaces"], capture_output=True, env=env)
            self.assertEqual(result.stdout, b"--arg\nwith spaces\n")
            self.assertEqual(result.returncode, 42)

    @unittest.skipUnless(shutil.which("jq") and shutil.which("openssl"), "requires jq and openssl")
    def test_publish_verifies_platforms_before_launcher_and_resumes(self):
        # Stub both network clients, including retries after partial publication.
        script = Path(__file__).with_name("publish-npm.sh").resolve()
        for name in ("nelvko-lazyclash-linux-x64", "nelvko-lazyclash-linux-arm64", "lazyclash"):
            (self.base / f"{name}-0.2.0.tgz").write_text(name)
        harness = """
        elapsed=0
        published=
        npm() { published=${2##*/}; echo "publish $published"; }
        sleep() { elapsed=$((elapsed + $1)); echo "wait $1"; }
        curl() {
          case "${!#}" in
            */@nelvko%2flazyclash-linux-x64/0.2.0) name=nelvko-lazyclash-linux-x64 ;;
            */@nelvko%2flazyclash-linux-arm64/0.2.0) name=nelvko-lazyclash-linux-arm64 ;;
            */lazyclash/0.2.0) name=lazyclash ;;
            *) return 1 ;;
          esac
          if [[ $published == "$name-0.2.0.tgz" ]]; then
            case "$scenario" in
              delayed) if ((elapsed < 135)); then echo 404; return; fi ;;
              timeout) echo 404; return ;;
              forbidden) echo 403; return ;;
              mismatch) name=wrong ;;
            esac
          elif [[ $scenario == conflict && $name == lazyclash ]]; then
            name=wrong
          elif [[ $scenario != complete && ($scenario == new || $name != *x64) ]]; then
            echo 404
            return
          fi
          data=$(printf '{"dist":{"integrity":"sha512-%s"}}' "$(printf %s "$name" | openssl dgst -sha512 -binary | openssl base64 -A)")
          while [[ $1 != -o ]]; do shift; done
          echo "$data" > "$2"
          echo 200
        }
        source "$1" v0.2.0 "$PWD"
        """
        x64 = "publish nelvko-lazyclash-linux-x64-0.2.0.tgz"
        arm64 = "publish nelvko-lazyclash-linux-arm64-0.2.0.tgz"
        main = "publish lazyclash-0.2.0.tgz"
        for scenario, success, expected in (
            ("new", True, [x64, arm64, main]), ("resume", True, [arm64, main]),
            ("complete", True, []), ("conflict", False, []), ("mismatch", False, [arm64]),
            ("delayed", True, [arm64] + ["wait 15"] * 9 + [main]),
            ("timeout", False, [arm64] + ["wait 15"] * 20),
            ("forbidden", False, [arm64]),
        ):
            result = subprocess.run(["bash", "-c", harness, "test", script], cwd=self.base,
                                    env=dict(os.environ, scenario=scenario), capture_output=True, text=True)
            self.assertEqual(result.returncode == 0, success, (scenario, result.stderr))
            events = [line for line in result.stdout.splitlines() if line.startswith(("publish ", "wait "))]
            self.assertEqual(events, expected, scenario)

    @unittest.skipUnless(shutil.which("jq"), "requires jq")
    def test_channel_update_retries_only_rate_limits(self):
        script = project / "scripts/check-channel-update.sh"
        harness = """
        sleep() { echo "wait $1"; }
        lazyclash() { test "$*" = "upgrade --check" && read -r response && echo "$response"; }
        source "$1" v0.3.0 homebrew
        """
        base = dict(source="homebrew", installedVersion="v0.3.0", canInstall=False)
        limited = dict(base, status="rate-limited")
        current = dict(base, status="current", latestVersion="v0.3.0")
        for responses, success, waits in (
            ([current], True, []),
            ([limited, limited, current], True, [60, 120]),
            ([limited] * 4, False, [60, 120, 240]),
            ([dict(base, status="unavailable")], False, []),
            ([dict(limited, source="npm")], False, []),
            ([dict(current, latestVersion="v0.2.0")], False, []),
        ):
            result = subprocess.run(["bash", "-c", harness, "test", script], cwd=self.base,
                                    input="".join(json.dumps(r) + "\n" for r in responses),
                                    capture_output=True, text=True)
            self.assertEqual(result.returncode == 0, success, (responses, result.stderr))
            events = [line for line in result.stdout.splitlines() if line.startswith("wait ")]
            self.assertEqual(events, [f"wait {delay}" for delay in waits], responses)

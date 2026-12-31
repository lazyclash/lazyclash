#!/usr/bin/env python3
"""Run the packaged core manager in an otherwise unused, non-systemd Linux VM.

As root, pass the directory containing lazyclash, lazyclash-fixture and mihomo.
Optionally include mihomo-old for a real version update. SSH stays on loopback
and uses a one-time account and key. The host TUN checks use local HTTP and DNS
servers and snapshot just the reserved resources and the unrelated test rule.
"""
import argparse
from concurrent.futures import ThreadPoolExecutor
from contextlib import ExitStack
import hashlib
import http.client
import importlib.util
import json
import os
from pathlib import Path
import pwd
import shlex
import shutil
import signal
import socket
import socketserver
import subprocess
import tempfile
import threading
import time
import uuid

from geodata_e2e import geosite, local_sources
from pty_driver import Terminal


def module(filename):
    path = Path(__file__).with_name(filename + ".py")
    spec = importlib.util.spec_from_file_location(filename.replace("-", "_"), path)
    imported = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(imported)
    return imported


scopes = module("service-scopes-e2e")
core_switch = module("core-toggle-e2e").core_switch
run, wait = scopes.run, scopes.wait


def report(message):
    print(message, flush=True)


class SSH:
    """One real login per command, using an account owned by this run only."""

    def __init__(self, temp, stack):
        self.user = "lcz" + uuid.uuid4().hex[:10]
        self.home = temp / "user"
        # Use the VM's existing password-protected administrative group.
        # No passwordless rule or custom sudoers command is installed.
        if Path("/etc/alpine-release").is_file():
            run(["adduser", "-D", "-h", self.home, self.user])
            stack.callback(run, ["deluser", self.user])
            run(["adduser", self.user, "wheel"])
        else:
            run(["useradd", "-m", "-d", self.home, "-G", "sudo", "-s", "/bin/bash", self.user])
            stack.callback(run, ["userdel", self.user])
        # A new account has a locked password. Only a public key can
        # authenticate to this loopback-only sshd. The disposable password
        # is used only in the sudo prompt and never included in evidence.
        self.password = uuid.uuid4().hex.encode()
        result = subprocess.run(["chpasswd"], input=self.user.encode()+b":"+self.password+b"\n",
                                stdout=subprocess.PIPE, stderr=subprocess.PIPE)
        result.check_returncode()
        private = temp / "keys"
        private.mkdir(mode=0o700)
        for key in ("host", "client"):
            run(["ssh-keygen", "-q", "-t", "ed25519", "-N", "", "-f", private / key])
        keyfile = self.home / ".ssh" / "authorized_keys"
        keyfile.parent.mkdir(mode=0o700)
        shutil.copyfile(private / "client.pub", keyfile)
        uid, gid = pwd.getpwnam(self.user).pw_uid, pwd.getpwnam(self.user).pw_gid
        for path in (keyfile.parent, keyfile):
            os.chown(path, uid, gid)
        keyfile.chmod(0o600)
        port = scopes.available_port()
        conf = private / "sshd_config"
        conf.write_text(f"ListenAddress 127.0.0.1\nPort {port}\nHostKey {private}/host\n"
                        f"PidFile {private}/pid\nAllowUsers {self.user}\nAuthorizedKeysFile .ssh/authorized_keys\n"
                        "AuthenticationMethods publickey\nPasswordAuthentication no\n"
                        "KbdInteractiveAuthentication no\nPermitRootLogin no\nUsePAM no\n"
                        "AllowTcpForwarding no\nX11Forwarding no\n")
        proc = subprocess.Popen([shutil.which("sshd"), "-D", "-e", "-f", conf],
                                stdout=subprocess.DEVNULL, stderr=subprocess.PIPE)
        def stop():
            proc.terminate()
            proc.wait(timeout=5)
            proc.stderr.close()
        stack.callback(stop)
        host_key = (private / "host.pub").read_text().split()
        known = private / "known_hosts"
        known.write_text(f"[127.0.0.1]:{port} {host_key[0]} {host_key[1]}\n")
        self.ssh = ["ssh", "-F", "/dev/null", "-i", str(private / "client"), "-p", str(port),
                    "-o", "BatchMode=yes", "-o", "IdentitiesOnly=yes", "-o", "LogLevel=ERROR",
                    "-o", "StrictHostKeyChecking=yes", "-o", "UserKnownHostsFile=" + str(known),
                    "-o", "ConnectTimeout=20"]
        self.host = self.user + "@127.0.0.1"
        def connected():
            if proc.poll() is not None:
                raise RuntimeError(proc.stderr.read().decode())
            return run(self.command(["true"]), success=None).returncode == 0
        wait(connected, timeout=60)

    def command(self, argv, tty=False):
        return self.ssh + (["-tt"] if tty else []) + [self.host, shlex.join(map(str, argv))]


class Instance:
    def __init__(self, bindir, name, home, ssh=None):
        self.name, self.home, self.ssh = name, home, ssh
        self.product = bindir / "lazyclash"
        self.fixture = bindir / "lazyclash-fixture"
        self.data = self.home / "installation"

    def command(self, *args, fixture=False, tty=False):
        if fixture:
            argv = [self.fixture, "--home", self.home, "--service-name", self.name, "--product-paths", *args]
        else:
            argv = [self.product, "--lang", "en", *args]
        if self.ssh and tty:
            # ssh does not propagate the local PTY driver's NO_COLOR setting.
            argv = ["env", "NO_COLOR=1", *argv]
        return self.ssh.command(argv, tty) if self.ssh else list(map(str, argv))

    def cli(self, *args, success=True):
        return run(self.command(*args), success=success)

    def use_case(self, *args, success=True):
        return run(self.command(*args, fixture=True), success=success)

    def status(self):
        return json.loads(self.cli("status", "--json").stdout)

    def ready(self):
        status = self.status()
        return status if status["Service"]["Active"] and not status["ServiceError"] and not status["APIError"] else None

    def assert_identity(self, tun=False, running_binary=None):
        s = self.ready()
        assert s, "Expected a ready managed Mihomo instance"
        svc = s["Service"]
        pid, watch = svc["PID"], svc["supervisor_pid"]
        assert pid > 1 and watch > 1 and pid != watch
        assert Path(f"/proc/{watch}/comm").read_text().strip() == "lazyclash-watch"
        # Staging replaces the directory entry. A live core must still hold
        # exactly the original inode until the user requests a restart.
        authorized = s["Capabilities"]["tun_authorized"]
        installed = self.data / "mihomo"
        if authorized and self.ssh:
            installed = Path("/var/lib/lazyclash/cores") / str(pwd.getpwnam(self.ssh.user).pw_uid) / "mihomo"
            assert not (self.data / "mihomo").exists()
        expected = running_binary or installed.stat()
        assert os.path.samestat(Path(f"/proc/{pid}/exe").stat(), expected)
        values = dict(line.split(":", 1) for line in Path(f"/proc/{pid}/status").read_text().splitlines() if ":" in line)
        assert int(values["PPid"]) == watch
        uid = int(values["Uid"].split()[0])
        assert uid > 0 and (not self.ssh or uid == pwd.getpwnam(self.ssh.user).pw_uid)
        cap = (1 << 12) if authorized else 0
        assert int(values["CapPrm"], 16) == int(values["CapEff"], 16) == cap
        assert int(values["CapInh"], 16) == int(values["CapAmb"], 16) == (0 if self.ssh else cap)
        assert int(values["NoNewPrivs"]) == int(not (self.ssh and authorized))
        if not self.ssh:
            assert int(values["CapBnd"], 16) == cap
        if tun:
            assert s["TUNActual"]
        assert s["Capabilities"]["backend"] == "builtin"
        assert not s["Capabilities"]["autostart"]["supported"]
        assert (s["Capabilities"]["scope"], s["Capabilities"]["tun"]["supported"]) == (("user", True) if self.ssh else ("system", True))
        return pid, watch

    def cleanup(self):
        if not self.data.exists():
            return
        self.cli("core", "stop")
        if self.ssh:
            capabilities = self.status()["Capabilities"]
            if capabilities["tun_authorized"] or capabilities.get("tun_needs_repair"):
                password_action(self, "tun", "revoke")
        self.cli("core", "uninstall", "--yes")
        assert not self.data.exists()
        shutil.rmtree(self.home)


def install(instance, binaries, old=None):
    assert not instance.home.exists(), "Refusing to replace an existing instance"
    initial = old or binaries / "mihomo"
    preview = instance.cli("core", "install", "--bin", initial, "--dry-run")
    assert json.loads(preview.stdout)["Backend"] == "builtin" and b"Built-in Supervisor" in preview.stderr
    instance.cli("core", "install", "--bin", initial)
    assert not instance.status()["Service"]["Active"]
    mixed = scopes.available_port()
    instance.use_case("settings", "ports", "--mixed-port", str(mixed))
    return mixed


def serve(stack, cls, handler):
    server = cls(("127.0.0.1", 0), handler)
    server.daemon_threads = True
    stack.callback(server.server_close)
    stack.callback(server.shutdown)
    threading.Thread(target=server.serve_forever, daemon=True).start()
    return server


def apply_profile(instance, path):
    instance.use_case("profile", "add", path, "--name", "e2e")
    profiles = json.loads(instance.use_case("profile", "list").stdout)
    pid = next(p["id"] for p in profiles if p["name"] == "e2e")
    instance.use_case("profile", "apply", pid)


def request(host, port, target):
    conn = http.client.HTTPConnection(host, port, timeout=5)
    try:
        conn.request("GET", target)
        assert conn.getresponse().read() == b"lazyclash-scope-fixture\n"
    finally:
        conn.close()


def check_tun_http_dns(fixture, dns):
    previous = len(fixture.connects)
    request(scopes.TUN_HTTP_V4, 80, "/through-tun")
    assert (scopes.TUN_HTTP_V4 + ":80", "/through-tun") in fixture.connects[previous:]
    scopes.check_tun_dns(dns)


def check_rejected_candidate(instance, binaries, port, target):
    # The official candidate answers -v normally. Inject an invalid document
    # only into its -t invocation, without touching the running configuration.
    candidate = binaries / "reject-config"
    candidate.write_text("#!/bin/sh\n"
                         "if [ \"$1\" = -t ]; then export CLASH_CONFIG_STRING='invalid: ['; fi\n"
                         f"exec {shlex.quote(str(binaries / 'mihomo'))} \"$@\"\n")
    candidate.chmod(0o755)
    pids = instance.assert_identity()
    before = instance.ready()
    generation = (instance.data / "current").readlink()
    digest = hashlib.sha256((instance.data / "mihomo").read_bytes()).digest()
    result = instance.cli("core", "install", "--bin", candidate, "--reinstall", success=False)
    assert b"configuration validation failed" in result.stderr
    after = instance.ready()
    assert after["Version"] == before["Version"] and after["RunningVersion"] == before["RunningVersion"]
    assert instance.assert_identity() == pids and generation == (instance.data / "current").readlink()
    assert digest == hashlib.sha256((instance.data / "mihomo").read_bytes()).digest()
    request("127.0.0.1", port, target)
    report("Rejected real candidate config validation left the installed binary, generation, live PIDs, controller and proxy intact")


def owned_processes(instance):
    uid = pwd.getpwnam(instance.ssh.user).pw_uid
    core_path = instance.data / "mihomo"
    cores, supervisors = set(), set()
    for proc in Path("/proc").glob("[0-9]*"):
        try:
            if proc.stat().st_uid != uid:
                continue
            if (proc / "exe").readlink() == core_path:
                cores.add(int(proc.name))
            if ((proc / "comm").read_text().strip() == "lazyclash-watch"
                    and os.fsencode(instance.home) in (proc / "cmdline").read_bytes().split(b"\x00")):
                supervisors.add(int(proc.name))
        except (FileNotFoundError, ProcessLookupError):
            continue
    return cores, supervisors


def check_failed_upgrade(instance, binaries, port, target):
    old = instance.ready()
    assert old["Version"] == old["RunningVersion"]
    old_generation = (instance.data / "current").readlink()
    bin_path = instance.data / "mihomo"
    old_digest = hashlib.sha256(bin_path.read_bytes()).digest()
    journal = instance.home / "core-pending.json"
    candidate = binaries / "upgrade-candidate"
    launched = instance.home / "test-candidate-ran"
    next_version = binaries / "mihomo"
    for interrupt in (False, True):
        # -v and -t invoke the official binary. The startup-only failure or
        # pause occurs after publication, alongside a real pending journal.
        startup = "exec sleep 30" if interrupt else "exit 23"
        candidate.write_text("#!/bin/sh\ncase \"$1\" in\n"
                             f"  -v|-t) exec {shlex.quote(str(next_version))} \"$@\" ;;\n"
                             f"esac\n: > {shlex.quote(str(launched))}\n{startup}\n")
        candidate.chmod(0o755)
        command = instance.command("upgrade-local", candidate, fixture=True)
        with subprocess.Popen(command, stdout=subprocess.PIPE, stderr=subprocess.PIPE) as upgrading:
            wait(launched.exists, timeout=210)
            assert journal.is_file() and (instance.data / "current").readlink() != old_generation
            assert hashlib.sha256(bin_path.read_bytes()).digest() == hashlib.sha256(candidate.read_bytes()).digest()
            if interrupt:
                # Identify the fixture driving this one upgrade, then kill
                # through its pidfd. Leave the core and supervisor untouched.
                managers = []
                for proc in Path("/proc").glob("[0-9]*"):
                    try:
                        if ((proc / "exe").readlink() == instance.fixture
                                and (proc / "cmdline").read_bytes().split(b"\x00")[-3:-1] == [b"upgrade-local", os.fsencode(candidate)]):
                            managers.append(int(proc.name))
                    except (FileNotFoundError, ProcessLookupError):
                        continue
                assert len(managers) == 1
                with os.fdopen(os.pidfd_open(managers[0]), "rb", buffering=0) as pidfd:
                    signal.pidfd_send_signal(pidfd.fileno(), signal.SIGKILL)
            _, stderr = upgrading.communicate(timeout=300)
            assert upgrading.returncode != 0
            if interrupt:
                assert journal.exists()
                # Explicit Stop must win over the interrupted upgrade's
                # recorded restart intent. The restored core can start later.
                instance.cli("core", "stop")
                assert owned_processes(instance) == (set(), set())
                assert not instance.status()["Service"]["Active"]
                instance.cli("core", "start")
            else:
                assert b"attempting rollback" in stderr
        restored = instance.ready()
        assert restored and restored["Version"] == restored["RunningVersion"] == old["Version"]
        pid, watch = instance.assert_identity()
        assert owned_processes(instance) == ({pid}, {watch})
        assert (instance.data / "current").readlink() == old_generation
        assert hashlib.sha256(bin_path.read_bytes()).digest() == old_digest
        assert not journal.exists() and not list(instance.data.glob("core-backup-*"))
        request("127.0.0.1", port, target)
        launched.unlink()
    report("Post-publication startup failure restored the previous binary, generation, running API and HTTP proxy; interrupted upgrade honored Stop, cleared its journal and restarted exactly one core and supervisor")


def resources_released(instance):
    if Path("/sys/class/net/Meta").exists():
        return False
    uid = pwd.getpwnam(instance.ssh.user).pw_uid if instance.ssh else 0
    namespace = os.stat("/proc/self/ns/net").st_ino
    if (Path("/var/lib/lazyclash/owners") / str(uid) / f"net-{namespace}.json").exists():
        return False
    for family in ("-4", "-6"):
        rules = json.loads(run([scopes.ip_command(), "-j", family, "rule", "show"]).stdout)
        routes = json.loads(run([scopes.ip_command(), "-j", family, "route", "show", "table", "all"]).stdout)
        if any(9000 <= int(rule.get("priority", -1)) <= 9010 for rule in rules):
            return False
        if any(str(route.get("table", "")) == "2022" for route in routes + rules):
            return False
    return True


def kill_activating_core(instance, core, product):
    # The supervisor can publish a PID before exec makes /proc/PID/exe
    # readable. Pin it first so a recycled PID cannot change the signal target.
    try:
        fd = os.pidfd_open(core)
    except ProcessLookupError:
        return False
    with os.fdopen(fd, "rb", buffering=0) as pidfd:
        try:
            if Path(f"/proc/{core}/exe").readlink() != product:
                return False
            signal.pidfd_send_signal(pidfd.fileno(), signal.SIGSTOP)
        except (FileNotFoundError, ProcessLookupError):
            return False
        try:
            # A pre-ready ordinary core has no TUN claim. The exact executable
            # and pinned PID are the evidence for this disposable signal.
            signal.pidfd_send_signal(pidfd.fileno(), signal.SIGKILL)
        finally:
            try:
                signal.pidfd_send_signal(pidfd.fileno(), signal.SIGCONT)
            except ProcessLookupError:
                pass
    return True


def kill_before_ready(instance):
    """Catch the real core after exec and before the supervisor declares readiness."""
    state_path = instance.home / "builtin-service/state.json"
    product = (instance.data / "mihomo").resolve()
    proc = subprocess.Popen(instance.command("core", "start"), stdout=subprocess.DEVNULL, stderr=subprocess.PIPE)
    try:
        deadline = time.monotonic() + 100
        while time.monotonic() < deadline:
            record = json.loads(state_path.read_text())
            core = record["core"].get("pid", 0)
            if record["state"] == "activating" and core and kill_activating_core(instance, core, product):
                break
            time.sleep(0.001)
        else:
            raise AssertionError("Did not observe a pre-ready core")
        wait(lambda: resources_released(instance))
        wait(instance.ready, timeout=150)
    finally:
        proc.communicate(timeout=180)


def password_action(user, *args, cli=False, expected_error=None, after_approval=None):
    prompt = "[test sudo] "
    argv = ([user.product, "--lang", "en"] if cli else
            [user.fixture, "--home", user.home, "--service-name", user.name, "--product-paths"])
    tty = Terminal(user.ssh.command(["env", "SUDO_PROMPT=" + prompt, *argv, *args], tty=True))
    try:
        tty.wait(prompt.strip(), timeout=240)
        tty.send(user.ssh.password + b"\r")
        if after_approval:
            wait(after_approval, timeout=240)
        tty.wait_exit(expected=1 if expected_error else 0, timeout=420)
        assert user.ssh.password not in tty.raw, "sudo input was echoed"
        if expected_error:
            assert expected_error in tty.text(), "Missing diagnostic after failed authorization"
    finally:
        tty.cleanup()


def check_private_geosite(user, expected):
    # A verified cache entry is also a valid source. Check the private
    # validation directory directly instead of counting HTTP downloads.
    def databases(paths):
        return [p for p in paths if p.name.lower() == "geosite.dat"]

    staged, = databases(user.home.glob(".validate-geo-*/data/*"))
    assert staged.read_bytes() == expected
    assert not databases((user.data / "runtime").iterdir())
    for name in ("permission-pending.json", "apply-pending.json"):
        assert not (user.home / name).exists()


def authorize_user_tun(user, database, *, cancel):
    prompt = "[test sudo] "
    command = user.ssh.command(["env", "NO_COLOR=1", "SUDO_PROMPT=" + prompt, user.product, "--lang", "en"], tty=True)
    terminal = Terminal(command)
    try:
        terminal.wait("Built-in Supervisor", timeout=120)
        terminal.wait("Running", timeout=120)
        scopes.open_tun_confirmation(terminal, user=True)
        terminal.key(b"\t\r")
        terminal.wait(prompt.strip(), timeout=240)
        check_private_geosite(user, database)
        terminal.send(b"\x03" if cancel else user.ssh.password + b"\r")
        # Do not retain the password prompt or terminal transcript.
        if cancel:
            terminal.wait("authorization was cancelled", timeout=120)
            status = user.status()
            assert not status["Capabilities"]["tun_authorized"] and not status["TUN"]
        else:
            scopes.wait_tun_grant(user, terminal)
        terminal.wait("Built-in Supervisor", timeout=120)
        terminal.settle()
        assert user.ssh.password not in terminal.raw, "sudo input was echoed"
        terminal.exit()
    finally:
        terminal.cleanup()


def edit_tun_device(user, name):
    # Exercise a real editor and its confirmation. Read back the persisted
    # instance settings separately so the form cannot silently save unrelated fields.
    before = user.assert_identity()
    generation = os.readlink(user.data / "current")
    terminal = Terminal(user.command(tty=True), columns=160, rows=45)
    try:
        terminal.wait("Built-in Supervisor", timeout=120)
        terminal.wait("Host TUN", timeout=120)
        terminal.settle()
        x, y = terminal.screen.require_text("Proxy Settings")
        terminal.click(terminal.screen.cells[y].index("›", x), y)
        # Opening the card scrolls Settings to its first network row.
        # A gear position in an intermediate frame can belong to another row.
        terminal.wait("Enter Terminal Proxy Settings", timeout=60)
        terminal.key(b"\x1b[B")
        terminal.wait_absent("Enter Terminal Proxy Settings", timeout=60)
        terminal.settle()
        if "Enter TUN Settings" not in terminal.screen.text():
            terminal.key(b"\x1b[B")
        terminal.wait("Enter TUN Settings", timeout=60)
        terminal.key(b"\r")
        terminal.wait("Enable host TUN", timeout=120)
        terminal.wait("Device Name", timeout=120)
        terminal.settle()
        # The device input is the first focus stop. Clear it to restore
        # automatic naming without changing the saved switch.
        terminal.key(b"\x15" + (name or "").encode())
        if name:
            terminal.wait(name)
        terminal.settle()
        terminal.click_text("[Save]")
        terminal.wait("Review network changes", timeout=60)
        terminal.wait("›[Back to edit]")
        terminal.key(b"\t\r")
        terminal.wait_absent("Review network changes", timeout=60)
        terminal.wait_until(lambda: os.readlink(user.data / "current") != generation
                            and not (user.home / "apply-pending.json").exists(),
                            "No committed TUN settings generation", timeout=240)
        editor = json.loads(user.use_case("tun", "settings").stdout)
        assert editor["Settings"] == ({"device": name} if name else {})
        terminal.settle()
        terminal.exit()
    finally:
        terminal.cleanup()
    assert user.assert_identity() == before and not user.status()["TUN"]


def check_failed_authorization(user):
    # Fail in the native activation hook, after the image and service
    # registration have changed. The original proxy must be restored.
    name = "lc" + uuid.uuid4().hex[:10]
    run([scopes.ip_command(), "tuntap", "add", "dev", name, "mode", "tun"])
    index = socket.if_nametoindex(name)
    try:
        edit_tun_device(user, name)
        generation = os.readlink(user.data / "current")
        password_action(user, "tun", "grant", expected_error=name)
        status = user.ready()
        assert status and not status["TUN"] and status["TUNActual"] is False
        assert not status["Capabilities"]["tun_authorized"]
        assert os.readlink(user.data / "current") == generation
        assert not (user.home / "permission-pending.json").exists()
        uid = str(pwd.getpwnam(user.ssh.user).pw_uid)
        for group in ("cores", "owners"):
            assert not (Path("/var/lib/lazyclash") / group / uid).exists()
        user.assert_identity()
    finally:
        assert socket.if_nametoindex(name) == index
        run([scopes.ip_command(), "tuntap", "del", "dev", name, "mode", "tun"])
    edit_tun_device(user, None)
    report("SSH settings pinned and released one field while preserving the PID and saved switch")
    report("A conflicting device rolled the first grant back to the original unprivileged proxy")


def withdraw_test_capability(binary, receipt, original, digest, expected_capability):
    fd = os.open(binary, os.O_RDONLY | os.O_NOFOLLOW | os.O_CLOEXEC)
    try:
        st = os.fstat(fd)
        if os.path.samestat(st, original):
            return False
        if (st.st_uid or st.st_nlink != 1 or json.loads(receipt.read_bytes())["sha256"] != digest
                or os.getxattr(fd, "security.capability") != expected_capability):
            raise AssertionError("Refusing to alter an unidentified candidate")
        os.removexattr(fd, "security.capability")
        return True
    finally:
        os.close(fd)


def check_failed_authorized_upgrade(user, upgrade, version):
    # Only the root-owned replacement for this disposable UID may lose
    # its file capability. Keep an fd on the candidate while checking
    # the receipt, so a rollback cannot redirect the write to the old inode.
    uid = str(pwd.getpwnam(user.ssh.user).pw_uid)
    protected = Path("/var/lib/lazyclash/cores") / uid
    stage = protected.parent / (".transaction-" + uid)
    journal = user.home / "permission-pending.json"
    assert not journal.exists() and not stage.exists()
    binary, receipt = protected / "mihomo", protected / "approval.json"
    original, approval = binary.stat(), receipt.read_bytes()
    generation = os.readlink(user.data / "current")
    digest = hashlib.sha256(upgrade.read_bytes()).hexdigest()
    assert json.loads(approval)["sha256"] != digest
    capability, acl = "security.capability", "system.posix_acl_access"
    attrs = {key: os.getxattr(binary, key) for key in (capability, acl)}

    def withdraw_candidate():
        if not journal.exists() or not stage.exists():
            return False
        return withdraw_test_capability(binary, receipt, original, digest, attrs[capability])

    password_action(user, "core", "install", "--bin", upgrade, cli=True,
                    expected_error="CAP_NET_ADMIN", after_approval=withdraw_candidate)
    assert not journal.exists() and not stage.exists()
    assert os.readlink(user.data / "current") == generation
    assert os.path.samestat(binary.stat(), original) and receipt.read_bytes() == approval
    assert all(os.getxattr(binary, key) == value for key, value in attrs.items())
    assert user.ready()["RunningVersion"] == version
    running = user.assert_identity(tun=True)
    report("Lost candidate capability restored the previous core, ACL, grant, generation and live TUN")
    return running


def check_live_grant_loss(user, current):
    # A removed file capability does not change the running process. Only
    # touch the identified, approved binary of the temporary SSH login.
    uid = pwd.getpwnam(user.ssh.user).pw_uid
    binary = Path("/var/lib/lazyclash/cores") / str(uid) / "mihomo"
    receipt = binary.with_name("approval.json")
    generation = os.readlink(user.data / "current")
    with os.fdopen(os.open(binary, os.O_RDONLY | os.O_NOFOLLOW | os.O_CLOEXEC), "rb") as core:
        original = os.fstat(core.fileno())
        digest = hashlib.sha256(core.read()).hexdigest()
        if (uid == 0 or original.st_uid or original.st_nlink != 1
                or not os.path.samestat(original, Path(f"/proc/{current[0]}/exe").stat())
                or digest != json.loads(receipt.read_bytes())["sha256"]):
            raise AssertionError("Refusing to change a core outside the live test installation")
        capability = os.getxattr(core.fileno(), "security.capability")
        os.removexattr(core.fileno(), "security.capability")
    scopes.enable_tun(user, success=False)
    status = user.ready()
    assert status and status["TUN"] and status["TUNActual"] and status["TUNError"]
    assert not status["Capabilities"]["tun_authorized"] and status["Capabilities"]["tun_needs_repair"]
    assert (status["Service"]["PID"], status["Service"]["supervisor_pid"]) == current
    assert os.readlink(user.data / "current") == generation
    assert os.path.samestat(binary.stat(), original) and "security.capability" not in os.listxattr(binary)
    password_action(user, "tun", "grant")
    renewed = user.assert_identity(tun=True)
    assert renewed[0] != current[0] and not os.path.samestat(binary.stat(), original)
    assert os.getxattr(binary, "security.capability") == capability
    assert json.loads(receipt.read_bytes())["sha256"] == digest
    report("A lost file grant left the active tunnel intact and required explicit reauthorization")
    return renewed


def check_user_tun(user, root, upgrade, database):
    check_failed_authorization(user)
    before = user.assert_identity()
    scopes.enable_tun(user, success=False)
    # The running core already loaded this synthetic database. Validation
    # must restore a copy, but a declined prompt cannot publish the repair.
    geo, = (p for p in (user.data / "runtime").iterdir() if p.name.lower() == "geosite.dat")
    assert geo.read_bytes() == database
    geo.unlink()
    generation = os.readlink(user.data / "current")
    authorize_user_tun(user, database, cancel=True)
    assert not geo.exists()
    assert os.readlink(user.data / "current") == generation
    assert not (user.home / "permission-pending.json").exists()
    assert not (user.home / "apply-pending.json").exists()
    assert user.assert_identity() == before
    authorize_user_tun(user, database, cancel=False)
    assert geo.read_bytes() == database
    assert user.status()["Capabilities"]["tun_authorized"]
    report("Cancelling sudo preserved both PIDs and the configuration generation. Only approval restored GeoSite.")
    current = user.assert_identity(tun=True)
    assert current != before
    current = check_live_grant_loss(user, current)
    # No tty is attached during these daily switches.
    for _ in range(2):
        scopes.enable_tun(root, success=False)
        user.use_case("tun", "off")
        assert user.assert_identity() == current
        wait(lambda: resources_released(user))
        scopes.enable_tun(user)
        assert user.assert_identity(tun=True) == current
    if upgrade:
        version = user.ready()["RunningVersion"]
        current = check_failed_authorized_upgrade(user, upgrade, version)
        password_action(user, "core", "install", "--bin", upgrade, cli=True)
        running = user.ready()
        assert running["Version"] != version and running["RunningVersion"] == running["Version"]
        assert running["TUNActual"] and running["Capabilities"]["tun_authorized"]
        after = user.assert_identity(tun=True)
        assert after != current
        current = after
        report("Approved user replacement preserved the active policy and verified the new version")
    user.use_case("tun", "off")
    # A capability exec can survive parent death. A subsequent start must
    # verify and reap that exact orphan, not just trust the numeric PID.
    os.kill(current[1], signal.SIGKILL)
    wait(lambda: not Path(f"/proc/{current[1]}").exists())
    user.cli("core", "start")
    assert user.assert_identity() != current and not Path(f"/proc/{current[0]}").exists()
    password_action(user, "tun", "revoke")
    user.assert_identity()
    assert not user.status()["Capabilities"]["tun_authorized"]
    uid = str(pwd.getpwnam(user.ssh.user).pw_uid)
    assert not (Path("/var/lib/lazyclash/cores") / uid).exists()
    assert not (Path("/var/lib/lazyclash/owners") / uid).exists()
    report("User TUN over SSH passed cancellation, authorization, hot switching, supervisor loss and revocation")


def check_interrupted_tun_activation(root, peer):
    # Hold a verified fixture core while its manager journals the API
    # request. Only a pidfd targets the core. The manager is a direct child.
    pid, _ = root.assert_identity()
    peer_identity = peer.assert_identity()
    generation = os.readlink(root.data / "current")
    journal = root.home / "apply-pending.json"
    assert not journal.exists() and resources_released(root)
    command = root.command("tun", "on", "--scope", "host", "--confirm-host", fixture=True)
    with os.fdopen(os.pidfd_open(pid), "rb", buffering=0) as core:
        assert os.path.samestat(Path(f"/proc/{pid}/exe").stat(), (root.data / "mihomo").stat())
        signal.pidfd_send_signal(core.fileno(), signal.SIGSTOP)
        try:
            with subprocess.Popen(command, stdout=subprocess.DEVNULL, stderr=subprocess.PIPE) as manager:
                def in_flight():
                    if manager.poll() is not None:
                        raise AssertionError("TUN operation ended before sending the API request")
                    try:
                        state = json.loads(journal.read_bytes())
                    except FileNotFoundError:
                        return False
                    if state.get("reloading", {}).get("pid") == pid:
                        return state["tun_change"]["operation"]
                    return False

                try:
                    operation = wait(in_flight, timeout=180)
                finally:
                    if manager.poll() is None:
                        manager.kill()
                    manager.wait(timeout=30)
                assert manager.returncode == -signal.SIGKILL
            scopes.enable_tun(peer, success=False)
            blocked = peer.ready()
            assert blocked and blocked["TUNOccupied"] and not blocked["TUNActual"]
            owner = blocked["TUNOwner"]
            assert owner["pid"] == pid and owner["operation"] == operation and owner["phase"] == "preparing"
            assert owner["pid_namespace"] == os.readlink("/proc/self/ns/pid")
            assert journal.exists()
            report("Interrupted API request kept its journal and blocked another instance")
        finally:
            signal.pidfd_send_signal(core.fileno(), signal.SIGCONT)
    # The request may already be queued. Recover the exact previous
    # generation, and prove the original process cannot finish it later.
    restored = wait(root.ready, timeout=240)
    assert restored["Service"]["PID"] != pid and restored["Capabilities"]["tun_authorized"]
    assert not restored["TUN"] and restored["TUNActual"] is False
    assert os.readlink(root.data / "current") == generation and not journal.exists()
    assert resources_released(root) and not Path("/sys/class/net/Handoff2").exists()
    scopes.enable_tun(peer)
    assert peer.assert_identity(tun=True) == peer_identity
    peer.use_case("tun", "off")
    assert resources_released(peer)
    report("Lost API reply recovered the original policy before the peer acquired TUN")


def check_native_handoff(temp, stack, binaries, first, root, fixture):
    # Two independently authorized logins and a dedicated system identity.
    # A non-owner connects DIRECT to a synthetic destination. The only
    # possible responder is the current owner's HTTP fixture.
    second_dir = temp / "peer"
    second_dir.mkdir(mode=0o755)
    second_dir.chmod(0o755)
    peer = SSH(second_dir, stack)
    second = Instance(binaries, first.name, peer.home / ".local/share/lazyclash", peer)
    stack.callback(second.cleanup)
    instances = (first, second, root)
    uids = [pwd.getpwnam(i.ssh.user).pw_uid if i.ssh else 0 for i in instances]
    assert len(set(uids)) == 3
    ports, versions = [], []
    for i, (instance, image) in enumerate(zip(instances, ("mihomo-old", "mihomo-middle", "mihomo"))):
        source = binaries / image
        ports.append(install(instance, binaries, source if source.is_file() else None))
        assert len(set(ports)) == len(ports)
        profile = temp / f"handoff-{i}.yaml"
        profile.write_text(
            "tun: {enable: true, device: Foreign, dns-mode: native}\n"
            f"proxies: [{{name: fixture, type: http, server: 127.0.0.1, port: {fixture.server_address[1]}}}]\n"
            f'rules: ["IP-CIDR,203.0.113.{71+i}/32,fixture,no-resolve", "MATCH,DIRECT"]\n')
        profile.chmod(0o644)
        instance.use_case("tun", "set", f"device=Handoff{i}", "dns-hijack=", "dns-mode=disabled")
        apply_profile(instance, profile)
        before = instance.status()
        assert not before["TUN"] and not before["Capabilities"]["tun_authorized"]
        versions.append(before["Version"])
        if instance.ssh:
            password_action(instance, "tun", "grant")
            protected = Path("/var/lib/lazyclash/cores") / str(uids[i]) / "mihomo"
            other = second if instance is first else first
            assert protected.is_file()
            check = run(other.ssh.command(["test", "-x", protected]), success=False)
            assert check.returncode == 1, "Cross-user executable check failed to run"
        else:
            instance.use_case("tun", "grant")
        report(f"Granted stopped instance {i+1} on {versions[-1]}")

    def check_outbound(winner):
        ip = f"203.0.113.{71+winner}"
        for i, port in enumerate(ports):
            if i != winner:
                previous = len(fixture.connects)
                path = f"/from-{i}"
                request("127.0.0.1", port, f"http://{ip}{path}")
                assert (ip + ":80", path) in fixture.connects[previous:]

    # Restoring three saved ON policies must start every ordinary proxy
    # successfully, with exactly one listener owning this network namespace.
    with ThreadPoolExecutor(3) as pool:
        list(pool.map(lambda instance: instance.cli("core", "start"), instances))
    states = [instance.ready() for instance in instances]
    assert all(s and s["TUN"] and s["Capabilities"]["tun_authorized"] for s in states)
    active, = [i for i, s in enumerate(states) if s["TUNActual"]]
    for i, s in enumerate(states):
        assert s["TUNOccupied"] == (i != active)
        assert s["TUNOwner"]["uid"] == uids[active]
        assert s["TUNOwner"]["pid_namespace"] == os.readlink("/proc/self/ns/pid")
        assert s["TUNOwner"]["index"] == socket.if_nametoindex(f"Handoff{active}")
    original = [instance.assert_identity(tun=(i == active)) for i, instance in enumerate(instances)]
    check_outbound(active)
    report("Three saved-on launches elected one owner and routed the other two proxies through it")
    for i, instance in enumerate(instances):
        if i != active:
            instance.use_case("tun", "off")
    instances[active].use_case("tun", "off")
    for i, instance in enumerate(instances):
        scopes.enable_tun(instance)
        assert instance.assert_identity(tun=True) == original[i]
        check_outbound(i)
        scopes.enable_tun(instances[(i + 1) % 3], success=False)
        instance.use_case("tun", "off")
        assert resources_released(instance)
        assert not (Path("/sys/class/net") / f"Handoff{i}").exists()
        report(f"Native ownership and cross-instance outbound traffic passed for instance {i+1}")
    for i, instance in enumerate(instances):
        assert instance.assert_identity() == original[i]
        final = instance.ready()
        assert final["RunningVersion"] == versions[i] and final["Capabilities"]["tun_authorized"]
    report("Two ordinary accounts and root handed off without replacing a core, supervisor or grant")
    check_interrupted_tun_activation(root, first)


def exercise(args, temp, stack):
    binpath = temp / "bin"
    binpath.mkdir(mode=0o755)
    binpath.chmod(0o755)
    for binary in ("lazyclash", "lazyclash-fixture", "mihomo", "mihomo-old", "mihomo-middle"):
        source = args.binaries / binary
        if binary in ("mihomo-old", "mihomo-middle") and not source.exists():
            continue
        shutil.copy(source, binpath / binary)
        (binpath / binary).chmod(0o755)
    token = uuid.uuid4().hex[:10]
    ssh = SSH(temp, stack)
    user = Instance(binpath, "lazyclash-mihomo", ssh.home / ".local/share/lazyclash", ssh)
    root = Instance(binpath, "lazyclash-mihomo", Path("/var/lib/lazyclash/lazyclash-mihomo"))
    assert not root.home.exists(), "Dedicated system instance path is already in use"
    root_identity = "lc-" + hashlib.sha256(root.name.encode()).hexdigest()[:12]
    try:
        pwd.getpwnam(root_identity)
    except KeyError:
        def remove_identity():
            try:
                pwd.getpwnam(root_identity)
            except KeyError:
                return
            run(["deluser" if Path("/etc/alpine-release").is_file() else "userdel", root_identity])
        stack.callback(remove_identity)
    else:
        raise RuntimeError("Dedicated system identity already exists")
    stack.callback(user.cleanup)
    stack.callback(root.cleanup)
    fixture = serve(stack, socketserver.ThreadingTCPServer, scopes.HTTPFixture)
    dns = serve(stack, socketserver.ThreadingUDPServer, scopes.DNSFixture)
    fixture.connects, dns.queries = [], 0
    if args.handoff_only:
        return check_native_handoff(temp, stack, binpath, user, root, fixture)
    addr = "127.0.0.1"
    profile = temp / "fixture.yaml"
    source = stack.enter_context(local_sources())
    source.content["/geosite"] = geosite("unused.fixture.invalid")
    shared = (f"tun:\n  dns-hijack: []\ndns:\n  enable: true\n  enhanced-mode: redir-host\n  nameserver: [udp://{addr}:{dns.server_address[1]}]\n"
              f"proxies:\n  - name: fixture\n    type: http\n    server: {addr}\n    port: {fixture.server_address[1]}\n"
              'proxy-groups:\n  - name: PROXY\n    type: select\n    proxies: [fixture, DIRECT]\n')
    profile.write_text(shared + 'rules: ["MATCH,PROXY"]\n')
    user_profile = temp / "user.yaml"
    user_profile.write_text(shared + f'geox-url: {{geosite: "http://{addr}:{source.server_port}/geosite"}}\n'
                            'rules: ["GEOSITE,cn,REJECT", "MATCH,PROXY"]\n')
    # Keep both synthetic profiles readable under a private root umask.
    for path in (profile, user_profile):
        path.chmod(0o644)
    old = binpath / "mihomo-old"
    user_port = install(user, binpath, old if old.exists() else None)
    root_port = install(root, binpath)
    apply_profile(user, user_profile)
    apply_profile(root, profile)
    scopes.assert_subscription_generations(user)
    scopes.assert_subscription_generations(root)
    # A resize over SSH can leave the previous frame on screen until the
    # remote program receives SIGWINCH. Click only in the final geometry.
    terminal = Terminal(user.command(tty=True), columns=160, rows=45)
    try:
        terminal.wait_until(lambda: core_switch(terminal, "○ Stopped"),
                            "No stopped core action", timeout=120)
        point = core_switch(terminal, "○ Stopped")
        assert point, terminal.screen.text()
        x, y = point
        terminal.key(f"\x1b[<0;{x+1};{y+1}M\x1b[<0;{x+1};{y+1}m".encode())
        terminal.wait("● Running", timeout=180)
        terminal.wait("User Service", timeout=120)
        terminal.wait("Built-in Supervisor")
        assert "systemd" not in terminal.text().lower() and "linger" not in terminal.text().lower()
        if args.evidence:
            (args.evidence / "overview-started-160x45.txt").write_text(terminal.screen.text())
        terminal.exit()
    finally:
        terminal.cleanup()
    root.cli("core", "start")
    user_pids = user.assert_identity()
    root.assert_identity()
    alternate_xdg = ssh.home / "another-xdg"
    changed = run(ssh.command(["env", f"XDG_DATA_HOME={alternate_xdg}", user.product,
                               "core", "install", "--bin", binpath / "mihomo"]), success=False)
    assert b"restore the XDG_DATA_HOME" in changed.stderr and not alternate_xdg.exists()
    assert user.assert_identity() == user_pids
    user.use_case("tun", "on", "--scope", "host", "--confirm-host", success=False)
    for action in ("enable", "disable"):
        user.cli("core", action, success=False)
    assert not any(b"linger" in instance.cli("doctor").stdout.lower() for instance in (user, root))
    for port in (user_port, root_port):
        request("127.0.0.1", port, f"http://{addr}:{fixture.server_address[1]}/scope")
    user.use_case("select", "PROXY", "DIRECT")
    assert next(g for g in user.status()["Groups"] if g["name"] == "PROXY")["now"] == "DIRECT"
    terminal = Terminal(user.command(tty=True), columns=160, rows=45)
    try:
        terminal.wait("User Service", timeout=120)
        terminal.wait("Built-in Supervisor", timeout=120)
        terminal.settle()
        terminal.key(b"7")
        terminal.wait("Start on Boot", timeout=120)
        terminal.wait("Unsupported", timeout=120)
        assert "loginctl" not in terminal.screen.text()
        if args.evidence:
            (args.evidence / "settings-user-160x45.txt").write_text(terminal.screen.text())
        terminal.key(b"1")
        terminal.resize(80, 24)
        terminal.wait("Built-in Supervisor (User)", timeout=120)
        if args.evidence:
            (args.evidence / "overview-user-80x24.txt").write_text(terminal.screen.text())
        terminal.exit()
    finally:
        terminal.cleanup()
    assert user.assert_identity() == user_pids, "SSH logout changed process identity"
    report("User and root proxies, real SSH logout/reconnect, PTY settings, node changes, permissions and control API passed")
    os.kill(user_pids[0], signal.SIGKILL)
    wait(lambda: user.ready() and user.status()["Service"]["PID"] != user_pids[0], timeout=150)
    core, watch = user.assert_identity()
    assert core != user_pids[0] and watch == user_pids[1]
    request("127.0.0.1", user_port, f"http://{addr}:{fixture.server_address[1]}/user-restart")
    report("User supervisor restarted the core after SIGKILL and restored private control API and proxy traffic")
    check_rejected_candidate(user, binpath, user_port, f"http://{addr}:{fixture.server_address[1]}/unpublished")
    if old.exists():
        check_failed_upgrade(user, binpath, user_port, f"http://{addr}:{fixture.server_address[1]}/rollback")
    check_user_tun(user, root, binpath / "mihomo" if old.exists() else None, source.content["/geosite"])
    # This rule is outside the service's reserved priorities. Verify that each
    # fault path preserves it and delete only the exact rule installed here.
    priority = 48000 + int(token[:4], 16) % 1000
    args_rule = ["priority", str(priority), "from", "192.0.2.127/32", "lookup", "49000"]
    rules = lambda: json.loads(run([scopes.ip_command(), "-j", "-4", "rule", "show"]).stdout)
    assert all(row["priority"] != priority for row in rules())
    run([scopes.ip_command(), "-4", "rule", "add", *args_rule])
    stack.callback(run, [scopes.ip_command(), "-4", "rule", "del", *args_rule])
    witness = next(row for row in rules() if row["priority"] == priority)
    before_tun = root.assert_identity()
    root.use_case("tun", "grant")
    assert root.assert_identity(tun=True) != before_tun
    assert root.ready()["TUNActual"]
    core, watch = root.assert_identity(tun=True)
    check_tun_http_dns(fixture, dns)
    os.kill(core, signal.SIGKILL)
    wait(lambda: resources_released(root))
    ready = wait(lambda: root.ready(), timeout=150)
    assert ready["TUNActual"] and ready["Service"]["PID"] != core and ready["Service"]["supervisor_pid"] == watch
    check_tun_http_dns(fixture, dns)
    assert witness in rules()
    report("Real host TUN HTTP/DNS and SIGKILL of Mihomo: reserved IPv4/IPv6 resources released before restart, unrelated rule retained")
    for both in (False, True):
        core, watch = root.assert_identity(tun=True)
        if both:
            # Freeze the supervisor first so it cannot record or repair the
            # core's death between the two signals.
            os.kill(watch, signal.SIGSTOP)
            os.kill(core, signal.SIGKILL)
        os.kill(watch, signal.SIGKILL)
        root.cli("core", "stop")
        wait(lambda: resources_released(root))
        stopped = root.status()["Service"]
        assert not stopped["Active"] and stopped["PID"] == 0 and not stopped.get("supervisor_pid")
        assert witness in rules()
        root.cli("core", "start")
        root.assert_identity(tun=True)
    # Stop requested during the two-second crash restart delay must suppress respawn.
    core, _ = root.assert_identity(tun=True)
    os.kill(core, signal.SIGKILL)
    root.cli("core", "stop")
    time.sleep(2.2)
    assert resources_released(root) and witness in rules()
    assert not root.status()["Service"]["Active"]
    kill_before_ready(root)
    assert root.ready()["TUNActual"] and witness in rules()
    root.cli("core", "stop")
    assert resources_released(root)
    user.assert_identity()
    report("Supervisor and simultaneous process loss, stop during respawn delay, pre-ready core death, external rule preservation and isolation passed")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("binaries", type=Path)
    parser.add_argument("--evidence", type=Path)
    parser.add_argument("--handoff-only", action="store_true",
                        help="test simultaneous startup and two-UID handoff with the system instance")
    args = parser.parse_args()
    if os.geteuid() != 0 or Path("/run/systemd/system").exists() or Path("/proc/1/comm").read_text().strip() == "systemd":
        raise SystemExit("Run as root in a dedicated non-systemd Linux test VM")
    if args.evidence:
        args.evidence.mkdir(mode=0o700, parents=True, exist_ok=True)
    initial_links = json.loads(run([scopes.ip_command(), "-j", "-d", "link", "show"]).stdout)
    assert not any(link.get("linkinfo", {}).get("info_kind") == "tun" for link in initial_links), "Existing TUN interface"
    for family in ("-4", "-6"):
        scopes.assert_policy_released(family)
    with tempfile.TemporaryDirectory(prefix="lc-e2e-", dir="/tmp") as path, ExitStack() as stack:
        temp = Path(path)
        temp.chmod(0o755)
        exercise(args, temp, stack)


if __name__ == "__main__":
    main()

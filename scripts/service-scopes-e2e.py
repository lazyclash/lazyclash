#!/usr/bin/env python3
"""User and system TUN checks in a dedicated Linux test VM.

Called by service-scopes-e2e.sh with a packaged executable. A dev build uses
only local fixtures for TUN. A release build also verifies its official digest
before the one-shot approval command runs.
"""
import argparse
from concurrent.futures import ThreadPoolExecutor
from contextlib import closing, contextmanager
import hashlib
import http.client
import json
import os
from pathlib import Path
import re
import shutil
import signal
import socket
import socketserver
import struct
import subprocess
import threading
import time
import uuid

from e2e_instance import matches_user_unit


# Keep the literal HTTP targets distinct from the DNS fixture's answers.
# redir-host can turn an address back into the queried name across reloads.
TUN_HTTP_V4 = "203.0.113.78"
TUN_HTTP_V6 = "2001:db8::78"


def ip_command():
    # Alpine keeps iproute2 in /sbin. Some callers use sudo, so ignore
    # the invoking user's search path on every distribution.
    binary = shutil.which("ip", path="/usr/sbin:/sbin:/usr/bin:/bin")
    if not binary:
        raise FileNotFoundError("Install iproute2 in the dedicated Linux test VM")
    return binary


def run(command, success=True, timeout=480, env=None):
    result = subprocess.run([str(x) for x in command], stdout=subprocess.PIPE,
                            stderr=subprocess.PIPE, timeout=timeout, env=env)
    if success is not None and (result.returncode == 0) != success:
        # Commands print redacted application diagnostics; never print status or
        # profile output, which is retained only in process memory.
        raise AssertionError("Unexpected command result: %s\n%s" %
                             (" ".join(str(x) for x in command[:5]),
                              result.stderr.decode(errors="replace")[-2500:]))
    return result


def wait(predicate, timeout=180):
    deadline = time.monotonic() + timeout
    while time.monotonic() < deadline:
        value = predicate()
        if value:
            return value
        time.sleep(0.1)
    raise AssertionError("Timed out waiting for dedicated runtime condition")


def available_port():
    with socket.socket() as tcp, socket.socket(type=socket.SOCK_DGRAM) as udp:
        tcp.bind(("127.0.0.1", 0))
        port = tcp.getsockname()[1]
        udp.bind(("127.0.0.1", port))
        return port


class HTTPFixture(socketserver.StreamRequestHandler):
    def handle(self):
        self.connection.settimeout(5)
        request = self.rfile.readline()
        while self.rfile.readline() not in (b"\r\n", b"\n", b""):
            pass
        if request.startswith(b"CONNECT "):
            authority = request.split()[1]
            # Background HTTPS probes also traverse TUN. Do not count them
            # as HTTP traffic or try to read a TLS handshake as HTTP headers.
            if authority.endswith(b":443"):
                self.wfile.write(b"HTTP/1.1 403 Forbidden\r\nContent-Length: 0\r\nConnection: close\r\n\r\n")
                return
            self.wfile.write(b"HTTP/1.1 200 Connection Established\r\n\r\n")
            self.wfile.flush()
            request = self.rfile.readline().split()
            if len(request) != 3 or request[0] != b"GET":
                return
            while self.rfile.readline() not in (b"\r\n", b"\n", b""):
                pass
            self.server.connects.append((authority.decode(), request[1].decode()))
        body = b"lazyclash-scope-fixture\n"
        self.wfile.write(b"HTTP/1.1 200 OK\r\nContent-Length: " +
                         str(len(body)).encode() + b"\r\nConnection: close\r\n\r\n" + body)


class DNSFixture(socketserver.DatagramRequestHandler):
    def handle(self):
        query = self.rfile.read()
        if len(query) < 12:
            return
        offset = 12
        while query[offset]:
            offset += query[offset] + 1
        question = query[12:offset + 5]
        self.server.queries += 1
        response = query[:2] + b"\x81\x80\x00\x01\x00\x01\x00\x00\x00\x00" + question
        qtype = int.from_bytes(question[-4:-2], "big")
        address = socket.inet_pton(socket.AF_INET6, "2001:db8::77") if qtype == 28 else socket.inet_aton("203.0.113.77")
        response += struct.pack("!HHHIH", 0xc00c, qtype, 1, 60, len(address)) + address
        self.wfile.write(response)


class OrbStackServiceDefaults:
    """Temporarily remove OrbStack's global weakening of unit sandbox settings.

    The production ownership check intentionally rejects this drop-in. Existing
    services are never restarted; only the test units are started while absent.
    """
    def __init__(self, token):
        self.path = Path("/run/systemd/system/service.d/zzz-lxc-service.conf")
        self.saved = Path("/run/lazyclash-scopes-env-" + token)
        self.digest = None
        self.generator = Path("/etc/systemd/system-generators/lxc")
        self.generator_digest = None
        self.moved = False

    def suspend(self):
        present = run(["sudo", "-n", "test", "-e", self.path], success=None)
        if present.returncode != 0:
            return
        content = run(["sudo", "-n", "cat", self.path]).stdout
        # OrbStack's LXC generator adds these two lines in this order on
        # systemd 254–255 (including Ubuntu 24.04). Match the whole file.
        version = int(run(["systemctl", "--version"]).stdout.split()[1])
        expected = (b"[Service]\nProcSubset=all\nProtectProc=default\nProtectControlGroups=no\n"
                    b"ProtectKernelTunables=no\nNoNewPrivileges=no\nLoadCredential=\n")
        if 254 <= version < 256:
            expected += b"PrivateNetwork=no\n"
        expected += (b"ProtectHome=no\nProtectSystem=no\nPrivateDevices=no\nPrivateTmp=no\n"
                     b"ProtectKernelLogs=no\nProtectKernelModules=no\nReadWritePaths=\nReadOnlyPaths=\n")
        if 254 <= version < 256:
            expected += b"ImportCredential=\n"
        assert content == expected, "Unknown global service drop-in; test environment was not changed"
        self.digest = hashlib.sha256(content).hexdigest()
        generator = run(["sudo", "-n", "cat", self.generator]).stdout
        assert b"fix_systemd_override_unit" in generator and b"zzz-lxc-service.conf" in generator
        self.generator_digest = hashlib.sha256(generator).hexdigest()
        code = """import os,shutil,stat,sys
p,d,g=sys.argv[1:]
for path in (p,g):
 s=os.lstat(path)
 assert stat.S_ISREG(s.st_mode) and s.st_uid==0 and not s.st_mode&0o022
os.mkdir(d,0o700)
shutil.copy2(g,d+'/lxc-generator')
try:
 os.unlink(g)
 os.rename(p,d+'/saved.conf')
except BaseException:
 if not os.path.lexists(g): shutil.copy2(d+'/lxc-generator',g)
 os.unlink(d+'/lxc-generator')
 os.rmdir(d)
 raise
"""
        run(["sudo", "-n", "python3", "-c", code, self.path, self.saved, self.generator])
        self.moved = True
        run(["sudo", "-n", "systemctl", "daemon-reload"])
        run(["sudo", "-n", "test", "-e", self.path], success=False)
        print("Dedicated VM: saved OrbStack global service drop-in and its generator for strict unit verification", flush=True)

    def restore(self):
        if not self.moved:
            return
        content = run(["sudo", "-n", "cat", self.saved / "saved.conf"]).stdout
        assert hashlib.sha256(content).hexdigest() == self.digest, "Saved VM drop-in changed; refusing to overwrite"
        generator = run(["sudo", "-n", "cat", self.saved / "lxc-generator"]).stdout
        assert hashlib.sha256(generator).hexdigest() == self.generator_digest, "Saved LXC generator changed"
        code = """import os,shutil,sys
p,d,g=sys.argv[1:]
assert not os.path.lexists(g)
if os.path.lexists(p):
 assert open(p,'rb').read()==open(d+'/saved.conf','rb').read()
 os.unlink(p)
os.rename(d+'/saved.conf',p)
shutil.copy2(d+'/lxc-generator',g)
os.unlink(d+'/lxc-generator')
os.rmdir(d)
"""
        run(["sudo", "-n", "python3", "-c", code, self.path, self.saved, self.generator])
        run(["sudo", "-n", "systemctl", "daemon-reload"])
        content = run(["sudo", "-n", "cat", self.path]).stdout
        assert hashlib.sha256(content).hexdigest() == self.digest, "Restored VM drop-in digest differs"
        generator = run(["sudo", "-n", "cat", self.generator]).stdout
        assert hashlib.sha256(generator).hexdigest() == self.generator_digest, "Restored LXC generator digest differs"
        self.moved = False
        print("OrbStack global service drop-in and generator restored with original digests; existing services were not restarted", flush=True)


class Instance:
    def __init__(self, work, name, root=False, home=None, binary="lazyclash"):
        self.root = root
        self.name = name
        self.home = Path(home) if home else Path("/var/lib/lazyclash") / name
        prefix = ["sudo", "-n"] if root else []
        product_env = prefix if root else ["env", f"XDG_DATA_HOME={self.home.parent}"]
        self.fixture = product_env + [str(work / "lazyclash-fixture"), "--home", str(self.home), "--service-name", name, "--product-paths"]
        self.command = product_env + [str(work / binary), "--lang", "en"]
        self.owned = False
        self.account = "lc-" + hashlib.sha256(name.encode()).hexdigest()[:12] if root else None
        self.unit = (Path("/etc/systemd/system") if root else Path.home() / ".config/systemd/user") / (name + ".service")

    def cli(self, *args, success=True):
        return run(self.command + list(args), success=success)

    def use_case(self, *args, success=True):
        return run(self.fixture + list(args), success=success)

    def status(self):
        return json.loads(self.cli("status", "--json").stdout)

    def ctl(self, *args):
        return run((["sudo", "-n"] if self.root else []) + ["systemctl"] + ([] if self.root else ["--user"]) + list(args))

    def install(self, binary):
        assert self.ctl("show", self.name, "--property=LoadState", "--value").stdout.strip() == b"not-found"
        assert run(["sudo", "-n", "test", "-e", self.unit], success=False).returncode != 0
        for path in (self.home, self.unit):
            run(["sudo", "-n", "test", "-L", path], success=False)
        run(["sudo", "-n", "test", "-e", self.home], success=False)
        if self.root:
            run(["getent", "passwd", self.account], success=False)
            run(["getent", "group", self.account], success=False)
        self.owned = True
        self.cli("core", "install", "--bin", binary)

    def ports(self, mixed=None, controller=None):
        mixed = mixed or available_port()
        fields = ["--mixed-port", str(mixed)]
        if controller is not None:
            fields += ["--controller-port", str(controller)]
        self.use_case("settings", "ports", *fields)
        return mixed

    def process(self):
        pid = int(self.ctl("show", self.name, "--property=MainPID", "--value").stdout)
        raw = run(["sudo", "-n", "cat", "/proc/%d/status" % pid]).stdout.decode()
        values = dict(line.split(":", 1) for line in raw.splitlines() if ":" in line)
        effective = int(values["CapEff"], 16)
        if not self.root:
            assert int(values["CapPrm"], 16) == effective, "Unexpected permitted user core capabilities"
            assert int(values["CapInh"], 16) == 0, "User core inherited manager capabilities"
            assert int(values["CapAmb"], 16) == 0, "Unexpected ambient user core capabilities"
        return pid, int(values["Uid"].split()[0]), effective

    def cleanup(self):
        if not self.owned:
            return
        present = run(["sudo", "-n", "test", "-f", self.unit], success=None).returncode == 0
        if present:
            unit = run(["sudo", "-n", "cat", self.unit]).stdout.decode()
            if self.root:
                assert str(self.home / "installation/runtime") in unit, "Dedicated system unit ownership changed"
            else:
                assert matches_user_unit(unit, self.home, self.name), "Dedicated user unit ownership changed"
            authorized = not self.root and protected_core().exists()
            # The uninstall transaction must stop even an active TUN and retire
            # the privileged image, with no preceding standalone revocation.
            self.cli("core", "uninstall", "--yes")
            if not self.root:
                assert not protected_core().exists(), "Authorized image survived uninstall"
                if authorized:
                    slot = Path("/var/lib/lazyclash/owners") / str(os.getuid())
                    assert not slot.exists(), "Revoked account kept a writable TUN ownership slot"
        assert self.ctl("show", self.name, "--property=LoadState", "--value").stdout.strip() == b"not-found"
        if self.root:
            run(["sudo", "-n", "rm", "-rf", "--", self.home])
            account = run(["getent", "passwd", self.account], success=None)
            if account.returncode == 0:
                run(["sudo", "-n", "/usr/sbin/userdel", self.account])
        else:
            run(["rm", "-rf", "--", self.home])
        self.owned = False


def protected_core():
    return Path("/var/lib/lazyclash/cores") / str(os.getuid()) / "mihomo"


def enable_tun(instance, success=True):
    return instance.use_case("tun", "on", "--scope", "host", "--confirm-host", success=success)


def check_foreign_rule(instance):
    # Reserve a priority in this fixture's native rule range. Never delete a
    # rule that was already present at preflight.
    ip = ["sudo", "-n", ip_command(), "-4", "rule"]
    existing = json.loads(run([ip_command(), "-j", "-N", "-4", "rule", "show"]).stdout)
    assert not any(rule.get("priority") == 9000 for rule in existing)
    selector = ["priority", "9000", "to", "192.0.2.72/32", "lookup", "2022"]
    before = instance.process()
    run([*ip, "add", *selector])
    try:
        conflict = enable_tun(instance, success=False)
        assert b"9000" in conflict.stderr
        assert instance.process() == before and not instance.status()["TUN"]
    finally:
        run([*ip, "delete", *selector])


def check_network_namespace(user):
    # The same login can reach its systemd bus and filesystem Unix sockets
    # across network namespaces. It must never close the original listener
    # while holding an unrelated namespace's operation lock.
    private = ["sudo", "-n", "unshare", "--net", "--"]
    if run([*private, "true"], success=None).returncode:
        print("Separate network namespace unavailable in this VM", flush=True)
        return
    before = user.status()
    assert before["TUNActual"] and not user.root
    uid = os.getuid()
    runtime = os.environ.get("XDG_RUNTIME_DIR") or f"/run/user/{uid}"
    command = [*private, "sudo", "-n", "-u", f"#{uid}", "env",
               f"HOME={Path.home()}", f"XDG_RUNTIME_DIR={runtime}",
               f"DBUS_SESSION_BUS_ADDRESS=unix:path={runtime}/bus"]
    rejected = run([*command, *user.fixture, "tun", "off"], success=False)
    assert b"network namespace" in rejected.stderr, "Expected a namespace refusal before changing TUN"
    after = user.status()
    assert after["TUNActual"] and after["Generation"] == before["Generation"]
    assert after["TUNOwner"] == before["TUNOwner"]
    print("A different network namespace could not disable the authorized user service's TUN", flush=True)


def check_live_tun_observation(instance):
    before = instance.status()
    assert before["TUNActual"]
    owner = before["TUNOwner"]
    device, index = owner["device"], owner["index"]
    ip = ["sudo", "-n", ip_command()]

    def verify_fault():
        status = instance.status()
        assert status["TUN"] and status["TUNActual"] is None and status["TUNNetworkError"]
        assert status["Service"]["PID"] == owner["pid"] and status["TUNOwner"] == owner

    # Change only the fixture's own interface. Recheck the kernel identity
    # before restoring it, even if status failed during the observation.
    assert socket.if_nametoindex(device) == index
    mtu = int((Path("/sys/class/net") / device / "mtu").read_text())
    assert mtu == 1450
    run([*ip, "link", "set", "dev", device, "mtu", "1400"])
    try:
        verify_fault()
    finally:
        assert socket.if_nametoindex(device) == index
        run([*ip, "link", "set", "dev", device, "mtu", str(mtu)])
    assert instance.status()["TUNActual"]

    # Extra lookups referencing this table invalidate the activation
    # snapshot even when the original default routes still exist.
    rules = json.loads(run([*ip, "-j", "-N", "-4", "rule", "show"]).stdout)
    assert not any(rule.get("priority") == 8997 for rule in rules)
    selector = ["priority", "8997", "to", "192.0.2.72/32", "lookup", str(owner["table"])]
    run([*ip, "-4", "rule", "add", *selector])
    try:
        verify_fault()
        instance.use_case("tun", "off", success=False)
        verify_fault()
    finally:
        run([*ip, "-4", "rule", "delete", *selector])
    assert instance.status()["TUNActual"] and instance.process()[0] == owner["pid"]
    print("Live MTU and policy drift detected, foreign lookup preserved and same core healthy after restoration", flush=True)


def assert_policy_released(family):
    rules = json.loads(run([ip_command(), "-j", family, "rule", "show"]).stdout)
    assert not any(9000 <= rule.get("priority", -1) <= 9010 or
                   str(rule.get("table", "")) == "2022" for rule in rules), "TUN rule survived stop"
    routes = json.loads(run([ip_command(), "-j", family, "route", "show", "table", "all"]).stdout)
    assert not any(str(route.get("table", "")) == "2022" for route in routes), "TUN route survived stop"


def assert_tun_released(instance, device="Meta"):
    assert not (Path("/sys/class/net") / device).exists(), "TUN interface survived stop"
    for family in ("-4", "-6"):
        assert_policy_released(family)
    uid = 0 if instance.root else os.getuid()
    namespace = os.stat("/proc/self/ns/net").st_ino
    assert not (Path("/var/lib/lazyclash/owners") / str(uid) / f"net-{namespace}.json").exists()


def assert_subscription_generations(instance):
    stats = json.loads(instance.use_case("generation-stats").stdout)
    assert stats["Count"] == stats["SourceCopies"] == 2 and not stats["Incomplete"], stats
    assert stats["Current"] == stats["History"] == 1 and stats["Recovery"] == stats["Unverified"] == 0, stats


def assert_private_controller(instance, mixed):
    status = instance.status()
    path = instance.home / "installation" / "runtime" / "control.sock"
    assert status["ControlSocket"] == str(path)
    assert not status["Controller"] and not status["APIError"]
    assert status["RunningVersion"]
    listen_info = run(["sudo", "-n", "ss", "-ltnpH"]).stdout.decode()
    pid = status["Service"]["PID"]
    owned_tcp_ports = {int(line.split()[3].rsplit(":", 1)[-1])
                       for line in listen_info.splitlines() if f"pid={pid}," in line}
    assert owned_tcp_ports == {mixed}, owned_tcp_ports

    owner = ["sudo", "-n"] if instance.root else []
    mode = run(owner + ["stat", "-c", "%a %u", path.parent]).stdout.split()
    assert mode == [b"700", str(instance.process()[1]).encode()], mode
    request = ["curl", "--noproxy", "*", "-fsS", "--max-time", "5",
               "--unix-socket", str(path), "http://localhost/version"]
    assert json.loads(run(owner + request).stdout)["version"] == status["RunningVersion"]
    outsider = [] if instance.root else ["sudo", "-n", "-u", "nobody"]
    code = """import errno, socket, sys
with socket.socket(socket.AF_UNIX) as conn:
    try:
        conn.connect(sys.argv[1])
    except OSError as error:
        assert error.errno == errno.EACCES, error
    else:
        raise AssertionError("unrelated UID reached the control socket")
"""
    run(outsider + ["python3", "-c", code, path])


def replace_private_bytes(path, content):
    code = "import sys; p=sys.argv[1]; f=open(p,'wb'); f.write(sys.stdin.buffer.read()); f.close()"
    result = subprocess.run(["sudo", "-n", "python3", "-c", code, str(path)], input=content,
                            stdout=subprocess.PIPE, stderr=subprocess.PIPE, timeout=10)
    assert result.returncode == 0, "Could not restore private fixture configuration"


def open_tun_confirmation(terminal, user=False, chinese=False):
    title = "授权虚拟网卡" if chinese else "Authorize TUN"
    label = "虚拟网卡" if chinese else "Host TUN"

    def toggle():
        return (terminal.screen.setting_control(label, "██░░") or
                terminal.screen.setting_control(label, "\ue0b6\ue0b4 \ue0b4"))

    for _ in range(18):
        terminal.settle()
        if toggle() or "Enter Review enabling TUN" in terminal.screen.text():
            break
        terminal.mouse_event(65, 59, 11)
    else:
        raise AssertionError("Overview did not reveal the TUN action\n"+terminal.screen.text())

    # A status refresh can move the switch after cancelling a previous
    # dialog. Re-read its position in the latest frame. Only repeat a
    # click on a visible off switch, never Enter or a confirmation.
    for attempt in range(3):
        if title in terminal.screen.text():
            break
        point = toggle()
        if point:
            terminal.click(*point)
        elif not attempt and "Enter Review enabling TUN" in terminal.screen.text():
            terminal.key(b"\r")
        try:
            terminal.wait(title, timeout=20)
            break
        except AssertionError:
            if terminal.closed or attempt == 2 or not toggle():
                raise
            terminal.settle()
    terminal.wait("sudo" if user else "CAP_NET_ADMIN")


def check_chinese_tun_confirmation(instance, terminal_class, work):
    from pty_driver import StyledScreen
    role = "root" if instance.root else "user"
    columns, rows = (120, 36) if instance.root else (80, 24)
    terminal = terminal_class([*instance.command[:-1], "zh-Hans"], columns=columns, rows=rows,
                              screen_type=StyledScreen, environment={"NO_COLOR": None, "COLORTERM": "truecolor"})
    try:
        terminal.wait("概览", timeout=120)
        terminal.wait("运行中", timeout=120)
        open_tun_confirmation(terminal, user=not instance.root, chinese=True)
        terminal.settle()
        assert "取消" in terminal.screen.text()
        action = "授权并开启"
        terminal.wait_until(lambda: action in terminal.screen.text().replace(action + "？", ""),
                            "Missing TUN confirmation button")
        # Save only visible fixture cells, never terminal input or sudo output.
        screen = terminal.screen
        path = work / f"pty-{role}-tun-zh-{columns}x{rows}.json"
        path.write_text(json.dumps({"cells": screen.cells, "styles": screen.styles, "columns": columns, "rows": rows}))
        terminal.key(b"\r")
        terminal.wait_absent("授权虚拟网卡")
        terminal.exit()
    finally:
        terminal.cleanup()


def tun_dns_query(qtype):
    # Repeated checks must reach the fixture even when Mihomo cached an earlier reply.
    label = uuid.uuid4().hex.encode()
    question = bytes([len(label)]) + label + b"\x07invalid\x00" + struct.pack("!HH", qtype, 1)
    packet = b"\x12\x34\x01\x00\x00\x01\x00\x00\x00\x00\x00\x00" + question
    with socket.socket(type=socket.SOCK_DGRAM) as client:
        client.settimeout(10)
        client.sendto(packet, ("203.0.113.53", 53))
        response, _ = client.recvfrom(4096)
    assert response[:2] == packet[:2] and response[3] & 0x0f == 0
    return response


def check_tun_dns(dns):
    previous = dns.queries
    assert socket.inet_aton("203.0.113.77") in tun_dns_query(1)
    assert dns.queries > previous


def check_dns_probe(instance, active):
    # Hosts resolves localhost to loopback. Mihomo must query our fixture
    # independently, even with a non-default virtual network.
    result = json.loads(instance.use_case("dns-probe", "localhost").stdout)
    system, core = result["System"], result["Core"]
    context = f"system={instance.root}, TUN={active}"
    assert system["Status"] == "ok", f"System localhost lookup returned {system['Status']} ({context})"
    assert "127.0.0.1" in system["Answer"].split(", "), f"Missing loopback hosts entry ({context})"
    if active:
        assert core["Status"] == "ok", f"Mihomo lookup returned {core['Status']} ({context})"
        assert core["Answer"] == "203.0.113.77", f"Unexpected Mihomo DNS fixture answer ({context})"
    else:
        assert core["Status"] == "skipped" and not core["Answer"], f"Unexpected core lookup ({context})"
    print(f"Independent hosts and Mihomo DNS results verified ({context})", flush=True)


def has_ipv6_route():
    # Check before the first managed device is created. No DNS or packet I/O.
    try:
        with socket.socket(socket.AF_INET6, socket.SOCK_DGRAM) as client:
            client.connect(("2606:4700:4700::1111", 443))
            return client.getsockname()[0] not in ("::", "::1")
    except OSError:
        return False


def check_tun_family(instance, fixture, dns, has_ipv6):
    status = instance.status()
    assert status["TUN"] and status["TUNActual"], status.get("TUNError")
    assert status["TUNIPv4Only"] == (not has_ipv6)
    assert status["Capabilities"]["tun_authorized"]
    owner = status["TUNOwner"]
    device = owner["device"]
    assert owner["phase"] == "active" and owner["pid"] == status["Service"]["PID"]
    assert owner["uid"] == (0 if instance.root else os.getuid())
    assert owner["namespace"] == os.readlink("/proc/self/ns/net")
    assert owner["pid_namespace"] == os.readlink("/proc/self/ns/pid")
    assert owner["index"] == socket.if_nametoindex(device)
    assert instance.process()[2] == 1 << 12
    addresses = json.loads(run([ip_command(), "-j", "addr", "show", "dev", device]).stdout)[0]["addr_info"]
    assert any(a["family"] == "inet" for a in addresses)
    assert any(a["family"] == "inet6" and a["scope"] == "global" for a in addresses) == has_ipv6
    if not has_ipv6:
        assert_policy_released("-6")
        if run([ip_command(), "-6", "route", "get", TUN_HTTP_V6], success=None).returncode != 0:
            # A client with an AAAA record but no IPv6 uplink must fall back
            # to the direct IPv4 destination without forcing curl -4.
            port = fixture.server_address[1]
            path = "/dual-" + uuid.uuid4().hex
            response = run(["curl", "--noproxy", "*", "-fsS", "--max-time", "20",
                            "--resolve", f"dual.invalid:{port}:[{TUN_HTTP_V6}],127.0.0.1",
                            f"http://dual.invalid:{port}{path}"])
            assert response.stdout == b"lazyclash-scope-fixture\n"
            assert all(target != path for _, target in fixture.connects)
    # Exercise real HTTP clients under three accounts. The targets belong to
    # documentation prefixes. Only the local HTTP proxy fixture can answer.
    for uid, prefix in ((os.getuid(), []), (0, ["sudo", "-n"]), (65534, ["sudo", "-n", "-u", "nobody"])):
        for addr in (TUN_HTTP_V4, TUN_HTTP_V6):
            route = run([ip_command(), "-j", "route", "get", addr, "uid", uid], success=None)
            selected = route.returncode == 0 and json.loads(route.stdout)[0]["dev"] == device
            if ":" in addr and not has_ipv6:
                assert not selected
                continue
            assert selected, (uid, device, addr)
            host = f"[{addr}]" if ":" in addr else addr
            path = "/family-" + uuid.uuid4().hex
            response = run([*prefix, "curl", "--noproxy", "*", "-fsS", "--max-time", "20", f"http://{host}{path}"])
            assert response.stdout == b"lazyclash-scope-fixture\n"
            assert (host + ":80", path) in fixture.connects, (uid, device, addr, "missing CONNECT")
    check_tun_dns(dns)
    aaaa = tun_dns_query(28)
    if status["CoreSettings"]["ipv6"] == "off":
        # Mihomo suppresses AAAA answers when IPv6 is disabled globally.
        assert int.from_bytes(aaaa[6:8], "big") == 0
    else:
        # An IPv4-only TUN on its own must not suppress DNS replies.
        assert socket.inet_pton(socket.AF_INET6, "2001:db8::77") in aaaa
    family = "dual-stack" if has_ipv6 else "IPv4-only"
    print(f"Native {device} {family} routes, DNS and host-wide HTTP for user, nobody and root passed", flush=True)


@contextmanager
def user_install(work):
    """Exercise the documented offline install in the disposable user's real home."""
    binary = Path.home() / ".local/bin/lazyclash"
    if binary.is_symlink() or binary.exists():
        raise RuntimeError("Use a disposable VM account without an existing user installation")
    subprocess.run(["install", "-Dm", "0755", "--", work / "lazyclash", binary], check=True)
    original = binary.lstat()
    try:
        assert original.st_uid == os.getuid()
        yield binary
    finally:
        if not os.path.samestat(original, binary.lstat()):
            raise RuntimeError("The user executable changed during scope tests")
        binary.unlink()


def apply_fixture(instance, profile):
    instance.use_case("profile", "add", profile, "--name", "scope-fixture")
    profiles = json.loads(instance.use_case("profile", "list").stdout)
    profile_id = next(p["id"] for p in profiles if p["name"] == "scope-fixture")
    instance.use_case("profile", "apply", profile_id)
    return profile_id


def wait_tun_grant(instance, terminal):
    # Both grant scenarios use the native default device and preflight its
    # absence. A transient notification can be missed when the PTY is redrawn
    # after sudo. Keep draining it while independently checking the committed
    # grant and running core, including the verified interface and routes.
    def committed():
        if not Path("/sys/class/net/Meta").exists():
            return False
        status = instance.status()
        return (status["Service"]["Active"] and status["TUN"] and status["TUNActual"]
                and status["Capabilities"]["tun_authorized"])

    with ThreadPoolExecutor(1) as pool:
        confirmed = pool.submit(wait, committed, timeout=420)
        terminal.wait_until(confirmed.done, "First TUN authorization did not finish", timeout=480)
        assert confirmed.result()
    terminal.wait("Overview", timeout=120)
    terminal.wait_absent("Waiting for system authorization", timeout=120)


def grant_in_tui(instance, terminal_class, work):
    before = instance.process()
    assert before[1] > 0 and before[2] == 0
    original = instance.status()
    assert original["Generation"] and not original["TUN"] and not original["Capabilities"]["tun_authorized"]
    role = "root" if instance.root else "user"

    def confirm_cancellation():
        status = instance.status()
        assert not status["TUN"] and not status["Capabilities"]["tun_authorized"]
        assert status["Generation"] == original["Generation"] and instance.process() == before

    print(f"Reviewing {role} authorization through the Chinese and English TUI", flush=True)
    check_chinese_tun_confirmation(instance, terminal_class, work)
    confirm_cancellation()
    # Finish each PTY before making blocking status queries. Otherwise a
    # slow manager can fill its unread output and leave us clicking on a
    # stale frame. Open a new session to verify cancellation persisted.
    for columns, rows, approve in ((80, 24, False), (120, 36, False), (120, 36, True)):
        terminal = terminal_class(instance.command, columns=columns, rows=rows)
        try:
            terminal.wait("Overview", timeout=120)
            terminal.wait("Running", timeout=120)
            open_tun_confirmation(terminal, user=not instance.root)
            terminal.wait("Authorize and enable")
            if approve:
                terminal.key(b"\t\r")
                wait_tun_grant(instance, terminal)
            else:
                (work / f"pty-{role}-tun-{columns}x{rows}.txt").write_text(terminal.screen.text())
                terminal.key(b"\r")
                terminal.wait_absent("Authorize TUN")
            terminal.exit()
        finally:
            terminal.cleanup()
        if not approve:
            confirm_cancellation()
            print(f"{role} default cancellation at {columns}x{rows} preserved the generation and unprivileged core", flush=True)
    status = instance.status()
    assert status["TUN"] and status["TUNActual"] and status["Capabilities"]["tun_authorized"]
    process = instance.process()
    assert process[0] != before[0] and process[1:] == (before[1], 1 << 12)
    unit = run(["sudo", "-n", "cat", instance.unit]).stdout
    assert b"CAP_NET_RAW" not in unit
    if instance.root:
        assert b"AmbientCapabilities=CAP_NET_ADMIN" in unit and b"NoNewPrivileges=true" in unit
    else:
        core = protected_core()
        assert matches_user_unit(unit.decode(), instance.home, instance.name)
        assert b"NoNewPrivileges=false" in unit and core.stat().st_uid == 0
        run(["sudo", "-n", "test", f"/proc/{process[0]}/exe", "-ef", core])
        assert not (instance.home / "installation/mihomo").exists()
        assert run(["sudo", "-n", "getcap", core]).stdout.split()[-1] == b"cap_net_admin=ep"
        run(["sudo", "-n", "-u", "nobody", "test", "-x", core], success=False)
    print(f"{role} PTY default cancellation, explicit grant, non-root identity and CAP_NET_ADMIN passed", flush=True)


def check_profile_address_family(user, fixture, dns, has_ipv6):
    from e2e_instance import UnixHTTPConnection

    before = user.process()
    # An explicit empty list belongs only to this override. Clearing the
    # override should restore host detection without changing the switch.
    for data, dual in ((b"tun: {enable: false, inet6-address: []}\n", False), (b"", has_ipv6)):
        subprocess.run([*user.fixture, "profile", "edit-overrides", ""],
                       input=data, stdout=subprocess.PIPE, stderr=subprocess.PIPE,
                       check=True, timeout=480)
        assert user.process() == before
        check_tun_family(user, fixture, dns, dual)
        # A global switch must preserve the applied profile's explicit [].
        # Once cleared, automatic addressing must survive the same round trip.
        for value in ("off", "on"):
            user.use_case("settings", "core", "ipv6", value)
            status = user.status()
            assert status["CoreSettings"]["ipv6"] == value and user.process() == before
            with closing(UnixHTTPConnection(status["ControlSocket"])) as conn:
                conn.request("GET", "/configs")
                response = conn.getresponse()
                assert response.status == 200 and json.load(response)["ipv6"] is (value == "on")
            check_tun_family(user, fixture, dns, dual and value == "on")
    print("Global IPv6 hot reload preserved the override and restored automatic addressing on the same core", flush=True)


def check_hot_switch(user, mixed):
    from geodata_e2e import established_udp

    before, unit = user.process(), user.unit.read_bytes()
    # Keep both ordinary proxy transports open through every off/on cycle.
    with socket.create_server(("127.0.0.1", 0)) as target, socket.create_connection(("127.0.0.1", mixed), timeout=10) as client:
        target.settimeout(10)
        addr = "127.0.0.1:%d" % target.getsockname()[1]
        client.sendall(f"CONNECT {addr} HTTP/1.1\r\nHost: {addr}\r\n\r\n".encode())
        response = http.client.HTTPResponse(client, method="CONNECT")
        response.begin()
        assert response.status == 200
        client.sendall(b"A")
        dest, _ = target.accept()
        with dest, established_udp(mixed) as check_udp:
            dest.settimeout(10)
            assert dest.recv(1) == b"A"
            for _ in range(20):
                user.use_case("tun", "off")
                assert_tun_released(user)
                assert user.process() == before
                client.sendall(b"B")
                assert dest.recv(1) == b"B"
                check_udp()
                enable_tun(user)
                assert user.process() == before and user.unit.read_bytes() == unit
                dest.sendall(b"C")
                assert client.recv(1) == b"C"
                check_udp()
        response.close()
    print("Twenty native TUN off/on cycles kept the PID, user unit, CONNECT session and SOCKS5 UDP mapping", flush=True)


def check_handoff(user, root, other):
    # Both are authorized and running. Starting an inactive third instance
    # with a saved true policy cannot steal the current listener.
    before = user.process(), root.process()
    enable_tun(user, success=False)
    other.use_case("tun", "grant")
    other.cli("core", "start")
    dormant = other.status()
    assert dormant["TUN"] and not dormant["TUNActual"] and dormant["Service"]["Active"]
    assert dormant["TUNOccupied"] and dormant["TUNOwner"]["pid"] == before[1][0]
    other.use_case("tun", "off")
    root.use_case("tun", "off")
    with ThreadPoolExecutor(2) as pool:
        attempts = list(pool.map(lambda instance: enable_tun(instance, success=None), (user, root)))
    assert sum(a.returncode == 0 for a in attempts) == 1
    winner, loser = (user, root) if attempts[0].returncode == 0 else (root, user)
    assert winner.status()["TUNActual"] and not loser.status()["TUNActual"]
    winner.use_case("tun", "off")
    assert_tun_released(winner)
    enable_tun(loser)
    assert loser.status()["TUNActual"]
    loser.use_case("tun", "off")
    assert (user.process(), root.process()) == before
    enable_tun(other)
    assert other.status()["TUNActual"]
    other.cli("core", "stop")
    assert_tun_released(other)
    other.use_case("tun", "off")
    print("Concurrent activation, occupied startup and native handoff without restarting either core passed", flush=True)


def check_recovery(root, fixture, dns, has_ipv6):
    enable_tun(root)
    pid, _, _ = root.process()
    root.ctl("kill", "--kill-who=main", "--signal=SIGKILL", root.name)
    wait(lambda: int(root.ctl("show", root.name, "--property=MainPID", "--value").stdout) not in (0, pid))
    wait(lambda: root.status()["TUNActual"])
    check_tun_family(root, fixture, dns, has_ipv6)
    print("Verified system policy cleanup and cold activation after SIGKILL", flush=True)
    config_path = root.home / "installation/current/config.yaml"
    original_config = run(["sudo", "-n", "cat", config_path]).stdout
    try:
        replace_private_bytes(config_path, original_config + b"\ninvalid: [\n")
        root.cli("core", "stop", success=False)
        assert int(root.ctl("show", root.name, "--property=MainPID", "--value").stdout) == 0
        assert_tun_released(root)
    finally:
        replace_private_bytes(config_path, original_config)
    assert not root.status()["Service"]["Active"]
    root.use_case("tun", "off")
    root.cli("core", "start")
    assert root.process()[2] == 1 << 12
    root.use_case("tun", "revoke")
    assert root.process()[2] == 0 and not root.status()["Capabilities"]["tun_authorized"]
    print("Corrupt-config stop, permission retention and explicit system revocation passed", flush=True)


def check_previous_installation(work, binary, root):
    """Exercise a real old release in the same disposable guest as the new package."""
    name = "lazyclash-mihomo"
    home = None if root else work / "user-data/lazyclash"
    previous = Instance(work, name, root, home, "lazyclash-previous")
    current = Instance(work, name, root, home, "lazyclash" if root else binary)
    assert previous.cli("--version").stdout.strip() == b"v0.3.0"
    previous.install(work / "mihomo")
    current.owned = previous.owned
    try:
        previous.cli("core", "enable")
        previous.cli("core", "start")
        before = previous.status()["Service"]
        base = current.home / "installation"

        def file_id(path):
            return run(["sudo", "-n", "stat", "-Lc", "%d:%i", path]).stdout

        core = file_id(base / "mihomo")
        config = run(["sudo", "-n", "sha256sum", base / "current/config.yaml"]).stdout
        registration = base / "instance.json"
        old = json.loads(run(["sudo", "-n", "cat", registration]).stdout)
        assert old.pop("tun_key")
        after = current.status()
        assert after["Installed"] and not after["TUN"] and not after["Capabilities"]["tun_authorized"]
        assert before["Active"] and after["Service"]["Active"] and after["Service"]["Enabled"]
        assert before["PID"] == after["Service"]["PID"] != 0
        assert file_id(base / "mihomo") == core
        assert run(["sudo", "-n", "sha256sum", base / "current/config.yaml"]).stdout == config
        assert json.loads(run(["sudo", "-n", "cat", registration]).stdout) == old
        generation = file_id(base / "current")
        current.cli("core", "restart")
        assert current.status()["Service"]["Active"] and file_id(base / "current") == generation
        assert current.process()[2] == 0
    finally:
        current.cleanup()
    print("Verified v0.3.0 in-place upgrade in %s scope" % ("system" if root else "user"), flush=True)


def main():
    def interrupted(_signum, _frame):
        raise KeyboardInterrupt("Scope test interrupted; restoring dedicated resources")
    signal.signal(signal.SIGTERM, interrupted)
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--work", type=Path, required=True)
    parser.add_argument("--other-name", required=True)
    parser.add_argument("--proxy-only", action="store_true")
    parser.add_argument("--ui-tun-only", action="store_true")
    parser.add_argument("--geodata-only", action="store_true")
    parser.add_argument("--check-upgrade", action="store_true")
    args = parser.parse_args()
    work = args.work
    assert os.geteuid() != 0 and work.is_absolute() and re.fullmatch(r"lazyclash-scopes\.[A-Za-z0-9]+", work.name)
    run(["sudo", "-n", "true"])
    from e2e_instance import disposable_product_settings
    with disposable_product_settings(), user_install(work) as binary:
        if args.check_upgrade:
            for root in (False, True):
                check_previous_installation(work, binary, root)
        run_scopes(args, work, binary)


def run_scopes(args, work, binary):
    token = uuid.uuid4().hex[:12]
    user = Instance(work, "lazyclash-mihomo", home=work / "user-data/lazyclash", binary=binary)
    assert re.fullmatch(r"lazyclash-scopes-[0-9a-f]{12}", args.other_name)
    root = Instance(work, "lazyclash-mihomo", root=True)
    other = Instance(work, args.other_name, root=True, binary="lazyclash-other")
    environment = OrbStackServiceDefaults(token)
    foreign_tun = "lcf" + token[:10]
    foreign_owned = False
    fixture = socketserver.ThreadingTCPServer(("127.0.0.1", 0), HTTPFixture)
    fixture.daemon_threads = True
    fixture.connects = []
    dns = socketserver.ThreadingUDPServer(("127.0.0.1", 0), DNSFixture)
    dns.daemon_threads = True
    dns.queries = 0
    for server in (fixture, dns):
        threading.Thread(target=server.serve_forever, daemon=True).start()
    # A loopback fixture neither uses an external server nor assumes a
    # particular VM interface name. Native TUN must preserve this route.
    address = "127.0.0.1"
    has_ipv6 = has_ipv6_route()
    failure = None
    try:
        environment.suspend()
        if args.geodata_only:
            from geodata_e2e import verify_geodata
            (work / "resources-started").touch()
            # This scenario never needs a host TUN or the default system instance.
            verify_geodata((user, other), work, run, wait)
            return
        links = json.loads(run([ip_command(), "-j", "-d", "link", "show"]).stdout)
        assert not any(link.get("linkinfo", {}).get("info_kind") == "tun" for link in links), "Dedicated VM already has a TUN owner; no existing service was stopped"
        for family in ("-4", "-6"):
            assert_policy_released(family)
        assert not protected_core().exists(), "Use a disposable account without an existing TUN grant"
        print("Packaged executable: root/system and ordinary-user/user installation", flush=True)
        (work / "resources-started").touch()
        for instance in (user, root, other):
            instance.install(work / "mihomo")
        user_mixed = user.ports()
        root_mixed = root.ports()
        other.ports()
        user.cli("core", "start")
        original_pid = user.process()[0]
        alternate_xdg = work / "alternate-data"
        changed = run(["env", f"XDG_DATA_HOME={alternate_xdg}", work / "lazyclash",
                       "core", "install", "--bin", work / "mihomo"], success=False)
        assert b"restore the XDG_DATA_HOME" in changed.stderr and not alternate_xdg.exists()
        run(["env", f"XDG_DATA_HOME={user.home.parent}", f"XDG_CONFIG_HOME={work / 'alternate-config'}",
             work / "lazyclash", "core", "stop"], success=False)
        assert user.process()[0] == original_pid
        assert user.status()["Capabilities"]["scope"] == "user"
        assert root.status()["Capabilities"]["scope"] == "system"
        assert user.status()["Capabilities"]["tun"]["supported"]
        assert user.status()["Capabilities"]["tun_scope"] == "host"
        assert root.status()["Capabilities"]["tun_scope"] == "host"
        assert not user.status()["Capabilities"]["tun_authorized"]
        user.use_case("tun", "on", "--scope", "host", "--confirm-host", success=False)
        # Occupied ports must be rejected without stopping the existing owner.
        root.use_case("settings", "ports", "--mixed-port", str(user_mixed), success=False)
        assert user.status()["Service"]["Active"]
        root.cli("core", "start")
        _, uid, caps = root.process()
        assert uid != 0 and caps == 0, (uid, caps)
        _, uid, caps = user.process()
        assert uid == os.getuid() and caps == 0, (uid, caps)
        for target, peer in ((user, root), (root, user)):
            before = target.process()[0], peer.process()[0]
            target.cli("core", "enable")
            assert target.status()["Service"]["Enabled"] and not peer.status()["Service"]["Enabled"]
            target.cli("core", "disable")
            assert not target.status()["Service"]["Enabled"]
            assert (target.process()[0], peer.process()[0]) == before
        print("Autostart is scoped to the chosen instance and preserved both PIDs", flush=True)
        for port in (user_mixed, root_mixed):
            connection = http.client.HTTPConnection("127.0.0.1", port, timeout=5)
            connection.request("GET", "http://%s:%d/ordinary" % (address, fixture.server_address[1]))
            assert connection.getresponse().read() == b"lazyclash-scope-fixture\n"
            connection.close()
        assert_private_controller(user, user_mixed)
        assert_private_controller(root, root_mixed)
        print("Both scopes own private Unix control sockets, reject unrelated UIDs and open no controller TCP port", flush=True)
        print("Concurrent proxy instances, occupied-port refusal and non-root core identities verified", flush=True)
        # A root invocation with an inherited user environment must use
        # root's default data tree, not the invoking user's installation.
        result = run(["sudo", "-n", "env", "HOME=" + str(Path.home()),
                      "XDG_DATA_HOME=" + str(work / "inherited-xdg"),
                      work / "lazyclash", "status", "--json"])
        direct = run(["sudo", "-n", "env", "-i", "HOME=/root", work / "lazyclash", "status", "--json"])
        assert json.loads(result.stdout)["ControlSocket"] == json.loads(direct.stdout)["ControlSocket"] == root.status()["ControlSocket"]
        print("sudo selects the root system instance without copying or adopting user state", flush=True)
        # Root TUI must be reachable with the same packaged executable.
        import pty_driver as module
        terminal = module.Terminal(root.command, columns=120, rows=36)
        try:
            terminal.wait("Overview", timeout=120)
            terminal.settle()
            terminal.wait("System Service", timeout=90)
            terminal.wait("systemd")
            terminal.key(b"1")  # Enter Overview card browsing.
            terminal.key(b"\x1b[F")  # Reveal the live traffic card.
            terminal.wait("Core memory")
            assert "Run lazyclash as your normal user" not in terminal.text()
            terminal.exit()
        finally:
            terminal.cleanup()
        print("Root packaged TUI opens successfully (120x36)", flush=True)
        if args.proxy_only:
            print("All packaged proxy-scope scenarios passed", flush=True)
            return
        if args.ui_tun_only:
            grant_in_tui(root, module.Terminal, work)
            root.use_case("tun", "off")
            assert_tun_released(root)
            print("All packaged root TUI TUN scenarios passed", flush=True)
            return
        profile = work / "fixture.yaml"
        profile.write_text(
            "ipv6: true\n"
            "tun: {enable: true, mtu: 1400, auto-route: false, dns-hijack: []}\n"
            "dns:\n  enable: true\n  ipv6: true\n  enhanced-mode: redir-host\n"
            "  use-hosts: false\n  use-system-hosts: false\n  fake-ip-range: 198.19.0.1/16\n"
            "  nameserver: [udp://%s:%d]\n"
            "proxies:\n  - name: fixture\n    type: http\n    server: %s\n    port: %d\n"
            "proxy-groups:\n  - name: PROXY\n    type: select\n    proxies: [fixture]\n"
            'rules: ["IP-CIDR,127.0.0.0/8,DIRECT,no-resolve", "MATCH,PROXY"]\n' %
            (address, dns.server_address[1], address, fixture.server_address[1]))
        for instance in (user, root):
            instance.use_case("tun", "set", "mtu=1450", "dns-hijack=any:53,tcp://any:53")
            profile_id = apply_fixture(instance, profile)
            assert not instance.status()["TUN"], "Subscription bypassed the saved switch"
        check_dns_probe(user, False)
        grant_in_tui(user, module.Terminal, work)
        check_tun_family(user, fixture, dns, has_ipv6)
        check_dns_probe(user, True)
        check_network_namespace(user)
        check_live_tun_observation(user)
        check_profile_address_family(user, fixture, dns, has_ipv6)
        user.use_case("tun", "off")
        grant_in_tui(root, module.Terminal, work)
        check_tun_family(root, fixture, dns, has_ipv6)
        check_dns_probe(root, True)
        before = root.process()
        root.use_case("profile", "apply", profile_id)
        assert_subscription_generations(root)
        assert root.status()["TUNActual"] and root.process() == before
        check_handoff(user, root, other)
        check_foreign_rule(root)
        root.use_case("tun", "set", "device=" + foreign_tun)
        run(["sudo", "-n", ip_command(), "tuntap", "add", "dev", foreign_tun, "mode", "tun"])
        foreign_owned = True
        conflict = enable_tun(root, success=False)
        assert foreign_tun.encode() in conflict.stderr
        run(["sudo", "-n", ip_command(), "link", "delete", "dev", foreign_tun])
        foreign_owned = False
        enable_tun(root)
        assert root.status()["TUNOwner"]["device"] == foreign_tun
        root.use_case("tun", "set", "device=")
        assert root.status()["TUNOwner"]["device"] == "Meta"
        assert root.process() == before
        root.use_case("tun", "off")
        check_recovery(root, fixture, dns, has_ipv6)
        enable_tun(user)
        check_hot_switch(user, user_mixed)
        assert_subscription_generations(user)
        print("Both authorized scopes kept only the current and previous subscription generations", flush=True)
        # Cleanup exercises a live authorized user uninstall.
    except BaseException as error:
        failure = error
    finally:
        failures = []
        if foreign_owned:
            try:
                run(["sudo", "-n", ip_command(), "link", "delete", "dev", foreign_tun])
            except BaseException as error:
                failures.append("dedicated foreign TUN fixture: %s" % error)
        for instance in (other, root, user):
            try:
                instance.cleanup()
            except BaseException as error:
                failures.append("%s: %s" % (instance.name, error))
        try:
            environment.restore()
        except BaseException as error:
            failures.append("VM service defaults: %s" % error)
        for server in (fixture, dns):
            server.shutdown()
            server.server_close()
        if failures:
            raise AssertionError("Dedicated cleanup failed; preserve test directory: " + "; ".join(failures)) from failure
        (work / "cleanup-complete").touch()
        print("Dedicated units, accounts, data, fixtures and TUN resources cleaned", flush=True)
    if failure:
        raise failure
    print("All packaged service-scope scenarios passed", flush=True)


if __name__ == "__main__":
    main()

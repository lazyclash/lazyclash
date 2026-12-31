"""GeoData transactions exercised through real Mihomo and both systemd scopes."""
import errno
import hashlib
import http.client
import os
from pathlib import Path
import socket
import subprocess
import threading
import time
from contextlib import ExitStack, contextmanager
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

from pty_driver import Terminal


def geosite(domain, category='CN'):
    # GeoSiteList.entry → GeoSite{country_code, domain} → Domain{Full, value}.
    # These fixture strings fit protobuf's single-byte length encoding.
    def field(tag, value):
        assert len(value) < 128
        return bytes([tag << 3 | 2, len(value)]) + value

    match = b'\x08\x03' + field(2, domain.encode())
    return field(1, field(1, category.encode()) + field(2, match))


def geoip(octet, category='CN'):
    # A single /32. Each profile uses an identically named CN list plus one
    # private list whose absence forces a change of the actual DAT file.
    assert len(category) == 2
    return (b'\x0a\x0e\x0a\x02' + category.encode() + b'\x12\x08\x0a\x04\x7f\x00\x00'
            + bytes([octet]) + b'\x10\x20')


@contextmanager
def local_sources(address='127.0.0.1'):
    class Handler(BaseHTTPRequestHandler):
        def do_CONNECT(self):
            # Terminate a fixture proxy tunnel here. Never dial a destination
            # supplied by a client, even on the dedicated test VM.
            if self.path not in self.server.targets or getattr(self, 'tunneled', False):
                self.send_error(403)
                return
            self.tunneled = True
            self.server.connects += 1
            self.wfile.write(b'HTTP/1.1 200 Connection established\r\n\r\n')
            self.handle_one_request()
            self.close_connection = True

        def do_GET(self):
            if self.path == '/stream':
                self.wfile.write(b'HTTP/1.1 200 OK\r\n\r\n')
                while data := self.rfile.readline():
                    self.wfile.write(data)
                return
            data = self.server.content.get(self.path)
            self.server.requests.append(self.path)
            if self.path == self.server.held:
                self.server.entered.set()
                if not self.server.release.wait(25):
                    self.send_error(504)
                    return
            if data is None:
                self.send_error(503)
                return
            self.send_response(200)
            self.send_header('Content-Length', str(len(data)))
            self.end_headers()
            if self.path == self.server.hold_after_prefix:
                self.wfile.write(data[:65536])
                # Several real foreground actions can take longer than a
                # fixed delay. The test releases the body on success or cleanup.
                self.server.release.wait()
                data = data[65536:]
            self.wfile.write(data)

        def log_message(self, *_):
            pass

    with ThreadingHTTPServer((address, 0), Handler) as server:
        server.targets = set()
        server.connects = 0
        server.content = {'/routed': b'geodata-e2e-origin'}
        server.requests = []
        server.held = None
        server.hold_after_prefix = None
        server.entered = threading.Event()
        server.release = threading.Event()
        worker = threading.Thread(target=server.serve_forever, daemon=True)
        worker.start()
        try:
            yield server
        finally:
            server.release.set()
            server.shutdown()
            worker.join()


@contextmanager
def established_tunnel(port, origin, host):
    """Exercise the same TCP socket throughout publication, with no reconnect."""
    with socket.create_connection(('127.0.0.1', port), timeout=4) as sock, sock.makefile('rb') as stream:
        address = f'{host}:{origin}'
        sock.sendall(f'CONNECT {address} HTTP/1.1\r\nHost: {address}\r\n\r\n'.encode())
        assert b' 200 ' in stream.readline(), 'CONNECT rejected'
        while (line := stream.readline()) != b'\r\n':
            assert line, 'CONNECT closed'
        sock.sendall(f'GET /stream HTTP/1.1\r\nHost: {address}\r\n\r\n'.encode())
        assert stream.readline().startswith(b'HTTP/1.1 200') and stream.readline() == b'\r\n'
        stop = threading.Event()
        failed = []
        received = 0

        def exercise():
            nonlocal received
            try:
                while not stop.is_set():
                    message = f'ping-{received}\n'.encode()
                    sock.sendall(message)
                    assert stream.readline() == message, 'established connection disconnected'
                    received += 1
                    stop.wait(.015)
            except Exception as error:
                failed.append(error)

        def check():
            before = received
            deadline = time.monotonic() + 5
            while received == before and not failed and time.monotonic() < deadline:
                time.sleep(.01)
            assert not failed and received > before, f'original tunnel failed after {received} replies: {failed}'

        worker = threading.Thread(target=exercise, daemon=True)
        worker.start()
        try:
            check()
            yield check
            check()
        finally:
            stop.set()
            worker.join(timeout=5)
        assert not failed and not worker.is_alive()
        print(f'Original CONNECT tunnel: {received} echo replies on one socket', flush=True)


@contextmanager
def established_udp(port):
    """Keep a SOCKS5 association and verify the original outbound UDP socket."""
    address = '127.0.0.1'
    with (socket.create_connection((address, port), timeout=4) as control, control.makefile('rb') as stream,
          socket.socket(type=socket.SOCK_DGRAM) as client, socket.socket(type=socket.SOCK_DGRAM) as origin):
        for sock in (client, origin):
            sock.bind((address, 0))
            sock.settimeout(4)
        control.sendall(b'\x05\x01\x00')
        assert stream.read(2) == b'\x05\x00', 'SOCKS5 handshake failed'
        control.sendall(b'\x05\x03\x00\x01' + socket.inet_aton(address) + client.getsockname()[1].to_bytes(2, 'big'))
        assert stream.read(3) == b'\x05\x00\x00', 'UDP association failed'
        stream.read({b'\x01': 4, b'\x04': 16}[stream.read(1)])
        client.connect((address, int.from_bytes(stream.read(2), 'big')))
        header = b'\x00\x00\x00\x01' + socket.inet_aton(address) + origin.getsockname()[1].to_bytes(2, 'big')
        peers = set()

        def check():
            payload = os.urandom(16)
            client.send(header + payload)
            data, peer = origin.recvfrom(512)
            peers.add(peer)
            assert data == payload and len(peers) == 1, 'outbound UDP mapping changed'
            origin.sendto(data, peer)
            assert client.recv(512) == header + payload, 'UDP reply lost'

        check()
        yield check
        check()


@contextmanager
def applying_profile(svc, name):
    # Capture the actual manager PID across sudo, then replace that exact
    # subprocess with the unmodified E2E app driver.
    prefix = ['sudo', '-n'] if svc.root else []
    command = svc.fixture[len(prefix):] if svc.root else svc.fixture
    announce = 'import os,sys; print(os.getpid(),flush=True); os.execvp(sys.argv[1],sys.argv[1:])'
    with subprocess.Popen(prefix + ['python3', '-c', announce] + command + ['profile', 'apply', name],
                          stdout=subprocess.PIPE, stderr=subprocess.PIPE) as applying:
        yield applying, int(applying.stdout.readline())


def accepted(port, origin_port, domain):
    link = http.client.HTTPConnection('127.0.0.1', port, timeout=4)
    try:
        link.request('GET', f'http://{domain}:{origin_port}/routed')
        response = link.getresponse()
        return response.status == 200 and response.read() == b'geodata-e2e-origin'
    except (ConnectionError, http.client.HTTPException):
        return False
    finally:
        link.close()


def capture_controller(port):
    # Hold the explicitly configured external controller port as soon as the
    # old service exits. The candidate cannot prove external listener readiness.
    sock = socket.socket()
    sock.setsockopt(socket.SOL_SOCKET, socket.SO_REUSEADDR, 1)
    deadline = time.monotonic() + 35
    try:
        while True:
            try:
                sock.bind(('127.0.0.1', port))
                sock.listen()
                return sock
            except OSError as error:
                if error.errno != errno.EADDRINUSE or time.monotonic() >= deadline:
                    raise
                time.sleep(.002)
    except BaseException:
        sock.close()
        raise


@contextmanager
def resources_terminal(svc, terminal_class):
    terminal = terminal_class(svc.command)
    try:
        terminal.wait('Overview')
        terminal.wait_absent('Loading state')
        terminal.resize_until(160, 45, lambda: 'q Quit' in ''.join(terminal.screen.cells[-1]),
                              'Overview did not reflow at 160x45')
        terminal.key(b'7')
        terminal.wait('Core Settings')
        terminal.click_text('GEO Data')
        terminal.wait('GEO Data Manager')
        terminal.wait('GeoSite.dat')
        yield terminal
        terminal.key(b'\x1b')
        terminal.wait_absent('GeoSite.dat')
        terminal.exit()
    finally:
        terminal.cleanup()


def wait_for_action_row(terminal, label):
    # The action is unavailable while the manager refreshes its inventory.
    terminal.wait_until(lambda: terminal.screen.setting_control('Close', label),
                        f'GEO manager did not restore {label}', timeout=15)


def check_geo_manager(terminal, ready, method, source):
    terminal.wait('GEO Data Manager')
    terminal.wait(f'{ready}/4 ready')
    terminal.screen.require_text(method)
    _, row = terminal.screen.require_text('GeoSite.dat')
    terminal.screen.require_text(source, first_row=row, last_row=row + 1)


def capture_action(terminal, work, state, action):
    for columns, rows in ((160, 45), (80, 24), (160, 45)):
        terminal.resize_until(columns, rows, lambda: action in terminal.screen.text(),
                              f'GEO manager did not reflow at {columns}x{rows}')
        terminal.screen.require_text('GEO Data Manager')
        (work / f'pty-geo-{state}-{columns}x{rows}.txt').write_text(terminal.screen.text())


def running_update(svc, terminal_class, source, databases, expect_live, read_database, work, wait):
    pid = svc.process()[0]
    source.content['/db-a'] = databases['updated']
    offset = len(source.requests)
    with resources_terminal(svc, terminal_class) as terminal:
        terminal.wait('Update active GEO data')
        if not svc.root:
            capture_action(terminal, work, 'running', 'Update active GEO data')
        check_geo_manager(terminal, 1, 'Mihomo routing', 'Custom')
        terminal.click_text('Update active GEO data')
        wait(lambda: read_database() == databases['updated'])
        wait_for_action_row(terminal, 'Update active GEO data')
        terminal.wait('completed')
        assert source.requests[offset:] == ['/db-a'], 'Mihomo must update only the active GeoSite from its configured URL'
        expect_live('updated')
    # Open a fresh page without the first result notification over the row.
    with resources_terminal(svc, terminal_class) as terminal:
        source.content['/db-a'] = databases['a']
        source.held = '/db-a'
        try:
            terminal.click_text('Update active GEO data')
            assert source.entered.wait(8), 'Mihomo never requested the held GeoSite update'
            terminal.click_text('Stop waiting')
            wait_for_action_row(terminal, 'Update active GEO data')
        finally:
            source.release.set()
        wait(lambda: read_database() == databases['a'])
        expect_live('a')
    assert svc.process()[0] == pid, 'running GeoData update restarted Mihomo'


def click_preparation(svc, terminal):
    # Make even a no-download check observable before the result is displayed.
    # Hold only this isolated instance's lock, then let the real action run.
    command = (['sudo', '-n'] if svc.root else []) + [
        'flock', '-x', str(svc.home / '.lock'), 'sh', '-c', 'echo ready; read release']
    with subprocess.Popen(command, stdin=subprocess.PIPE, stdout=subprocess.PIPE) as holder:
        try:
            assert holder.stdout.readline() == b'ready\n'
            terminal.click_text('Prepare default GEO data')
            terminal.wait('Cancel preparation')
        finally:
            holder.communicate(b'release\n', timeout=5)
    wait_for_action_row(terminal, 'Prepare default GEO data')


def default_asset(source, filename, data):
    path = '/https://github.com/MetaCubeX/meta-rules-dat/releases/download/latest/' + filename
    source.content[path] = data
    source.content[path + '.sha256sum'] = f'{hashlib.sha256(data).hexdigest()}  {filename}\n'.encode()
    return path


def stopped_preparation(svc, terminal_class, source, url, databases, uid, read, work, mixed):
    svc.cli('core', 'stop')
    svc.use_case('profile', 'deactivate')
    svc.use_case('settings', 'download-prefix', url)
    assets = [
        ('geoip.metadb', 'geoip.metadb', svc.use_case('geo-fixture', 'mmdb').stdout),
        ('geosite.dat', 'GeoSite.dat', databases['a']),
        ('geoip.dat', 'GeoIP.dat', svc.use_case('geo-fixture', 'geoip').stdout),
        ('GeoLite2-ASN.mmdb', 'ASN.mmdb', svc.use_case('geo-fixture', 'asn').stdout),
    ]
    paths = []
    for filename, _, data in assets:
        path = default_asset(source, filename, data)
        if filename != 'geosite.dat':  # The working copy survived deactivation.
            paths.extend((path, path + '.sha256sum'))
    offset = len(source.requests)
    with resources_terminal(svc, terminal_class) as terminal:
        terminal.wait('Prepare default GEO data')
        if not svc.root:
            capture_action(terminal, work, 'stopped', 'Prepare default GEO data')
        click_preparation(svc, terminal)
        terminal.wait('Prepared')
        assert sorted(source.requests[offset:]) == sorted(paths), f'expected only three missing assets and their checksums, observed {source.requests[offset:]}'
    runtime = svc.home / 'installation/runtime'
    for _, name, data in assets:
        destination = runtime / name
        assert read('cat', destination).stdout == data
        owner, mode = read('stat', '-c', '%u %a', destination).stdout.split()
        assert int(owner) == uid and int(mode, 8) == 0o600
    # A fresh TUI cannot match the previous notification and also proves that
    # provenance survives reopening and valid files need no request.
    offset = len(source.requests)
    with resources_terminal(svc, terminal_class) as terminal:
        check_geo_manager(terminal, 4, 'GitHub acceleration', 'Built-in')
        click_preparation(svc, terminal)
        terminal.wait('Already')
    assert source.requests[offset:] == []
    assert not svc.status()['Service']['Active']
    # The domain needs GeoSite; the literal IP must match both country and ASN.
    # Changing geodata-mode makes Mihomo read the other country database.
    for mode, name in (('false', 'prepared-mmdb'), ('true', 'prepared-dat')):
        source.content['/' + name] = (
            f'geodata-mode: {mode}\n'
            'hosts: {"a.fixture.invalid": 127.0.0.1}\n'
            'rules: ["GEOSITE,cn,DIRECT", "DOMAIN,a.fixture.invalid,REJECT", '
            '"AND,((GEOIP,cn),(IP-ASN,64512)),DIRECT", "MATCH,REJECT"]\n').encode()
        svc.use_case('profile', 'add', url + '/' + name, '--name', name)
        svc.use_case('profile', 'apply', name)
        if mode == 'false':
            svc.cli('core', 'start')
        assert accepted(mixed, source.server_port, 'a.fixture.invalid'), name
        assert accepted(mixed, source.server_port, '127.0.0.1'), name
    for _, name, data in assets:
        assert read('cat', runtime / name).stdout == data, f'{name} replaced while validating or applying a default-source profile'

    # Neither the custom nor the built-in address should affect a valid file.
    offset = len(source.requests)
    pid = svc.process()[0]
    svc.use_case('profile', 'apply', 'beta')
    svc.use_case('profile', 'apply', 'prepared-dat')
    assert svc.process()[0] == pid
    assert source.requests[offset:] == [], source.requests[offset:]
    assert read('cat', runtime / 'GeoSite.dat').stdout == databases['a']
    owner, mode = read('stat', '-c', '%u %a', runtime / 'GeoSite.dat').stdout.split()
    assert int(owner) == uid and int(mode, 8) == 0o600
    assert accepted(mixed, source.server_port, 'a.fixture.invalid')


def verify_two_databases(svc, source, url, hosts, read, mixed, generation, expect_live, scope, node):
    runtime = svc.home / 'installation/runtime'
    ips = runtime / 'GeoIP.dat'
    sites = runtime / 'GeoSite.dat'
    libraries = {
        'a': geoip(1) + geoip(3, 'AA'),
        'b': geoip(2) + geoip(4, 'BB'),
    }
    node.targets = {f'{host}:{source.server_port}' for host in ('a.fixture.invalid', '127.0.0.1')}
    for key, data in libraries.items():
        source.content['/ips-' + key] = data
        category = key * 2
        # Removing this outbound from B must not tear down A's open tunnel.
        proxy = (f'proxies: [{{name: via-a, type: http, server: 127.0.0.1, port: {node.server_port}}}]\n'
                 if key == 'a' else '')
        route = 'via-a' if key == 'a' else 'DIRECT'
        source.content['/dual-' + key] = (
            f'geodata-mode: true\ngeox-url: {{geosite: "{url}/db-{key}", geoip: "{url}/ips-{key}"}}\n'
            'dns: {enable: true, enhanced-mode: fake-ip, fake-ip-range: 198.18.32.1/20, '
            'nameserver: ["rcode://refused"]}\n'
            f'hosts: {{{hosts}}}\n{proxy}'
            f'rules: ["GEOSITE,cn,{route}", "GEOSITE,{category},DIRECT", '
            '"DOMAIN-SUFFIX,fixture.invalid,REJECT", "GEOIP,cn,DIRECT,no-resolve", '
            f'"GEOIP,{category},DIRECT,no-resolve", "MATCH,REJECT"]\n').encode()
        svc.use_case('profile', 'add', url + '/dual-' + key, '--name', 'dual-' + key)
    source.content = {'/routed': source.content['/routed']}
    offset = len(source.requests)

    def check(key):
        before = node.connects
        expect_live(key)
        assert read('cat', ips).stdout == libraries[key]
        assert read('stat', '-c', '%u %a', ips).stdout.split() == [str(uid).encode(), b'600']
        addresses = [accepted(mixed, origin.server_port, origin.server_address[0]) for origin in origins]
        assert addresses == [key == 'a', key == 'b'] * 2, f'{key}: wrong CN or private GeoIP route: {addresses}'
        assert node.connects - before == (1 if key == 'a' else 0), 'traffic used the wrong outbound'
        assert svc.process()[0] == pid, 'multi-file switch restarted Mihomo'
        assert all(p == '/routed' for p in source.requests[offset:]), 'offline multi-file switch requested upstream'
        read('test', '-e', svc.home / 'apply-pending.json', success=False)

    pid, uid = svc.process()[:2]
    with ExitStack() as stack:
        # Each IP has a reachable origin. A missing route must fail even for
        # the profile-specific lists and for CN on the second profile.
        origins = [source] + [stack.enter_context(local_sources(f'127.0.0.{n}')) for n in (2, 3, 4)]
        svc.use_case('profile', 'apply', 'dual-a')
        check('a')
        before = node.connects
        ping = stack.enter_context(established_tunnel(mixed, source.server_port, 'a.fixture.invalid'))
        assert node.connects == before + 1, 'the long-lived connection bypassed the proxy'
        # 127.0.0.1 is permitted by A and denied for new connections in B.
        udp = stack.enter_context(established_udp(mixed))
        override = svc.fixture + ['profile', 'edit-overrides', '']
        for loader in ('memconservative', 'standard'):
            subprocess.run(override, input=f'geodata-loader: {loader}\n'.encode(), capture_output=True, check=True, timeout=30)
            # Both requests arrive. The service may write GeoSite but cannot
            # write GeoIP. Reversing the successful half must also clear CN.
            old = generation()
            stamp = read('stat', '-c', '%y', sites).stdout
            read('chmod', '0400', ips)
            try:
                result = svc.use_case('profile', 'apply', 'dual-b', success=False)
                assert result.stderr.strip() and generation() == old, 'failed apply selected a new profile'
                assert read('stat', '-c', '%y', sites).stdout != stamp, 'did not exercise a partial database write'
            finally:
                read('chmod', '0600', ips)
            check('a')
            ping()
            udp()
            for key in ('b', 'a') * 2:
                svc.use_case('profile', 'apply', 'dual-' + key)
                check(key)
                ping()
                udp()
            print(f'{scope}/{loader}: partial GeoIP failure reversed live, 4 offline GeoIP + GeoSite switches, '
                  'same PID, HTTP proxy tunnel, UDP mapping and exact routing', flush=True)
        subprocess.run(override, input=b'', capture_output=True, check=True, timeout=30)


def verify_final_reload_failure(svc, source, url, read, work, generation, expect_live, scope, yaml, fault):
    # -t only parses the provider. Its initial HTTP load holds the final
    # controller PUT open after both the file and the generation have changed.
    gate = '/gate-' + fault
    source.content[gate] = b'payload: ["blocked.fixture.invalid"]\n'
    source.content['/' + fault] = yaml('b') + (
        f'rule-providers: {{gate: {{type: http, behavior: domain, url: "{url}{gate}", interval: 3600}}}}\n'
    ).encode()
    svc.use_case('profile', 'add', url + '/' + fault, '--name', fault)
    old = generation()
    pid, uid, _ = svc.process()
    site = svc.home / 'installation/runtime/GeoSite.dat'
    previous = read('cat', site).stdout
    source.release.clear()
    source.entered.clear()
    source.held = gate
    offset = len(source.requests)
    with applying_profile(svc, fault) as (applying, manager):
        try:
            assert source.entered.wait(12), 'final PUT did not reach the held rule provider'
            assert generation() != old and svc.process()[0] == pid, 'interruption did not reach a live reload'
            current = read('cat', site).stdout
            assert current != previous, 'the new library was not installed'
            if fault == 'interrupted':
                assert read('readlink', f'/proc/{manager}/exe').stdout.decode().strip() == str(work / 'lazyclash-fixture')
                read('kill', '-KILL', str(manager))
            else:
                # A concurrent writer can leave different bytes, or put back
                # exactly A's file while B's classifiers are still in memory.
                data = previous if fault == 'reverted' else current + geosite('extra.fixture.invalid', 'CC')
                prefix = ['sudo', '-n', '-u', f'#{uid}'] if svc.root else []
                subprocess.run(prefix + ['tee', site], input=data, stdout=subprocess.DEVNULL, check=True, timeout=5)
        finally:
            source.release.set()
            source.held = None
        applying.communicate(timeout=12)
        assert applying.returncode != 0
    if fault == 'interrupted':
        read('test', '-f', svc.home / 'apply-pending.json')
        svc.use_case('profile', 'list')
    assert generation() == old, 'failed reload changed the applied subscription'
    same_process = svc.process()[0] == pid
    assert same_process == (fault == 'modified'), f'{fault}: incorrect rollback process'
    read('test', '-e', svc.home / 'apply-pending.json', success=False)
    assert source.requests[offset:] == [gate], 'recovery should not need an upstream database'
    expect_live('a')
    print(f'{scope}: {fault} during final PUT, recovered old routing offline, same PID={same_process}', flush=True)


def verify_geodata(instances, work, run, wait):
    terminal_class = Terminal
    binary = work / 'mihomo'
    print(run([binary, '-v']).stdout.decode().splitlines()[0], flush=True)
    active = []
    for svc in instances:
        with local_sources() as source:
            svc.install(binary)
            with socket.socket() as controller_port, socket.socket() as mixed_port:
                controller_port.bind(('127.0.0.1', 0))
                mixed_port.bind(('127.0.0.1', 0))
                controller = controller_port.getsockname()[1]
                mixed = mixed_port.getsockname()[1]
            svc.ports(mixed=mixed, controller=controller)
            svc.cli('core', 'start')
            uid = svc.process()[1]
            assert uid != 0
            scope = 'system' if svc.root else 'user'
            origin_port = source.server_port
            url = f'http://127.0.0.1:{origin_port}'
            names = ['a.fixture.invalid', 'b.fixture.invalid', 'aa.fixture.invalid', 'bb.fixture.invalid']
            # Each library has the core's required CN list. The additional
            # categories force replacement only when the rules require it.
            databases = {
                'a': geosite(names[0]) + geosite(names[2], 'AA'),
                'b': geosite(names[1]) + geosite(names[3], 'BB'),
                'updated': geosite(names[1]) + geosite(names[3], 'AA'),
            }
            for key, data in databases.items():
                source.content['/db-' + key] = data

            hosts = ', '.join(f'"{domain}": 127.0.0.1' for domain in names)

            def yaml(key):
                category = {'a': 'aa', 'b': 'bb', 'shared': 'aa', 'offline': 'missing'}[key]
                return (f'geox-url: {{geosite: "{url}/db-{key}"}}\n'
                        f'hosts: {{{hosts}}}\n'
                        # HTTPVehicle is an INNER connection. External proxy
                        # requests must still match the tested GeoSite rule.
                        f'rules: ["IN-TYPE,INNER,DIRECT", "GEOSITE,cn,DIRECT", "GEOSITE,{category},DIRECT", "MATCH,REJECT"]\n').encode()

            def read(*args, success=True):
                return run((['sudo', '-n'] if svc.root else []) + list(args), success=success)

            def generation():
                return read('readlink', svc.home / 'installation/current').stdout.decode().strip()

            runtime = svc.home / 'installation/runtime'

            def database():
                files = read('find', runtime, '-maxdepth', '1', '-iname', 'geosite.dat').stdout.splitlines()
                assert len(files) <= 1, 'multiple GeoSite aliases in active directory'
                return Path(os.fsdecode(files[0])) if files else None

            def expect_live(key):
                assert database(), 'GeoSite database is missing'
                assert read('cat', database()).stdout == databases[key], 'wrong deployed GeoSite bytes'
                owner, mode = read('stat', '-c', '%u %a', database()).stdout.split()
                assert int(owner) == uid and int(mode, 8) & 0o077 == 0, 'GeoSite publication ownership'
                routes = [accepted(mixed, origin_port, domain) for domain in names]
                assert routes == [key == 'a', key != 'a'] * 2, f'{key}: stale CN or profile-specific classification: {routes}'

            def add(name, key):
                source.content['/' + name] = yaml(key)
                svc.use_case('profile', 'add', url + '/' + name, '--name', name)

            default_pid = svc.process()[0]
            add('alpha', 'a')
            assert svc.process()[0] != default_pid, 'first selection changed deployed GeoData without replacing Mihomo'
            expect_live('a')
            # A profile with a completely unavailable address can reuse AA.
            pid = svc.process()[0]
            offset = len(source.requests)
            add('shared', 'shared')
            for name in ('shared', 'alpha'):
                svc.use_case('profile', 'apply', name)
                assert svc.process()[0] == pid, 'URL-only change restarted the core'
                expect_live('a')
            assert [p for p in source.requests[offset:] if p != '/routed'] == ['/shared']
            original, pid = generation(), svc.process()[0]
            # ImportProfile also validates inactive subscriptions. The candidate
            # uses its own database, without replacing the active generation.
            offset = len(source.requests)
            add('beta', 'b')
            assert '/db-b' in source.requests[offset:], 'inactive import skipped isolated GEO validation'
            assert original == generation() and svc.process()[0] == pid, 'inactive import replaced the active generation'
            expect_live('a')
            # Neither the running nor the cached library contains this category.
            source.content['/unreachable'] = yaml('offline')
            svc.use_case('profile', 'add', url + '/unreachable', '--name', 'unreachable', success=False)
            offset = len(source.requests)
            svc.use_case('profile', 'apply', 'unreachable', success=False)
            assert '/db-offline' in source.requests[offset:], 'missing category did not try its own source'
            assert svc.process()[0] == pid and generation() == original, 'failed validation replaced the running process'
            expect_live('a')
            source.content.pop('/db-b')
            source.content.pop('/db-a')
            # With both endpoints offline, each switch must restore the right
            # bytes and routing without even attempting a database request.
            with established_tunnel(mixed, origin_port, names[0]) as check:
                for name, key in [('beta', 'b'), ('alpha', 'a')] * 3 + [('beta', 'b')]:
                    offset = len(source.requests)
                    svc.use_case('profile', 'apply', name)
                    assert source.requests[offset:] == [], 'switch redownloaded an already validated database'
                    assert svc.process()[0] == pid, 'GeoSite replacement restarted Mihomo'
                    check()
                    expect_live(key)
            copies = read('find', svc.home / '.geo-cache', '-maxdepth', '1', '-name', 'GeoSite.dat*',
                          '!', '-name', '*.sha256', '-printf', '%U %m %n\\n').stdout.splitlines()
            owner = 0 if svc.root else os.getuid()
            assert copies == [f'{owner} 600 1'.encode()] * 2, 'expected two private, unlinked GeoSite versions'
            print(f'{scope}: 7 offline switches, zero downloads, same PID, exact CN and unique category routing', flush=True)
            source.content['/db-b'] = databases['b']
            assert original != generation() and svc.process()[0] == pid
            pid = svc.process()[0]
            source.content['/db-a'] = databases['a']
            source.content['/beta'] = yaml('a')
            svc.use_case('profile', 'refresh', 'beta')
            expect_live('a')
            assert svc.process()[0] == pid, 'refresh that changed GeoData restarted Mihomo'
            # Changing Fast Open on an existing listener still needs a restart.
            # Exercise cold-path crash recovery independently of the live path.
            source.content['/alpha'] = b'inbound-tfo: true\n' + yaml('b')
            svc.use_case('profile', 'refresh', 'alpha')
            old = generation()
            source.content.pop('/db-a')
            print(f'{scope}: cross-URL reuse, required category repair, cached selection, failed validation and active refresh verified by live routing', flush=True)

            for crash in (False, True):
                svc.ctl('reset-failed', svc.name)
                old_pid = svc.process()[0]
                with applying_profile(svc, 'alpha') as (applying, manager):
                    with capture_controller(controller):
                        wait(lambda: generation() != old and database() is not None and
                             read('cat', database()).stdout == databases['b'], timeout=15)
                        wait(lambda: int(svc.ctl('show', svc.name, '--property=MainPID', '--value').stdout) not in (0, old_pid))
                        if crash:
                            assert read('readlink', f'/proc/{manager}/exe').stdout.decode().strip() == str(work / 'lazyclash-fixture')
                            read('kill', '-KILL', str(manager))
                        else:
                            # Release before systemd starts the restored old generation.
                            wait(lambda: generation() == old, timeout=30)
                    _, errors = applying.communicate(timeout=40)
                    assert applying.returncode != 0, f'{scope}: update unexpectedly succeeded'
                    if not crash:
                        assert errors.strip(), 'expected a failure diagnostic'
                if crash:
                    read('test', '-f', svc.home / 'apply-pending.json')
                    svc.use_case('profile', 'list')  # next management operation replays the journal
                assert generation() == old and svc.status()['Service']['Active']
                read('test', '-e', svc.home / 'apply-pending.json', success=False)
                expect_live('a')
                print(f'{scope}: {"SIGKILL and next-invocation recovery" if crash else "real failed API readiness and rollback"} restored old config, exact database and routing with old source offline', flush=True)
            active_config = read('cat', svc.home / 'installation/current/config.yaml').stdout
            assert (url + '/db-a').encode() in active_config, 'recovery selected the wrong GeoSite source'
            running_update(svc, terminal_class, source, databases, expect_live,
                           lambda: read('cat', database()).stdout, work, wait)
            print(f'{scope}: real 160x45 Settings PTY updated the active GeoSite, kept the PID and continued the held update after Stop waiting', flush=True)
            stopped_preparation(svc, terminal_class, source, url, databases, uid, read, work, mixed)
            print(f'{scope}: retained GeoSite, prepared three missing files and repeated with zero requests; all four libraries routed traffic', flush=True)
            # All profile and database endpoints are now offline. A global
            # reset of geox-url must use the existing built-in GeoSite even
            # for a subscription whose own source was never reachable.
            source.content = {'/routed': source.content['/routed']}
            override = svc.fixture + ['profile', 'edit-overrides', '']
            pid = svc.process()[0]
            offset = len(source.requests)
            subprocess.run(override, input=b'geox-url: null\n', capture_output=True, check=True, timeout=30)
            for name in ('shared', 'beta', 'shared'):
                svc.use_case('profile', 'apply', name)
                assert svc.process()[0] == pid, 'sharing the same databases restarted the running core'
                expect_live('a')
            # Restoring the custom URL alone must not change routing or PID.
            subprocess.run(override, input=b'', capture_output=True, check=True, timeout=30)
            assert svc.process()[0] == pid
            expect_live('a')
            assert (url + '/db-shared').encode() in read('cat', svc.home / 'installation/current/config.yaml').stdout
            assert all(path == '/routed' for path in source.requests[offset:]), 'offline selection attempted a download'
            print(f'{scope}: adding and removing a global override kept the shared files and running process offline', flush=True)
            with local_sources() as node:
                verify_two_databases(svc, source, url, hosts, read, mixed, generation, expect_live, scope, node)
                for fault in ('modified', 'reverted', 'interrupted'):
                    verify_final_reload_failure(svc, source, url, read, work, generation, expect_live, scope, yaml, fault)
            active.append((svc, generation(), svc.process()[0]))
    for svc, expected, pid in active:
        current = (['sudo', '-n'] if svc.root else []) + ['readlink', svc.home / 'installation/current']
        assert run(current).stdout.decode().strip() == expected and svc.process()[0] == pid
    print('Independent scope ownership and final processes verified', flush=True)

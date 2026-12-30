#!/usr/bin/env python3
"""Real Linux CLI and TUI + isolated systemd/Mihomo terminal-proxy acceptance.

On systemd, use a disposable user with no lazyclash settings or service.
The CLI cases also run with the built-in supervisor in a temporary home.
Both executable files must be local.
"""
import argparse
from contextlib import ExitStack, closing, contextmanager
import fcntl
import importlib.util
import json
import os
from pathlib import Path
import re
import shlex
import signal
import socket
import shutil
import struct
import subprocess
import tempfile
import termios
import threading
import time
from http.server import BaseHTTPRequestHandler, HTTPServer

from e2e_instance import UserInstance, disposable_product_settings

import pty_driver as VT


def load(name, filename):
    spec = importlib.util.spec_from_file_location(name, Path(__file__).with_name(filename))
    mod = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(mod)
    return mod


HOOKS = load('shell_hooks', 'shell-integration-pty.py')
ACTIVATION_NOTICE = 'Run the following command in this terminal to enable the proxy.'


class Terminal(HOOKS.Shell):
    columns, rows = 160, 60

    def __init__(self, name, env, output):
        self.output = output
        self.screen = VT.Screen(self.columns, self.rows)
        super().__init__(name, env)
        fcntl.ioctl(self.fd, termios.TIOCSWINSZ, struct.pack('HHHH', self.rows, self.columns, 0, 0))
        os.kill(self.pid, signal.SIGWINCH)

    def read_for(self, duration):
        data = super().read_for(duration)
        self.screen.feed(data)
        return data

    def wait(self, text, timeout=20):
        deadline = time.monotonic() + timeout
        while time.monotonic() < deadline:
            self.read_for(.05)
            if not self.screen.synchronized and text in self.screen.text():
                return
        raise AssertionError('missing '+text+'\n'+self.screen.text())

    def start_tui(self, command):
        # The VT parser retains the last frame after leaving the alternate screen.
        # Never click a control from the previous process while this one starts.
        self.screen = VT.Screen(self.columns, self.rows)
        return self.start_command(command)

    @contextmanager
    def tui(self, command):
        marker = self.start_tui(command)
        yield
        os.write(self.fd, b'q')
        # The TUI can still consume input after leaving the alternate screen.
        # Let the parent shell confirm exit before sending another command.
        self.wait_command(command, marker)

    def toggle(self, command, label, initial_state=None, inactive='Off'):
        def click(point):
            x, y = point
            os.write(self.fd, f'\x1b[<0;{x+1};{y+1}M\x1b[<0;{x+1};{y+1}m'.encode())

        with self.tui(command):
            state = initial_state or ('On' if label == 'Disable' else inactive)
            action = '░░██' if label == 'Disable' else '██░░'
            requested = '██░░' if label == 'Disable' else '░░██'
            point = self.wait_terminal_state(state, action)
            (self.output/('network-'+label.lower()+'.txt')).write_text(self.screen.text())
            click(point)
            if initial_state:
                self.wait('Start and enable')
                os.write(self.fd, b'\t\r')
                self.wait('Enable now')
                os.write(self.fd, b'\x1b')
                click(self.wait_terminal_state(inactive, action))
                self.wait('Enable now')
                return
            saved = '◌ Off after exit' if label == 'Disable' else '◌ On after exit'
            # Until the next prompt, reversing the switch cancels the request.
            click(self.wait_terminal_state(saved, requested))
            click(self.wait_terminal_state(state, action))
            self.wait_terminal_state(saved, requested)

    def wait_terminal_state(self, state, action=None):
        deadline = time.monotonic() + 20
        while time.monotonic() < deadline:
            self.read_for(.05)
            # The switched row can already be visible behind the activation prompt.
            if self.screen.synchronized or 'First-Time Terminal Proxy Setup' in self.screen.text():
                continue
            # Status is read-only. Only the control to its right accepts clicks.
            status = self.screen.setting_control('Terminal Proxy', state)
            if status:
                if not action:
                    return status
                target = self.screen.setting_control('Terminal Proxy', action)
                if target and target[1] == status[1] and target[0] > status[0]:
                    return target
        raise AssertionError('Terminal Proxy did not show '+state+'\n'+self.screen.text())


def check_authenticated_client(term, port):
    class Origin(BaseHTTPRequestHandler):
        def do_GET(self):
            self.send_response(200)
            self.end_headers()
            self.wfile.write(b'proxied')

        def log_message(self, *args):
            pass

    with HTTPServer(('127.0.0.1', 0), Origin) as origin:
        thread = threading.Thread(target=origin.serve_forever)
        thread.start()
        try:
            url = f'http://127.0.0.1:{origin.server_port}/'
            curl = shlex.join(['curl', '-qfsS', '--max-time', '5', '--noproxy', '', '-w', ' %{remote_port}', url])
            # curl uses http_proxy for the first request and ALL_PROXY for the second.
            # The peer port proves that both authenticated requests traversed Mihomo.
            for command in [curl, 'env -u http_proxy -u HTTP_PROXY '+curl]:
                term.command(f'test "$({command})" = "proxied {port}"')
        finally:
            origin.shutdown()
            thread.join()


def check_temporary_bash(env, run, argv, port, instance, output):
    command = shlex.join(argv)

    def enter(term, *, start):
        marker = term.start_tui(command)
        x, y = term.wait_terminal_state("External", "██░░")
        os.write(term.fd, f'\x1b[<0;{x+1};{y+1}M\x1b[<0;{x+1};{y+1}m'.encode())
        if start:
            term.wait("Start and enable")
            os.write(term.fd, b"\t\r")
        term.wait("Enable now")
        term.wait("Cancel")
        os.write(term.fd, b"\r")
        term.wait("Type exit to return to your original shell")
        return marker

    def leave(term, marker):
        os.write(term.fd, b"exit 0\n")
        term.wait_command(command, marker)
        term.command('test "$HTTPS_PROXY" = original && test "$NO_PROXY" = office.test && test -z "$LAZYCLASH_SHELL_SESSION"')

    with closing(Terminal("dash", dict(env, HTTPS_PROXY="original", NO_PROXY="office.test"), output)) as term:
        assert "Enable now" in term.command(command + " on", expected=1)
        status = term.command(command + " status")
        assert "External proxy variables" in status and "Enable now" in status
        marker = enter(term, start=True)
        term.command(f'test -n "$BASH_VERSION" && test "$http_proxy" = http://127.0.0.1:{port}')
        check_authenticated_client(term, port)
        with term.tui("LAZYCLASH_ICONS=nerd " + command):
            term.wait_terminal_state("On", "░░██")
        auth = instance.fixture("settings", "proxy-auth")
        run(auth, input=json.dumps({"temporary": os.urandom(12).hex()}))
        term.command("true")  # Give the hook a prompt after the core restart.
        check_authenticated_client(term, port)
        term.command(command + " off")
        term.command('test -z "$HTTPS_PROXY" && test "$NO_PROXY" = office.test')
        term.command(command + " on")
        check_authenticated_client(term, port)
        leave(term, marker)
        # Opening another session must reuse the authenticated core.
        pid = json.loads(run(argv + ['status', '--json']))['Service']['PID']
        assert pid > 1
        marker = enter(term, start=False)
        check_authenticated_client(term, port)
        leave(term, marker)
        assert json.loads(run(argv + ['status', '--json']))['Service']['PID'] == pid
        assert not (Path(env["HOME"])/".bashrc").exists()
        assert not (Path(env["XDG_CONFIG_HOME"])/"lazyclash/shell/bash.sh").exists()
        assert b"\x1b]52;" not in term.transcript
        print("PASS Dash to temporary Bash, HTTP, SOCKS, authenticated restart, off/on and original session")


def check_terminal_cli(env, run, argv, port, instance):
    command = shlex.join(argv)
    config = Path(env['XDG_CONFIG_HOME'])
    if os.path.lexists(config / 'fish/conf.d/lazyclash.fish'):
        raise RuntimeError('Use a disposable account without an existing Fish integration')

    def quiet_toggle(shell, action):
        output = Path(env['HOME']) / 'toggle-output'
        shell.command(f'{command} {action} >{shlex.quote(str(output))} 2>&1')
        assert output.stat().st_size == 0, f'{shell.name} {action} produced unexpected output'

    def status():
        state = json.loads(run(argv + ['status', '--json']))
        assert not state['TerminalDefault'], 'session request changed the new-terminal default'
        return state['Service']

    def assert_no_shell(*args):
        result = subprocess.run(argv + list(args), env=env, capture_output=True, timeout=15)
        assert result.returncode == 1 and b'interactive Bash' in result.stderr

    assert_no_shell('on')
    assert not status()['Active'], 'non-interactive request started the core'
    if not Path('/run/systemd/system').is_dir():
        capabilities = json.loads(run(argv + ['status', '--json']))['Capabilities']
        assert capabilities['backend'] == 'builtin' and not capabilities['autostart']['supported']
        for action in ('enable', 'disable'):
            result = subprocess.run(argv + ['core', action], env=env, capture_output=True, timeout=15)
            assert result.returncode == 1 and b'built-in supervisor' in result.stderr
        assert not status()['Active']
        print('PASS built-in supervisor rejected autostart without changing the process')
    for name in ('bash', 'zsh', 'fish'):
        script = config / 'lazyclash/shell' / ('fish.fish' if name == 'fish' else name + '.sh')
        assert not script.exists()
        shell_env = dict(env, HTTPS_PROXY='original', NO_PROXY='example.invalid')
        # A fresh, unattached shell removes only this run's integration receipts
        # after all other shells have exited. Fish uses the real XDG config root.
        with closing(HOOKS.Shell(name, shell_env)) as cleanup, ExitStack() as sessions:
            sessions.callback(cleanup.command, command + ' __shell uninstall')
            shell = sessions.enter_context(closing(HOOKS.Shell(name, shell_env)))
            notice = shell.command(command + ' on')
            expected = f"First-Time Terminal Proxy Setup\n{ACTIVATION_NOTICE}\n\nsource '{script}'\n"
            assert expected in notice.replace('\r\n', '\n') and script.is_file()
            pid = status()['PID']
            assert pid > 1
            shell.command('test "$HTTPS_PROXY" = original')
            assert "source '" + str(script) + "'" in shell.command(command + ' on')
            # An unclaimed request can be canceled without clearing inherited variables.
            assert 'Proxy variables in this shell are unchanged.' in shell.command(command + ' off')
            shell.command('source ' + shlex.quote(str(script)))
            shell.command('test "$HTTPS_PROXY" = original')
            quiet_toggle(shell, 'on')
            shell.command(f'test "$http_proxy" = http://127.0.0.1:{port}')
            shell.command(f'test "$ALL_PROXY" = socks5h://127.0.0.1:{port}')
            assert f'Terminal Proxy  On · 127.0.0.1:{port}' in shell.command(command + ' status')
            quiet_toggle(shell, 'on')
            assert_no_shell('off', '--stop')
            assert status()['PID'] == pid, 'repeated enable or non-interactive off restarted/stopped Mihomo'

            other = sessions.enter_context(closing(HOOKS.Shell(name, shell_env)))
            other.command('test "$HTTPS_PROXY" = original')
            notice = other.command(command + ' on')
            assert "source '" + str(script) + "'" in notice
            other.command('source ' + shlex.quote(str(script)))
            other.command(f'test "$HTTPS_PROXY" = http://127.0.0.1:{port}')
            shell.command('set -gx NO_PROXY edited; set -gx HTTP_PROXY manual' if name == 'fish'
                          else 'export NO_PROXY=edited HTTP_PROXY=manual')
            quiet_toggle(shell, 'on')
            shell.command(f'test "$HTTP_PROXY" = http://127.0.0.1:{port}')
            shell.command('set -gx HTTP_PROXY edited' if name == 'fish' else 'export HTTP_PROXY=edited')
            quiet_toggle(shell, 'off')
            shell.command('not set -q HTTP_PROXY' if name == 'fish' else 'test "${HTTP_PROXY+x}" != x')
            shell.command('set -gx HTTP_PROXY external' if name == 'fish' else 'export HTTP_PROXY=external')
            shell.command('test "$HTTP_PROXY" = external')
            quiet_toggle(shell, 'off')
            shell.command('not set -q HTTPS_PROXY' if name == 'fish' else 'test "${HTTPS_PROXY+x}" != x')
            shell.command('not set -q HTTP_PROXY' if name == 'fish' else 'test "${HTTP_PROXY+x}" != x')
            shell.command('test "$NO_PROXY" = edited')
            shell.command('not set -q http_proxy' if name == 'fish' else 'test "${http_proxy+x}" != x')
            other.command(f'test "$HTTPS_PROXY" = http://127.0.0.1:{port}')
            assert status()['PID'] == pid, 'plain off stopped or replaced Mihomo'
            # Keep a real HTTP request in flight through the local mixed port.
            with socket.create_server(('127.0.0.1', 0)) as origin, socket.create_connection(('127.0.0.1', port), timeout=5) as client:
                origin.settimeout(5)
                address = f'127.0.0.1:{origin.getsockname()[1]}'
                client.sendall(f'GET http://{address}/ HTTP/1.1\r\nHost: {address}\r\n\r\n'.encode())
                with origin.accept()[0] as upstream:
                    upstream.settimeout(5)
                    assert upstream.recv(1) == b'G'
                    assert 'Stopping Mihomo' in shell.command(command + ' off --stop')
            assert not status()['Active']
            other.command(f'test "$HTTPS_PROXY" = http://127.0.0.1:{port}')
            other.command(command + ' off')
            other.command('not set -q HTTPS_PROXY' if name == 'fish' else 'test "${HTTPS_PROXY+x}" != x')
            other.command('test "$NO_PROXY" = example.invalid')

            quiet_toggle(shell, 'on')  # Start through an already loaded hook.
            shell.command(f'test "$http_proxy" = http://127.0.0.1:{port}')
            if name == 'bash':
                auth = instance.fixture('settings', 'proxy-auth')
                run(auth, input=json.dumps({'fixture@user': os.urandom(12).hex() + " /:@%'"}))
                quiet_toggle(shell, 'on')
                check_authenticated_client(shell, port)
                run(auth, input='{}')
            quiet_toggle(shell, 'off --stop')
            shell.command('not set -q HTTPS_PROXY' if name == 'fish' else 'test "${HTTPS_PROXY+x}" != x')
            assert not status()['Active']
            quiet_toggle(shell, 'off --stop')
            assert not status()['Active']
        assert not script.exists(), 'temporary integration was not removed'
        print(f'PASS {name} CLI startup, isolation, repeated on/off, address cleanup and bypass restoration and off --stop')


def check_integration_management(env, run, argv, port, output):
    """Exercise the real settings controls with three installations in one home."""
    command = shlex.join(argv)
    root, config = Path(env['HOME']), Path(env['XDG_CONFIG_HOME'])
    hooks = config / 'lazyclash/shell'
    startup = {'bash': root / '.bashrc', 'zsh': root / '.zshrc',
               'fish': config / 'fish/conf.d/lazyclash.fish'}
    if os.path.lexists(startup['fish']):
        raise RuntimeError('Use a disposable account without an existing Fish integration')

    def click(term, point):
        x, y = point
        os.write(term.fd, f'\x1b[<0;{x+1};{y+1}M\x1b[<0;{x+1};{y+1}m'.encode())

    def manage(term, action, success, client=command):
        with term.tui(client):
            click(term, term.wait_terminal_state('⚙'))
            term.wait('Terminal Proxy Settings')
            term.wait(action)
            click(term, term.screen.require_text(action))
            if action == 'Remove integration':
                title = f'Remove {term.name.capitalize()} integration?'
                term.wait(title)
                os.write(term.fd, b'\r')  # Default is Cancel.
                term.wait('Terminal Proxy Settings')
                term.wait(action)
                click(term, term.screen.require_text(action))
                term.wait(title)
                os.write(term.fd, b'\t\r')
            term.wait(success)
            os.write(term.fd, b'\x1b')
            term.wait('Enter Terminal Proxy Settings')

    def status():
        snapshot = json.loads(run(argv + ['status', '--json']))
        assert not snapshot['TerminalDefault']
        return snapshot['Service']

    # Retire a real client path so the updater sees a stale, intact receipt.
    old = root / 'previous-client'
    shutil.copy2(argv[0], old)
    installed = {}
    for name, rc in startup.items():
        with closing(Terminal(name, env, output)) as term:
            manage(term, 'Install integration', 'Integration installed.', shlex.join([str(old), *argv[1:]]))
            script = hooks / ('fish.fish' if name == 'fish' else name + '.sh')
            receipt = hooks / 'metadata' / ('installed-' + name + '.json')
            assert str(old) in script.read_text() and rc.is_file()
            installed[name] = (rc, script, receipt)
            info = term.command(command + ' __shell status --json')
            assert '"loaded":false' in info and '"pending":false' in info and '"desired":false' in info
    old.unlink()
    assert not status()['Active'], 'install started the core'

    for name, (rc, script, receipt) in installed.items():
        others = {p: p.read_bytes() for other, paths in installed.items() if other != name for p in paths if p.exists()}
        with closing(Terminal(name, dict(env, NO_PROXY='work.invalid'), output)) as term:
            manage(term, 'Update integration', 'Shell integration updated')
            assert str(argv[0]) in script.read_text()
            personal = '# user edit after install\n'
            if name == 'fish':
                # On systemd the conf.d entry lives in the test account's
                # actual config directory. Let removal delete it completely.
                script.unlink()
            else:
                rc.write_text(personal)
            manage(term, 'Repair integration', 'Integration repaired.')
            assert script.is_file() and rc.read_text().count('# >>> lazyclash') == 1
            if name != 'fish':
                assert rc.read_text().startswith(personal)
            assert not status()['Active'], 'management started the core'
            if name == 'zsh':
                manage(term, 'Remove integration', 'Integration removed.')
                assert not script.exists() and not receipt.exists() and rc.read_text() == personal
                notice = term.command(command + ' on')
                assert ACTIVATION_NOTICE in notice.replace('\r\n', '\n') and script.is_file(), 'automatic reinstall failed'
                pid = status()['PID']
                manage(term, 'Remove integration', 'Integration removed.')
                info = term.command(command + ' __shell status --json')
                assert '"pending":false' in info and '"desired":false' in info
                assert status()['PID'] == pid, 'canceling activation interrupted the running core'
                run(argv + ['core', 'stop'])
            else:
                term.command('source ' + shlex.quote(str(script)))
                term.command(command + ' on')
                term.command(f'test "$http_proxy" = http://127.0.0.1:{port}')
                term.command('set -gx all_proxy edited' if name == 'fish' else 'export all_proxy=edited')
                pid = status()['PID']
                manage(term, 'Remove integration', 'Exit lazyclash to finish')
                term.read_for(.4)
                term.command('not set -q http_proxy' if name == 'fish' else 'test "${http_proxy+x}" != x')
                term.command('test "$all_proxy" = edited')
                term.command('test "$NO_PROXY" = work.invalid')
                assert status()['PID'] == pid, 'removal interrupted the running core'
                run(argv + ['core', 'stop'])
            deadline = time.monotonic() + 5
            while receipt.exists() and time.monotonic() < deadline:
                time.sleep(.1)
            assert not script.exists() and not receipt.exists()
            if name == 'fish':
                assert not os.path.lexists(rc), 'left the test integration in conf.d'
            else:
                assert rc.read_text() == personal
            assert all(p.read_bytes() == original for p, original in others.items()), 'modified another shell'
        print(f'PASS {name} manual integration, update, repair, safe cancel and scoped removal', flush=True)


def check_new_terminal_default(shell, env, command, run, argv, port, instance):
    def click(term, point):
        x, y = point
        os.write(term.fd, f'\x1b[<0;{x+1};{y+1}M\x1b[<0;{x+1};{y+1}m'.encode())
        term.read_for(.2)

    def default(term, old, new):
        with term.tui(command):
            term.wait('● Running')
            click(term, term.wait_terminal_state('⚙'))
            label = 'Proxy in new terminals'
            term.wait(label)
            point = term.screen.setting_control(label, old)
            assert point, term.screen.text()
            click(term, point)
            deadline = time.monotonic() + 5
            while time.monotonic() < deadline:
                term.read_for(.05)
                if not term.screen.synchronized and term.screen.setting_control(label, new):
                    break
            else:
                raise AssertionError('Terminal default switch did not change\n'+term.screen.text())
            # The draft hint above the switch can also contain "Save".
            save = term.screen.setting_control('Cancel', 'Save')
            assert save, term.screen.text()
            click(term, save)
            term.wait('Enter Terminal Proxy Settings')
            os.write(term.fd, b'\x1b')
            term.read_for(.2)

    def fresh():
        term = Terminal('bash', env, shell.output)
        # Read the installed .bashrc through the normal interactive startup path.
        os.write(term.fd, b'exec bash --noprofile -i\n')
        term.read_for(.6)
        return term

    def off(term, status):
        with term.tui(command):
            click(term, term.wait_terminal_state(status, '░░██'))
            term.wait_terminal_state('◌ Off after exit')

    default(shell, '██░░', '░░██')
    shell.command('test "$HTTPS_PROXY" = corporate')
    auth_command = instance.fixture('settings', 'proxy-auth')
    def change_password():
        run(auth_command, input=json.dumps({'fixture@user': os.urandom(12).hex()+" /:@%'"}))

    change_password()
    authenticated = fresh()
    try:
        check_authenticated_client(authenticated, port)
        authenticated.toggle(command, 'Disable')
        authenticated.command('test "${HTTPS_PROXY+x}" != x')
        authenticated.toggle(command, 'Enable')
        check_authenticated_client(authenticated, port)
        authenticated.command('export HTTP_PROXY=manual; unset https_proxy; export -n HTTPS_PROXY')
        change_password()
        authenticated.command(':')
        authenticated.command('test "$HTTP_PROXY" = manual && test "${https_proxy+x}" != x && ! printenv HTTPS_PROXY >/dev/null')
        check_authenticated_client(authenticated, port)
        authenticated.command(command + ' on')
        authenticated.command('test "$HTTP_PROXY" = "$http_proxy" && test "$https_proxy" = "$http_proxy" && printenv HTTPS_PROXY >/dev/null')
        check_authenticated_client(authenticated, port)
        print('PASS default and explicit authenticated HTTP/SOCKS, same-port password rotation and proxy cleanup')
    finally:
        authenticated.close()
    run(auth_command, input='{}')
    run(argv+['core', 'stop'])
    waiting = fresh()
    cancelled = fresh()
    try:
        for term in (waiting, cancelled):
            term.command('test "$HTTPS_PROXY" = corporate && test "${all_proxy+x}" != x')
        # Two command round trips include the intervening prompt hook. A busy
        # manager used to hold that prompt for the entire one-second deadline.
        with (instance.home / '.lock').open('rb') as manager_lock:
            fcntl.flock(manager_lock, fcntl.LOCK_EX)
            time.sleep(1.05)  # The first waiting prompt is eligible to probe again.
            start = time.monotonic()
            for _ in range(3):
                waiting.command('test "$HTTPS_PROXY" = corporate')
            elapsed = time.monotonic() - start
            assert elapsed < .8, f'busy manager blocked terminal prompts for {elapsed:.3f}s'
            print(f'PASS three prompts while manager is locked: {elapsed:.3f}s')
        off(cancelled, '◌ Waiting')
        run(argv+['core', 'start'])
        waiting.command(':')  # The first prompt after the listener becomes ready.
        waiting.command(f'test "$HTTPS_PROXY" = http://127.0.0.1:{port}')
        cancelled.command(':')
        cancelled.command('test "$HTTPS_PROXY" = corporate')
        active = fresh()
        try:
            active.command(f'test "$HTTPS_PROXY" = http://127.0.0.1:{port}')
        finally:
            active.close()
        default(shell, '░░██', '██░░')
        waiting.command(f'test "$HTTPS_PROXY" = http://127.0.0.1:{port}')
        disabled = fresh()
        try:
            disabled.command('test "$HTTPS_PROXY" = corporate')
        finally:
            disabled.close()
        waiting.command('export HTTP_PROXY=manual NO_PROXY=edited; unset all_proxy')
        run(argv+['core', 'stop'])
        waiting.command('test "$HTTP_PROXY" = manual && test -n "$http_proxy"')
        off(waiting, 'Vars changed')
        waiting.command('test -z "${HTTPS_PROXY+x}${HTTP_PROXY+x}${all_proxy+x}" && test "$NO_PROXY" = edited')
    finally:
        waiting.close()
        cancelled.close()


def port():
    with socket.socket() as sock:
        sock.bind(('127.0.0.1', 0))
        return sock.getsockname()[1]


def main():
    import test_artifacts

    parser = argparse.ArgumentParser()
    parser.add_argument('--binary', required=True)
    parser.add_argument('--mihomo', required=True)
    cases = parser.add_mutually_exclusive_group()
    cases.add_argument('--integration-management', action='store_true', help='Manage per-shell startup files from Terminal Proxy Settings')
    cases.add_argument('--cli', action='store_true', help='Exercise on and off in Bash, Zsh and Fish with a local HTTP server')
    cases.add_argument('--temporary-bash', action='store_true', help='Enable the proxy from Dash in an isolated Bash session')
    cases.add_argument('--new-terminal-default', action='store_true', help='Exercise default-on startup, override, delayed listener and proxy cleanup')
    cases.add_argument('--missing-reference', action='store_true', help='Start with a valid Bash hook and a missing .bashrc loading block')
    test_artifacts.run_pty(parser, run_suite)


def run_suite(args, parser):
    binary = str(Path(args.binary).resolve())
    output = Path(args.output).resolve()
    output.mkdir(parents=True, exist_ok=True)
    result = {}
    with tempfile.TemporaryDirectory(prefix='lazyclash-shell-tui-') as root, ExitStack() as resources:
        root = Path(root)
        env = HOOKS.env_for(root, binary)
        builtin = (args.cli or args.temporary_bash or args.integration_management) and not Path('/run/systemd/system').is_dir()
        if builtin:
            actual_config = Path(env['XDG_CONFIG_HOME'])
            (actual_config / 'lazyclash').mkdir(mode=0o700, parents=True)
        else:
            # systemd reads the actual user unit search path.
            actual_config = resources.enter_context(disposable_product_settings())
            env['XDG_CONFIG_HOME'] = str(actual_config)
        settings = actual_config/'lazyclash'
        owner = settings.lstat()
        integration_dir = settings/'shell'

        def clear_integration():
            if not os.path.samestat(owner, settings.lstat()):
                raise RuntimeError('fixture settings directory changed')
            if integration_dir.exists():
                shutil.rmtree(integration_dir)

        env.update(LANG='C.UTF-8', LC_ALL='C.UTF-8', TERM='xterm-256color', LAZYCLASH_SWITCH_STYLE='pixel',
                   LAZYCLASH_ICONS='basic', XDG_DATA_HOME=str(root/'data'))
        name = 'lazyclash-mihomo'
        home = root/'data'/'lazyclash'
        instance = UserInstance(binary, home, name, product_paths=True)
        argv = [str(binary), '--lang', 'en']
        unit = actual_config/'systemd/user'/(name+'.service')

        def run(parts, **kw):
            completed = subprocess.run(parts, env=env, capture_output=True, text=True, timeout=60, **kw)
            if completed.returncode:
                raise AssertionError(str(parts)+'\n'+completed.stdout+completed.stderr)
            return completed.stdout

        # A transient unit or a unit from another search path has no file here.
        if not builtin:
            state = run(['systemctl', '--user', 'show', unit.name, '-p', 'LoadState', '-p', 'ActiveState'])
            if unit.exists() or unit.is_symlink() or set(state.splitlines()) != {'LoadState=not-found', 'ActiveState=inactive'}:
                raise RuntimeError(f'Use a disposable VM account without an existing {unit.name}')

        with ExitStack() as cleanup:
            if args.cli:
                with closing(HOOKS.Shell('bash', env)) as terminal:
                    notice = terminal.command(shlex.join(argv) + ' on', expected=1)
                    assert 'lazyclash core install' in notice
                    assert not (home / 'installation').exists() and not (root / '.bashrc').exists()
            run(argv+['core', 'install', '--bin', str(Path(args.mihomo).resolve())])
            # Only the product can verify the service still belongs to this instance.
            cleanup.callback(clear_integration)
            cleanup.callback(run, argv+['core', 'uninstall', '--yes'])
            cleanup.callback(run, argv+['core', 'stop'])
            mixed = port()
            run(instance.fixture('settings', 'ports', '--mixed-port', str(mixed)))
            if args.integration_management:
                check_integration_management(env, run, argv, mixed, output)
                return
            if args.temporary_bash:
                check_temporary_bash(env, run, argv, mixed, instance, output)
                return
            if args.cli:
                check_terminal_cli(env, run, argv, mixed, instance)
                return
            if args.new_terminal_default:
                run(argv+['core', 'start'])
                env['HTTPS_PROXY'] = 'corporate'
            shell = Terminal('bash', env, output)
            cleanup.callback(shell.close)

            def save_terminal():
                (output/'terminal.ansi').write_bytes(shell.transcript)
                (output/'terminal.txt').write_text(shell.screen.text())

            cleanup.callback(save_terminal)
            if args.new_terminal_default:
                check_new_terminal_default(shell, env, shlex.join(argv), run, argv, mixed, instance)
                print('PASS new terminal default, delayed endpoint, session override, proxy cleanup and independent sessions')
                return
            shell.command("export http_proxy='original-lower' HTTP_PROXY='original-upper'; unset https_proxy HTTPS_PROXY all_proxy ALL_PROXY no_proxy NO_PROXY")
            command = shlex.join(argv)
            if args.missing_reference:
                rc, profile = root/'.bashrc', root/'.profile'
                rc.write_text('# user bashrc\n')
                profile.write_text('# user profile\n')
                shell.command(shlex.quote(binary)+' __shell install')
                profile_before = profile.read_bytes()
                rc.write_text('# user replaced bashrc\n')
            start = len(shell.transcript)
            shell.toggle(command, 'Enable', 'Needs repair' if args.missing_reference else 'External', inactive='External')
            if args.missing_reference:
                assert rc.read_text().startswith('# user replaced bashrc\n') and rc.read_text().count('# >>> lazyclash') == 1
                assert profile.read_bytes() == profile_before
                result['missing_reference_repaired'] = True
            first_exit = bytes(shell.transcript[start:])
            activation_notice = ACTIVATION_NOTICE.encode()
            assert activation_notice not in first_exit and b"\x1b]52;" not in first_exit
            script = Path(env['XDG_CONFIG_HOME'])/'lazyclash/shell/bash.sh'
            assert "source '" + str(script) + "'" in shell.command(command + ' status')
            shell.command('source '+shlex.quote(str(script))+f'; test "$http_proxy" = http://127.0.0.1:{mixed} && test "$HTTP_PROXY" = "$http_proxy" && test "$all_proxy" = socks5h://127.0.0.1:{mixed}')
            status = shell.command(shlex.quote(binary)+' __shell status --json')
            assert '"state":"on"' in status and '"pending":false' in status, status
            result['first_source_immediate'] = True
            curl = shell.command("curl -v -I --max-time 30 https://github.com", timeout=40)
            (output/'curl.txt').write_text(curl)
            assert 'CONNECT github.com:443' in curl and re.search(r'HTTP/[12](?:\.\d)? 200', curl), curl
            result['curl_github_via_mihomo'] = True
            newer = port()
            shell.command(shlex.join(instance.fixture('settings','ports','--mixed-port',str(newer),'--restart')),timeout=40)
            shell.command(f'test "$http_proxy" = http://127.0.0.1:{newer}')
            result['committed_port_sync'] = True
            shell.toggle(command, 'Disable')
            shell.command('test -z "${http_proxy+x}${HTTP_PROXY+x}${https_proxy+x}${HTTPS_PROXY+x}${all_proxy+x}${ALL_PROXY+x}"')
            result['tui_disable_clears_addresses'] = True
            # The next activation replaces old addresses without saving them for uninstall.
            shell.command('export http_proxy=original-lower HTTP_PROXY=original-upper')
            # A SIGKILL during a later TUI leaves the already applied shell state intact.
            shell.toggle(command, 'Enable', inactive='External')
            child_text = shell.command('printf "LC_OWNER:%s\\n" "$$"')
            shell.start_tui(command)
            shell.wait('Terminal Proxy')
            children = Path(f'/proc/{shell.pid}/task/{shell.pid}/children').read_text().split()
            tui_pid = next(int(pid) for pid in children if Path(f'/proc/{pid}/exe').resolve()==Path(binary))
            os.kill(tui_pid,signal.SIGKILL)
            # SIGKILL cannot restore terminal modes. This is an acceptance driver reset.
            shell.read_for(.2); os.write(shell.fd,b'stty sane\n'); shell.read_for(.2)
            shell.command(f'test "$http_proxy" = http://127.0.0.1:{newer}')
            result['tui_sigkill_retains_applied_proxy'] = True
            assert activation_notice not in bytes(shell.transcript[start:]), 'first activation notice repeated'
            # Uninstall detaches only the managed addresses after returning to the prompt.
            shell.command('export all_proxy=edited')
            shell.command(shlex.quote(binary)+' __shell uninstall')
            shell.read_for(.7)
            shell.command('test -z "${http_proxy+x}${HTTP_PROXY+x}" && test "$all_proxy" = edited')
            deadline=time.monotonic()+5
            while script.exists() and time.monotonic()<deadline:
                time.sleep(.1)
            assert not script.exists(), 'uninstall worker did not complete'
            result['uninstall_preserves_only_edits'] = True
        (output/'result.json').write_text(json.dumps(result,indent=2)+'\n')
        print(json.dumps(result))


if __name__=='__main__':
    main()

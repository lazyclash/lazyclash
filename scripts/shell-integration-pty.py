#!/usr/bin/env python3
"""Exercise actual Shell Integration in Linux controlling PTYs.

The test helper only installs and writes requests via the shared Manager API;
_attach/_finalize/status are handled by the supplied production executable.
No real user startup files or proxy services are changed.
"""
import argparse
import errno
import json
import os
import pathlib
import pty
import re
import select
import shlex
import shutil
import signal
import subprocess
import tempfile
import time


class Shell:
    def __init__(self, name, env):
        self.name = name
        self.transcript = bytearray()
        self.pid, self.fd = pty.fork()
        if self.pid == 0:
            argv = {"bash": ["bash", "--noprofile", "--norc", "-i"],
                    "dash": ["dash", "-i"],
                    "zsh": ["zsh", "-f", "-i"],
                    "fish": ["fish", "--no-config", "--interactive"]}[name]
            os.execvpe(name, argv, env)
        self.read_for(.2)

    def read_for(self, duration):
        end = time.monotonic() + duration
        result = bytearray()
        while time.monotonic() < end:
            ready, _, _ = select.select([self.fd], [], [], max(0, end-time.monotonic()))
            if not ready:
                break
            try:
                chunk = os.read(self.fd, 65536)
            except OSError as exc:
                if exc.errno == errno.EIO:
                    break
                raise
            if not chunk:
                break
            result.extend(chunk)
            self.transcript.extend(chunk)
        return bytes(result)

    def command(self, text, expected=0, timeout=20):
        marker = self.start_command(text)
        return self.wait_command(text, marker, expected, timeout)

    def start_command(self, text):
        token = os.urandom(8).hex()
        status = "$status" if self.name == "fish" else "$?"
        marker = "LC_DONE_" + token
        os.write(self.fd, (text + "; printf '\\n" + marker + ":%s\\n' " + status + "\n").encode())
        return marker

    def wait_command(self, text, marker, expected=0, timeout=20):
        result = bytearray()
        deadline = time.monotonic() + timeout
        pattern = re.compile((marker+r":(\d+)\r?\n").encode())
        while time.monotonic() < deadline:
            result.extend(self.read_for(.05))
            match = pattern.search(result)
            if match:
                if int(match[1]) != expected:
                    raise AssertionError(f"{self.name} command returned {match[1].decode()}: {text}\n{result.decode(errors='replace')}")
                return result.decode(errors="replace")
        raise AssertionError(f"{self.name} command timed out: {text}\n{result.decode(errors='replace')}")

    def close(self):
        try:
            os.write(self.fd, b"exit\n")
            deadline = time.monotonic()+3
            while time.monotonic()<deadline:
                pid, status = os.waitpid(self.pid, os.WNOHANG)
                if pid:
                    break
                self.read_for(.05)
            else:
                os.kill(self.pid, signal.SIGKILL)
                os.waitpid(self.pid, 0)
        finally:
            os.close(self.fd)


def env_for(root, binary):
    env = {key: value for key, value in os.environ.items()
           if key not in {"http_proxy", "https_proxy", "all_proxy", "HTTP_PROXY", "HTTPS_PROXY", "ALL_PROXY", "no_proxy", "NO_PROXY"}
           and not key.startswith("LAZYCLASH_SHELL_")}
    # Redirected startup files and history must stay outside the host's real shell state.
    for key in ("ZDOTDIR", "HISTFILE", "BASH_ENV", "ENV", "SUDO_UID"):
        env.pop(key, None)
    env.update(HOME=str(root), XDG_CONFIG_HOME=str(root/"config"), XDG_CACHE_HOME=str(root/"cache"),
               XDG_DATA_HOME=str(root/"data"), TERM="xterm-256color", PS1="LC> ",
               LAZYCLASH_SHELL_PTY_DRIVER="1", LAZYCLASH_TEST_SHELL_BINARY=str(binary))
    return env


def main():
    import test_artifacts

    parser = argparse.ArgumentParser()
    parser.add_argument("--binary", required=True, type=pathlib.Path)
    parser.add_argument("--helper", required=True, type=pathlib.Path)
    parser.add_argument("--go-run", action="store_true", help="Install and check the hook via go run . from the repository root")
    test_artifacts.run_pty(parser, run_suite)


def temporary_bash(binary, helper):
    with tempfile.TemporaryDirectory(prefix="lazyclash-temporary-") as directory:
        root = pathlib.Path(directory)
        q = shlex.quote
        startup = root / ".bashrc"
        original = "export LAZYCLASH_TEST_RC_LOADED=yes\n"
        startup.write_text(original)
        shell = Shell("dash", env_for(root, binary))
        action = "LAZYCLASH_SHELL_PTY_ACTION={} " + q(str(helper)) + " -test.run='^TestShellPTYDriver$'"
        status = q(str(binary)) + " __shell status --json"
        try:
            shell.command("export http_proxy=original no_proxy=intranet")
            assert '"can_start_bash":true' in shell.command(status)
            assert '"can_start_bash":true' not in shell.command("SUDO_UID=1000 " + status)
            if os.geteuid() != 0:
                # A script launched on this TTY cannot claim the original shell.
                wrapped = shell.command("bash -c " + q(status + "; :"))
                assert '"state":"unsupported"' in wrapped and '"can_start_bash":true' in wrapped
            launch = action.format("temporary")
            marker = shell.start_command(launch)
            shell.command('test -n "$BASH_VERSION" && test -z "$LAZYCLASH_TEST_RC_LOADED" && '
                          'test "$http_proxy" = http://127.0.0.1:17891 && '
                          'test "$ALL_PROXY" = socks5h://127.0.0.1:17891 && test "$no_proxy" = intranet,localhost,127.0.0.1,::1')
            report = shell.command(status)
            assert '"state":"on"' in report and '"loaded":true' in report, report
            shell.command(action.format("disable"))
            shell.command('test -z "$http_proxy" && test "$no_proxy" = intranet')
            shell.command(action.format("enable"))
            shell.command('test "$HTTPS_PROXY" = http://127.0.0.1:17891')
            os.write(shell.fd, b"exit 0\n")
            shell.wait_command(launch, marker)
            shell.command('test "$http_proxy" = original && test "$no_proxy" = intranet && test -z "$LAZYCLASH_SHELL_SESSION"')
            assert startup.read_text() == original
            assert not (root/"config"/"lazyclash"/"shell"/"bash.sh").exists()
            for subdir in ("pending", "sessions"):
                assert not list((root/"cache"/"lazyclash"/"shell"/subdir).iterdir())
        finally:
            shell.close()


def run_suite(args, parser):
    binary, helper = args.binary.resolve(), args.helper.resolve()
    results = []
    if shutil.which("dash") and pathlib.Path("/bin/bash").is_file():
        temporary_bash(binary, helper)
        results.append({"shell": "dash", "temporary_bash": True, "parent_preserved": True})
    for name in ("bash", "zsh", "fish"):
        if not shutil.which(name):
            raise RuntimeError(name+" is required for this acceptance matrix")
        with tempfile.TemporaryDirectory(prefix="lazyclash-shell-pty-") as directory:
            root = pathlib.Path(directory)
            env = env_for(root, binary)
            if args.go_run:
                # Keep the build caches when isolating the shell's HOME.
                env.update(json.loads(subprocess.check_output(["go", "env", "-json", "GOCACHE", "GOMODCACHE"])))
            if name == "fish":
                # Avoid racing Fish's background man-page indexer at cleanup.
                (root/"data"/"fish"/"generated_completions").mkdir(parents=True)
            first = Shell(name, env)
            second = None
            q = shlex.quote
            join = "; and " if name == "fish" else " && "
            def assert_cmd(test):
                return ("test "+test)
            def action(shell, mode, port=17891):
                command = f"LAZYCLASH_SHELL_PTY_ACTION={mode} LAZYCLASH_SHELL_PTY_PORT={port} {q(str(helper))} -test.run='^TestShellPTYDriver$'"
                return shell.command(command)
            script = root/"config"/"lazyclash"/"shell"/("fish.fish" if name == "fish" else name+".sh")
            try:
                if name == "fish":
                    first.command("function fish_prompt; printf 'LC> '; end; function existing_prompt --on-event fish_prompt; set -g existing_hits (math 1 + 0$existing_hits); end; set -g existing_hits 0")
                    first.command("set -gu http_proxy 'original\nquote\"value'; set -gx HTTP_PROXY 'UPPER original'; set -gx https_proxy ''; set -eg all_proxy; set -eg ALL_PROXY; set -gx no_proxy 'old, localhost'; set -gx NO_PROXY 'UPPER,old'; true")
                elif name == "bash":
                    first.command("PROMPT_COMMAND=': existing_prompt'; http_proxy='original\nquote\"value'; export -n http_proxy; export HTTP_PROXY='UPPER original' https_proxy=''; unset all_proxy ALL_PROXY; export no_proxy='old, localhost' NO_PROXY='UPPER,old'")
                else:
                    first.command("existing_hits=0; existing_precmd() { (( existing_hits++ )); return 0; }; precmd_functions=(existing_precmd); http_proxy='original\nquote\"value'; typeset +x http_proxy; export HTTP_PROXY='UPPER original' https_proxy=''; unset all_proxy ALL_PROXY; export no_proxy='old, localhost' NO_PROXY='UPPER,old'")
                if args.go_run:
                    first.command("go run . __shell install", timeout=180)
                    entry = script.parent/"metadata"/("go-run-"+name)
                    assert entry.is_file() and entry.stat().st_mode & 0o777 == 0o700, entry
                    assert str(entry) in script.read_text(), script
                    if name == "bash":
                        for invocation in ("go run ./", "go run main.go"):
                            status = first.command(invocation + " __shell status --json", timeout=180)
                            assert '"state":"off"' in status and '"shell":"bash"' in status, status
                        if shutil.which("make"):
                            (root/"bin").mkdir()
                            shutil.copy2(binary, root/"bin"/"lazyclash")
                            (root/"Makefile").write_text("run:\n\t@./bin/lazyclash __shell status --json\n")
                            status = first.command("cd " + q(str(root)) + " && make run && cd -")
                            assert '"state":"off"' in status and '"shell":"bash"' in status, status
                        # Keep the noninteractive wrapper alive as Go's parent.
                        status = first.command("bash -c 'go run . __shell status --json; :'")
                        assert '"state":"unsupported"' in status, status
                else:
                    action(first, "install")
                action(first, "enable")
                # The same PTY must return to the original, unchanged session on exit.
                launch = f"LAZYCLASH_SHELL_PTY_ACTION=subshell {q(str(helper))} -test.run='^TestShellPTYDriver$'"
                marker = first.start_command(launch)
                first.command(assert_cmd('"$http_proxy" = http://127.0.0.1:17891')+join+assert_cmd('"$all_proxy" = socks5h://127.0.0.1:17891'))
                status = first.command(q(str(binary))+" __shell status --json")
                assert '"state":"on"' in status and '"loaded":true' in status, status
                os.write(first.fd, b"exit 0\n")
                first.wait_command(launch, marker)
                first.command(assert_cmd('"$HTTP_PROXY" = "UPPER original"'))
                status = first.command(q(str(binary))+" __shell status --json")
                assert '"pending":false' in status and '"loaded":false' in status, status
                action(first, "enable")
                # The check is in the same command as first source: no next prompt
                # and no second TUI/enable request may be needed.
                first.command("source "+q(str(script))+join+assert_cmd('"$http_proxy" = http://127.0.0.1:17891')+join+assert_cmd('"$all_proxy" = socks5h://127.0.0.1:17891'))
                first.command(q(str(binary))+" __shell status")
                first.command("source "+q(str(script))+join+assert_cmd('"$no_proxy" = old,localhost,UPPER,127.0.0.1,::1'))
                launcher = "go run ." if args.go_run else q(str(binary))
                status = first.command(launcher+" __shell status --json")
                assert '"state":"on"' in status and '"loaded":true' in status, status
                # A second independent terminal shares installation and cache,
                # but must neither inherit nor claim terminal A's enabled intent.
                second = Shell(name, env)
                second.command("source "+q(str(script)))
                if name == "fish":
                    second.command("not set -q http_proxy")
                else:
                    second.command('[ "${http_proxy+x}" != x ]')
                action(second, "enable")
                second.command(assert_cmd('"$http_proxy" = http://127.0.0.1:17891'))
                action(first, "bypass")
                # B sees the new endpoint before its prompt hook has run.
                status = second.command(q(str(binary))+" __shell status --json")
                assert '"state":"syncing"' in status, status
                status = second.command(q(str(binary))+" __shell status --json")
                assert '"state":"on"' in status, status
                first.command(assert_cmd('"$no_proxy" = old,localhost,UPPER,127.0.0.1,::1,corp.test,10.0.0.0/8'))
                second.command(assert_cmd('"$NO_PROXY" = localhost,127.0.0.1,::1,corp.test,10.0.0.0/8'))
                first.command("set -gx NO_PROXY external.test" if name == "fish" else "export NO_PROXY=external.test")
                action(first, "port", 17892)
                first.command(assert_cmd('"$no_proxy" = old,localhost,UPPER,127.0.0.1,::1')+join+assert_cmd('"$NO_PROXY" = external.test'))
                first.command(assert_cmd('"$http_proxy" = http://127.0.0.1:17892'))
                second.command("true")  # Run B's next prompt hook after endpoint publication.
                second.command(assert_cmd('"$http_proxy" = http://127.0.0.1:17892'))
                action(first, "disable", 17892)
                for key in ("http_proxy", "https_proxy", "all_proxy", "HTTP_PROXY", "HTTPS_PROXY", "ALL_PROXY"):
                    first.command("not set -q "+key if name == "fish" else 'test "${'+key+'+x}" != x')
                first.command(assert_cmd('"$no_proxy" = \'old, localhost\'')+join+assert_cmd('"$NO_PROXY" = external.test'))
                # A's off never alters B.
                second.command(assert_cmd('"$http_proxy" = http://127.0.0.1:17892'))
                action(second, "disable", 17892)
                if name == "fish": second.command("not set -q http_proxy")
                else: second.command('[ "${http_proxy+x}" != x ]')
                if args.go_run:
                    first.command("go run . __shell uninstall")
                    deadline = time.monotonic()+5
                    while entry.exists() and time.monotonic() < deadline:
                        first.read_for(.1)
                    assert not entry.exists(), entry
                results.append({"shell": name, "first_source_immediate": True, "addresses_cleared": True, "bypass_preserved": True,
                                "isolated_terminals": True, "port_update": True, "repeat_source": True})
            finally:
                if args.output:
                    args.output.mkdir(parents=True, exist_ok=True)
                    (args.output/(name+"-a.ansi")).write_bytes(first.transcript)
                    if second: (args.output/(name+"-b.ansi")).write_bytes(second.transcript)
                if second: second.close()
                first.close()
    print(json.dumps(results, ensure_ascii=False, indent=2))
    if args.output: (args.output/"summary.json").write_text(json.dumps(results, indent=2)+"\n")


if __name__ == "__main__":
    main()

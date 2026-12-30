"""Check PTY child exit and cleanup on success and failure."""
import importlib.util
from pathlib import Path
import tempfile
from types import SimpleNamespace
import unittest
from unittest.mock import Mock, patch


def load(name):
    spec = importlib.util.spec_from_file_location(name, Path(__file__).with_name(name + ".py"))
    module = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(module)
    return module


theme = load("theme-pty")
logo = load("logo-intro-pty")
shell = load("shell-tui-e2e")


class ShellExitTests(unittest.TestCase):
    def test_tui_does_not_click_the_previous_process_frame(self):
        term = object.__new__(shell.Terminal)
        term.fd = 42
        term.screen = shell.VT.Screen(80, 4)
        term.screen.feed("Terminal Proxy  Off  ██░░".encode())
        term.start_command, term.wait_command = Mock(), Mock()
        frames = iter([b"", "\x1b[?1049h\r\nTerminal Proxy  Off  ██░░".encode()])
        term.read_for = Mock(side_effect=lambda _: term.screen.feed(next(frames)))
        with patch.object(shell.os, "write"):
            with term.tui("lazyclash"):
                point = term.wait_terminal_state("Off", "██░░")
                self.assertEqual(point[1], 1)
                self.assertEqual(term.read_for.call_count, 2)

    def test_terminal_switch_waits_for_the_activation_prompt_to_close(self):
        term = object.__new__(shell.Terminal)
        term.screen = shell.VT.Screen(80, 4)
        term.screen.feed(("Terminal Proxy  ◌ Activation needed  ░░██\r\n"
                          "First-Time Terminal Proxy Setup").encode())
        # The dashboard can already show the saved switch behind the prompt.
        frames = iter([b"", b"\r\x1b[2K"])
        term.read_for = Mock(side_effect=lambda _: term.screen.feed(next(frames)))
        point = term.wait_terminal_state("◌ Activation needed", "░░██")
        self.assertEqual(term.read_for.call_count, 2)
        self.assertEqual(point, term.screen.find_text("░░██"))

    def test_exit_waits_for_the_shell_status_even_after_the_screen_is_restored(self):
        term = object.__new__(shell.Terminal)
        term.name, term.fd = "bash", 42
        term.read_for = Mock(side_effect=[b"\x1b[?1049l", b"", b"LC_DONE_0102:", b"7\r\n"])
        with patch.object(shell.os, "urandom", return_value=b"\x01\x02"), patch.object(shell.os, "write") as write:
            with self.assertRaisesRegex(AssertionError, "command returned 7"):
                with term.tui("lazyclash"):
                    self.assertIn(b"LC_DONE_0102", write.call_args.args[1])
                    term.read_for.assert_not_called()
            write.assert_called_with(term.fd, b"q")



class ShellServiceTests(unittest.TestCase):
    def exercise(self, root, runner):
        args = SimpleNamespace(binary=root / "lazyclash", output=root / "out", mihomo=root / "core",
                               cli=False, temporary_bash=False, integration_management=False)
        with patch.dict(shell.os.environ, {"XDG_CONFIG_HOME": str(root)}), patch.object(shell, "UserInstance"):
            with patch.object(shell.subprocess, "run", side_effect=runner):
                shell.run_suite(args, None)

    def test_transient_service_blocks_install_even_without_a_unit_file(self):
        def active(parts, **kwargs):
            self.assertEqual(parts[:3], ["systemctl", "--user", "show"])
            return SimpleNamespace(returncode=0, stdout="LoadState=loaded\nActiveState=active\n")

        with tempfile.TemporaryDirectory() as tmp, self.assertRaisesRegex(RuntimeError, "lazyclash-mihomo.service"):
            self.exercise(Path(tmp), active)

    def test_failed_install_never_stops_or_removes_a_competing_unit(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            unit = root / "systemd/user/lazyclash-mihomo.service"

            def busy(parts, **kwargs):
                if parts[:3] == ["systemctl", "--user", "show"]:
                    return SimpleNamespace(returncode=0, stdout="LoadState=not-found\nActiveState=inactive\n")
                self.assertEqual(parts[3:5], ["core", "install"])
                unit.parent.mkdir(parents=True)
                unit.write_text("competing service")
                return SimpleNamespace(returncode=1, stdout="", stderr="unit exists")

            with self.assertRaisesRegex(AssertionError, "unit exists"):
                self.exercise(root, busy)
            self.assertEqual(unit.read_text(), "competing service")


class CleanupTests(unittest.TestCase):
    def terminal(self):
        return SimpleNamespace(raw=b"captured output", screen=SimpleNamespace(columns=120, rows=40),
                               wait=Mock(side_effect=RuntimeError("startup failed")), cleanup=Mock())

    def test_theme_cleans_up_when_transcript_write_fails(self):
        terminal = self.terminal()
        with tempfile.TemporaryDirectory() as directory, patch.object(theme.SMOKE, "Terminal", return_value=terminal):
            with patch.object(Path, "write_bytes", side_effect=OSError("transcript unavailable")):
                with self.assertRaisesRegex(OSError, "transcript unavailable"):
                    theme.exercise(Path("unused"), Path(directory), "truecolor", False, True, None)
        terminal.cleanup.assert_called_once_with()

    def test_logo_cleans_up_when_observations_write_fails(self):
        for compact in (False, True):
            with self.subTest(compact=compact):
                terminal = self.terminal()
                with tempfile.TemporaryDirectory() as directory, patch.object(logo, "spawn", return_value=terminal):
                    with patch.object(logo, "ready", side_effect=RuntimeError("startup failed")):
                        with patch.object(Path, "write_text", side_effect=OSError("observations unavailable")):
                            with self.assertRaisesRegex(OSError, "observations unavailable"):
                                if compact:
                                    logo.verify_compact_start(Path("unused"), Path(directory) / "output", [], "no-color")
                                else:
                                    logo.verify(Path("unused"), Path(directory) / "output", (160, 45), "no-color", False)
                terminal.cleanup.assert_called_once_with()


if __name__ == "__main__":
    unittest.main()

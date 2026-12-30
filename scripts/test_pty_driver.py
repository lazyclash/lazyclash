"""Regression checks for PTY polling semantics and Go fixture startup."""
import base64
import json
import os
from pathlib import Path
import runpy
import struct
import sys
import tempfile
from types import SimpleNamespace
import unittest
from unittest.mock import Mock, patch

import pty_driver as smoke


class PollingTerminal(smoke.Terminal):
    def __init__(self, frames=()):
        self.screen = SimpleNamespace(synchronized=False, state="text", text=lambda: "current screen")
        self.raw = bytearray()
        self.closed = False
        self.frames = iter(frames)
        self.intervals = []

    def read(self, timeout=0.1):
        self.intervals.append(timeout)
        frame = next(self.frames)
        self.screen.state = frame.get("state", "text")
        self.screen.synchronized = frame.get("synchronized", False)
        self.raw.extend(frame.get("data", b""))
        self.closed = frame.get("closed", False)


class PollingTests(unittest.TestCase):
    def test_user_unit_requires_the_exact_main_command(self):
        from e2e_instance import matches_user_unit

        home, name = Path("/tmp/test home"), "lazyclash-e2e-123456abcdef"
        command = f'"{home}/installation/lazyclash" __service exec-core --home "{home}" --service-name {name}'
        for prefix in ("", ":"):
            unit = f"[Service]\nExecStart={prefix}{command}\n"
            self.assertTrue(matches_user_unit(unit, home, name))
            self.assertFalse(matches_user_unit(unit, home / "other", name))
            self.assertFalse(matches_user_unit(unit, home, name[:-1]))
            self.assertFalse(matches_user_unit(unit.replace("ExecStart=", "ExecStartPre="), home, name))
            self.assertFalse(matches_user_unit(unit.replace("exec-core", "ready"), home, name))

    def test_only_service_transitions_use_the_longer_process_timeout(self):
        from e2e_instance import UserInstance

        instance = object.__new__(UserInstance)
        instance.command = Mock(return_value=["owned-test-binary"])
        for args, limit in (
            (("core", "start"), 120), (("core", "stop"), 120), (("core", "restart"), 120),
            (("core", "install"), 20), (("rules",), 20), (("logs", "--lines", "1"), 20),
            (("stats",), 20), (("status", "--json"), 20),
        ):
            with self.subTest(args=args), patch("e2e_instance.subprocess.run") as run:
                self.assertIs(instance.run_captured(*args), run.return_value)
                run.assert_called_once_with(["owned-test-binary"], input=None, capture_output=True, timeout=limit)
                instance.command.assert_called_with(*args)
        with patch("e2e_instance.subprocess.run") as run:
            instance.run_captured("profile", "edit", default_timeout=60, body=b"draft")
            run.assert_called_once_with(["owned-test-binary"], input=b"draft", capture_output=True, timeout=60)

    def test_listener_conflict_waits_for_the_reviewed_dispatch(self):
        wait = runpy.run_path(str(Path(__file__).with_name("ports-e2e.py")))["wait_listener_dispatch"]
        journal, change = Mock(), Mock()
        change.poll.return_value = None
        transaction = {"Old": "generation-a", "listener_patch": True}
        journal.read_bytes.side_effect = [
            FileNotFoundError, json.dumps(transaction), json.dumps(dict(transaction, reloading={"pid": 17})),
        ]
        with patch("time.monotonic", side_effect=[0, 13, 17]), patch("time.sleep") as sleep:
            wait(journal, change, 17, "generation-a")
            self.assertEqual(sleep.call_count, 2)

    def test_listener_conflict_rejects_unrelated_transactions_and_early_exit(self):
        wait = runpy.run_path(str(Path(__file__).with_name("ports-e2e.py")))["wait_listener_dispatch"]
        journal, change = Mock(), Mock()
        change.poll.return_value = None
        pending = {"Old": "generation-a", "listener_patch": True, "reloading": {"pid": 17}}
        for replacement, reason in [({"Old": "generation-b"}, "Unexpected transaction"),
                                    ({"listener_patch": False}, "Unexpected transaction"),
                                    ({"reloading": {"pid": 18}}, "different core")]:
            journal.read_bytes.return_value = json.dumps(dict(pending, **replacement))
            with self.subTest(reason=reason), self.assertRaisesRegex(AssertionError, reason):
                wait(journal, change, 17, "generation-a")
        journal.read_bytes.side_effect = FileNotFoundError
        with patch("time.monotonic", side_effect=[0, 61]), self.assertRaisesRegex(AssertionError, "still running"):
            wait(journal, change, 17, "generation-a")
        change.poll.return_value = 1
        with self.assertRaisesRegex(AssertionError, "exited before listener dispatch"):
            wait(journal, change, 17, "generation-a")

    def test_committed_install_only_retries_an_explicit_read_failure(self):
        actions = runpy.run_path(str(Path(__file__).with_name("pty-smoke.py")))["wait_install_result"]
        normal = "Import config  Start core"
        for screen, clicks in ((normal, []), ("Could not refresh the service status.  ›[Refresh]", ["[Refresh]"])):
            with self.subTest(screen=screen):
                terminal = Mock()
                terminal.screen.text.return_value = screen
                terminal.wait_until.side_effect = lambda ready, *a, **kw: self.assertTrue(ready())
                terminal.click_text.side_effect = lambda label: setattr(terminal.screen.text, "return_value", normal)
                terminal.wait.side_effect = lambda label, **kw: self.assertIn(label, terminal.screen.text())
                actions(terminal, "Import config")
                self.assertEqual([c.args[0] for c in terminal.click_text.call_args_list], clicks)
                terminal.key.assert_not_called()

    def test_start_acknowledges_only_a_completed_running_install(self):
        leave = runpy.run_path(str(Path(__file__).with_name("pty-smoke.py")))["leave_started_install"]
        result = "Installation complete  ✓  ● Running  [Import config] ›[View overview]"
        for screen, should_click in ((result, True), ("● Running", False),
                                     (result.replace("● Running", "○ Stopped"), False),
                                     (result.replace("View overview", "Start core"), False)):
            with self.subTest(screen=screen):
                terminal = Mock()
                terminal.screen.text.return_value = screen
                terminal.text.return_value = ""
                leave(terminal, 0)
                if should_click:
                    terminal.click_text.assert_called_once_with("[View overview]")
                else:
                    terminal.click_text.assert_not_called()
                terminal.key.assert_not_called()

    def test_kitty_counts_startup_icons_through_the_first_plot_only(self):
        graphics = runpy.run_path(str(Path(__file__).with_name("graphics-pty.py")))
        end = graphics["FRAME_END"]

        def upload(width, height, kind):
            # The dashboard check reads just the PNG header of each upload.
            header = b"\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR"
            header += struct.pack(">IIBBBBB", width, height, 8, kind, 0, 0, 0)
            return b"\x1b_Ga=T,f=100;" + base64.b64encode(header) + b"\x1b\\"

        icons = upload(24, 24, 6) * 7
        plot = upload(192, 120, 2) * 8 + end
        update = upload(84, 120, 2) + end
        zoom = upload(22, 23, 6) * 7 + end
        for separator in (b"", end):
            with self.subTest(separate_frames=bool(separator)):
                term = PollingTerminal([
                    {"data": icons + separator + plot + update}, {"data": icons + end},
                    {"data": b"\x1b[14t"}, {"data": zoom}, {"data": zoom},
                ])
                term.send, term.resize = Mock(), Mock()
                with patch("builtins.print"):
                    graphics["dashboard_updates"](term)
                term.resize.assert_called_once_with(145, 42)

        # A later frame in the same PTY read must not hide missing startup icons.
        term = PollingTerminal([{"data": plot + icons + end}])
        with self.assertRaisesRegex(AssertionError, "uploaded 0 vector icons"):
            graphics["dashboard_updates"](term)

    def test_complete_wait_skips_partial_and_synchronized_frames(self):
        terminal = PollingTerminal([{"state": "csi"}, {"synchronized": True}, {}])
        checked = []
        terminal.wait_until(lambda: checked.append(True) or True, "ready", interval=0.04)
        self.assertEqual(checked, [True])
        self.assertEqual(terminal.intervals, [0.04] * 3)

    def test_resize_requires_new_output_even_when_the_old_marker_is_still_visible(self):
        terminal = PollingTerminal([{}, {"data": b"header", "synchronized": True},
                                    {"data": b" ready"}, {"data": b" body"}, {}, {}])
        terminal.screen.columns, terminal.screen.rows = 114, 24
        terminal.raw.extend(b"old")
        terminal.resize = Mock()
        inspected = []
        terminal.resize_until(80, 24, lambda: inspected.append(bytes(terminal.raw)) or True, "header")
        terminal.resize.assert_called_once_with(80, 24)
        self.assertEqual(inspected, [b"oldheader ready"])
        self.assertEqual(terminal.raw, b"oldheader ready body")

    def test_unchanged_size_needs_no_redraw(self):
        terminal = PollingTerminal([{}, {}])
        terminal.screen.columns, terminal.screen.rows = 120, 32
        terminal.resize = Mock()
        terminal.resize_until(120, 32, lambda: True, "already laid out")
        terminal.resize.assert_called_once_with(120, 32)

    def test_legacy_page_wait_can_accept_partial_parser_state(self):
        terminal = PollingTerminal([{"state": "csi"}])
        terminal.wait_until(lambda: True, "ready", require_complete=False)
        self.assertEqual(terminal.intervals, [0.05])

    def test_text_wait_checks_before_read_and_keeps_after_guard(self):
        terminal = PollingTerminal([{"data": b"new"}, {}])
        terminal.screen.text = lambda: "needle"
        terminal.wait("needle", after=1)
        # wait checks the predicate before the first read, and again only after
        # that read and the closed check, matching its original ordering.
        self.assertEqual(terminal.intervals, [0.1])
        terminal.wait("needle")
        self.assertEqual(terminal.intervals, [0.1])

    def test_wait_reports_closed_child_with_current_screen(self):
        terminal = PollingTerminal([{"closed": True}])
        with self.assertRaisesRegex(AssertionError, "missing\\ncurrent screen"):
            terminal.wait_until(lambda: False, "missing")
        self.assertEqual(terminal.intervals, [0.05])

    def test_absence_wait_rechecks_after_eof(self):
        terminal = PollingTerminal([{"closed": True}])
        terminal.screen.text = lambda: "needle" if not terminal.closed else ""
        terminal.wait_absent("needle")
        self.assertEqual(terminal.intervals, [0.1])

    def test_proxy_save_waits_for_the_new_port_on_the_actionable_settings_row(self):
        terminal = PollingTerminal([{}, {}, {}, {}, {}])
        saved = "Proxy Ports  17897\nEnter Edit ports"
        terminal.screen.text = Mock(side_effect=[
            "Edit Proxy Ports\n" + saved, "Proxy Ports  17897\nSaving",
            "Proxy Ports  7897\nOther row 17897\nEnter Edit ports", "Proxy Ports  178970\nEnter Edit ports", saved,
        ])
        terminal.wait_proxy_port_saved(17897)
        self.assertEqual(len(terminal.intervals), 5)

    def test_review_waits_for_a_slow_validation_once_without_submitting_it(self):
        terminal = PollingTerminal()
        terminal.key = Mock()
        terminal.screen.text = lambda: "Checking changes\nChecking runtime settings\nChecking port availability"
        terminal.wait = Mock(side_effect=[smoke.WaitTimeout("still validating"), None])
        smoke.wait_runtime_review(terminal, "Removing the last account")
        self.assertEqual([call.args for call in terminal.wait.call_args_list], [("Removing the last account",)] * 2)
        self.assertEqual([call.kwargs["timeout"] for call in terminal.wait.call_args_list], [20, 100])
        terminal.key.assert_not_called()

    def test_expired_review_does_not_chain_a_previous_screen_into_the_final_error(self):
        terminal = PollingTerminal()
        terminal.screen.text = lambda: "Checking runtime settings"
        terminal.wait = Mock(side_effect=[smoke.WaitTimeout("earlier screen"), smoke.WaitTimeout("last screen")])
        with self.assertRaisesRegex(smoke.WaitTimeout, "last screen") as raised:
            smoke.wait_runtime_review(terminal, "Apply & restart")
        self.assertIsNone(raised.exception.__context__)

    def test_review_rejects_unexpected_or_incomplete_screens_without_retry(self):
        for message, closed, synchronized, state in (
            ("Edit User Authentication\nCancel   Save", False, False, "text"),
            ("Applying runtime settings", False, False, "text"),
            ("Checking runtime settings", True, False, "text"),
            ("Checking runtime settings", False, True, "text"),
            ("Checking runtime settings", False, False, "csi"),
        ):
            with self.subTest(message=message, closed=closed, synchronized=synchronized, state=state):
                terminal = PollingTerminal()
                terminal.screen.text = lambda: message
                terminal.closed, terminal.screen.synchronized, terminal.screen.state = closed, synchronized, state
                terminal.wait = Mock(side_effect=smoke.WaitTimeout("missing review"))
                with self.assertRaisesRegex(smoke.WaitTimeout, "missing review"):
                    smoke.wait_runtime_review(terminal, "Apply & restart")
                terminal.wait.assert_called_once_with("Apply & restart", timeout=20)

    def test_hot_save_waits_once_more_only_for_a_visible_operation(self):
        terminal = PollingTerminal()
        terminal.key = Mock()
        timeouts = []
        saved = "Proxy Ports  17897\nEnter Edit ports"

        def observe(done, problem, *, timeout):
            timeouts.append(timeout)
            terminal.screen.text = lambda: "Applying runtime settings\n" + saved
            self.assertFalse(done())
            if len(timeouts) == 1:
                raise smoke.WaitTimeout(problem)
            terminal.screen.text = lambda: saved
            self.assertTrue(done())

        terminal.wait_until = observe
        terminal.wait_proxy_port_saved(17897)
        self.assertEqual(timeouts, [30, 90])
        terminal.key.assert_not_called()

    def test_hot_save_never_extends_a_stalled_or_incomplete_screen(self):
        for message, closed, synchronized, state in (
            ("Edit Proxy Ports", False, False, "text"),
            ("Applying runtime settings", True, False, "text"),
            ("Applying runtime settings", False, True, "text"),
            ("Applying runtime settings", False, False, "csi"),
        ):
            with self.subTest(message=message, closed=closed, synchronized=synchronized, state=state):
                terminal = PollingTerminal()
                terminal.screen.text = lambda: message
                terminal.closed, terminal.screen.synchronized, terminal.screen.state = closed, synchronized, state
                terminal.wait_until = Mock(side_effect=smoke.WaitTimeout("not saved"))
                with self.assertRaisesRegex(AssertionError, "not saved"):
                    terminal.wait_proxy_port_saved(17897)
                terminal.wait_until.assert_called_once()

    def test_runtime_rules_retries_only_an_explicit_read_timeout(self):
        wait = runpy.run_path(str(Path(__file__).with_name("pty-smoke.py")))["wait_runtime_rules"]
        deadline = "Could not load rules\ncontext deadline exceeded\nRetry"
        for text, retry in ((deadline, True), ("All remaining traffic", False)):
            terminal = PollingTerminal([{}])
            terminal.key = Mock()
            terminal.screen.text = lambda: text
            terminal.wait = Mock()
            wait(terminal)
            if retry:
                terminal.key.assert_called_once_with(b"\x12")
                terminal.wait.assert_called_once_with("All remaining traffic")
            else:
                terminal.key.assert_not_called()
                terminal.wait.assert_not_called()

        for text in ("Could not load rules\nRetry", "context deadline exceeded\nRetry",
                     "Could not load rules\ncontext deadline exceeded"):
            terminal = PollingTerminal([{"closed": True}])
            terminal.screen.text = lambda: text
            terminal.key = Mock()
            with self.assertRaises(smoke.WaitTimeout):
                wait(terminal)
            terminal.key.assert_not_called()

    def test_controller_save_waits_for_an_actionable_listener_row(self):
        action = "Enter Edit HTTP(S) Listener"
        terminal = PollingTerminal([{}, {}, {}])
        terminal.screen.text = Mock(side_effect=["Saving", "Edit External Control (API)\n" + action, action])
        terminal.wait_controller_saved()
        self.assertEqual(len(terminal.intervals), 3)

    def test_running_controller_restart_waits_for_the_new_actionable_row(self):
        terminal = PollingTerminal()
        action = "Enter Edit HTTP(S) Listener"

        def observe(done, problem, *, timeout):
            self.assertEqual(timeout, 120)
            for overlay in ("Apply & restart", "Applying runtime settings", "[Back to Settings]"):
                terminal.screen.text = lambda: overlay + "\n" + action
                self.assertFalse(done())
            terminal.screen.text = lambda: action
            self.assertTrue(done())

        terminal.wait_until = observe
        terminal.wait_controller_saved(restart=True)

    def test_runtime_refresh_does_not_acknowledge_a_second_error(self):
        terminal = PollingTerminal()
        result = "Runtime settings applied\nCould not refresh the dashboard\n[Back to Settings]"
        terminal.screen.setting_control = Mock(side_effect=[None, (50, 17)])
        terminal.screen.text = lambda: result
        terminal.key, terminal.wait_absent = Mock(), Mock()
        calls = []

        def observe(done, problem, *, timeout):
            calls.append(timeout)
            self.assertEqual(done(), len(calls) == 1)
            if len(calls) == 2:
                # The disabled listener temporarily gave focus to another setting.
                terminal.screen.text = lambda: "Enter Choose language"
                self.assertFalse(done())
                self.assertTrue(done())
                terminal.screen.setting_control.assert_called_with("HTTP(S) Listener", "⚙")

        terminal.wait_until = observe
        terminal.wait_controller_saved()
        self.assertEqual(calls, [30, 120])
        self.assertEqual([c.args[0] for c in terminal.key.call_args_list], [b"\r", b"\x12"])

    def test_keepalive_validates_its_own_commit_and_fresh_snapshot(self):
        wait = runpy.run_path(str(Path(__file__).with_name("settings-restoration-e2e.py")))["wait_keepalive_saved"]
        terminal = PollingTerminal()
        terminal.key, terminal.wait_absent = Mock(), Mock()
        terminal.screen.setting_control = Mock(side_effect=[None, (45, 12), (50, 20)])
        suffix = "Could not refresh the dashboard\n[Back to Settings]"
        terminal.screen.text = Mock(side_effect=[
            "Runtime settings applied\n" + suffix, "TCP Keep Alive saved\nCould not publish\n" + suffix,
            "TCP Keep Alive saved\n" + suffix, "Enter Choose language", "Enter Choose language",
        ])
        calls = []

        def observe(done, problem, *, timeout):
            calls.append(timeout)
            if len(calls) == 1:
                self.assertFalse(done())
            self.assertFalse(done())
            self.assertTrue(done())

        terminal.wait_until = observe
        wait(terminal, True)
        self.assertEqual(calls, [30, 120])
        terminal.screen.setting_control.assert_called_with("TCP Keep Alive", "On ❯")
        self.assertEqual([c.args[0] for c in terminal.key.call_args_list], [b"\r", b"\x12"])

    def test_auth_editor_opens_from_the_saved_row_even_when_the_title_is_repeated(self):
        open_auth = runpy.run_path(str(Path(__file__).with_name("settings-restoration-e2e.py")))["open_auth"]
        for count, summary in ((0, "Not configured ❯"), (1, "1 user ❯")):
            with self.subTest(count=count):
                terminal = Mock()
                terminal.screen = smoke.Screen(60, 5)
                terminal.screen.feed(("User Authentication saved\r\n\r\n"
                                      f"User Authentication    {summary}\r\n"
                                      "Enter Edit User Authentication").encode())
                terminal.wait_until.side_effect = lambda ready, *a, **kw: self.assertTrue(ready())
                open_auth(terminal, count)
                terminal.click.assert_called_once_with(23, 2)
                terminal.click_text.assert_not_called()
                terminal.wait.assert_called_once_with("Add user", timeout=30)

    def test_account_save_waits_for_both_scrolled_fields_without_printing_the_value(self):
        enter = runpy.run_path(str(Path(__file__).with_name("settings-restoration-e2e.py")))["enter_account"]
        terminal = Mock()
        value = "fixture-value-not-for-output"

        def observe(ready, description, *, timeout):
            self.assertNotIn(value[-8:], description)
            for text in ("replacement", value, "replacement " + value[:-1]):
                terminal.screen.text.return_value = text
                self.assertFalse(ready())
            terminal.screen.text.return_value = "replacement  Password  " + value[-10:]
            self.assertTrue(ready())

        terminal.wait_until.side_effect = observe
        enter(terminal, "replacement", value)
        terminal.wait_until.assert_called_once()
        self.assertEqual([c.args[0] for c in terminal.paste.call_args_list], ["replacement", value])
        terminal.key.assert_called_once_with(b"\t")

    def test_connections_tab_only_dismisses_an_obscuring_dashboard_timeout(self):
        module = runpy.run_path(str(Path(__file__).with_name("settings-restoration-e2e.py")))
        for tab, message, control, dismiss in (
                ("", "context deadline exceeded", "⚙", True),
                ("Connections & DNS", "context deadline exceeded", "⚙", False),
                ("", "Could not publish", "⚙", False),
                ("", "context deadline exceeded", "—", False)):
            with self.subTest(tab=tab, message=message, control=control):
                terminal = Mock()
                terminal.screen = smoke.Screen(180, 60)
                terminal.screen.feed(("\x1b[3;174H×" + f"\x1b[6;130H{message}"
                                      f"\x1b[7;103HPorts & Access    {tab}"
                                      f"\x1b[23;105HHTTP(S) Listener   {control}").encode())
                module["open_connections_after_controller"](terminal)
                if dismiss:
                    terminal.click.assert_called_once_with(173, 2)
                else:
                    terminal.click.assert_not_called()
                terminal.click_text.assert_called_once_with("Connections & DNS")

    def test_controller_toggle_uses_the_restart_wait_only_for_a_running_core(self):
        toggle = runpy.run_path(str(Path(__file__).with_name("settings-restoration-e2e.py")))["toggle_controller"]
        for running in (False, True):
            terminal = Mock()
            terminal.screen.setting_control.return_value = (20, 12)
            toggle(terminal, True, running=running)
            terminal.wait_controller_saved.assert_called_once_with(restart=running)
            self.assertEqual(terminal.click_text.call_count, int(running))

    def test_profile_card_age_tracks_fetch_and_can_cross_a_minute_during_save(self):
        module = runpy.run_path(str(Path(__file__).with_name("profiles-pty.py")))
        check = module["assert_fetch_age"]
        updated = "1970-01-01T00:00:00.123456789Z"
        with patch("time.time", return_value=62):
            check("Test    just now", updated, 58)
            check("Test    1m ago", updated, 58)
            for wrong in ("Test    just now", "Test    11m ago", "1m ago    Test"):
                with self.assertRaisesRegex(AssertionError, "misplaced fetch age"):
                    check(wrong, updated, 61)

    def test_profile_column_waits_for_all_cards_after_resize(self):
        module = runpy.run_path(str(Path(__file__).with_name("profiles-pty.py")))
        visible = module["profile_column_visible"]
        terminal = PollingTerminal()
        names = ["Home", "Work", "Travel"]
        terminal.screen.cells = [" Home   Work  ", " Travel  "]
        self.assertFalse(visible(terminal, names))
        terminal.screen.cells = [" Home  ", " Travel  "]
        self.assertFalse(visible(terminal, names))
        terminal.screen.cells = [" Home  ", " Work  ", " Travel  "]
        self.assertTrue(visible(terminal, names))

    def test_saved_profile_menus_wait_for_validation_and_keep_an_exact_count(self):
        module = runpy.run_path(str(Path(__file__).with_name("profiles-pty.py")))
        check = module["assert_saved_cards"]
        terminal = PollingTerminal([{}, {}, {"data": b"done"}])
        terminal.screen.text = lambda: "First ⋯\nSecond " + ("⋯" if terminal.raw else "Cancel")
        check(terminal, 2)
        self.assertTrue(terminal.raw)

        extra = PollingTerminal([{}, {}, {"closed": True}])
        extra.screen.text = lambda: "First ⋯\nSecond ⋯\nThird ⋯"
        with self.assertRaisesRegex(AssertionError, "expected 2 saved profile card menus"):
            check(extra, 2)

    def test_provider_resize_waits_for_toolbar_and_modal_close(self):
        resize = runpy.run_path(str(Path(__file__).with_name("rules-management-pty.py")))["resize_provider_panel"]
        terminal = PollingTerminal([{"data": b"body"}, {}, {}, {"data": b"title"},
                                    {}, {}, {"data": b"actions"}, {}, {}])
        terminal.screen = smoke.Screen(40, 16)
        terminal.resize = Mock()
        # Shrinking can leave the first provider visible while clipping the
        # toolbar. The last line repeats the close shortcut outside the modal.
        cells = terminal.screen.cells
        cells[1][3] = "▦"
        cells[7][:9] = "scroll-00"
        cells[15][:5] = "Close"
        read = terminal.read

        def redraw(interval):
            read(interval)
            if len(terminal.intervals) == 4:
                cells[1][31] = "↻"
            if len(terminal.intervals) == 7:
                cells[13][32:37] = "Close"

        terminal.read = redraw
        resize(terminal, 40, 16, {"providers.close": "Close"})
        self.assertEqual(len(terminal.intervals), 9)

    def test_log_search_waits_past_cleared_query_and_partial_results(self):
        check = runpy.run_path(str(Path(__file__).with_name("logs-pty.py")))["wait_for_case_match"]
        terminal = PollingTerminal([{}, {}, {}, {}, {"data": b"last row"}, {}, {}])
        match = "event-054 Case-Needle"
        states = [match + " ERROR-MARKER", "case-needle " + match,
                  "case-needle " + match + " 11 / 60", "case-needle " + match + " 1 / 60 ERROR-MARKER"]
        terminal.screen.text = lambda: ("case-needle " + match + " 1 / 60" if terminal.raw
                                        else states[len(terminal.intervals) - 1])
        check(terminal)
        self.assertTrue(terminal.raw)

        retained = PollingTerminal([{}, {}, {}])
        retained.screen.text = lambda: "case-needle ERROR-MARKER " + match + " 1 / 60"
        with self.assertRaisesRegex(AssertionError, "unrelated messages"):
            check(retained)

    def test_log_pause_reads_past_header_into_paused_rows(self):
        paused = runpy.run_path(str(Path(__file__).with_name("logs-pty.py")))["paused_events"]
        words = {"logs.resume_display": "Resume", "logs.display_paused": "Paused",
                 "logs.latest": "Latest", "logs.new_count": "%d new"}
        terminal = PollingTerminal([{}, {}, {}, {"data": b"list and footer"}, {}, {}])
        terminal.screen = smoke.Screen(40, 5)
        cells = terminal.screen.cells
        cells[0][:6] = "Resume"
        cells[1][:9] = "event-001"
        read = terminal.read

        def redraw(interval):
            read(interval)
            if terminal.raw:
                cells[1][:9] = "event-002"
                cells[-2][:13] = "Paused Latest"

        terminal.read = redraw
        self.assertEqual(paused(terminal, words), [2])

    def test_wrapped_log_rechecks_message_column_after_resize(self):
        module = runpy.run_path(str(Path(__file__).with_name("logs-pty.py")))
        terminal = PollingTerminal([{}, {}, {}, {}, {}])
        terminal.screen = smoke.Screen(40, 4)
        terminal.screen.cells[0] = list("                 event-057")
        read = terminal.read

        def redraw(interval):
            read(interval)
            if len(terminal.intervals) == 3:
                terminal.screen.cells = [list("   LONG-MESSAGE-END")]
            if len(terminal.intervals) == 4:
                terminal.screen.cells = [list("   event-057"), list("   LONG-MESSAGE-"), list("   END")]

        terminal.read = redraw
        module["wait_long_payload"](terminal)
        self.assertEqual(len(terminal.intervals), 4)

    def test_overview_tab_waits_for_new_complete_output(self):
        module = runpy.run_path(str(Path(__file__).with_name("overview-pty.py")))
        terminal = PollingTerminal([{}, {}, {"data": b"new", "synchronized": True}, {"data": b" focus"}])
        terminal.raw.extend(b"old")
        terminal.send = Mock()
        module["tab_to_next_control"](terminal)
        terminal.send.assert_called_once_with(b"\t")
        self.assertEqual(terminal.raw, b"oldnew focus")

    def test_local_install_waits_for_focus_before_sending_another_tab(self):
        terminal = PollingTerminal([{}, {}, {}, {}, {"data": b"focus"}, {}, {}])
        terminal.wait = Mock()
        terminal.send = Mock()
        terminal.screen.text = lambda: "Path  ›[ Install from file ]" if terminal.raw else "› Path"
        # Only the Tab redraw is delayed. The source and path are already visible.
        terminal.key = lambda data: terminal.send(data) if data == b"\t" else None
        terminal.local_ready("/tmp/test-mihomo")
        terminal.send.assert_called_once_with(b"\t")

    def test_install_result_refreshes_only_the_failed_status_read(self):
        module = runpy.run_path(str(Path(__file__).with_name("pty-smoke.py")))
        terminal = PollingTerminal()
        terminal.screen.text = lambda: "Could not refresh the service status.  ›[Refresh]"
        terminal.click_text = Mock()
        terminal.wait = Mock()
        module["wait_install_result"](terminal, "Running")
        terminal.click_text.assert_called_once_with("[Refresh]")
        terminal.wait.assert_called_once_with("Running", timeout=120)
        terminal.screen.text = lambda: "Installation complete  Running"
        module["wait_install_result"](terminal, "Running")
        terminal.click_text.assert_called_once()

    def test_only_a_recovered_start_dismisses_the_retained_install_result(self):
        module = runpy.run_path(str(Path(__file__).with_name("pty-smoke.py")))
        terminal = PollingTerminal()
        terminal.click_text = Mock()
        terminal.screen.text = lambda: "Installation complete  Running\n[Import config] [View overview]"
        terminal.raw.extend(b"refresh current state: earlier operation")
        start = len(terminal.text())
        terminal.settle = Mock()
        module["leave_started_install"](terminal, start)
        terminal.click_text.assert_not_called()
        terminal.raw.extend(b"refresh current state: context deadline exceeded")
        module["leave_started_install"](terminal, start)
        terminal.click_text.assert_called_once_with("[View overview]")
        terminal.screen.text = lambda: "Installation complete  Unknown\n[Refresh] [View overview]"
        module["leave_started_install"](terminal, start)
        terminal.click_text.assert_called_once()

    def test_overview_cards_wait_for_the_outline_before_reading_a_heading(self):
        module = runpy.run_path(str(Path(__file__).with_name("overview-pty.py")))
        terminal = PollingTerminal([{}, {"data": b"clock"}, {}, {},
                                    {"data": b"card", "synchronized": True},
                                    {"data": b" heading"}, {}, {}])
        terminal.send = Mock()
        terminal.screen.cells = [list("User service")]
        read = terminal.read

        def redraw(interval):
            read(interval)
            if b"card" in terminal.raw:
                terminal.screen.cells = [list("┌──┐"), list("Core")]

        terminal.read = redraw
        module["tab_to_cards"](terminal)
        terminal.send.assert_called_once_with(b"\t")
        self.assertEqual(terminal.raw, b"clockcard heading")
        self.assertEqual(len(terminal.intervals), 8)

    def test_overview_tab_recognizes_adjacent_offline_site_menus(self):
        module = runpy.run_path(str(Path(__file__).with_name("overview-pty.py")))
        terminal = PollingTerminal([{}, {}, {"data": b"site"}, {}, {}, {"data": b"next"}, {}, {}])
        terminal.send = Mock()
        terminal.screen.cells = [list("Enter Menu")]
        terminal.screen.text = lambda: {b"": "› GitHub", b"site": "› Google",
                                        b"sitenext": "› Start"}[bytes(terminal.raw)]
        module["tab_controls"](terminal, ["Start"], (), [], "no-color")
        self.assertEqual(terminal.send.call_count, 2)

    def test_overview_tab_recognizes_wide_plain_mode_markers(self):
        module = runpy.run_path(str(Path(__file__).with_name("overview-pty.py")))
        terminal = PollingTerminal([{}, {}, {"data": b"next"}, {}, {}])
        terminal.send = Mock()
        terminal.screen.cells = [list("Enter Mode")]
        terminal.screen.text = lambda: "+   规则        全局" if not terminal.raw else "*   规则    ›   全局"
        modes = ["规则", "全局"]
        module["tab_controls"](terminal, modes, modes, [], "no-color")
        terminal.send.assert_called_once_with(b"\t")

    def test_overview_hover_waits_for_a_complete_color_change(self):
        module = runpy.run_path(str(Path(__file__).with_name("overview-pty.py")))
        wait = module["wait_ip_refresh_hover"]
        terminal = PollingTerminal([{}, {}, {"data": b"hover", "synchronized": True},
                                    {"data": b"end"}])
        terminal.screen.styles = [[None, ("idle", "surface")]]
        read = terminal.read

        def redraw(interval):
            read(interval)
            if terminal.raw:
                terminal.screen.styles[0][1] = ("accent", "surface")

        terminal.read = redraw
        wait(terminal, 1, 0, "accent", "surface")
        self.assertEqual(terminal.raw, b"hoverend")

        terminal = PollingTerminal([{"closed": True}])
        terminal.screen.styles = [[None, ("accent", "wrong")]]
        with self.assertRaisesRegex(AssertionError, "IP refresh icon"):
            wait(terminal, 1, 0, "accent", "surface")

    def test_default_sort_waits_for_the_same_completed_header(self):
        module = runpy.run_path(str(Path(__file__).with_name("connections-pty.py")))
        words = {"connections.destination": "Host", "connections.chain": "Chain"}
        terminal = PollingTerminal([{}, {}, {}, {"synchronized": True}, {}, {}, {}])
        terminal.screen.cells = [list("Host Chain ▼")]
        rows = iter(["Host Chain ▼", "", "Host Chain ▲", "Host Chain", "Host Chain"])
        read = terminal.read

        def redraw(interval):
            read(interval)
            terminal.screen.cells[0] = list(next(rows, "Host Chain"))

        terminal.read = redraw
        module["wait_for_default_sort"](terminal, words, 0)
        self.assertEqual(len(terminal.intervals), 7)

    def test_group_wait_does_not_accept_the_previous_disclosure(self):
        module = runpy.run_path(str(Path(__file__).with_name("proxies-pty.py")))
        wait = module["wait_group_disclosure"]
        old, new = module["DISCLOSURE_EXPANDED"], module["DISCLOSURE_COLLAPSED"]
        terminal = PollingTerminal([{}, {}, {"synchronized": True}, {}, {"data": b"cards"}, {}, {}])
        disclosure = Mock(side_effect=[old, old, None, new])
        with patch.dict(wait.__globals__, group_disclosure=disclosure):
            wait(terminal, "PROXY", new)
        self.assertEqual(terminal.raw, b"cards")

    def test_home_waits_for_the_group_not_the_focused_member(self):
        module = runpy.run_path(str(Path(__file__).with_name("proxies-pty.py")))
        focus = module["focus_first_group"]
        terminal = PollingTerminal([{}, {}, {"data": b"header"}, {"data": b"footer"}, {}, {}])
        terminal.key = Mock()
        terminal.screen.text = lambda: "› AUTO"

        def header(_, name):
            if not terminal.raw:
                return 2, 4, 80, "  AUTO"
            return 2, 4, 80, "› ← AUTO"

        with patch.dict(focus.__globals__, group_header=header):
            focus(terminal, "AUTO")
        terminal.key.assert_called_once_with(b"\x1b[H")
        self.assertEqual(terminal.raw, b"headerfooter")

    def test_proxy_height_waits_for_updated_group_spacing(self):
        module = runpy.run_path(str(Path(__file__).with_name("proxies-pty.py")))
        resize = module["resize_directory"]
        terminal = PollingTerminal([{"data": b"header"}, {}, {}, {"data": b"body"}, {}, {}])
        terminal.screen.columns, terminal.screen.rows = 80, 32
        terminal.resize = Mock()
        first = (4, 4, 76, "PROXY")
        header = Mock(side_effect=[first, (0, 7), AssertionError(), first, (0, 7), first, (0, 6)])
        with patch.dict(resize.__globals__, group_header=header):
            resize(terminal, 80, 20, 2)
        terminal.resize.assert_called_once_with(80, 20)
        self.assertEqual(terminal.raw, b"headerbody")
        self.assertEqual(len(terminal.intervals), 6)

    def test_collapse_all_waits_for_toolbar_and_closed_groups(self):
        module = runpy.run_path(str(Path(__file__).with_name("proxies-pty.py")))
        action = "Collapse all"
        open_group = "PROXY " + module["DISCLOSURE_EXPANDED"]
        closed_group = "AUTO " + module["DISCLOSURE_COLLAPSED"]
        terminal = PollingTerminal([{}, {}, {}, {}, {}, {"data": b"toolbar"}, {}, {},
                                    {"data": b"groups"}, {"data": b"footer"}, {}, {}])
        terminal.screen.cells = [list(action), list(open_group), list(closed_group)]
        terminal.screen.text = lambda: "\n".join(map("".join, terminal.screen.cells))
        terminal.click_text = Mock()
        read = terminal.read

        def redraw(interval):
            read(interval)
            if terminal.raw == b"toolbar":
                terminal.screen.cells = [list(open_group), list(closed_group)]
            elif terminal.raw == b"toolbargroups":
                terminal.screen.cells = [list(closed_group)]

        terminal.read = redraw
        module["collapse_all"](terminal, {"proxies.collapse_all": action})
        terminal.click_text.assert_called_once_with(action)
        self.assertEqual(terminal.raw, b"toolbargroupsfooter")

    def test_settle_needs_two_quiet_complete_reads(self):
        terminal = PollingTerminal([{}, {"state": "csi"}, {}, {"data": b"x"}, {}, {}])
        terminal.settle(interval=0.1)
        self.assertEqual(terminal.intervals, [0.1] * 6)

    def test_settle_keeps_timeout_and_diagnostic(self):
        terminal = PollingTerminal([{"synchronized": True}])
        with patch.object(smoke.time, "monotonic", side_effect=[0, 0, 3]):
            with self.assertRaisesRegex(AssertionError, "custom timeout\\ncurrent screen"):
                terminal.settle(timeout=3, description="custom timeout")
        self.assertEqual(terminal.intervals, [0.03])


class ScreenLookupTests(unittest.TestCase):
    def test_grapheme_joiner_does_not_shift_or_split_the_wide_icon(self):
        screen = smoke.Screen(10, 1)
        screen.feed("⚡\u034f\ufe0eX".encode())
        self.assertEqual(screen.cells[0][:3], ["⚡︎", "", "X"])
        self.assertEqual(screen.find_text("X"), (2, 0))

    def test_literal_matches_keep_visual_order_and_cell_coordinates(self):
        screen = smoke.Screen(20, 3)
        screen.feed("中文 é X\r\nX 中文\r\nX".encode())
        self.assertEqual(list(screen.text_positions("中文")), [(0, 0), (2, 1)])
        self.assertEqual(screen.find_text("X"), (7, 0))
        self.assertEqual(list(screen.text_positions("X", first_row=1, last_row=2)), [(0, 1)])
        self.assertEqual(list(screen.text_positions("中文", last_column=2)), [])
        self.assertEqual(screen.find_text("文", last_column=4), (2, 0))

    def test_required_text_reports_missing_label_and_screen(self):
        screen = smoke.Screen(20, 1)
        screen.feed(b"Update all")
        self.assertIsNone(screen.find_text("Update all", last_column=6))
        with self.assertRaisesRegex(AssertionError, "Missing action\\nUpdate all"):
            screen.require_text("Absent", description="Missing action")

    def test_character_offsets_skip_wide_continuations_and_count_combining_marks(self):
        row = ["中", "", "é", "⚡︎", "", "X"]
        self.assertEqual([smoke.Screen.cell_offset(row, i) for i in (0, 1, 3, 5, 6)],
                         [0, 2, 3, 5, 6])


class InputTests(unittest.TestCase):
    def test_settings_gear_click_uses_the_requested_row(self):
        terminal = PollingTerminal([{}])
        terminal.screen = smoke.Screen(40, 3)
        terminal.screen.feed("Allow LAN ⓘ  ⚙︎    ██░░\r\nHTTP(S) Listener ⓘ  ⚙︎    ░░██".encode())
        terminal.click = Mock()
        terminal.click_settings_gear("HTTP(S) Listener")
        terminal.click.assert_called_once_with(20, 1)

    def test_mouse_and_paste_keep_one_write_and_read_without_settling(self):
        terminal = object.__new__(smoke.Terminal)
        terminal.send, terminal.read, terminal.settle = Mock(), Mock(), Mock()
        cases = [
            (lambda: terminal.click(3, 5), b"\x1b[<0;4;6M\x1b[<0;4;6m"),
            (lambda: terminal.click(3, 5, button=2), b"\x1b[<2;4;6M\x1b[<2;4;6m"),
            (lambda: terminal.hover(0, 0), b"\x1b[<35;1;1M"),
            (lambda: terminal.mouse_event(32, 3, 5, "m"), b"\x1b[<32;4;6m"),
            (lambda: terminal.mouse_event(65, 3, 5, count=3), b"\x1b[<65;4;6M" * 3),
            (lambda: terminal.paste("中文\nX"), "\x1b[200~中文\nX\x1b[201~".encode()),
        ]
        for action, expected in cases:
            with self.subTest(expected=expected):
                terminal.send.reset_mock()
                terminal.read.reset_mock()
                action()
                terminal.send.assert_called_once_with(expected)
                terminal.read.assert_called_once_with(0.08)
                terminal.settle.assert_not_called()


class FixtureTests(unittest.TestCase):
    def test_fixture_sets_real_pty_size_environment_and_arguments(self):
        with tempfile.TemporaryDirectory(prefix="lazyclash-driver-") as directory:
            binary = Path(directory) / "fixture"
            binary.write_text("#!" + sys.executable + "\n" + '''import fcntl, json, os, struct, sys, termios
keys = ('TERM', 'NO_COLOR', 'COLORTERM', 'CLICOLOR', 'CLICOLOR_FORCE',
        'TERM_PROGRAM', 'TMUX', 'TMUX_PANE', 'LC_ALL', 'REPORT', 'SCENARIO')
print(json.dumps({'size': list(struct.unpack('HHHH', fcntl.ioctl(0, termios.TIOCGWINSZ, b'\\0' * 8)))[:2],
                  'env': {key: os.environ.get(key) for key in keys}, 'args': sys.argv[1:]}))
''')
            binary.chmod(0o700)
            inherited = dict.fromkeys(('NO_COLOR', 'COLORTERM', 'CLICOLOR', 'CLICOLOR_FORCE',
                                       'TERM_PROGRAM', 'TMUX', 'TMUX_PANE'), 'inherited')
            for profile, colorterm, no_color in (("truecolor", "truecolor", None),
                                                ("256", "256color", None), ("no-color", None, "1")):
                with self.subTest(profile=profile), patch.dict(os.environ, inherited):
                    terminal = smoke.Terminal.fixture(
                        binary, "TestExampleFixture", environment={"REPORT": "path with ' quotes", "SCENARIO": "retry"},
                        language="zh-Hans", profile=profile, columns=80, rows=24)
                    try:
                        terminal.wait_exit()
                        observed = json.loads(terminal.raw.decode())
                        self.assertEqual(observed['size'], [24, 80])
                        self.assertEqual((terminal.screen.columns, terminal.screen.rows), (80, 24))
                        self.assertEqual(observed['args'], ['-test.run=^TestExampleFixture$', '-test.count=1'])
                        self.assertEqual(observed['env'], dict(TERM="xterm-256color", NO_COLOR=no_color,
                            COLORTERM=colorterm, CLICOLOR=None, CLICOLOR_FORCE=None, TERM_PROGRAM=None,
                            TMUX=None, TMUX_PANE=None, LC_ALL="zh_CN.UTF-8",
                            REPORT="path with ' quotes", SCENARIO="retry"))
                    finally:
                        terminal.cleanup()


if __name__ == "__main__":
    unittest.main()

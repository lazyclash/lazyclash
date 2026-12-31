"""Keep the host probe on the guest LAN even when a TUN owns policy routing."""
import json
from pathlib import Path
import runpy
import unittest
from unittest.mock import Mock, call, patch


lan = runpy.run_path(str(Path(__file__).with_name("lan-access-e2e.py")))


class SavedLANTests(unittest.TestCase):
    def test_waits_for_confirmed_restart_without_accepting_a_background_switch(self):
        terminal = Mock()
        terminal.screen.setting_control.return_value = (20, 12)

        def wait_until(ready, description, *, timeout):
            self.assertEqual(timeout, 120)
            for text in ("Binding address", "Apply & restart", "Applying runtime settings"):
                terminal.screen.text.return_value = text
                self.assertFalse(ready())
            terminal.screen.text.return_value = "Core Settings"
            self.assertTrue(ready())
            terminal.screen.setting_control.assert_called_once_with("Allow LAN", "░░██")

        terminal.wait_until.side_effect = wait_until
        lan["wait_lan_saved"](terminal, True, restart=True)
        terminal.settle.assert_called_once_with()

    def test_refreshes_only_an_explicitly_committed_save_without_submitting_again(self):
        terminal = Mock()
        terminal.screen.setting_control.return_value = (20, 12)
        refresh = "Could not refresh the dashboard [Back to Settings]"
        terminal.screen.text.return_value = "Runtime settings applied " + refresh

        def wait_until(ready, description, *, timeout):
            if timeout == 30:
                for failure in ("Runtime settings did not complete", "Runtime settings applied Could not publish"):
                    terminal.screen.text.return_value = failure + " " + refresh
                    self.assertFalse(ready())
                terminal.screen.text.return_value = "Runtime settings applied " + refresh
                self.assertTrue(ready())
            else:
                self.assertFalse(ready())
                terminal.screen.text.return_value = "Core Settings"
                self.assertTrue(ready())

        terminal.wait_until.side_effect = wait_until
        lan["wait_lan_saved"](terminal, True)
        self.assertEqual(terminal.key.call_args_list, [call(b"\r"), call(b"\x12")])
        terminal.wait_absent.assert_called_once_with("[Back to Settings]")
        terminal.screen.setting_control.assert_called_once_with("Allow LAN", "░░██")

    def test_hot_save_keeps_the_shorter_wait_and_requires_the_new_state(self):
        terminal = Mock()
        terminal.screen.text.return_value = "Core Settings"
        terminal.screen.setting_control.side_effect = [None, (20, 12)]

        def wait_until(ready, description, *, timeout):
            self.assertEqual(timeout, 30)
            self.assertFalse(ready())
            self.assertTrue(ready())
            terminal.screen.setting_control.assert_called_with("Allow LAN", "██░░")

        terminal.wait_until.side_effect = wait_until
        lan["wait_lan_saved"](terminal, False)
        terminal.settle.assert_called_once_with()


class GuestLANAddressTests(unittest.TestCase):
    @patch("subprocess.check_output")
    def test_uses_main_table_instead_of_tun_policy(self, command):
        command.return_value = json.dumps([
            {"dev": "eth1", "metric": 200, "prefsrc": "192.0.2.8"},
            {"dev": "eth2", "flags": ["linkdown"], "prefsrc": "192.0.2.9"},
            {"dev": "eth0", "metric": 100, "prefsrc": "192.0.2.7"},
        ])
        with patch("socket.socket", side_effect=AssertionError("unexpected policy route lookup")):
            self.assertEqual(lan["guest_lan_address"](), "192.0.2.7")
        command.assert_called_once_with(
            ["ip", "-j", "-4", "route", "show", "table", "main", "default"], timeout=5)

    @patch("subprocess.check_output")
    def test_static_route_uses_its_own_interface(self, command):
        command.side_effect = [
            json.dumps([{"dev": "ens3"}]),
            json.dumps([{"addr_info": [{"local": "192.0.2.8", "secondary": True}, {"local": "192.0.2.7"}]}]),
        ]
        self.assertEqual(lan["guest_lan_address"](), "192.0.2.7")
        self.assertEqual(command.call_args, call(
            ["ip", "-j", "-4", "address", "show", "dev", "ens3", "scope", "global"], timeout=5))

    def test_missing_address_fails_before_host_probe(self):
        for responses in (["[]"], ['[{"dev":"eth0"}]', "[]"]):
            with self.subTest(responses=responses), patch("subprocess.check_output", side_effect=responses):
                with self.assertRaisesRegex(RuntimeError, "main routing table"):
                    lan["guest_lan_address"]()

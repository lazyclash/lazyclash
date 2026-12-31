"""Regression checks for locating proxy page controls in a terminal."""
from pathlib import Path
import runpy
from types import SimpleNamespace
import unittest

from pty_driver import Screen


class ProxyActionLookupTests(unittest.TestCase):
    def test_wide_group_progress_excludes_member_sort_labels(self):
        helpers = runpy.run_path(str(Path(__file__).with_name("proxies-pty.py")))
        screen = Screen(115, 4)
        terminal = SimpleNamespace(screen=screen, settle=lambda: None)
        screen.feed("  PROXY   台北 A-Z  23 ms    Selector   Cancel 2/7   ⌖   ≡   7  ⌄".encode())
        self.assertTrue(helpers["group_progress"](terminal, helpers["labels"]("en"), "PROXY", 7))
        for label in ("ms", "A-Z"):
            self.assertFalse(helpers["group_has_action"](terminal, "PROXY", label))

    def test_resize_waits_for_reflowed_group_before_reading_its_position(self):
        helpers = runpy.run_path(str(Path(__file__).with_name("proxies-pty.py")))
        for columns, rows in ((160, 4), (120, 3)):
            with self.subTest(columns=columns, rows=rows):
                screen = Screen(columns, rows)
                old = ("  PROXY   AUTO   Selector".ljust(columns - 12) + "7  ⌃").encode()
                screen.feed(old)
                terminal = SimpleNamespace(screen=screen, resize=screen.resize)

                def wait_until(ready, *args, **kwargs):
                    self.assertFalse(ready())
                    home = "\x1b[2J\x1b[2;1H"
                    frame = "  PROXY   AUTO   Selector"
                    screen.feed((home + frame + "    7  ⌃").encode())
                    self.assertFalse(ready(), "an old narrow row is not the resized heading")
                    screen.feed((home + frame.ljust(screen.columns - 7) + "7  ⌃").encode())
                    self.assertTrue(ready())

                terminal.wait_until = wait_until
                helpers["resize_with_group"](terminal, 120, 4, "PROXY", helpers["DISCLOSURE_EXPANDED"], expected_row=1)
                self.assertEqual(helpers["group_header"](terminal, "PROXY")[1], 1)

    def test_selected_card_alone_cannot_confirm_a_resize(self):
        helpers = runpy.run_path(str(Path(__file__).with_name("proxies-pty.py")))
        screen = Screen(40, 16)
        screen.feed("▌ HK 01  45\r\n  Shadowsocks\r\n  US 01\r\n  VMess\r\n  JP 01\r\n  VLESS".encode())

        def resize_until(width, height, ready, description):
            screen.resize(width, height)
            self.assertFalse(ready(), "the old grid still has the selected card and its delay")
            screen.feed("\x1b[2J\x1b[H▌ HK 01  45         US 01\r\n  Shadowsocks       VMess\r\n  JP 01\r\n  VLESS".encode())
            self.assertFalse(ready(), "the right-aligned toolbar has not arrived yet")
            screen.feed("\x1b[6;66H▦".encode())
            self.assertFalse(ready(), "the toolbar still has its old position")
            screen.feed("\x1b[6;1H\x1b[2K\x1b[6;78H▦".encode())
            self.assertTrue(ready())

        helpers["resize_selected_cards"](SimpleNamespace(screen=screen, resize_until=resize_until), {}, 80, 24, 2)

    def test_header_resize_waits_for_full_provider_name_at_new_edge(self):
        helpers = runpy.run_path(str(Path(__file__).with_name("proxies-pty.py")))
        screen = Screen(40, 16)
        words = helpers["labels"]("en")
        terminal = SimpleNamespace(screen=screen)
        label = "▦ " + words["providers.title.proxies"]
        screen.feed("\x1b[4;5HRule      Global      Direct ▦".encode())
        screen.resize(160, 45)
        self.assertFalse(helpers["provider_aligned"](terminal, words))
        screen.feed(("\x1b[2J\x1b[2;100H" + label).encode())
        self.assertFalse(helpers["provider_aligned"](terminal, words))
        screen.feed(("\x1b[2J\x1b[2;%dH%s" % (159 - len(label), label)).encode())
        self.assertTrue(helpers["provider_aligned"](terminal, words))

    def test_scroll_can_move_the_same_visible_cards(self):
        helpers = runpy.run_path(str(Path(__file__).with_name("proxies-pty.py")))
        screen = Screen(160, 40)
        cards = b"  HK 01              US 01\r\n  Shadowsocks        VMess"
        screen.feed(b"\x1b[15;1H" + cards)
        terminal = SimpleNamespace(screen=screen, settle=lambda: None, mouse_event=lambda *args: None)
        before = helpers["candidate_order"](terminal)
        self.assertEqual(before, ["HK 01", "US 01"])

        def wait_until(ready, *args, **kwargs):
            self.assertFalse(ready())
            screen.feed(b"\x1b[15;10H45 ms")
            self.assertFalse(ready(), "a latency update should not count as scrolling")
            screen.feed(b"\x1b[2J\x1b[12;1H" + cards)
            self.assertEqual(helpers["candidate_order"](terminal), before)
            self.assertTrue(ready())

        terminal.wait_until = wait_until
        helpers["wheel_body"](terminal)
        self.assertEqual(helpers["candidate_position"](terminal, "US 01")[1], 11)

    def test_reference_card_counts_only_the_title_as_a_candidate(self):
        helpers = runpy.run_path(str(Path(__file__).with_name("proxies-pty.py")))
        screen = Screen(40, 8)
        terminal = SimpleNamespace(screen=screen)
        screen.feed("▌ AUTO  URLTest\r\n▌ HK 02                        →\r\n  HK 02                      36\r\n  Trojan · UDP".encode())
        self.assertEqual(helpers["candidate_order"](terminal), ["AUTO", "HK 02"])
        self.assertEqual(helpers["candidate_position"](terminal, "HK 02"), (2, 2))
        self.assertTrue(helpers["chosen"](terminal, "AUTO"))
        self.assertFalse(helpers["chosen"](terminal, "HK 02"))

    def test_wide_group_name_skips_another_groups_selected_member(self):
        helpers = runpy.run_path(str(Path(__file__).with_name("proxies-pty.py")))
        screen = Screen(115, 4)
        terminal = SimpleNamespace(screen=screen)
        screen.feed("  PROXY   AUTO    Selector   ⚡︎   ⌖   ≡   7  ⌄\r\n  AUTO    HK 02   URLTest    ⚡︎   ⌖   ≡   4  ⌄".encode())
        self.assertEqual(helpers["group_header"](terminal, "AUTO")[:2], (2, 1))

    def test_group_disclosure_stops_before_the_scrollbar(self):
        helpers = runpy.run_path(str(Path(__file__).with_name("proxies-pty.py")))
        for rail in ("│", "┃", "↑", "↓", "↕"):
            with self.subTest(rail=rail):
                screen = Screen(40, 4)
                screen.feed(f"  工作│组  台北  7  ⌄    {rail} \r\n  NODE  1  ⌄  text".encode())
                terminal = SimpleNamespace(screen=screen)
                self.assertEqual(helpers["group_disclosure"](terminal, "工作│组"), "⌄")
                self.assertIsNone(helpers["group_disclosure"](terminal, "NODE"))

    def test_rule_mode_marker_precedes_title_padding(self):
        helpers = runpy.run_path(str(Path(__file__).with_name("proxies-pty.py")))
        words = helpers["labels"]("en")
        for marker in ("*", "+"):
            with self.subTest(marker=marker):
                screen = Screen(40, 4)
                screen.feed(f"{marker} rule   global  direct ".encode())
                terminal = SimpleNamespace(screen=screen, wait_until=lambda ready, *args, **kwargs: self.assertTrue(ready()))
                self.assertEqual(helpers["proxy_mode_faces"](terminal, words), [(0, 0, 8), (8, 0, 8), (16, 0, 8)])
                helpers["wait_mode"](terminal, words, "rule")

    def test_back_button_padding_is_not_a_group_heading(self):
        helpers = runpy.run_path(str(Path(__file__).with_name("proxies-pty.py")))
        parse = helpers["member_header"]
        for title in ("Back", "返回", "HK 01"):
            self.assertIsNone(parse((" " * 25 + "← " + title).ljust(160)))
        for prefix in ("  ", " › "):
            match = parse((prefix + "← HK 01   AUTO → HK 02     14").ljust(80))
            self.assertEqual((match["name"], match["count"], match.start("icon")), ("HK 01", "14", len(prefix)))

    def test_member_heading_distinguishes_current_path_from_group(self):
        helpers = runpy.run_path(str(Path(__file__).with_name("proxies-pty.py")))
        screen = Screen(40, 4)
        terminal = SimpleNamespace(screen=screen, settle=lambda: None)
        screen.feed("› ← PROXY  AUTO → HK 02      8    \r\n    Selector   ⚡︎   ⌖   ≡".encode())
        self.assertEqual(helpers["group_disclosure"](terminal, "PROXY"), "←")
        self.assertIsNone(helpers["group_disclosure"](terminal, "AUTO"))
        self.assertIsNone(helpers["group_disclosure"](terminal, "HK 02"))
        self.assertEqual(helpers["group_action_position"](terminal, "PROXY", "⌖"),
                         (screen.cells[1].index("⌖"), 1))

    def test_action_position_ignores_group_and_node_text(self):
        helpers = runpy.run_path(str(Path(__file__).with_name("proxies-pty.py")))
        for width in (40, 80, 115, 160):
            with self.subTest(width=width):
                screen = Screen(width, 4)
                terminal = SimpleNamespace(screen=screen, settle=lambda: None)
                # Both names include text that also appears on sort buttons.
                if width < 115:
                    screen.feed("  A-Z  台北 Amsterdam ms  7  ⌄\r\n  Selector   ⚡︎   ⌖   ≡".encode())
                    action_y = 1
                else:
                    screen.feed("  A-Z   台北 Amsterdam ms    Selector   ⚡︎   ⌖   ≡   7  ⌄".encode())
                    action_y = 0
                for label in ("ms", "A-Z"):
                    self.assertFalse(helpers["group_has_action"](terminal, "A-Z", label))
                for label in ("⌖", "≡"):
                    self.assertEqual(helpers["group_action_position"](terminal, "A-Z", label),
                                     (screen.cells[action_y].index(label), action_y))

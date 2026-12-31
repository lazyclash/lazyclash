#!/usr/bin/env python3
"""Verify Overview through a real controlling PTY with an in-memory backend.

No real core, managed data, network or service is used. Optional PNGs redraw captured VT
cells and colors; they are not native terminal-app screenshots.
"""
import argparse
import base64
import json
from pathlib import Path
import re
import sys
import time
import uuid

from pty_driver import cell_width
from tui_layout import sidebar_visible

from pty_checks import button_text, check_color_profile, check_segmented_selection, load_labels, segment_focused


SIZES = ((160, 45), (120, 32), (80, 24), (60, 20), (40, 16), (160, 45))
PROFILE_NAME = "日常订阅 · 工作与生活.yaml"
PROFILE_SCENARIOS = ("profiles-empty", "profiles-unselected", "profiles-applied")
DEFAULT_SITES = ("GitHub", "Google", "Cloudflare", "Bilibili")
WEBSITE_TEST_ICON = "⚡︎"
WEBSITE_SPINNER_FRAMES = frozenset("⠋⠙⠹⠸⠼⠴⠦⠧⠇⠏")


def labels(language):
    return load_labels(language)


def fixture_terminal(preview, binary, report, language, profile, scenario):
    environment = {"LAZYCLASH_OVERVIEW_PTY_REPORT": str(report),
                   "LAZYCLASH_OVERVIEW_PTY_LANGUAGE": language,
                   "LAZYCLASH_OVERVIEW_PTY_SCENARIO": scenario}
    return preview.Terminal.fixture(
        binary, "TestOverviewPTYFixture", environment=environment, language=language,
        profile=profile, screen_type=preview.StyledScreen)


def focused(terminal, label):
    # A trailing chevron in the left card cannot focus the adjacent card.
    pattern = r"(?:› {0,2}(?:[<\[] *)?|\+ {0,2})" + re.escape(label) + r"(?:\s|[>\]]|$)"
    return any(re.search(pattern, button_text(row)) for row in terminal.screen.text().splitlines())


def heading_focused(terminal, label):
    for x, y in text_points(terminal, label):
        if terminal.screen.styles[y][x][3] == 1:
            return True
        for column, cell in enumerate(terminal.screen.cells[y][x:], x):
            if cell in ("›", "❯", "󰅂", "󰄾"):
                return terminal.screen.styles[y][column][3] == 1 or cell in ("❯", "󰄾")
    return False


def core_heading(terminal, words, scenario):
    title = words["dashboard.overview.service"]
    scope = words["settings.systemService" if scenario == "pending" else "settings.userService"]
    for label in (title, "Mihomo · " + scope, scope):
        if text_point(terminal, label):
            return label
    raise AssertionError("Missing core heading\n" + terminal.screen.text())


def assert_core_affordance(terminal, words, scenario, profile, expect_focus=False):
    cells = terminal.screen.cells
    title = core_heading(terminal, words, scenario)
    x, y = text_point(terminal, title)
    right = next(i for i in range(x, len(cells[y])) if cells[y][i] in ("›", "❯")) + 1
    heading = "".join(cells[y][x:right-1]).strip()
    scope = words["settings.systemService" if scenario == "pending" else "settings.userService"]
    compact = scope in heading
    assert heading in (title, title + "  Mihomo · " + scope), "incorrect heading: " + repr(heading)
    assert heading_focused(terminal, title) == expect_focus, "incorrect core heading focus"
    if scenario == "unavailable":
        status = "! " + words["dashboard.status.unknown"]
    elif scenario == "stopped":
        status = "○ " + words["dashboard.status.stopped"]
    else:
        status = "● " + words["dashboard.status.running"]

    # The plain heading leaves a cell after its chevron. The closing
    # bracket of the lifecycle button can occupy that last cell below.
    body_end = right + 1 if profile == "no-color" else right
    body = ["".join(row[x:body_end]).strip() for row in cells[y + (1 if compact else 2):]]
    assert body and body[0].startswith(status), "missing state below the core heading: " + repr(body[:3])
    clock = r"\b[0-9]{2,}:[0-5][0-9]:[0-5][0-9]\b"
    running = scenario not in ("stopped", "unavailable")
    assert bool(re.search(clock, body[0])) == running, "incorrect core uptime: " + repr(body[:2])
    if running:
        assert re.match(re.escape(status) + "  " + clock, body[0]), "expected a plain clock beside the running status"
    action = words["dashboard.core.stop" if running else "dashboard.core.start"]
    if scenario != "unavailable":
        tail = button_text(body[0]).removeprefix(status).strip()
        expected = r"\[\s*" + re.escape(action) + r"\s*\]$" if profile == "no-color" else re.escape(action) + r"\s*\]?$"
        assert re.search(expected, tail), "missing separate lifecycle button: " + body[0]
    else:
        assert not body[0].removeprefix(status).strip(), "unknown state offered a service action"
    if sidebar_visible(terminal.screen.columns, terminal.screen.rows):
        assert not any(re.search(clock, "".join(row[:20])) for row in cells), "sidebar duplicated the core uptime"
    if terminal.screen.rows >= 16 and not compact:
        assert any("Mihomo" in row for row in body), "missing core identity below the state"
    if scenario in ("drift", "unavailable") and terminal.screen.rows >= 24:
        key = "dashboard.core.restartVersion" if scenario == "drift" else "dashboard.core.doctorHint"
        assert any(words[key] in row for row in body), "missing core diagnostic: " + words[key]
    if scenario == "running":
        assert words["dashboard.core.restartVersion"] not in terminal.screen.text(), "equivalent versions prompted a restart"
    return action


def inspect_core_management(preview, terminal, output, words, scenario, args, mouse):
    manage = core_heading(terminal, words, scenario)
    installed = words["settings.coreVersion"]
    version = "v1.20.0" if scenario == "drift" else "v1.19.33"
    if mouse:
        terminal.click(*heading_point(terminal, manage))
    else:
        assert heading_focused(terminal, manage), "keyboard focus did not enter Manage"
        terminal.key(b"\r")
    terminal.wait(version + " ❯")
    terminal.settle()
    screen = terminal.screen.text()
    heading = text_point(terminal, words["settings.core"])
    field = text_point(terminal, version + " ❯")
    assert heading and field and heading[1] < field[1], "Core Management heading and installed version must be visible"
    row = screen.splitlines()[field[1]]
    assert version + " ❯" in row, "missing version link in Settings: " + row
    assert re.search(r"›\s*" + re.escape(installed), row), "Settings did not focus the installed version: " + row
    assert words["wizard.manual_install"] not in screen, "Manage opened version details before the row was activated"
    preview.capture(terminal, output, "core-management-%dx%d" % (terminal.screen.columns, terminal.screen.rows), args)
    if not mouse:
        terminal.key(b"\r")
        terminal.wait(words["wizard.manual_install"])
        terminal.wait(words["core_update.check"])
        terminal.key(b"\x1b")
        terminal.wait_absent(words["wizard.manual_install"])
        terminal.settle()
        assert focused(terminal, installed), "Closing version details did not return to the installed version"
    terminal.key(b"\x1b")
    terminal.wait(manage)
    terminal.settle()
    # Returning to a mouse entry restores its action without a keyboard marker.
    assert heading_focused(terminal, manage) == (not mouse), "unexpected Manage focus marker"
    assert "Enter " + words["navigation.controls.manageCore"] in terminal.screen.text().splitlines()[-1]


def wait_ip_refresh_hover(terminal, x, y, accent, surface):
    # A quiet PTY may still show the idle icon from keyboard traversal.
    terminal.wait_until(lambda: terminal.screen.styles[y][x][:2] == (accent, surface),
                        "IP refresh icon did not show its hover style",
                        timeout=4, interval=0.03, read_first=False)


def tab_to_next_control(terminal, moved=None):
    # A quiet PTY can still be displaying the previous focus. Advance one
    # control per completed redraw, even on a slow machine.
    before = len(terminal.raw)
    terminal.send(b"\t")
    terminal.wait_until(lambda: len(terminal.raw) > before and (moved is None or moved()),
                        "Tab did not redraw keyboard focus",
                        timeout=4, interval=0.03)


def tab_to_cards(terminal):
    # Navigation can still show the bottom of the page. Wait for the outline
    # before reading a title: the service scope alone can look like a compact heading.
    tab_to_next_control(terminal, lambda: any("┌" in row for row in terminal.screen.cells))
    terminal.settle()


def tab_controls(terminal, expected, modes, headings, profile):
    expected = expected + headings

    def has_focus(label):
        if label in headings:
            return heading_focused(terminal, label)
        if label in modes:
            if profile == "no-color":
                # On a 12-cell segment the marker can be three blanks from the label.
                pattern = r"[›+] {0,3}" + re.escape(label) + r"(?=\s|$)"
                return any(re.search(pattern, row) for row in terminal.screen.text().splitlines())
            return any(terminal.screen.styles[y][x][3] == 1 for x, y in text_points(terminal, label))
        return focused(terminal, label)

    def current():
        return {label for label in expected if has_focus(label)}

    def site_focus():
        # Offline site menus share a footer and only move the focus marker.
        return tuple(site for site in DEFAULT_SITES if focused(terminal, site))

    seen = set()
    for _ in range(30):
        terminal.settle()
        active = current()
        seen.update(active)
        if seen == set(expected):
            return
        # A clock update can arrive before the Tab redraw. Adjacent mode
        # buttons share a footer, so also check which control has focus.
        footer = terminal.screen.cells[-1].copy()
        sites = site_focus()
        tab_to_next_control(terminal, lambda: terminal.screen.cells[-1] != footer or current() != active
                            or site_focus() != sites)
    raise AssertionError("Tab did not reveal controls: " + repr(set(expected) - seen) + "\n" + terminal.screen.text())


def focus_control(terminal, label, check=focused):
    for _ in range(30):
        terminal.settle()
        if check(terminal, label):
            return
        tab_to_next_control(terminal)
    raise AssertionError("Tab did not focus: " + label + "\n" + terminal.screen.text())


def check_profile(preview, terminal, profile):
    raw = bytes(terminal.raw)
    check_color_profile(raw, profile)


def assert_borderless(terminal):
    assert not any(value in terminal.screen.text() for value in "┌┐└┘"), "inactive card retained an outer border"
    # Allow a divider inside the card content.
    for row in terminal.screen.cells:
        assert row.count("│") <= 1, "inactive card retained outer sides"


def return_navigation(terminal, words):
    terminal.settle()
    wide = sidebar_visible(terminal.screen.columns, terminal.screen.rows)
    prefix = words["navigation.sidebar" if wide else "navigation.menu"].split(" · ")[0]
    if prefix in terminal.screen.text().splitlines()[-1]:
        return
    terminal.key(b"\x1b")
    deadline = time.monotonic() + 5
    while time.monotonic() < deadline:
        terminal.read(0.05)
        if (not terminal.screen.synchronized and terminal.screen.state == "text"
                and prefix in terminal.screen.text().splitlines()[-1]):
            return
    raise AssertionError("Esc did not restore navigation focus\n" + terminal.screen.text())


def text_point(terminal, label):
    return terminal.screen.find_text(label)


def heading_point(terminal, label):
    x, y = terminal.screen.require_text(label)
    for column in range(x + cell_width(label), len(terminal.screen.cells[y])):
        if terminal.screen.cells[y][column] in ("›", "❯", "󰅂", "󰄾"):
            return column, y
    raise AssertionError("Missing heading arrow: " + label)


def text_points(terminal, label):
    return terminal.screen.text_positions(label)


def click_point(terminal, point):
    terminal.click(*point)


def mouse_event(terminal, button, point, final):
    terminal.mouse_event(button, *point, final)


def check_network_modal(terminal, title, profile):
    cells = terminal.screen.cells
    if profile == "no-color":
        x, y = next((x, y) for x, y in text_points(terminal, title)
                    if y > 0 and "┌" in cells[y-1][:x] and "┐" in cells[y-1][x+1:])
        top = y - 1
        left = max(i for i in range(x) if cells[top][i] == "┌")
        right = next(i for i in range(x+1, len(cells[top])) if cells[top][i] == "┐")
        bottom = next(i for i in range(y+1, len(cells)) if cells[i][left] == "└" and cells[i][right] == "┘")
    else:
        styles = terminal.screen.styles
        x, y = next((x, y) for x, y in text_points(terminal, title)
                    if y > 0 and styles[y][x][1] != styles[y][0][1])
        top = y - 1
        surface = styles[y][x][1]
        columns = [i for i, cell in enumerate(styles[top]) if cell[1] == surface]
        left, right = min(columns), max(columns)
        bottom = next(i for i in range(y+1, len(cells)) if styles[i][left][1] != surface) - 1
        for row in (cells[top], cells[bottom]):
            assert all(cell == " " for cell in row[left:right+1]), (title, row)
    margins = left, len(cells[top])-1-right, top, len(cells)-1-bottom
    assert min(margins[:2]) >= 2 and min(margins[2:]) >= 1, (title, margins)
    assert abs(margins[0]-margins[1]) <= 1 and abs(margins[2]-margins[3]) <= 1, (title, margins)
    return left, top, right, bottom


def inspect_network_editors(preview, terminal, output, words, profile, scenario, args):
    edit = words["dashboard.overview.network"]
    focus_control(terminal, edit, heading_focused)
    point = text_point(terminal, edit)
    assert point, "network card missing its settings shortcut"
    click_point(terminal, heading_point(terminal, edit))
    terminal.wait(words["settings.network"])
    terminal.wait(words["terminal.title"])
    terminal.wait("17897 ❯")
    terminal.settle()
    if scenario == "pending":
        note = words["tun.notApplied"]
        assert terminal.screen.setting_control(words["dashboard.network.tun"], note)
        assert terminal.screen.text().count(note) == 1
    if scenario == "running":
        # The unfocused settings behind the dialog can also contain 关闭.
        close = words["profiles.close"]
        close_button = f"›[{close}]" if profile == "no-color" else f"› {close}"
        for heading, title, marker in (("dashboard.field.systemProxy", "network.systemConfig.title", words["bypass.offline"]),
                                       ("dashboard.network.tun", "network.tunConfig.title", close_button)):
            click_point(terminal, terminal.screen.setting_control(words[heading], "⚙"))
            terminal.wait(words[title])
            terminal.wait(marker)
            assert words["system.enable"] not in terminal.screen.text()
            assert words["tun.enable"] not in terminal.screen.text()
            terminal.key(b"\x1b")
            terminal.wait_absent(marker)
            terminal.settle()
            terminal.wait("Enter " + words[title])
            terminal.key(b"\r")
            terminal.wait(marker)
            terminal.key(b"\x1b")
            terminal.wait_absent(marker)
            terminal.settle()
    preview.capture(terminal, output, "proxy-access-160x45", args)
    click_point(terminal, terminal.screen.setting_control(words["settings.proxyPorts"], "17897 ❯"))
    terminal.wait(words["access.proxyTitle"])
    terminal.wait(words["access.proxyHint"])
    terminal.key(b"\x1b")
    terminal.wait_absent(words["access.proxyHint"])
    terminal.settle()
    sections = [("terminal", words["terminal.title"], words["network.terminalConfig.title"])]
    if scenario == "pending":
        sections.append(("system", words["dashboard.field.systemProxy"], words["network.systemConfig.title"]))
        sections.append(("tun", words["dashboard.network.tun"], words["network.tunConfig.title"]))
    for section, heading, title in sections:
        terminal.settle()
        point = terminal.screen.setting_control(heading, "⚙")
        assert point, "missing settings detail: " + heading
        click_point(terminal, point)
        cancel = words["ports.back" if section == "system" else "ports.cancel"]
        terminal.wait(title)
        terminal.wait(cancel)
        if section == "system":
            terminal.wait("GNOME")
            terminal.wait(words["system.enable"])
        if section == "terminal":
            terminal.wait("Bash")
            terminal.wait(words["profile_settings.save"])
            if scenario in ("stopped", "unavailable"):
                terminal.wait(words["dashboard.status.unavailable"])
                assert "127.0.0.1:17897" not in terminal_dialog_text(terminal, words, profile), "editor exposed a stale port"
            else:
                terminal.wait("127.0.0.1:17897")
            for hidden in ("19097", "private-user", "private-password", "private-path", "private-token", "private-fragment"):
                assert hidden not in terminal.screen.text(), "terminal editor leaked controller details: " + hidden
        for w, h in ((160, 45), (80, 24), (40, 16)):
            terminal.resize_until(
                w, h, lambda: text_point(terminal, title) and text_point(terminal, cancel),
                f"Network dialog did not reflow at {w}x{h}")
            left, top, right, _ = check_network_modal(terminal, title, profile)
            assert "─" in terminal.screen.cells[top+2][left+1:right], "missing proxy dialog divider"
            if h >= 24:
                assert not "".join(terminal.screen.cells[top+3][left+1:right]).strip(), "crowded proxy header"
            # Clicking the backdrop and paging the viewport leave the modal in control.
            click_point(terminal, (0, 0))
            terminal.key(b"\x1b[6~")
            terminal.wait(title)
            terminal.wait(cancel)
            preview.capture(terminal, output, f"{section}-config-{w}x{h}", args)
        # A delayed SIGWINCH can leave the entire 40x16 dialog visible.
        # Wait for the footer in the expanded area before reading its bounds.
        old_rows = terminal.screen.rows
        terminal.resize_until(
            160, 45, lambda: text_point(terminal, title) and any(y >= old_rows for _, y in text_points(terminal, cancel)),
            "Network dialog did not return to 160x45")
        if section == "tun" and scenario == "pending":
            terminal.wait(cancel)
            # The runtime mismatch needs an explicit recovery action.
            terminal.wait(words["diagnostic.snapshot.tunMismatch"])
            assert terminal.screen.setting_control(words["network.tunConfig.runtime"], words["tun.notApplied"])
            terminal.wait(words["tun.retry"])
            terminal.wait(words["tun.clear"])
        if section == "tun":
            # The backdrop can contain the same Chinese word in a status label.
            left, top, right, bottom = check_network_modal(terminal, title, profile)
            point = next((x, y) for x, y in text_points(terminal, cancel) if left < x < right and top < y < bottom)
            # Wait for the editable form before closing without saving.
            terminal.wait(words["tun.field.device"])
            click_point(terminal, point)
        else:
            terminal.key(b"\x1b")
        # The settings row's Enter hint uses the same text as the dialog title.
        modal_action = {"system": "system.enable", "terminal": "profile_settings.save", "tun": "tun.enable"}
        terminal.wait_absent(words[modal_action[section]])
        terminal.settle()
        # Keyboard activation reopens the editor that the mouse entered.
        terminal.key(b"\r")
        terminal.wait(title)
        terminal.wait(cancel)
        terminal.key(b"\x1b")
        terminal.wait_absent(words[modal_action[section]])
        terminal.settle()

    def resize_bypass(width, height):
        # A growing terminal can briefly retain both section labels from
        # the compact layout. Wait for the right-aligned action to move.
        def ready():
            save = text_point(terminal, words["profile_settings.save"])
            return save and save[0] >= width // 2

        terminal.resize_until(width, height, ready, f"Bypass dialog did not reflow at {width}x{height}")

    title = words["network.bypassConfig.title"]
    click_point(terminal, terminal.screen.setting_control(title, "❯"))
    terminal.wait(words["bypass.common"])
    terminal.wait(words["bypass.systemSection"])
    terminal.settle()
    assert words["bypass.effective"] not in terminal.screen.text()
    resize_bypass(80, 24)
    terminal.wait(words["bypass.terminalSection"])
    terminal.wait(words["bypass.systemSection"])
    preview.capture(terminal, output, "bypass-80x24", args)
    if scenario == "pending":
        heading = words["bypass.terminalSection"]
        terminal.click_text(heading)
        terminal.wait(words["bypass.matches"])
        terminal.wait(words["bypass.defaultsOnly"])
        terminal.settle()
        assert words["bypass.inherited"] not in terminal.screen.text()
        preview.capture(terminal, output, "bypass-matched-80x24", args)
        terminal.click_text(heading)
        terminal.wait_absent(words["bypass.matches"])
        terminal.key(b"\x1b[Z" * 2)
        terminal.settle()
    terminal.key(b"corp.example")
    terminal.key(b"\t\r")
    terminal.wait("192.168.0.0/16")
    terminal.settle()
    resize_bypass(160, 45)
    for scope in ("terminal", "system"):
        heading = words["bypass." + scope + "Section"]
        terminal.click_text(heading)
        terminal.wait(words["bypass.effective"])
        terminal.wait("corp.example")
        preview.capture(terminal, output, f"bypass-{scope}-160x45", args)
        terminal.click_text(heading)
        terminal.wait_absent(words["bypass.effective"])
        terminal.settle()
    resize_bypass(40, 16)
    terminal.key(b"\x1b[Z" * 3)
    terminal.key(b"\x1b[A" * 3)
    terminal.wait("corp.example")
    preview.capture(terminal, output, "bypass-40x16", args)
    resize_bypass(160, 45)
    terminal.key(b"\x1b")
    terminal.wait_absent(words["bypass.common"])
    terminal.key(b"\r")
    terminal.wait(words["bypass.common"])
    assert "corp.example" not in terminal.screen.text()
    terminal.key(b"\x1b")
    terminal.wait_absent(words["bypass.common"])
    terminal.key(b"\x1b")
    terminal.wait(words["dashboard.website.title"])
    terminal.settle()
    assert heading_focused(terminal, edit), "Esc did not return to the network card shortcut"


def subscription_usage(terminal, *, overview=True):
    amount = "3.0 GiB / 10.0 GiB"
    date = r"(\d{4}-\d{2}-\d{2})"
    point = text_point(terminal, amount)
    assert point is not None, "subscription card omitted its used and total quota"
    x, y = point
    row = "".join(terminal.screen.cells[y][x:])
    expected = amount + " (30.0%)" if overview else amount
    expiry = re.match(re.escape(expected) + r"\s+" + date, row)
    assert expiry, "unexpected quota or expiry: " + row
    bar_y = y + 1
    assert x == 0 or terminal.screen.cells[bar_y][x - 1] not in ("━", "─"), "quota must align with the usage bar"
    track = "".join(terminal.screen.cells[bar_y][x:])
    bar = re.match(r"━+─+", track)
    assert bar, "subscription card omitted the usage bar"
    assert "%" not in track, "subscription card repeated usage as a percentage"
    assert abs(bar.group().count("━") - len(bar.group()) * 0.3) <= 0.5, "usage bar should be 30% full"
    return expiry.group(1)


def assert_card_outline(terminal, profile, complete=True):
    terminal.wait_until(lambda: any("┌" in row for row in terminal.screen.cells),
                        "Card outline did not appear", timeout=4, interval=0.03, read_first=False)
    cells = terminal.screen.cells
    corners = [(x, y) for y, row in enumerate(cells) for x, value in enumerate(row) if value == "┌"]
    assert len(corners) == 1, "card focus did not draw exactly one top-left corner"
    left, top = corners[0]
    right = next((x for x in range(left + 1, len(cells[top])) if cells[top][x] == "┐"), None)
    assert right is not None, "card focus omitted its top-right corner"
    assert all(value == "─" for value in cells[top][left + 1:right]), "card focus has an incomplete top edge"
    bottom = next((y for y in range(top + 1, len(cells)) if cells[y][left] == "└"), None)
    if complete:
        assert bottom is not None, "card focus omitted its bottom-left corner"
    if bottom is not None:
        assert cells[bottom][right] == "┘", "card focus omitted its bottom-right corner"
        assert all(value == "─" for value in cells[bottom][left + 1:right]), "card focus has an incomplete bottom edge"
        assert all(cells[y][left] == cells[y][right] == "│" for y in range(top + 1, bottom)), "card focus has incomplete side edges"
    if profile != "no-color":
        color = terminal.screen.styles[top][left][0]
        if isinstance(color, str):
            color = tuple(int(color[index:index + 2], 16) for index in (1, 3, 5))
        assert color[0] > 190 and color[0] >= color[1] > color[2] and color[1] >= 110, "card outline lost its yellow focus color"
    return {"x": left, "y": top, "width": right - left + 1,
            "height": bottom - top + 1 if bottom is not None else None}


def inspect_network_card(terminal, outline, words, scenario):
    x, y = outline["x"], outline["y"]
    right, bottom = x + outline["width"], y + outline["height"]
    card_rows = ["".join(row[x:right]) for row in terminal.screen.cells[y:bottom]]
    card_text = "\n".join(card_rows)
    assert card_text.count("›") == 1, "network card needs one settings entry"
    title = words["dashboard.overview.network"]
    assert any(title in line and "›" in line for line in card_rows), "configuration must be in the header"
    # When a narrow row needs a short label both names change together.
    compact = words["dashboard.field.systemProxy"] not in card_text
    shell = words["dashboard.network.terminalShort" if compact else "terminal.title"]
    assert shell in card_text, "fixture shell must always remain visible"
    tun = words["dashboard.network.tun"]
    assert tun in card_text, card_text
    desktop = words["dashboard.network.desktopShort" if compact else "dashboard.field.systemProxy"]
    names = (shell, desktop, tun)
    rows = [next(i for i, line in enumerate(card_rows) if name in line) for name in names]
    assert rows[0] < rows[1] < rows[2], card_text
    # Basic mode uses the slider for steady state and the gear for details.
    for i, row in enumerate(rows):
        check_network_switch(card_rows[row], on=False)
        assert " ›" not in card_rows[row].rstrip(), card_text
    if scenario == "running":
        assert "○" not in card_rows[rows[0]], card_text
    for hidden in ("127.0.0.1:", "17897"):
        assert hidden not in card_text, "network summary retained " + hidden


def check_network_switch(row, on, *, gear=True):
    tracks = ("░░██", "\ue0b6 \ue0b6\ue0b4") if on else ("██░░", "\ue0b6\ue0b4 \ue0b4")
    if gear:
        assert "⚙" in row, row
    assert any(track in row for track in tracks), row


def network_switch_point(screen, label):
    gear, y = screen.setting_control(label, "⚙")
    return next(x for x in range(gear, screen.columns) if screen.cells[y][x] in ("░", "█", "\ue0b6")), y


def route_mode_titles(preview, terminal, words, x, y, right, bottom):
    titles = {}
    for mode in ("rule", "global", "direct"):
        label = words["dashboard.mode." + mode]
        tx, ty = next((tx, ty) for tx, ty in text_points(terminal, label)
                      if x <= tx < right and y <= ty < bottom)
        titles[mode] = (tx, ty, preview.cell_width(label))
    return titles


def next_card(terminal, title):
    def focused_title():
        point = text_point(terminal, title)
        if point is None:
            return False
        x, y = point
        row = terminal.screen.cells[y]
        return "│" in row[:x] and "│" in row[x + 1:]

    # Both titles can already be visible while the previous card is focused.
    terminal.key(b"\x1b[B")
    terminal.wait_until(focused_title, "card focus did not reach " + title, read_first=False)
    terminal.settle()  # The rest of the outline can arrive in a later PTY read.


def card_title(words, name):
    if name == "profile":
        return words["dashboard.profile.active"]
    if name == "websites":
        return words["dashboard.website.title"]
    if name == "traffic":
        return words["dashboard.traffic.title"]
    return words["dashboard.overview." + name]


def inspect_row_cards(preview, terminal, output, width, height, words, profile, scenario, args):
    names = ("service", "profile", "network", "route", "websites", "ipInfo", "traffic")
    titles = [card_title(words, name) for name in names]
    initial_positions = [text_point(terminal, title) for title in titles]
    if profile != "no-color" and all(initial_positions[i] for i in (2, 3, 5)):
        network_x, _ = initial_positions[2]
        route_x, route_y = initial_positions[3]
        ip_y = initial_positions[5][1]
        backgrounds = terminal.screen.styles
        panel = backgrounds[route_y][route_x][1]
        gutter = backgrounds[ip_y - 2]  # The IP title is one row below its top edge.
        assert all(cell[1] != panel for cell in gutter[network_x:route_x + 1]), \
            "the gap between card rows must continue across both columns"
    geometry = []
    for index, (name, title) in enumerate(zip(names, titles)):
        outline = assert_card_outline(terminal, profile)
        point = text_point(terminal, title)
        assert point is not None and outline["x"] < point[0] < outline["x"] + outline["width"], "card browsing lost semantic identity: " + name
        assert outline["y"] < point[1] < outline["y"] + outline["height"], "card outline surrounds the wrong title: " + name
        geometry.append(outline)
        if name in ("route", "ipInfo"):
            x, y = outline["x"], outline["y"]
            bottom = "".join(terminal.screen.cells[y + outline["height"] - 2][x:x + outline["width"]])
            assert not re.search(r"\d+/\d+ ›", bottom), f"{name} card shows a page button: {bottom}"
        if name == "traffic" and scenario in ("running", "pending", "drift", "direct"):
            for value in ("12.0 KB/s", "2.2 MB/s"):
                assert value in terminal.screen.text(), "traffic card omitted a live rate: " + value
        if name == "network":
            inspect_network_card(terminal, outline, words, scenario)
        if name == "route":
            x, y = outline["x"] + 1, outline["y"] + 1
            right, bottom = x + outline["width"] - 2, y + outline["height"] - 2
            lines = ["".join(row[x:right]).strip() for row in terminal.screen.cells[y:bottom]]
            if scenario != "unavailable":
                selected = {"direct": "direct", "drift": "global"}.get(scenario, "rule")
                mode_titles = route_mode_titles(preview, terminal, words, x, y, right, bottom)
                check_segmented_selection(terminal, mode_titles, selected, profile)
                modes = mode_titles["rule"][1] - y
                assert modes == 3 and lines[1] == lines[6] == "", lines
                if profile == "no-color":
                    assert lines[2] == lines[4] == "", lines
                else:
                    assert lines[2] and set(lines[2]) == {"▁"} and lines[4] == "▔" * len(lines[2]), lines
            if scenario in ("running", "pending", "drift", "direct", "stopped"):
                detail = {
                    "running": "AUTO ▾ → 新加坡 02",
                    "pending": "PROXY → 香港 01 · 日常线路 ▾",
                    "drift": "GLOBAL → PROXY ▾ → 香港 01 · 日常线路",
                    "direct": words["dashboard.overview.modeDirect"],
                    "stopped": words["dashboard.overview.nextStart"],
                }[scenario]
                assert lines[5] == detail, lines
            else:
                assert not any("香港 01" in line or "▾" in line for line in lines), lines
        if name == "websites":
            x, y = outline["x"], outline["y"]
            right, bottom = x + outline["width"], y + outline["height"]
            card_text = "\n".join("".join(row[x:right]) for row in terminal.screen.cells[y:bottom])
            for label in (*DEFAULT_SITES, WEBSITE_TEST_ICON):
                assert label in card_text, "website card omitted " + label
            if scenario in ("stopped", "unavailable"):
                key = "dashboard.website.afterStart" if scenario == "stopped" else "dashboard.ip.unavailable"
                assert card_text.count(words[key]) == 1, "website card must show one proxy status"
                assert card_text.count("⚡︎") == 1, "offline sites retained test actions"
        if name == "ipInfo":
            if scenario in ("stopped", "unavailable"):
                message = "dashboard.ip.afterStart" if scenario == "stopped" else "dashboard.ip.unavailable"
                assert words[message] in terminal.screen.text(), "incorrect IP status message"
            else:
                assert_fixture_ip(terminal, words)
        preview.capture(terminal, output, "%s-card-%dx%d" % (name, width, height), args)
        if index + 1 < len(names):
            next_card(terminal, titles[index + 1])
    for first in (0, 2, 4):
        assert geometry[first]["width"] == geometry[first + 1]["width"], "paired cards have unequal column widths"
        assert geometry[first]["height"] == geometry[first + 1]["height"], "paired cards have unequal heights"
        left, right = initial_positions[first:first + 2]
        if left is not None and right is not None:
            assert left[1] == right[1], "paired card titles do not start on the same row"
    assert all(card["height"] == 9 for card in geometry[2:6]), \
        "middle cards should stay nine rows tall: " + repr(geometry[2:6])
    if scenario == "running":
        assert geometry[0]["height"] == (9 if height >= 33 else 7), \
            "first pair did not adapt to the viewport: " + repr(geometry[:2])
    for first in (2, 4, 6):
        before, current = initial_positions[first - 2], initial_positions[first]
        if before is not None and current is not None:
            expected = before[1] + max(geometry[first - 2]["height"], geometry[first - 1]["height"]) + 1
            assert current[1] == expected, "next card row does not follow the taller card and one blank row"
    left, right, websites, ip, traffic = geometry[0], geometry[1], *geometry[4:]
    paired_width = right["x"] + right["width"] - left["x"]
    assert traffic["x"] == left["x"] and traffic["width"] in (paired_width, paired_width + 1), "traffic card does not span the paired columns"
    assert websites["x"] == left["x"] and websites["width"] == left["width"], "website card does not align with the left column"
    assert ip["x"] == right["x"] and ip["y"] == websites["y"], "IP card does not align with the website card"
    (output / ("card-geometry-%dx%d.json" % (width, height))).write_text(json.dumps(dict(zip(names, geometry)), indent=2) + "\n")
    return_navigation(terminal, words)
    tab_to_cards(terminal)


def assert_fixture_ip(terminal, words):
    assert_ip_card(terminal, words, "IPv4", (("203.0.113.17", "Japan · Tokyo"), ("", "")),
                   "25% " + words["dashboard.ip.risk.neutral"],
                   words["dashboard.ip.residential"] + " · " + words["dashboard.ip.native"])


def assert_ip_card(terminal, words, family, address_rows, risk, ip_type):
    screen = terminal.screen.text()
    x, title_y = terminal.screen.require_text(words["dashboard.overview.ipInfo"])
    rows = ((family, words["dashboard.ip.location"]), *address_rows,
            (words["dashboard.ip.riskScore"], words["dashboard.ip.type"]), (risk, ip_type))
    for offset, (left, right) in enumerate(rows, 2):
        # The IP card is rightmost. Ignore its optional outline and the page scrollbar.
        row = "".join(terminal.screen.cells[title_y + offset][x:]).rstrip(" │┃↑↓↕")
        expected = (left + " " + right).strip()
        assert " ".join(row.split()) == expected, f"IP row {offset}: expected {expected!r}, got {row!r}"
    age = re.escape(words["profiles.updated_minutes"]).replace("%d", r"\d+")
    stamp = rf"(?:{re.escape(words['profiles.just_updated'])}|{age})  ↻"
    assert any(re.search(stamp, row)
               for row in screen.splitlines()[title_y:title_y+2]), \
        "IP heading omitted its update time or refresh action"


def inspect_route_picker(preview, terminal, output, words, args):
    def member_delays():
        return re.findall(r"(?:香港 01 · 日常线路|新加坡 02) +(\d+)\b", terminal.screen.text())

    for width, height in ((160, 45), (40, 16)):
        terminal.resize(width, height)
        terminal.settle()
        focus_control(terminal, "AUTO")
        terminal.key(b"\r")
        terminal.wait("负载均衡")
        assert "GLOBAL" not in terminal.screen.text(), "global group offered in Rule mode"
        preview.capture(terminal, output, f"group-menu-{width}x{height}", args)
        terminal.key(b"\x1b[B")  # PROXY follows AUTO in the Rule-mode menu.
        terminal.key(b"\r")
        terminal.wait_absent("负载均衡")
        terminal.wait("香港 01")
        terminal.click_text("▾")
        terminal.wait("办公")
        terminal.click_text("办公")
        terminal.wait_absent("负载均衡")
        terminal.wait("新加坡 02")
        screen = terminal.screen.text()
        assert "办公 ▾ → AUTO ▾ → 新加坡 02" in screen, screen
        preview.capture(terminal, output, f"group-path-{width}x{height}", args)

        # Browsing the direct members must neither select one nor change AUTO.
        terminal.click_text("AUTO ▾")
        terminal.wait_until(lambda: member_delays() == ["36", "78"], "missing member delays")
        preview.capture(terminal, output, f"member-menu-{width}x{height}", args)
        terminal.key(b"02")
        terminal.wait_until(lambda: member_delays() == ["78"], "wrong delay after filtering members")
        preview.capture(terminal, output, f"member-filter-{width}x{height}", args)
        terminal.key(b"\x1b")
        terminal.wait_until(lambda: not member_delays(), "member delays remained after closing the picker")
        terminal.wait("AUTO ▾ → 新加坡 02")

        terminal.click_text("▾")
        terminal.wait("负载均衡")
        terminal.click_text("负载均衡")
        terminal.wait(words["proxies.distributed"])
        terminal.key(b"\r")
        terminal.wait("办公")
        terminal.click_text("AUTO")
        terminal.wait_absent("负载均衡")
        terminal.wait("新加坡 02")
    terminal.resize(160, 45)
    terminal.settle()


def exercise_ip_route(preview, terminal, output, words, profile, report, args):
    terminal.wait("203.0.113.17")
    terminal.settle()
    assert_fixture_ip(terminal, words)
    terminal.key(b"2")
    terminal.wait(words["providers.title.proxies"])
    terminal.click_text(words["dashboard.mode.direct"])
    terminal.wait(words["proxies.direct.description"])
    terminal.click_text(words["dashboard.mode.global"])
    terminal.wait("GLOBAL")

    # The return to Overview starts one lookup for Global. Change the actual
    # mode again while that response is held back by the fixture.
    terminal.key(b"1")
    terminal.wait(words["dashboard.ip.loading"])
    terminal.click_text(words["dashboard.mode.direct"])
    terminal.wait(words["dashboard.overview.modeDirect"])
    parts = ("2001:db8:1020:3040:", "5060:7080:90ab:cdef")
    paired = ((parts[0], "United States"), (parts[1], "San Francisco"))
    risk = "72% " + words["dashboard.ip.risk.veryHigh"]
    ip_type = words["dashboard.ip.nonResidential"] + " · " + words["dashboard.ip.broadcast"]

    def visible_type(width):
        if cell_width(ip_type) <= width:
            return ip_type
        prefix = ip_type
        while cell_width(prefix) >= width:
            prefix = prefix[:-1]
        return prefix + "…"

    terminal.wait(parts[1])
    terminal.settle()
    assert_ip_card(terminal, words, "IPv6", paired, risk, ip_type)
    assert "203.0.113.99" not in terminal.screen.text(), terminal.screen.text()
    preview.capture(terminal, output, "ip-latest-route", args)
    terminal.resize(120, 32)
    terminal.settle()
    compact_type = visible_type(20)
    assert_ip_card(terminal, words, "IPv6", paired, risk, compact_type)
    preview.capture(terminal, output, "ip-route-120x32", args)
    details = [("location", "San Francisco", "United States · California · San Francisco")]
    if compact_type != ip_type:
        details.append(("type", compact_type, ip_type))
    for field, visible, full in details:
        mouse_event(terminal, 35, terminal.screen.require_text(visible), "M")
        terminal.wait(full)
        assert all(part in terminal.screen.text() for part in parts), "IP detail tooltip covered the address"
        preview.capture(terminal, output, f"ip-route-{field}-hover", args)
        mouse_event(terminal, 35, (0, 0), "M")
        terminal.wait_absent(full)
    return_navigation(terminal, words)

    # Stacked cards show the region as well. The full IPv6 address needs
    # three lines at 40 columns and two at 80 columns.
    for width, height, address, kind in (
        (40, 16, ("2001:db8:1020:", "3040:5060:7080:", "90ab:cdef"), visible_type(15)),
        (80, 24, (*parts, ""), ip_type),
    ):
        terminal.resize(width, height)
        terminal.settle()
        if width == 40:
            terminal.key(b"\t")
            terminal.settle()
            for _ in range(5):
                terminal.key(b"\x1b[B")
                terminal.settle()
        outline = assert_card_outline(terminal, profile)
        x, y = terminal.screen.require_text(words["dashboard.overview.ipInfo"])
        assert outline["y"] < y < outline["y"] + outline["height"] and outline["x"] < x, outline
        rows = zip(address, ("United States", "California", "San Francisco"))
        assert_ip_card(terminal, words, "IPv6", rows, risk, kind)
        preview.capture(terminal, output, f"ip-route-{width}x{height}", args)
    terminal.exit()
    calls = json.loads(report.read_text())
    assert calls["ip_lookups"] == 3 and calls["modes"] == 3 and calls["selections"] == 0, calls
    print("PASS IP route changes: one initial lookup, deferred off Overview, latest selection displayed", flush=True)


def exercise_mode_read_error(preview, terminal, output, words, profile, report, args):
    saved = words["dashboard.mode.direct"]
    diagnostic = words["diagnostic.api.configResponse"]
    direct_route = words["dashboard.overview.modeDirect"]
    for width, height in ((160, 45), (120, 32), (88, 38)):
        terminal.resize(width, height)
        terminal.wait(saved)
        terminal.settle()
        x, y = text_point(terminal, words["dashboard.overview.route"])
        titles = route_mode_titles(preview, terminal, words, x, y + 1, width, height)
        check_segmented_selection(terminal, titles, "direct", profile)
        screen = terminal.screen.text()
        assert words["dashboard.sidebar.savedMode"] in screen, screen
        assert words["dashboard.overview.retryMode"].split(".")[0] in screen, screen
        for label in (words["dashboard.control.savedMode"] % "", words["dashboard.control.runningMode"] % "",
                      words["dashboard.overview.reapplyMode"], diagnostic, direct_route):
            assert label.strip() not in screen, screen
        preview.capture(terminal, output, f"mode-read-error-{width}x{height}", args)
    click_point(terminal, titles["direct"][:2])
    terminal.wait(diagnostic[:15])
    # A click preserves logical focus for Enter, but hides keyboard decoration.
    terminal.wait_until(lambda: words["dashboard.overview.reapplyMode"] in terminal.screen.text().splitlines()[-1],
                        "failed retry lost the saved segment's action")
    assert not segment_focused(terminal, titles, "direct", profile), "mouse retry showed keyboard focus"
    terminal.key(b"\r")
    terminal.wait(direct_route)
    terminal.exit()
    calls = json.loads(report.read_text())
    assert calls["reapplications"] == 2 and calls["modes"] == calls["service_changes"] == 0, calls
    print("PASS saved mode retry by mouse and keyboard at 160x45, 120x32 and 88x38", flush=True)


def website_site_bounds(terminal, name, dialog_title=None, *, columns=2):
    width, height = terminal.screen.columns, terminal.screen.rows
    if dialog_title:
        inner = min(82, width) - 4
        heading = text_point(terminal, dialog_title)
        assert heading is not None, "All-sites heading is not visible"
        grid_x, title_y = heading
        names = ((x, y) for x, y in text_points(terminal, name)
                 if grid_x <= x < grid_x + inner and y >= title_y + 3)
        point = next(names, None)
        columns = 2 if inner >= 50 else 1
    else:
        sidebar = sidebar_visible(width, height)
        body = width - (25 if sidebar else 4)
        grid_x = 24 if sidebar else 4
        inner = ((body - 2) // 2 if body >= 90 else body) - 4
        point = text_point(terminal, name)
    assert point is not None, f"{name} is outside the website grid\n" + terminal.screen.text()
    name_x, name_y = point
    space = inner - 2*(columns-1)
    for col in range(columns):
        left = grid_x + 2*col + col*space//columns
        right = grid_x + 2*col + (col+1)*space//columns
        if left <= name_x < right:
            inset = 2 if dialog_title else max(2, (right-left-cell_width(name))//2)
            assert name_x == left + inset, f"{name} is misaligned in its column\n" + terminal.screen.text()
            return left, right, name_x, name_y
    raise AssertionError(f"{name} is outside its column\n" + terminal.screen.text())


def website_status_point(terminal, name, status, dialog_title=None, *, columns=2):
    left, right, _, y = website_site_bounds(terminal, name, dialog_title, columns=columns)
    if dialog_title:
        point = (right-cell_width(status), y)
    else:
        point = (left+(right-left-cell_width(status))//2, y+1)
    assert point in text_points(terminal, status), f"{name} did not display {status!r} at {point}\n" + terminal.screen.text()
    return point


def wait_website_status(terminal, name, status, dialog_title=None, *, columns=2):
    deadline = time.monotonic() + 5
    while time.monotonic() < deadline:
        if not terminal.screen.synchronized and terminal.screen.state == "text":
            try:
                return website_status_point(terminal, name, status, dialog_title, columns=columns)
            except AssertionError:
                pass
        terminal.read(0.05)
    return website_status_point(terminal, name, status, dialog_title, columns=columns)


def website_header_control(terminal, title, icon):
    heading = text_point(terminal, title)
    if heading is None:
        return None
    return next(((x, y) for x, y in text_points(terminal, icon) if y == heading[1]), None)


def terminal_website_color(preview, profile, rgb, ansi256):
    return preview.palette(ansi256) if profile == "256" else tuple(bytes.fromhex(rgb))


def focus_website_all(terminal, title):
    for _ in range(30):
        terminal.settle()
        if point := website_header_control(terminal, title, WEBSITE_TEST_ICON):
            x, y = point
            if terminal.screen.cells[y][x - 2] == "›":
                return
        terminal.key(b"\t")
    raise AssertionError("Tab did not focus the website batch control\n" + terminal.screen.text())


def exercise_websites(preview, terminal, output, words, report, profile, args):
    title = words["dashboard.website.title"]
    test = WEBSITE_TEST_ICON
    terminal.wait("203.0.113.17")
    terminal.wait(title)
    terminal.settle()
    assert "⠿" not in terminal.screen.text(), terminal.screen.text()
    sites = [website_status_point(terminal, name, test) for name in DEFAULT_SITES]
    assert sites[0][0] == sites[2][0] < sites[1][0] == sites[3][0], sites
    assert sites[0][1] == sites[1][1] == sites[2][1] - 3 == sites[3][1] - 3, sites
    heading, icon = text_point(terminal, title), website_header_control(terminal, title, test)
    assert icon[0] > sites[-1][0] and icon[1] == heading[1]
    # Replay the same frame with a one-cell stand-in for the VS15 bolt.
    # The second cell must keep its background, and neither the gutter nor
    # the IP card may shift after the header bolt or the four site bolts.
    screen = terminal.screen
    narrow = preview.StyledScreen(screen.columns, screen.rows)
    narrow.feed(terminal.raw.replace(test.encode(), b"!"))
    for _, y in (heading, sites[0], sites[2]):
        expected = screen.cells[y].copy()
        assert expected.count(test) == (1 if y == heading[1] else 2)
        for x, cell in enumerate(expected):
            if cell == test:
                expected[x:x+2] = ["!", " "]
        assert narrow.cells[y] == expected, f"one-cell lightning shifted text on row {y}"
        assert narrow.styles[y] == screen.styles[y], f"one-cell lightning shifted colors on row {y}"
    add = website_header_control(terminal, title, "＋")
    assert add[1] == icon[1] and icon[0] - add[0] == 5, (add, icon)
    assert not website_header_control(terminal, title, words["dashboard.website.all"]), terminal.screen.text()
    if profile != "no-color":
        screen = terminal.screen
        idle = terminal_website_color(preview, profile, "a9afbc", 249)
        accent = terminal_website_color(preview, profile, "85b3e0", 110)
        assert screen.styles[add[1]][add[0]][0] == idle
        assert screen.styles[icon[1]][icon[0]][0] == idle
        for target, neighbor in ((add, icon), (icon, add)):
            x, y = target
            surface = screen.styles[y][x][1]
            mouse_event(terminal, 35, target, "M")
            terminal.settle()
            assert screen.styles[y][x][:2] == (accent, surface)
            assert screen.styles[neighbor[1]][neighbor[0]][:2] == (idle, surface)
        mouse_event(terminal, 35, heading, "M")
        terminal.settle()
    preview.capture(terminal, output, "website-defaults-160x45", args)

    return_navigation(terminal, words)
    terminal.key(b"\r")
    for _ in range(4):
        terminal.key(b"\x1b[B")
    terminal.key(b"\r")
    terminal.settle()
    assert focused(terminal, "＋"), terminal.screen.text()
    terminal.key(b"\t")
    terminal.settle()
    x, y = website_header_control(terminal, title, test)
    assert terminal.screen.cells[y][x - 2] == "›", terminal.screen.text()
    tip = words["dashboard.website.all"]

    def tip_visible():
        text_y = heading[1] - (2 if profile == "no-color" else 1)
        return any(y == text_y for _, y in text_points(terminal, tip))

    def wait_for_tip():
        deadline = time.monotonic() + 5
        while time.monotonic() < deadline:
            if not terminal.screen.synchronized and tip_visible():
                return
            terminal.read(0.05)
        raise AssertionError("missing tooltip above the lightning button\n" + terminal.screen.text())

    wait_for_tip()
    assert words["dashboard.website.all"] not in terminal.screen.text().splitlines()[-1], terminal.screen.text()
    preview.capture(terminal, output, "website-test-tooltip", args)
    for _ in range(4):
        terminal.key(b"\t")
        terminal.settle()
        if words["dashboard.website.testSite"] % "GitHub" in terminal.screen.text().splitlines()[-1]:
            break
    else:
        raise AssertionError("Tab did not reach the GitHub test\n" + terminal.screen.text())
    assert not tip_visible(), "moving to a site kept the all-sites tooltip open"
    # Clear the tooltip before measuring the row and check that focus stays put.
    if words["tooltip.dismiss"] in terminal.screen.text().splitlines()[-1]:
        terminal.key(b"\x1b")
        terminal.settle()
        assert words["dashboard.website.testSite"] % "GitHub" in terminal.screen.text().splitlines()[-1]
        assert words["tooltip.dismiss"] not in terminal.screen.text().splitlines()[-1]
    hover_website_lightning(preview, terminal, "GitHub", profile, words, focused=True)
    preview.capture(terminal, output, "website-lightning-hover-160x45", args)
    terminal.key(b"\r")
    wait_website_status(terminal, "GitHub", "173 ms")
    website_status_point(terminal, "Google", test)
    website_status_point(terminal, "Cloudflare", test)
    website_status_point(terminal, "Bilibili", test)
    hover_website_grip(preview, terminal, "GitHub")
    hover_website_result(preview, terminal, "GitHub", "173 ms", profile, focused=True)
    assert words["dashboard.website.clickTest"] % "GitHub" in terminal.screen.text().splitlines()[-1]
    click_point(terminal, website_status_point(terminal, "GitHub", "173 ms"))
    terminal.settle()
    website_status_point(terminal, "Google", test)
    website_status_point(terminal, "Cloudflare", test)
    website_status_point(terminal, "Bilibili", test)

    mouse_event(terminal, 35, website_header_control(terminal, title, test), "M")
    wait_for_tip()
    preview.capture(terminal, output, "website-test-all-hover-160x45", args)
    click_point(terminal, website_header_control(terminal, title, test))
    wait_website_status(terminal, "Google", "212 ms")  # HTTP 403 still has a measured response time.
    assert not tip_visible(), "starting the website tests kept the tooltip open"
    website_status_point(terminal, "Google", "212 ms")
    terminal.wait(words["dashboard.website.timeout"])
    hover_website_grip(preview, terminal, "Cloudflare")
    hover_website_result(preview, terminal, "Cloudflare", words["dashboard.website.timeout"], profile, focused=False)
    assert words["dashboard.website.clickTest"] % "Cloudflare" in terminal.screen.text().splitlines()[-1]
    click_point(terminal, website_status_point(terminal, "Cloudflare", words["dashboard.website.timeout"]))
    terminal.settle()
    terminal.click_text("Cloudflare")
    terminal.settle()
    website_status_point(terminal, "Cloudflare", words["dashboard.website.timeout"])
    mouse_event(terminal, 35, (0, 0), "M")
    for width, height in ((160, 45), (120, 32), (40, 16)):
        if width != terminal.screen.columns:
            terminal.resize(width, height)
        terminal.settle()
        website_status_point(terminal, "GitHub", "173 ms")
        website_status_point(terminal, "Google", "212 ms")
        website_status_point(terminal, "Cloudflare", words["dashboard.website.timeout"])
        website_status_point(terminal, "Bilibili", "26 ms")
        assert words["dashboard.website.viewAll"] not in terminal.screen.text()
        preview.capture(terminal, output, f"website-tests-{width}x{height}", args)
    terminal.resize(80, 24)
    terminal.settle()
    focus_website_all(terminal, title)
    terminal.key(b"\r")
    terminal.wait("Cloudflare")
    terminal.wait(words["dashboard.website.timeout"])
    for _ in range(3):
        terminal.key(b"\t")
        terminal.settle()
    assert words["dashboard.website.testSite"] % "Cloudflare" in terminal.screen.text().splitlines()[-1]
    terminal.key(b"\r")
    terminal.wait(words["dashboard.website.timeout"])
    preview.capture(terminal, output, "website-tests-80x24", args)
    terminal.exit()
    calls = json.loads(report.read_text())
    # Two batches include Google and Bilibili. Only GitHub and Cloudflare receive additional single-site tests.
    assert (calls["website_github"], calls["website_google"], calls["website_cloudflare"], calls["website_bilibili"]) == (4, 2, 4, 2), calls
    print("PASS website tests: keyboard, latency, timeout, and all-sites actions; clicking a name leaves probes idle", flush=True)


def open_website_menu(terminal, words, name, keyboard=False):
    point = text_point(terminal, name)
    if keyboard:
        click_point(terminal, point)  # Focus this site without testing it.
        terminal.key(b"m")
    else:
        mouse_event(terminal, 2, point, "M")
        mouse_event(terminal, 2, point, "m")
    terminal.wait(words["dashboard.website.remove"])
    terminal.settle()
    # Remove uniquely locates this two-action menu, even on a crowded overview.
    x, y = text_point(terminal, words["dashboard.website.remove"])
    edit = words["dashboard.website.edit"]
    assert y > 0 and "".join(terminal.screen.cells[y-1][x:]).startswith(edit), terminal.screen.text()
    return x, y-1, y


def choose_website_action(terminal, words, name, action, keyboard=False):
    x, top, bottom = open_website_menu(terminal, words, name, keyboard)
    label = words[action]
    for cx, cy in text_points(terminal, label):
        if top <= cy <= bottom and x <= cx <= x+4:
            click_point(terminal, (cx, cy))
            return
    raise AssertionError("Missing site menu action " + label + "\n" + terminal.screen.text())


def add_custom_website(terminal, words, address):
    terminal.click_text("＋")
    terminal.wait(words["websiteEditor.address"])
    terminal.key(address.encode() + b"\r\r")
    terminal.wait_absent(words["websiteEditor.address"])
    terminal.settle()


def assert_website_order(terminal, names, *, after_move=False):
    def order():
        positions = {name: text_point(terminal, name) for name in names}
        if None in positions.values():
            return []
        return sorted(names, key=lambda name: positions[name][::-1])

    # The release clears the arrow before the asynchronous settings write
    # returns the new order. A quiet frame can still show the old order.
    if after_move:
        terminal.wait_until(lambda: order() == names, "Website move did not produce " + repr(names))
    terminal.settle()
    assert order() == names, terminal.screen.text()


def assert_website_grip(terminal, name):
    x, y = text_point(terminal, name)
    assert terminal.screen.cells[y][x-2:x] == ["⠿", " "], terminal.screen.text()
    assert terminal.screen.text().count("⠿") == 1, terminal.screen.text()


def hover_website_grip(preview, terminal, name):
    terminal.settle()
    x, y = text_point(terminal, name)
    width = preview.cell_width(name)
    expected = terminal.screen.styles[y][x:x+width]
    # Traverse the name, one-cell gap, and handle with no mouse button down.
    for offset in (0, -1, -2):
        mouse_event(terminal, 35, (x+offset, y), "M")
        terminal.settle()
        assert_website_grip(terminal, name)
        assert text_point(terminal, name) == (x, y), terminal.screen.text()
        assert terminal.screen.styles[y][x:x+width] == expected, (
            name, offset, "unexpected name style", expected, terminal.screen.styles[y][x:x+width])
        assert terminal.screen.styles[y][x-2][1] == expected[0][1], (name, offset, "grip background")
    return x-2, y


def hover_website_result(preview, terminal, name, status, profile, focused):
    x, y = website_status_point(terminal, name, status)
    width = preview.cell_width(status)
    screen = terminal.screen
    before = screen.styles[y][x:x+width]
    left, _, _, _ = website_site_bounds(terminal, name)
    marker = "›" if focused else " "
    markers = [col for col in range(left, x) if screen.cells[y][col] == "›"]
    if focused:
        assert len(markers) == 1 and 0 < x - markers[0] <= 6, screen.text()
    else:
        assert not markers, screen.text()
    gutter = markers[0] if focused else x-1
    gutter_style = screen.styles[y][gutter]
    if focused and profile != "no-color":
        assert gutter_style[0] == terminal_website_color(preview, profile, "f9ae58", 215)
    mouse_event(terminal, 35, (x, y), "M")
    terminal.settle()
    assert "⠿" not in screen.text(), screen.text()
    assert screen.cells[y][gutter] == marker and screen.styles[y][gutter] == gutter_style, screen.text()
    assert screen.styles[y][x:x+width] == before, (name, status, before, screen.styles[y][x:x+width])
    assert not any(style[3] for style in before)
    if profile != "no-color":
        assert all(style[1] == gutter_style[1] for style in before), (name, status, before, gutter_style)


def hover_website_lightning(preview, terminal, name, profile, words, *, focused=False, dialog_title=None, columns=2):
    # Clear hover help left by the preceding gesture. A keyboard tooltip
    # stays open when the mouse moves and has its own Escape action.
    mouse_event(terminal, 35, (0, 0), "M")
    terminal.settle()
    dismiss = words["tooltip.dismiss"]
    if dismiss in terminal.screen.text().splitlines()[-1]:
        terminal.key(b"\x1b")
        terminal.wait_absent(dismiss)
    x, y = website_status_point(terminal, name, WEBSITE_TEST_ICON, dialog_title, columns=columns)
    left, _, _, _ = website_site_bounds(terminal, name, dialog_title, columns=columns)
    screen = terminal.screen
    idle = terminal_website_color(preview, profile, "a9afbc", 249)
    accent = terminal_website_color(preview, profile, "85b3e0", 110)
    orange = terminal_website_color(preview, profile, "f9ae58", 215)
    marker = next((col for col in range(left, x) if screen.cells[y][col] == "›"), None)
    assert (marker is not None) == focused, screen.text()
    for point, expected in (((x - 1, y), idle), ((x, y), accent)):
        before = screen.styles[y][x]
        mouse_event(terminal, 35, point, "M")
        terminal.settle()
        assert "⠿" not in screen.text(), screen.text()
        assert screen.styles[y][x][2:] == before[2:], (name, point, screen.styles[y][x], before)
        if marker is not None:
            assert screen.cells[y][marker] == "›", screen.text()
        if profile != "no-color":
            assert screen.styles[y][x][0] == expected, (name, point, screen.styles[y][x][0], expected)
            assert screen.styles[y][x][1] == before[1], "lightning hover changed the cell background"
            if marker is not None:
                assert screen.styles[y][marker][0] == orange, screen.text()


def website_drop_arrow(preview, terminal, source, target, direction):
    sx, sy = text_point(terminal, source)
    tx, ty = text_point(terminal, target)
    target_width = preview.cell_width(target)
    if direction == "→":
        spot = (tx-2, ty)
        assert sy == ty and sx+preview.cell_width(source) <= spot[0]
    elif direction == "←":
        spot = (tx+target_width+1, ty)
        assert sy == ty and spot[0] < sx
    else:
        row = ty-1 if direction in ("↓", "↙", "↘") else ty+2
        assert min(sy, ty) < row < max(sy, ty)
        if direction in ("↙", "↖"):
            assert sx > tx
            spot = (tx+target_width, row)
        elif direction in ("↘", "↗"):
            assert sx < tx
            spot = (tx-1, row)
        else:
            assert website_site_bounds(terminal, source, columns=3)[:2] == website_site_bounds(terminal, target, columns=3)[:2]
            marks = [(x, row) for x in range(tx, tx+target_width) if terminal.screen.cells[row][x] == direction]
            assert len(marks) == 1, terminal.screen.text()
            spot = marks[0]
    x, y = spot
    assert terminal.screen.cells[y][x] == direction, terminal.screen.text()
    return spot


def exercise_overview_drag(preview, terminal, output, words, names, args):
    test = WEBSITE_TEST_ICON
    points = [website_status_point(terminal, name, test, columns=3) for name in names]
    assert points[0][1] == points[1][1] == points[2][1] < points[3][1] == points[4][1], points
    assert points[0][0] == points[3][0] < points[1][0] == points[4][0] < points[2][0], points
    terminal.click_text("Status API")
    terminal.settle()
    for name in names:
        website_status_point(terminal, name, test, columns=3)
    click_point(terminal, website_status_point(terminal, "Status API", test, columns=3))
    wait_website_status(terminal, "Status API", "91 ms", columns=3)

    for source, target, direction in (("GitHub", "Status API", "↘"), ("Status API", "Cloudflare", "↗"),
                                      ("GitHub", "Status API", "↑"), ("GitHub", "Google", "←"),
                                      ("Google", "Bilibili", "↓")):
        start = text_point(terminal, source)
        end = website_status_point(terminal, target, "91 ms", columns=3) if direction == "↑" else text_point(terminal, target)
        if direction == "←":
            start = hover_website_grip(preview, terminal, source)
            preview.capture(terminal, output, "website-overview-hover-160x45", args)
        mouse_event(terminal, 0, start, "M")
        mouse_event(terminal, 32, end, "M")
        terminal.settle()
        arrow = website_drop_arrow(preview, terminal, source, target, direction)
        assert_website_grip(terminal, source)
        if direction == "←":
            preview.capture(terminal, output, "website-overview-drag-160x45", args)
        mouse_event(terminal, 32, arrow, "M")
        terminal.settle()
        assert website_drop_arrow(preview, terminal, source, target, direction) == arrow
        mouse_event(terminal, 0, arrow, "m")
        index = names.index(target)
        names.insert(index, names.pop(names.index(source)))
        assert_website_order(terminal, names, after_move=True)
        assert terminal.screen.cells[arrow[1]][arrow[0]] != direction, terminal.screen.text()
        for name in names:
            website_status_point(terminal, name, "91 ms" if name == "Status API" else test, columns=3)


def exercise_website_diagonal(preview, terminal, output, names, words, profile, args):
    terminal.wait("203.0.113.17")
    assert_website_order(terminal, names)
    hover_website_grip(preview, terminal, "YouTube")
    preview.capture(terminal, output, "youtube-hover-160x45", args)
    hover_website_lightning(preview, terminal, "YouTube", profile, words, columns=3)
    click_point(terminal, text_point(terminal, "YouTube"))
    # A click sets logical focus without drawing the keyboard chevron.
    mouse_event(terminal, 35, (0, 0), "M")
    terminal.wait(words["dashboard.website.testSite"] % "YouTube")
    hover_website_lightning(preview, terminal, "YouTube", profile, words, columns=3)
    terminal.key(b"\t\x1b[Z")  # Tab and Shift+Tab restore the keyboard marker.
    terminal.settle()
    hover_website_lightning(preview, terminal, "YouTube", profile, words, focused=True, columns=3)
    hover_website_grip(preview, terminal, "YouTube")
    preview.capture(terminal, output, "youtube-result-160x45", args)
    for source_index, target_index, direction in ((2, 3, "↙"), (0, 4, "↘"), (3, 2, "↗"), (4, 0, "↖"),
                                                  (4, 1, "↑"), (1, 4, "↓"), (0, 1, "→"), (1, 0, "←")):
        source, target = names[source_index], names[target_index]
        start = hover_website_grip(preview, terminal, source) if direction == "↙" else text_point(terminal, source)
        mouse_event(terminal, 0, start, "M")
        mouse_event(terminal, 32, text_point(terminal, target), "M")
        terminal.settle()
        assert_website_grip(terminal, source)
        arrow = website_drop_arrow(preview, terminal, source, target, direction)
        if direction == "↙":
            preview.capture(terminal, output, "diagonal-drag-160x45", args)
        mouse_event(terminal, 32, arrow, "M")
        terminal.settle()
        assert website_drop_arrow(preview, terminal, source, target, direction) == arrow
        mouse_event(terminal, 0, arrow, "m")
        names.insert(target_index, names.pop(source_index))
        assert_website_order(terminal, names, after_move=True)
        assert terminal.screen.cells[arrow[1]][arrow[0]] != direction, terminal.screen.text()
    terminal.exit()
    print("PASS website hover grips and drag-to-arrow ordering in all eight directions", flush=True)


def prepare_custom_website(preview, terminal, output, words, report, args):
    terminal.wait("203.0.113.17")
    choose_website_action(terminal, words, "GitHub", "dashboard.website.edit")
    terminal.wait(words["websiteEditor.name"])
    terminal.wait("https://github.com/")
    terminal.key(b"\x1b")
    terminal.wait_absent(words["websiteEditor.address"])

    add_custom_website(terminal, words, "status.example/health")
    add_custom_website(terminal, words, "tail.example")
    names = [*DEFAULT_SITES, "status.example", "tail.example"]
    for address, name, save in (("status.example/discard", "Unsent", False),
                                ("status.example/ready", "Status API", True)):
        choose_website_action(terminal, words, "status.example", "dashboard.website.edit", keyboard=save)
        terminal.wait(words["websiteEditor.name"])
        terminal.wait("https://status.example/health")
        terminal.settle()
        # At 160 columns the input sits beside its label. The address above
        # and the dimmed website card below also contain this hostname.
        x, y = terminal.screen.require_text(words["websiteEditor.name"])
        row = terminal.screen.cells[y]
        left = row.index("│", x)
        right = row.index("│", left + 1)
        field = "".join(row[left + 1:right]).split()
        assert field == ["status.example", "x"], ("expected saved hostname and clear button", field)
        terminal.key(b"\x05\x15" + address.encode() + b"\r")
        terminal.key(b"\x05\x15" + name.encode())
        terminal.wait(address)
        terminal.wait(name)
        if save:
            preview.capture(terminal, output, "website-edit-160x45", args)
            terminal.click_text(words["websiteEditor.save"])
        else:
            terminal.key(b"\x1b")
        terminal.wait_absent(words["websiteEditor.address"])
        # The editor can disappear a line at a time on unsynchronized terminals.
        terminal.settle()

    # A site after the edited entry makes a delete-and-append implementation observable.
    names[-2] = "Status API"
    assert_website_order(terminal, names)
    choose_website_action(terminal, words, "tail.example", "dashboard.website.remove")
    terminal.wait_absent("tail.example")
    names.pop()

    terminal.wait("Status API")
    open_website_menu(terminal, words, "Status API", keyboard=True)
    preview.capture(terminal, output, "website-menu-160x45", args)
    terminal.key(b"\x1b[B\x1b")  # Escape the highlighted Remove action.
    terminal.wait_absent(words["dashboard.website.remove"])
    assert_website_order(terminal, names)
    exercise_overview_drag(preview, terminal, output, words, names, args)
    terminal.exit()
    calls = json.loads(report.read_text())
    assert [calls[key] for key in ("website_github", "website_google", "website_cloudflare", "website_bilibili", "website_custom")] == [0, 0, 0, 0, 1], calls


def verify_custom_website(preview, terminal, output, words, report, args):
    names = ["GitHub", "Status API", "Cloudflare", "Bilibili", "Google"]
    terminal.wait("203.0.113.17")
    assert_website_order(terminal, names)
    assert "tail.example" not in terminal.screen.text(), terminal.screen.text()
    test = WEBSITE_TEST_ICON
    click_point(terminal, website_status_point(terminal, "Status API", test, columns=3))
    wait_website_status(terminal, "Status API", "91 ms", columns=3)  # Only the saved URL returns this value.
    for name in DEFAULT_SITES:
        website_status_point(terminal, name, test, columns=3)
    click_point(terminal, website_header_control(terminal, words["dashboard.website.title"], test))
    wait_website_status(terminal, "GitHub", "173 ms", columns=3)
    terminal.wait(words["dashboard.website.timeout"])
    preview.capture(terminal, output, "website-custom-grid-160x45", args)

    terminal.resize(40, 16)
    terminal.settle()
    focus_control(terminal, words["dashboard.website.viewAll"])
    terminal.key(b"\r")
    terminal.wait(words["dashboard.website.listTitle"])
    terminal.key(b"\x1b[F")  # End reveals the last site in the compact dialog.
    terminal.wait("Google")
    wait_website_status(terminal, "Google", "212 ms", words["dashboard.website.listTitle"])
    preview.capture(terminal, output, "website-custom-full-list", args)
    open_website_menu(terminal, words, "Google")
    preview.capture(terminal, output, "website-menu-40x16", args)
    terminal.key(b"\x1b")
    terminal.wait_absent(words["dashboard.website.remove"])
    terminal.key(b"\x1b")
    terminal.wait_absent(words["dashboard.website.listTitle"])
    terminal.resize(160, 45)
    terminal.settle()

    open_website_menu(terminal, words, "Status API", keyboard=True)
    terminal.key(b"\x1b[B\r")  # Select Remove and activate it directly.
    terminal.wait_absent("Status API")
    names.remove("Status API")
    assert_website_order(terminal, names)
    terminal.exit()
    calls = json.loads(report.read_text())
    assert [calls[key] for key in ("website_github", "website_google", "website_cloudflare", "website_bilibili", "website_custom")] == [1, 1, 1, 1, 2], calls
    prefs = json.loads((output / "settings" / "settings.json").read_text())
    assert [site["Name"] for site in prefs["Websites"]] == names, prefs
    print("PASS custom websites: add, right-click and keyboard menus, edit, sort across columns and rows, restart, test, remove", flush=True)


def exercise_website_list(preview, terminal, output, words, report, profile, args):
    more = words["dashboard.website.viewAll"]
    title = words["dashboard.website.listTitle"]
    terminal.wait("203.0.113.17")
    terminal.wait(more)
    terminal.settle()
    assert "Google" not in terminal.screen.text(), terminal.screen.text()
    before_ip = text_point(terminal, "203.0.113.17")
    before_chart = text_point(terminal, words["dashboard.traffic.title"])
    preview.capture(terminal, output, "website-overview-160x45", args)
    terminal.click_text(more)
    terminal.wait(title)
    terminal.wait("Google")
    terminal.settle()
    assert focused(terminal, words["dashboard.website.back"]), terminal.screen.text()
    terminal.key(b"\x1b[H")
    terminal.settle()
    hover_website_lightning(preview, terminal, "GitHub", profile, words, focused=True, dialog_title=title)
    preview.capture(terminal, output, "website-list-lightning-hover-160x45", args)
    click_point(terminal, website_status_point(terminal, "Google", WEBSITE_TEST_ICON, title))
    wait_website_status(terminal, "Google", "212 ms", title)
    # The overview now has the same action label. Use the modal footer.
    click_point(terminal, max(text_points(terminal, words["dashboard.website.all"]), key=lambda pt: pt[1]))

    sites = ("GitHub", "YouTube", "Wikipedia", "Cloudflare", "GitLab", "Apple", "Mozilla", "Google", "Codeberg")
    active = terminal_website_color(preview, profile, "b8cfec", 153)
    queued = terminal_website_color(preview, profile, "a9afbc", 249)

    def shared_frame(previous=None):
        deadline = time.monotonic() + 1
        while time.monotonic() < deadline:
            if not terminal.screen.synchronized and terminal.screen.state == "text":
                cells = []
                for name in sites:
                    _, right, _, y = website_site_bounds(terminal, name, title)
                    x = right - 1
                    cells.append((terminal.screen.cells[y][x], terminal.screen.styles[y][x][0]))
                frame = cells[0][0]
                if frame != previous and frame in WEBSITE_SPINNER_FRAMES and all(cell[0] == frame for cell in cells):
                    assert profile == "no-color" or cells == [(frame, active)] * 3 + [(frame, queued)] * 6, cells
                    return frame
            terminal.read(0.05)
        raise AssertionError("active and queued sites did not share a changing Test spinner\n" + terminal.screen.text())

    frame = shared_frame()
    shared_frame(frame)
    preview.capture(terminal, output, "website-list-testing-160x45", args)
    wait_website_status(terminal, "GitHub", "173 ms", title)
    wait_website_status(terminal, "Google", "212 ms", title)
    wait_website_status(terminal, "Codeberg", words["dashboard.status.failed"], title)
    for name, key in (("Cloudflare", "dashboard.website.timeout"), ("Codeberg", "dashboard.status.failed")):
        x, y = website_status_point(terminal, name, words[key], title)
        if profile != "no-color":
            error = terminal_website_color(preview, profile, "f28d92", 210)
            assert terminal.screen.styles[y][x][0] == error, (name, key)
    preview.capture(terminal, output, "website-list-160x45", args)
    x, y = website_status_point(terminal, "Google", "212 ms", title)
    reading = terminal.screen.styles[y][x]
    gap = terminal.screen.styles[y][x - 1]
    terminal.hover(x, y)
    terminal.settle()
    if profile != "no-color":
        assert terminal.screen.styles[y][x] == (*reading[:2], True, False), "hover should only bold the reading"
        assert terminal.screen.styles[y][x - 1] == gap, "hovering the reading changed the gap"
    terminal.wait(words["tooltip.latencyHistory"])
    terminal.wait("212  212")
    terminal.hover(0, 0)
    terminal.wait_absent(words["tooltip.latencyHistory"])
    _, _, target_x, target_y = website_site_bounds(terminal, "GitHub", title)
    target = (target_x, target_y)
    source = hover_website_grip(preview, terminal, "Google")
    mouse_event(terminal, 0, source, "M")
    mouse_event(terminal, 32, target, "M")
    terminal.settle()
    mouse_event(terminal, 0, target, "m")
    terminal.settle()
    terminal.key(b"\x1b")
    terminal.wait_absent(title)
    terminal.wait("Google")
    assert_website_order(terminal, ["Google", "GitHub"], after_move=True)
    assert before_ip == text_point(terminal, "203.0.113.17")
    assert before_chart == text_point(terminal, words["dashboard.traffic.title"])
    terminal.exit()
    calls = json.loads(report.read_text())
    assert calls["website_google"] == 2 and calls["website_github"] == 1, calls
    print("PASS fixed website grid, full-list single and batch tests, drag to overview, stable surrounding cards", flush=True)


def exercise_profile_state(preview, terminal, output, words, profile, scenario, args):
    empty = scenario == "profiles-empty"
    applied = scenario == "profiles-applied"
    action_key, proxy_key = {
        "profiles-empty": ("profiles.add_subscription", "proxies.no_profiles"),
        "profiles-unselected": ("dashboard.profile.choose", "dashboard.profile.unselected"),
        "profiles-applied": (None, "proxies.no_groups"),
    }[scenario]
    action = words["dashboard.profile.active"] if applied else words[action_key]

    def check_profile_link(label):
        if label == words["dashboard.profile.active"]:
            terminal.click(*heading_point(terminal, label))
        else:
            terminal.click_text(label)
        terminal.wait(words["profiles.create"])
        if empty:
            # Returning from the other page can show the previous draft
            # before the PTY has processed this visit's input.
            leave = words["navigation.profiles.inputEmpty"].rsplit(" · ", 1)[-1]
            terminal.wait(leave)
            source = f"https://input.example/{terminal.screen.columns}/{int(label == action)}"
            terminal.key(b"\x15" + source.encode())
            terminal.wait(source)
            terminal.key(b"\x1b")
            terminal.wait_absent(leave)
            terminal.settle()
        elif not applied:
            terminal.wait(PROFILE_NAME)
            terminal.key(b"\r")
            terminal.wait(words["profile_settings.title"])
            terminal.wait("│ " + PROFILE_NAME)
            terminal.key(b"\x1b")
            terminal.wait_absent(words["profile_settings.title"])
        else:
            terminal.wait(PROFILE_NAME)

    terminal.wait(action)
    terminal.wait(words["dashboard.groups.empty"])
    terminal.settle()
    for width, height in ((160, 45), (80, 24)):
        terminal.resize(width, height)
        terminal.settle()
        terminal.wait(action)
        screen = terminal.screen.text()
        if applied:
            assert screen.count(PROFILE_NAME) == 1, screen
            if width == 160:
                assert "subscription.example" in screen, screen
            assert words["profiles.updated_hours"] % 2 + "  ↻" in screen, "missing subscription refresh"
            subscription_usage(terminal)
        else:
            assert PROFILE_NAME not in screen and words["dashboard.profile.active"] not in screen, screen
            assert words["dashboard.profile.title"] in screen, screen
            assert (words["dashboard.profile.unselected"] in screen) == (not empty), screen
        preview.capture(terminal, output, f"overview-{width}x{height}", args)
        if applied:
            stamp = words["profiles.updated_hours"] % 2
            start, y = text_point(terminal, stamp)
            x = terminal.screen.cells[y].index("↻", start)
            surface = terminal.screen.styles[y][start][1]
            if profile != "no-color":
                idle = terminal_website_color(preview, profile, "a9afbc", 249)
                assert terminal.screen.styles[y][x][:2] == (idle, surface), "unexpected idle refresh style"
            mouse_event(terminal, 35, (x, y), "M")
            terminal.settle()
            if profile != "no-color":
                accent = terminal_website_color(preview, profile, "85b3e0", 110)
                assert terminal.screen.styles[y][x][:2] == (accent, surface), "unexpected subscription hover"
                assert terminal.screen.styles[y][start][:2] == (idle, surface), "hover recolored the timestamp"
                assert all(terminal.screen.styles[y][i][1] == surface for i in range(x-2, x+2)), "refresh hover added a fill"
            preview.capture(terminal, output, f"refresh-hover-{width}x{height}", args)
        check_profile_link(action)
        terminal.key(b"2")
        terminal.wait(words[proxy_key])
        preview.capture(terminal, output, f"proxies-{width}x{height}", args)
        link = words["proxies.open_profiles"]
        if applied:
            assert link not in terminal.screen.text()
        else:
            check_profile_link(link)
        terminal.key(b"1")
        terminal.wait(action)
        terminal.settle()
    terminal.exit()
    print(f"PASS {scenario}: overview title and actions, proxy empty state and navigation", flush=True)


def open_tun_settings(terminal, words):
    before = len(terminal.text())
    click_point(terminal, terminal.screen.setting_control(words["dashboard.network.tun"], "⚙"))
    terminal.wait(words["tun.field.device"])
    terminal.wait(words["tun.field.route-exclude-address"])
    # The settled screen alone would miss a short-lived loading dialog.
    opening = terminal.text()[before:]
    for key in ("ports.loading_current", "network.tunConfig.loading"):
        assert words[key].strip() not in opening, "TUN settings flashed a loading dialog"


def check_tun_yaml(preview, terminal, output, words, args):
    def frame(mode):
        terminal.settle()
        screen = terminal.screen
        header = screen.require_text(words["network.tunConfig.title"])
        button = screen.require_text(words["yaml_editor." + mode])
        assert header[1] == button[1] and button[0] > screen.columns // 2, screen.text()
        return header, button, screen.require_text(words["tun.settings.reset"])

    terminal.key(b"\x1bOQ")  # F2 in the device input.
    terminal.wait("tun: {}")
    terminal.key(b"\x07")
    terminal.paste("tun:\n  enable: true\n")
    terminal.key(b"\x13")
    terminal.wait("tun.enable")
    terminal.wait("enable: true")
    assert words["tun.grant_title"] not in terminal.screen.text()
    terminal.key(b"\x07")
    terminal.paste("tun:\n  stack: mixed\n  mtu: 1500\n  strict-route: false\n  dns-hijack: []\n"
                   "  route-exclude-address:\n    - 192.0.2.0/24\n    - 198.51.100.0/24\n")
    terminal.wait("198.51.100.0/24")
    for w, h in ((160, 45), (120, 32), (80, 24), (40, 24)):
        terminal.resize(w, h)
        bounds = frame("form")
        terminal.wait("mtu: 1500")
        terminal.wait("dns-hijack: []")
        preview.capture(terminal, output, f"tun-yaml-{w}x{h}", args)
        click_point(terminal, bounds[1])
        terminal.wait(words["tun.field.device"])
        assert frame("yaml") == bounds, "switching to the form moved the dialog"
        terminal.wait("1500")
        terminal.key(b"\x1bOQ")
        terminal.wait("strict-route: false")
        assert frame("form") == bounds, "switching to YAML moved the dialog"
    terminal.resize(160, 45)
    terminal.settle()
    terminal.key(b"\x13")
    terminal.wait(words["tun.settings.review"])
    terminal.wait("198.51.100.0/24")
    terminal.key(b"\r")  # The first action returns to the draft.
    terminal.wait("mtu: 1500")
    terminal.click_text(words["tun.settings.reset"])
    terminal.wait("tun: {}")
    terminal.click_text(words["yaml_editor.form"])
    terminal.wait(words["tun.field.device"])
    terminal.wait_absent("1500")


def open_terminal_settings(terminal, words, *, manual=False):
    # The initial compact frame can show the same heading at a different position.
    terminal.wait_until(lambda: "".join(terminal.screen.cells[-1]).strip(), "Missing full-height overview footer")
    terminal.click(*heading_point(terminal, words["dashboard.overview.network"]))
    # Both cards are named Proxy Settings. Wait for the actual settings row.
    terminal.wait("17897 ❯")
    terminal.settle()
    click_point(terminal, terminal.screen.setting_control(words["terminal.title"], "⚙"))
    terminal.wait(words["network.terminalConfig.title"])
    terminal.wait(words["profiles.close" if manual else "profile_settings.save"])
    terminal.settle()


def clipboard_command(terminal, words, point=None):
    offset = len(terminal.raw)
    if point is None:
        terminal.key(b"\r")
    else:
        terminal.click(*point)
    terminal.wait(words["notification.copyRequested"])
    pattern = re.compile(rb"\x1b\]52;c;([A-Za-z0-9+/=]+)(?:\x07|\x1b\\\\)")
    terminal.wait_until(lambda: pattern.search(terminal.raw, offset), "missing clipboard payload")
    return base64.b64decode(pattern.search(terminal.raw, offset)[1], validate=True)


def terminal_dialog_text(terminal, words, profile):
    left, top, right, bottom = check_network_modal(terminal, words["network.terminalConfig.title"], profile)
    return "\n".join("".join(row[left:right]) for row in terminal.screen.cells[top:bottom])


def exercise_terminal_integration(preview, terminal, output, words, report, args):
    terminal.wait(words["terminal.title"])
    open_terminal_settings(terminal, words)
    install = words["dashboard.network.installIntegration"]
    remove = words["dashboard.network.removeIntegration"]
    repair = words["dashboard.network.repairIntegration"]
    title = words["terminal.integration.removeTitle"] % "Bash"
    for width, height in ((120, 32), (80, 24), (40, 16)):
        terminal.resize(width, height)
        terminal.settle()
        terminal.wait(repair)
        terminal.wait(remove)
        preview.capture(terminal, output, f"repair-{width}x{height}", args)
    terminal.resize(80, 24)
    terminal.settle()
    terminal.key(b"\r")
    terminal.wait(words["terminal.integration.installed"])
    terminal.wait_absent(repair)
    terminal.wait(words["terminal.activationCopy"])
    terminal.click_text(remove)
    terminal.wait(title)
    terminal.settle()
    preview.capture(terminal, output, "confirm-80x24", args)
    terminal.key(b"\r")
    terminal.wait_absent(title)
    terminal.wait(words["terminal.activationCopy"])
    terminal.click_text(remove)
    terminal.wait(title)
    terminal.key(b"\t\r")
    terminal.wait_absent(title)
    terminal.wait(install)
    terminal.settle()
    preview.capture(terminal, output, "removed-80x24", args)
    terminal.click_text(install)
    terminal.wait(words["terminal.activationCopy"])
    terminal.settle()
    preview.capture(terminal, output, "installed-80x24", args)
    assert clipboard_command(terminal, words) == b"source '/test/bash.sh'"
    terminal.key(b"\x1b")
    # The underlying settings footer can repeat the dialog title.
    terminal.wait_absent(words["terminal.activationCopy"])
    terminal.wait("17897 ❯")
    terminal.exit()
    calls = json.loads(report.read_text())
    assert calls["terminal_changes"] == calls["settings_writes"] == calls["service_changes"] == 0, calls
    print("PASS shell integration: repair, safe cancel, remove, reinstall, activation copy", flush=True)


def exercise_terminal_settings(preview, terminal, output, words, profile, report, args):
    terminal.wait(words["terminal.title"])
    open_terminal_settings(terminal, words)
    help_text = words["network.terminalConfig.defaultHelp"]
    label = words["network.manualConfig.variables"]
    for width, height in ((120, 32), (80, 24), (40, 16)):
        terminal.resize(width, height)
        terminal.settle()
        terminal.wait(label)
        text = terminal_dialog_text(terminal, words, profile)
        assert text.count("Bash") == 2 and text.count("127.0.0.1:17897") == 1, text
        lines = text.splitlines()
        label_row = next(y for y, line in enumerate(lines) if label in line)
        action_row = next(y for y, line in enumerate(lines) if re.search("Bash.*⧉", line))
        assert action_row == label_row or (width == 40 and action_row == label_row + 1), text
        labels = (words["network.terminalConfig.shell"], words["network.terminalConfig.state"],
                  words["network.manualConfig.address"])
        rows = [y for y, line in enumerate(lines) if any(label in line for label in labels)
                and words["network.terminalConfig.integration"] not in line]
        step = 1 if height == 16 else 2
        assert len(rows) == 3 and rows[1] - rows[0] == rows[2] - rows[1] == step, text
        assert words["network.terminalConfig.default"] in text and help_text[:16] not in text
        assert words["network.manualConfig.closeCommand"] not in text and "socks5h://" not in text
        preview.capture(terminal, output, f"terminal-settings-{width}x{height}", args)
    terminal.resize(120, 32)
    terminal.settle()
    row = terminal.screen.require_text(label)[1]
    x, y = next(point for point in text_points(terminal, "⧉") if point[1] == row)
    terminal.hover(x, y)
    terminal.wait_until(lambda: any(abs(tx - x) < 6 and abs(ty - y) <= 2
                                   for tx, ty in text_points(terminal, words["tooltip.copy"])),
                        "missing short copy hint next to the icon")
    assert words["network.manualConfig.applyHelp"][:14] not in terminal.screen.text()
    preview.capture(terminal, output, "copy-hover-120x32", args)
    terminal.key(b"?")
    terminal.wait(words["network.manualConfig.applyHelp"][:14])
    preview.capture(terminal, output, "copy-help-120x32", args)
    terminal.key(b"\x1b")
    terminal.wait_absent(words["network.manualConfig.applyHelp"][:14])
    terminal.key(b"\t?")
    terminal.wait(help_text[:16])
    preview.capture(terminal, output, "default-help-120x32", args)
    terminal.key(b"\x1b")
    terminal.wait_absent(help_text[:16])
    terminal.key(b"\x1b[Z")
    command = clipboard_command(terminal, words)
    http, socks = b'"http://127.0.0.1:17897"', b'"socks5h://127.0.0.1:17897"'
    addresses = [(b"http_proxy", http), (b"https_proxy", http), (b"all_proxy", socks),
                 (b"HTTP_PROXY", http), (b"HTTPS_PROXY", http), (b"ALL_PROXY", socks)]
    assert command.splitlines() == [b"export " + name + b"=" + url for name, url in addresses]
    terminal.wait_absent(words["notification.copyRequested"])
    offset = len(terminal.raw)
    terminal.key(b"\x1b[Z\r")
    terminal.wait("PowerShell")
    terminal.settle()
    preview.capture(terminal, output, "copy-format-120x32", args)
    terminal.key(b"\x1b")
    terminal.wait_absent("PowerShell")
    # A click changes only the command syntax. The detected shell and
    # selected preference keep their original values.
    terminal.click(*max(text_points(terminal, "Bash"), key=lambda point: point[1]))
    terminal.wait("PowerShell")
    terminal.click_text("Fish")
    terminal.wait_absent("PowerShell")
    terminal.settle()
    text = terminal_dialog_text(terminal, words, profile)
    assert "Bash" in text and "Fish" in text and "⧉" in text, text
    assert b"\x1b]52;" not in terminal.raw[offset:]
    preview.capture(terminal, output, "copy-fish-120x32", args)
    row = terminal.screen.require_text("Fish")[1]
    copy = next(point for point in text_points(terminal, "⧉") if point[1] == row)
    command = clipboard_command(terminal, words, copy)
    assert command.splitlines() == [b"set -gx " + name + b" " + url for name, url in addresses]
    for current, target, prefix in (("Fish", "Nushell", b"$env."), ("Nushell", "PowerShell", b"$env:")):
        terminal.wait_absent(words["notification.copyRequested"])
        terminal.click_text(current)
        terminal.wait(target)
        terminal.click_text(target)
        terminal.wait_absent("Bash / Zsh / Dash")
        terminal.settle()
        command = clipboard_command(terminal, words)
        assert command.splitlines() == [prefix + name + b" = " + url for name, url in addresses]
    terminal.key(b"\x1b")
    terminal.exit()
    calls = json.loads(report.read_text())
    assert calls["terminal_changes"] == calls["settings_reads"] == calls["settings_writes"] == 0, calls
    print("PASS terminal settings, verified address, environment clipboard and question mark help", flush=True)


def exercise_manual_credentials(preview, terminal, output, words, profile, args):
    receipt = words["notification.copyRequested"]
    terminal.wait(words["terminal.title"])
    open_terminal_settings(terminal, words, manual=True)
    terminal.wait(words["network.manualConfig.setup"])
    for width, height in ((160, 45), (40, 24), (40, 16)):
        terminal.resize(width, height)
        terminal.settle()
        terminal.wait(words["network.manualConfig.authCommandHelp"][:15])
        assert "pty-fixture" not in terminal.screen.text()
        assert "http://" not in terminal_dialog_text(terminal, words, profile)
        preview.capture(terminal, output, f"manual-addresses-{width}x{height}", args)
        if width == 160:
            command = clipboard_command(terminal, words)
            assert b"pty-fixture" not in command and b"127.0.0.1" in command and b"NO_PROXY" not in command.upper()
            terminal.wait_absent(receipt)
            terminal.key(b"\t")  # The picker will return to this action after each copy.
        terminal.key(b"\r")
        terminal.wait("tablet")
        preview.capture(terminal, output, f"accounts-{width}x{height}", args)
        offset = len(terminal.raw)
        terminal.key(b"\x1b")
        terminal.wait_absent("tablet")
        terminal.settle()
        assert b"\x1b]52;" not in terminal.raw[offset:]
        terminal.key(b"\r")  # Focus returns to the explicit copy action.
        terminal.wait("tablet")
        terminal.settle()
        terminal.click_text("tablet")
        expected = base64.b64encode(b"http://tablet:pty-fixture@127.0.0.1:17897")
        terminal.wait_until(lambda: expected in terminal.raw[offset:], "missing credential clipboard command")
        assert b"\x1b]52;" in terminal.raw[offset:] and b"pty-fixture" not in terminal.raw
        terminal.wait(receipt)
        preview.capture(terminal, output, f"requested-{width}x{height}", args)
        terminal.wait_absent(receipt)
    terminal.key(b"\x1b")
    terminal.exit()
    print("PASS account selection, cancellation, focus and credential-only OSC 52 at 160x45, 40x24 and 40x16", flush=True)


def check_network_hover(preview, terminal, output, words, profile, args):
    screen = terminal.screen
    label = words["dashboard.field.systemProxy"]
    x, y = screen.require_text(label)
    gear, _ = screen.setting_control(label, "⚙")
    row = screen.cells[y]
    track, _ = network_switch_point(screen, label)
    status = next(i for i in range(gear + 1, track - 2) if row[i].strip())
    left, right = x - 2, track + 6
    original, styles = row[left:right], screen.styles[y][:]
    for col in (x, gear, status, track, track - 1, track - 3, right - 1):
        terminal.hover(col, y)
        terminal.settle()
        current = screen.styles[y]
        assert screen.cells[y][left:right] == original, "hover changed the proxy row text"
        if profile == "no-color":
            assert current[left:right] == styles[left:right], "monochrome hover changed the row"
        else:
            fill = current[left][1]
            assert fill != styles[left][1] and all(current[i][1] == fill for i in range(left, track))
            assert current[right - 1][1] == fill, "partial proxy row highlight"
            assert (current[gear][0] != styles[gear][0]) == (col == gear), "unexpected gear hover"
            assert (current[track+1] != styles[track+1]) == (col == track), "unexpected track hover"
        if col == x:
            preview.capture(terminal, output, "proxy-row-hover-160x45", args)
        if col in (x, status, track - 3):
            terminal.click(col, y)
            terminal.settle()
            assert screen.cells[y][left:right] == original, "a text or gap click activated a proxy action"
    terminal.hover(left - 1, y)
    terminal.settle()
    assert screen.styles[y][left:right] == styles[left:right], "hover remained outside the card"


def exercise_desktop(preview, terminal, output, words, report, profile, args):
    terminal.wait("subscription.example")
    for width, height in SIZES:
        terminal.resize(width, height)
        terminal.settle()
        cells = terminal.screen.cells
        terminal_y = text_point(terminal, words["terminal.title"])[1]
        desktop_y = text_point(terminal, words["dashboard.field.systemProxy"])[1]
        tun_y = text_point(terminal, words["dashboard.network.tun"])[1]
        assert terminal_y < desktop_y < tun_y, terminal.screen.text()
        for y in (terminal_y, desktop_y, tun_y):
            check_network_switch("".join(cells[y]), on=y == desktop_y)
        preview.capture(terminal, output, f"desktop-{width}x{height}", args)
    check_network_hover(preview, terminal, output, words, profile, args)
    focus_control(terminal, words["dashboard.overview.network"], heading_focused)
    # Each gear precedes its switch in keyboard order.
    terminal.key(b"\t")
    terminal.wait("Enter " + words["network.terminalConfig.title"])
    terminal.key(b"\t\t")
    terminal.wait("Enter " + words["network.systemConfig.title"])
    terminal.key(b"\t")
    terminal.wait("Enter " + words["system.disable"])
    terminal.exit()
    calls = json.loads(report.read_text())
    assert calls["service_changes"] == calls["terminal_changes"] == calls["tun_changes"] == calls["settings_writes"] == 0, calls
    print("PASS desktop and terminal switches, disable hint and user TUN action", flush=True)


def exercise_activation_command(preview, terminal, output, words, args):
    terminal.wait(words["dashboard.network.pending"])
    open_terminal_settings(terminal, words)
    terminal.wait(words["terminal.activationCopy"])
    preview.capture(terminal, output, "activation-command-160x45", args)
    terminal.resize(40, 24)
    terminal.settle()
    terminal.wait(words["terminal.activationCopy"])
    preview.capture(terminal, output, "activation-command-40x24", args)
    assert clipboard_command(terminal, words) == b"source '/home/demo/.config/lazyclash/shell/bash.sh'"
    terminal.key(b"\x1b")
    terminal.exit()
    print("PASS 40x24 activation command and immediate Enter to copy", flush=True)


def check_terminal_hint(preview, terminal, output, words, args, key):
    label = words["dashboard.network." + key]
    terminal.wait(label)
    terminal.settle()
    preview.capture(terminal, output, "status-160x45", args)
    point = terminal.screen.require_text(label)
    mouse_event(terminal, 35, point, "M")
    first_words = words["dashboard.network." + key + "Help"][:18]
    terminal.wait(first_words)
    preview.capture(terminal, output, "hint-160x45", args)
    mouse_event(terminal, 35, (0, 0), "M")
    terminal.wait_absent(first_words)


def exercise_temporary_bash(preview, terminal, output, words, report, args):
    check_terminal_hint(preview, terminal, output, words, args, "temporary")
    focus_control(terminal, words["dashboard.overview.network"], heading_focused)
    terminal.key(b"\t\t\r")
    terminal.wait(words["terminal.useNow"])
    terminal.key(b"\t\r")
    terminal.wait_absent(words["terminal.temporaryTitle"])
    assert words["network.manualConfig.variables"] not in terminal.screen.text()
    terminal.key(b"\r")
    for width, height in ((120, 32), (80, 24), (40, 16)):
        terminal.resize(width, height)
        terminal.settle()
        # "Enable now" also appears in the body before the buttons are drawn.
        terminal.wait_until(lambda: terminal.screen.find_text(words["wizard.cancel"]),
                            "Temporary Bash confirmation did not render its buttons")
        terminal.screen.require_text(words["terminal.useNow"])
        terminal.screen.require_text(words["wizard.cancel"])
        terminal.screen.require_text("exit")
        preview.capture(terminal, output, f"temporary-{width}x{height}", args)
    terminal.exit(b"\r")
    assert b"\x1b]52;" not in terminal.raw
    assert json.loads(report.read_text())["terminal_changes"] == 0
    print("PASS temporary Bash choice without writing to the original shell or clipboard", flush=True)


def exercise_manual_commands(preview, terminal, output, words, args):
    terminal.wait(words["terminal.title"])
    check_terminal_hint(preview, terminal, output, words, args, "manual")
    open_terminal_settings(terminal, words, manual=True)
    terminal.wait(words["network.manualConfig.setup"])
    terminal.wait(words["network.manualConfig.closeCommand"])
    for width, height in ((120, 32), (80, 24), (40, 16)):
        terminal.resize(width, height)
        terminal.settle()
        text = terminal.screen.text()
        assert words["network.terminalConfig.default"] not in text
        assert words["profiles.close"] in text and "127.0.0.1:17897" in text
        preview.capture(terminal, output, f"manual-{width}x{height}", args)
    apply = clipboard_command(terminal, words)
    assert b"127.0.0.1:17897" in apply and b"NO_PROXY" not in apply.upper() and b"ALL_PROXY" in apply
    terminal.key(b"\t")
    close = clipboard_command(terminal, words)
    assert b"HTTP_PROXY" in close and b"all_proxy" in close and b"127.0.0.1:17897" not in close and b"NO_PROXY" not in close.upper()
    terminal.key(b"\x1b")
    terminal.wait_absent(words["network.manualConfig.closeCommand"])
    terminal.wait("Enter " + words["network.terminalConfig.title"])
    terminal.exit()
    print("PASS manual environment and close clipboard commands at 120x32, 80x24 and 40x16", flush=True)


def exercise(preview, binary, output, language, profile, scenario, args):
    output.mkdir(parents=True)
    words = labels(language)
    report = output / "calls.json"
    fixture = scenario
    if scenario in ("website-diagonal", "website-list"):
        names = ["京东", "gpt", "YouTube", "claude", "Google", "GitHub"]
        if scenario == "website-list":
            names = ["GitHub", "YouTube", "Wikipedia", "Cloudflare", "GitLab", "Apple", "Mozilla", "Google", "Codeberg"]
        settings = output / "settings"
        settings.mkdir(mode=0o700)
        sites = [{"Name": name, "URL": f"https://site{i}.example/"} for i, name in enumerate(names)]
        (settings / "settings.json").write_text(json.dumps({"Network": {"method": "direct"}, "Websites": sites}))
        if scenario == "website-diagonal":
            fixture = "manage-websites"
    terminal = fixture_terminal(preview, binary, report, language, profile, fixture)
    try:
        if scenario == "tun-notices":
            terminal.wait(words["dashboard.network.tun"])
            terminal.settle()
            open_tun_settings(terminal, words)
            preview.capture(terminal, output, "from-overview-160x45", args)
            terminal.key(b"\x1b")
            terminal.wait_absent(words["tun.field.device"])
            terminal.settle()
            edit = words["dashboard.overview.network"]
            click_point(terminal, heading_point(terminal, edit))
            terminal.wait("17897 ❯")
            terminal.settle()
            open_tun_settings(terminal, words)
            terminal.wait(words["tun.needs_grant"])
            terminal.wait("Meta")
            terminal.wait("9000")
            check_tun_yaml(preview, terminal, output, words, args)
            for w, h in ((160, 45), (80, 24)):
                terminal.resize(w, h)
                terminal.settle()
                terminal.wait(words["tun.field.route-exclude-address"])
                preview.capture(terminal, output, f"defaults-{w}x{h}", args)
            terminal.key(b"\x1bOP")  # F1 also works inside an input.
            terminal.wait("tun.device")
            terminal.key(b"\x1b")
            terminal.wait_absent("tun.device")
            terminal.resize(160, 45)
            terminal.settle()
            for field, hint, capture in (
                ("tun.authorization", "CAP_NET_ADMIN", "permission-help"),
                ("tun.field.stack", "tun.stack", "stack-help"),
                ("tun.field.dns-hijack", "tun.dns-hijack", "hijack-help"),
            ):
                x, y = terminal.screen.require_text(words[field])
                terminal.hover(terminal.screen.cells[y].index("ⓘ", x), y)
                terminal.wait(hint)
                if field == "tun.field.stack":
                    for line in words[field + ".tooltip"].splitlines():
                        terminal.wait(line)
                preview.capture(terminal, output, capture + "-160x45", args)
                terminal.hover(0, 0)
                terminal.wait_absent(hint)
            terminal.click_text(words["tun.grant"])
            terminal.wait(words["tun.grant_title"])
            terminal.key(b"\r")  # Cancel is the default, even on first authorization.
            terminal.wait(words["tun.field.device"])
            terminal.wait(words["tun.needs_grant"])
            terminal.key(b"\x1b")
            terminal.wait_absent(words["tun.field.device"])
            terminal.key(b"\x1b")
            terminal.wait_absent("17897 ❯")
            terminal.settle()
            for confirm, pending, outcome in (
                ("tun.grant", "tun.authorizing", "tun.enabled"),
                ("tun.disable", "tun.disabling", "tun.disabled"),
                ("tun.enable", "tun.enabling", "tun.enabled"),
            ):
                click_point(terminal, network_switch_point(terminal.screen, words["dashboard.network.tun"]))
                terminal.wait(words[confirm])
                if confirm == "tun.grant":
                    terminal.settle()
                    preview.capture(terminal, output, "grant-160x45", args)
                terminal.key(b"\t\r")
                terminal.wait(words[pending])
                terminal.wait(words[outcome])
                shown = time.monotonic()
                preview.capture(terminal, output, outcome, args)
                assert words["tun.authorizing"] not in terminal.screen.text()
                assert words[pending] not in terminal.screen.text()
                terminal.wait_absent(words[outcome])
                assert time.monotonic() - shown >= 2.7, "TUN result disappeared too soon"
                assert words["tun.authorizing"] not in terminal.screen.text()
            preview.capture(terminal, output, "cleared", args)
            click_point(terminal, heading_point(terminal, edit))
            terminal.wait("17897 ❯")
            terminal.settle()
            open_tun_settings(terminal, words)
            terminal.wait("9000")
            terminal.wait("mips")
            terminal.settle()
            terminal.click_text(words["tun.enable"])
            terminal.wait(words["tun.confirm_disable"])
            terminal.key(b"\x1b")
            terminal.wait(words["tun.field.device"])
            terminal.click_text(words["tun.field.device"])
            terminal.settle()
            for w, h in ((160, 45), (80, 24), (120, 32), (160, 45)):
                terminal.resize(w, h)
                terminal.settle()
                terminal.wait(words["network.tunConfig.title"])
                for key in ("device", "stack", "mtu", "auto-route", "auto-redirect", "auto-detect-interface",
                            "strict-route", "dns-mode", "dns-hijack", "route-exclude-address"):
                    terminal.wait(words["tun.field." + key])
                stack_y = terminal.screen.require_text(words["tun.field.stack"])[1]
                titles = {label: (next(x for x, y in text_points(terminal, label) if y == stack_y),
                                  stack_y, cell_width(label)) for label in ("mips", "mixed", "system", "gvisor")}
                check_segmented_selection(terminal, titles, "mips", profile)
                dns_y = terminal.screen.require_text(words["tun.field.dns-mode"])[1]
                dns = {label: (next(x for x, y in text_points(terminal, label) if y == dns_y),
                                  dns_y, cell_width(label))
                       for label in ("auto", "disabled", "native", "hijack")}
                check_segmented_selection(terminal, dns, "auto", profile)
                assert words["network.tunConfig.live"] not in terminal.screen.text()
                assert words["tun.settings.nativeDNS"] not in terminal.screen.text()
                for key, on in (("auto-route", True), ("auto-redirect", False),
                                ("auto-detect-interface", True), ("strict-route", False)):
                    x, y = terminal.screen.require_text(words["tun.field." + key])
                    check_network_switch("".join(terminal.screen.cells[y][x:]), on, gear=False)
                preview.capture(terminal, output, f"settings-{w}x{h}", args)
            terminal.key(b"TestTun")
            terminal.wait("TestTun")
            terminal.key(b"\t\x1b[C")
            terminal.settle()
            check_segmented_selection(terminal, titles, "mips", profile, focused="mixed")
            terminal.key(b"\r")
            terminal.settle()
            check_segmented_selection(terminal, titles, "mixed", profile, focused="mixed")
            preview.capture(terminal, output, "stack-160x45", args)
            terminal.key(b"\t1500")
            terminal.wait("1500")
            terminal.click(*dns["native"][:2])
            terminal.settle()
            check_segmented_selection(terminal, dns, "native", profile)
            terminal.key(b"?")
            terminal.wait("tun.dns-mode")
            preview.capture(terminal, output, "dns-help-160x45", args)
            terminal.key(b"\x1b")
            terminal.wait_absent("tun.dns-mode")
            terminal.wait("TestTun")
            terminal.click_text(words["tun.field.auto-route"])
            terminal.settle()
            assert words["tun.settings.manual"].split(".")[0] not in terminal.screen.text()
            terminal.click_text("any:53")
            terminal.key(b"\x05\x15")  # Move to end of line, then clear the DNS list.
            terminal.wait(words["tun.field.dns-hijack.placeholder"])
            terminal.paste("any:53, tcp://any:53")
            terminal.wait("tcp://any:53")
            terminal.key(b"\t")
            terminal.paste("192.0.2.0/24, 198.51.100.0/24\n203.0.113.0/24, fd00::/8")
            terminal.wait("fd00::/8")
            subnets = ["192.0.2.0/24", "198.51.100.0/24", "203.0.113.0/24", "fd00::/8"]
            first = terminal.screen.require_text(subnets[0])[1]
            for i, subnet in enumerate(subnets):
                assert terminal.screen.require_text(subnet)[1] == first + i
            preview.capture(terminal, output, "lists-160x45", args)
            click_point(terminal, list(text_points(terminal, words["profile_settings.save"]))[-1])
            terminal.wait(words["tun.settings.review"])
            terminal.wait(words["tun.settings.coreDefault"] + " (mips) → mixed")
            terminal.wait("auto → native")
            terminal.wait("tcp://any:53")
            for subnet in subnets:
                terminal.wait(subnet)
            terminal.wait(words["tun.settings.manual"].split(".")[0])
            terminal.wait(words["network.tunConfig.live"].split(".")[0])
            terminal.wait(words["ports.back_edit"])
            preview.capture(terminal, output, "review-160x45", args)
            terminal.key(b"\x1b")
            terminal.wait_absent(words["tun.settings.review"])
            terminal.wait("192.0.2.0/24")
            terminal.click_text(words["tun.settings.reset"])
            terminal.wait("9000")
            terminal.wait("Meta")
            terminal.wait("any:53")
            for value in ("TestTun", "192.0.2.0/24", "1500", "tcp://any:53"):
                terminal.wait_absent(value)
            terminal.key(b"\x1b")
            terminal.wait_absent(words["tun.enable"])
            terminal.exit()
            report_data = json.loads(report.read_text())
            assert report_data["tun_changes"] == 3 and report_data["settings_writes"] == 0, report_data
            print(f"PASS {language}/{profile}: TUN form, YAML, review, authorization, enable and disable notices", flush=True)
            return
        if scenario == "start-limit":
            terminal.wait(words["dashboard.core.retry"])
            for width, height in ((239, 54), (80, 24), (160, 45)):
                terminal.resize(width, height)
                terminal.wait_until(lambda: "Ctrl+T" in "".join(terminal.screen.cells[-1]), "missing resized footer")
                terminal.wait(words["dashboard.core.retry"])
                terminal.settle()
                screen = terminal.screen.text()
                assert words["dashboard.core.startLimit"] in screen, screen
                assert "start-limit-hit" not in screen
                preview.capture(terminal, output, f"limited-{width}x{height}", args)
            terminal.click_text(words["dashboard.core.retry"])
            terminal.wait(words["dashboard.status.starting"])
            terminal.wait("fixture.service")
            shown = time.monotonic()
            preview.capture(terminal, output, "retry", args)
            terminal.wait_absent("fixture.service")
            assert time.monotonic() - shown >= 7.7, "start-limit error disappeared too soon"
            assert words["dashboard.core.startLimit"] in terminal.screen.text(), "lost the diagnosis with the notice"
            preview.capture(terminal, output, "retry-after-notice", args)
            terminal.key(b"\r")  # Retry is still focused.
            terminal.wait(words["model.service_start"])
            done = words["model.service_start_done"]
            terminal.wait(done)
            shown = time.monotonic()
            terminal.wait("● " + words["dashboard.status.running"])
            terminal.wait_absent(words["runtime.status.failed"])
            assert done in terminal.screen.text()
            preview.capture(terminal, output, "started", args)
            terminal.wait_absent(done)
            assert time.monotonic() - shown >= 2.7, "start result disappeared too soon"
            terminal.exit()
            assert json.loads(report.read_text())["service_changes"] == 2
            print(f"PASS {language}/{profile}: start limit and retry", flush=True)
            return
        if scenario == "desktop":
            exercise_desktop(preview, terminal, output, words, report, profile, args)
            return
        if scenario == "terminal-integration":
            exercise_terminal_integration(preview, terminal, output, words, report, args)
            return
        if scenario == "terminal-settings":
            exercise_terminal_settings(preview, terminal, output, words, profile, report, args)
            return
        if scenario == "manual-credentials":
            exercise_manual_credentials(preview, terminal, output, words, profile, args)
            return
        if scenario == "temporary-bash":
            exercise_temporary_bash(preview, terminal, output, words, report, args)
            return
        if scenario == "terminal-toggle":
            terminal.wait(words["terminal.title"])
            focus_control(terminal, words["dashboard.overview.network"], heading_focused)
            terminal.key(b"\t\t\r")
            terminal.wait(words["dashboard.network.enabling"])
            for width, height in ((160, 45), (120, 32), (80, 24)):
                terminal.resize(width, height)
                terminal.wait(words["dashboard.network.enabling"])
                preview.capture(terminal, output, f"toggle-{width}x{height}", args)
                assert words["terminal.saved"] not in terminal.screen.text()
            terminal.exit()
            assert json.loads(report.read_text())["terminal_changes"] == 1
            print(f"PASS {language}/{profile} terminal toggle without duplicate notice", flush=True)
            return
        if scenario == "terminal-start":
            terminal.wait(words["terminal.title"])
            focus_control(terminal, words["dashboard.overview.network"], heading_focused)
            terminal.key(b"\t\t\r")  # Skip the settings gear and activate the switch.
            terminal.wait(words["terminal.startConfirm"])
            for title, stage in (("terminal.startConfirm", "start"), ("terminal.useNow", "activate")):
                for width, height in ((120, 32), (80, 24), (40, 16)):
                    terminal.resize(width, height)
                    terminal.settle()
                    terminal.wait(words[title])
                    if stage == "activate":
                        terminal.screen.require_text(words["terminal.activateTitle"])
                        terminal.screen.require_text(words["terminal.activationCopy"])
                        terminal.screen.require_text(words["wizard.cancel"])
                        terminal.screen.require_text("exit")
                    preview.capture(terminal, output, f"{stage}-{width}x{height}", args)
                if stage == "start":
                    terminal.key(b"\t\r")
                    terminal.wait(words["terminal.useNow"])
            terminal.key(b"\t\r")
            terminal.wait_absent(words["terminal.activateTitle"])
            terminal.resize(120, 32)
            terminal.settle()
            assert terminal.screen.setting_control(words["terminal.title"], words["dashboard.network.off"])
            preview.capture(terminal, output, "cancel-120x32", args)
            terminal.exit()
            assert b"\x1b]52;" not in terminal.raw
            assert json.loads(report.read_text())["terminal_changes"] == 2
            print(f"PASS {language}/{profile} cancel disables terminal proxy without copying", flush=True)
            return
        if scenario == "activation-command":
            exercise_activation_command(preview, terminal, output, words, args)
            return
        if scenario in ("manual-dash", "manual-nu"):
            exercise_manual_commands(preview, terminal, output, words, args)
            return
        if scenario in PROFILE_SCENARIOS:
            exercise_profile_state(preview, terminal, output, words, profile, scenario, args)
            return
        if scenario == "website-list":
            exercise_website_list(preview, terminal, output, words, report, profile, args)
            return
        if scenario == "website-diagonal":
            exercise_website_diagonal(preview, terminal, output, names, words, profile, args)
            return
        if scenario == "manage-websites":
            prepare_custom_website(preview, terminal, output, words, report, args)
            terminal.cleanup()
            terminal = fixture_terminal(preview, binary, report, language, profile, scenario)
            verify_custom_website(preview, terminal, output, words, report, args)
            return
        if scenario == "ip-route":
            exercise_ip_route(preview, terminal, output, words, profile, report, args)
            return
        if scenario == "mode-read-error":
            exercise_mode_read_error(preview, terminal, output, words, profile, report, args)
            return
        if scenario == "websites":
            exercise_websites(preview, terminal, output, words, report, profile, args)
            return
        terminal.wait("subscription.example")
        terminal.settle()
        preview.capture(terminal, output, "overview-initial", args)
        screen = terminal.screen.text()
        lifecycle = assert_core_affordance(terminal, words, scenario, profile)
        if scenario in ("running", "pending"):
            for value in ("新加坡 02" if scenario == "running" else "香港 01", "日常订阅"):
                assert value in screen, "missing initial observation: " + value
            assert "4242" not in screen, "core status retained diagnostic PID"
        elif scenario == "drift":
            for value in (words["dashboard.kernel.installed"] % "v1.20.0",
                          words["dashboard.kernel.running"] % "v1.19.33", words["dashboard.core.restartVersion"]):
                assert value in screen, "missing state discrepancy: " + value
        elif scenario == "direct":
            assert words["dashboard.overview.modeDirect"] in screen, "actual Direct omitted its explanation"
            assert "香港 01" not in screen, "Direct retained a stale selected node"
        else:
            assert "12.0 KB/s" not in screen, "unavailable observation retained live metrics"
        profile_title = text_point(terminal, words["dashboard.profile.active"])
        profile_name = text_point(terminal, PROFILE_NAME)
        source = text_point(terminal, "subscription.example")
        assert profile_name and source, "profile card omitted the applied name or its source"
        assert profile_title and profile_name == (profile_title[0], profile_title[1] + 2), "misplaced active profile name"
        assert source[1] == profile_name[1] + (2 if scenario in ("pending", "unavailable") else 1), \
            "unexpected status rows between the applied name and source"
        stamp = words["profiles.updated_hours"] % 2
        assert stamp + "  ↻" in "".join(terminal.screen.cells[profile_name[1]][profile_name[0]:]), "missing subscription refresh"
        expiry = subscription_usage(terminal)
        assert "17897" not in screen, "the saved mixed port belongs in its editor"
        assert "127.0.0.1:" not in screen, "overview retained addresses intended for network details"
        if scenario == "pending":
            assert words["profiles.refresh_failed"] in screen, "profile card hid its unapplied changes"

        if scenario == "running":
            def resize_overview(width, height):
                # The clipped old layout can still show the quota without its
                # expiry. Wait for the footer to reach the new bottom right.
                quit_hint = words["dashboard.footer.quit"]
                expected = (width - 2 - cell_width(quit_hint), height - 1)
                terminal.resize_until(
                    width, height,
                    lambda: terminal.screen.find_text(quit_hint, first_row=height - 1) == expected,
                    f"Overview footer did not reflow at {width}x{height}")

            action_positions = None
            for rows in (32, 33):
                resize_overview(120, rows)
                assert subscription_usage(terminal) == expiry
                positions = (text_point(terminal, words["dashboard.overview.service"]), text_point(terminal, lifecycle))
                assert all(positions) and (action_positions is None or positions == action_positions), \
                    "resizing the first pair moved the core actions"
                action_positions = positions
                if rows == 33:
                    version = text_point(terminal, "v1.19.33")
                    manager = text_point(terminal, "systemd")
                    assert version and manager and manager[1] == version[1] + 2, "missing spaced service details"
                    assert version[0] + len("v1.19.33") == manager[0] + len("systemd"), "misaligned service details"
                else:
                    assert "Mihomo · " + words["settings.userService"] in terminal.screen.text()
                preview.capture(terminal, output, f"first-pair-120x{rows}", args)
            resize_overview(120, 10)
            assert_core_affordance(terminal, words, scenario, profile)
            assert "12.0 KB/s" in terminal.screen.text(), "short sidebar left the overview without rates"
            preview.capture(terminal, output, "short-sidebar-card-uptime", args)
            for width, height in ((93, 24), (94, 24), (80, 27), (80, 28)):
                resize_overview(width, height)
                screen = terminal.screen.text()
                for value in ("2.2 MB/s", "12.0 KB/s", "AUTO ▾ → 新加坡 02"):
                    assert value in screen, f"{width}x{height} lost {value!r}:\n{screen}"
                assert subscription_usage(terminal) == expiry
                preview.capture(terminal, output, f"overview-{width}x{height}", args)
            resize_overview(160, 45)

        # The first observation may already focus a card. Start explicitly from
        # navigation before checking both safe Enter transitions.
        return_navigation(terminal, words)
        assert_borderless(terminal)
        preview.capture(terminal, output, "overview-navigation", args)
        terminal.key(b"\r")
        terminal.settle()
        assert_card_outline(terminal, profile)
        preview.capture(terminal, output, "card-focus", args)
        terminal.key(b"\r")
        terminal.settle()
        assert_core_affordance(terminal, words, scenario, profile, expect_focus=True)
        assert_borderless(terminal)
        preview.capture(terminal, output, "control-focus", args)

        inspect_core_management(preview, terminal, output, words, scenario, args, mouse=False)

        expected = []
        modes = []
        if scenario != "unavailable":
            expected.append(lifecycle)
            modes = [words["dashboard.mode." + mode] for mode in ("rule", "global", "direct")]
            expected.extend(modes)

        for width, height in SIZES:
            terminal.resize(width, height)
            terminal.settle()
            terminal.key(b"\x1b[H")
            terminal.settle()
            if scenario == "running" and width in (40, 80):
                terminal.wait("12.0 KB/s")
                screen = terminal.screen.text()
                shell = words["dashboard.network.terminalShort" if width == 40 else "terminal.title"]
                for text in (words["settings.userService"], words["dashboard.core.stop"],
                             "日常订阅", shell, words["dashboard.network.tun"], "2.2 MB/s"):
                    assert text in screen, f"compact overview lost {text!r}:\n{screen}"
                if width == 80:
                    assert subscription_usage(terminal) == expiry
                    assert "AUTO ▾" in screen and "→ 新加坡 02" in screen, screen
                    assert words["navigation.controls.viewGroup"] not in screen, screen
            preview.capture(terminal, output, "overview-%dx%d" % (width, height), args)
            return_navigation(terminal, words)
            assert_borderless(terminal)
            preview.capture(terminal, output, "navigation-%dx%d" % (width, height), args)
            # Navigation's next Tab stop is the safe card-browsing surface.
            tab_to_cards(terminal)
            assert_card_outline(terminal, profile, complete=scenario == "running" or height >= 32)
            preview.capture(terminal, output, "card-focus-%dx%d" % (width, height), args)
            if width >= 120:
                inspect_row_cards(preview, terminal, output, width, height, words, profile, scenario, args)
            elif width in (80, 40):
                for _ in range(2):
                    terminal.key(b"\x1b[B")
                    terminal.settle()
                outline = assert_card_outline(terminal, profile)
                inspect_network_card(terminal, outline, words, scenario)
                preview.capture(terminal, output, "network-card-%dx%d" % (width, height), args)
                if width == 80 and scenario == "running":
                    for name in ("route", "websites", "ipInfo", "traffic"):
                        title = card_title(words, name)
                        next_card(terminal, title)
                        x, y = text_point(terminal, title)
                        card = assert_card_outline(terminal, profile)
                        assert card["y"] < y < card["y"] + card["height"] and card["x"] < x, name
                        assert (card["x"], card["width"]) == (outline["x"], outline["width"]), name
                        if name == "ipInfo":
                            assert_fixture_ip(terminal, words)
                            preview.capture(terminal, output, "ipInfo-card-%dx%d" % (width, height), args)
                return_navigation(terminal, words)
                tab_to_cards(terminal)
            # Enter moves focus from the card to its heading. A quiet PTY
            # before that frame can still contain the old card outline.
            title = core_heading(terminal, words, scenario)
            terminal.key(b"\r")
            terminal.wait_until(lambda: heading_focused(terminal, title), "Enter did not focus the core heading",
                                timeout=4, interval=0.03, read_first=False)
            terminal.settle()
            assert_borderless(terminal)
            assert_core_affordance(terminal, words, scenario, profile, expect_focus=True)
            preview.capture(terminal, output, "control-focus-%dx%d" % (width, height), args)
            if width == 80:
                inspect_core_management(preview, terminal, output, words, scenario, args, mouse=True)
            tab_to_next_control(terminal, lambda: not heading_focused(terminal, title))
            terminal.settle()
            if scenario != "unavailable":
                assert focused(terminal, lifecycle), "Tab from Manage did not focus the core switch"
            headings = [core_heading(terminal, words, scenario), words["dashboard.profile.active"],
                        words["dashboard.overview.network"], words["dashboard.overview.route"]]
            tab_controls(terminal, expected, modes, headings, profile)
            preview.capture(terminal, output, "tab-revealed-%dx%d" % (width, height), args)
            footer = terminal.screen.text().splitlines()[-1]
            if width < 54:
                assert "Enter" in footer or "Tab" in footer, "Short footer lost the focused action"
            else:
                assert "Ctrl+T" in footer, "Footer toggle left the footer"
                assert words["dashboard.footer.quit"] in footer, "Quit hint left the footer"

        if scenario == "running":
            refresh = "↻"
            # The subscription timestamp also has a refresh icon.
            for _ in range(30):
                terminal.settle()
                title = next(((tx, ty) for tx, ty in text_points(terminal, words["dashboard.overview.ipInfo"])
                              if refresh in terminal.screen.cells[ty][tx:]), None)
                if title and focused(terminal, refresh):
                    y = title[1]
                    x = terminal.screen.cells[y].index(refresh, title[0])
                    if terminal.screen.cells[y][x - 2] == "›":
                        break
                tab_to_next_control(terminal)
            else:
                raise AssertionError("Tab did not focus IP refresh")
            screen = terminal.screen
            stamp_x = x - 3 if screen.cells[y][x - 3] else x - 4
            assert screen.cells[y][stamp_x].strip(), "missing timestamp next to IP refresh"
            idle = terminal_website_color(preview, profile, "a9afbc", 249)
            accent = terminal_website_color(preview, profile, "85b3e0", 110)
            orange = terminal_website_color(preview, profile, "f9ae58", 215)
            surface = screen.styles[y][stamp_x][1]
            for column, color in ((stamp_x, idle), (x, accent)):
                mouse_event(terminal, 35, (column, y), "M")
                if column == x and profile != "no-color":
                    wait_ip_refresh_hover(terminal, x, y, accent, surface)
                terminal.settle()
                assert screen.cells[y][x - 2] == "›", "IP refresh lost its keyboard marker"
                if profile != "no-color":
                    assert screen.styles[y][stamp_x][:2] == (idle, surface), "IP timestamp changed under hover"
                    assert screen.styles[y][x][:2] == (color, surface), "IP refresh icon has the wrong hover style"
                    assert screen.styles[y][x - 2][:2] == (orange, surface), "IP refresh focus marker has the wrong style"
            preview.capture(terminal, output, "ipInfo-refresh-hover", args)
            terminal.key(b"\r")
            terminal.wait(words["dashboard.ip.failed"])
            assert focused(terminal, refresh), "failed IP lookup lost the refresh control"
            preview.capture(terminal, output, "ipInfo-failed", args)
            terminal.click(x, y)
            terminal.wait("203.0.113.18")
            # Mouse activation suppresses the marker until keyboard traversal resumes.
            terminal.key(b"\t\x1b[Z")
            terminal.wait_until(lambda: focused(terminal, refresh), "successful IP retry lost the refresh control")
            preview.capture(terminal, output, "ipInfo-refreshed", args)
            inspect_route_picker(preview, terminal, output, words, args)
        inspect_network_editors(preview, terminal, output, words, profile, scenario, args)

        # Read-only page transitions use the card's real mouse target.
        focus_control(terminal, words["dashboard.profile.active"], heading_focused)
        terminal.click(*heading_point(terminal, words["dashboard.profile.active"]))
        terminal.wait(words["dashboard.page.profiles"])
        terminal.wait_absent(words["dashboard.action.restart"])
        preview.capture(terminal, output, "profiles-from-overview", args)
        assert subscription_usage(terminal, overview=False) == expiry, "subscription expiry differs between pages"
        terminal.key(b"1")
        terminal.settle()
        if scenario not in ("stopped", "unavailable"):
            focus_control(terminal, words["dashboard.overview.route"], heading_focused)
            terminal.click(*heading_point(terminal, words["dashboard.overview.route"]))
            expected_proxy = words["proxies.direct.description"] if scenario == "direct" else "GLOBAL" if scenario == "drift" else "PROXY"
            terminal.wait(expected_proxy)
            terminal.wait_absent(words["dashboard.action.restart"])
            preview.capture(terminal, output, "proxies-from-overview", args)
            terminal.key(b"1")
            terminal.settle()
        terminal.exit()
        calls = json.loads(report.read_text())
        assert calls["website_github"] == calls["website_google"] == calls["website_cloudflare"] == calls["website_bilibili"] == 0, calls
        assert calls["service_changes"] == calls["modes"] == calls["selections"] == 0, calls
        assert calls["tun_changes"] == calls["terminal_changes"] == 0, calls
        assert calls["settings_reads"] == calls["settings_writes"] == 0, calls
        assert calls["runtime_queries"] > 0, calls
        if scenario in ("stopped", "unavailable"):
            assert calls["ip_lookups"] == 0, calls
        elif scenario == "running":
            assert calls["ip_lookups"] == 3, calls
        else:
            assert calls["ip_lookups"] == 1, calls
        check_profile(preview, terminal, profile)
        (output / "pty.raw").write_bytes(terminal.raw)
        print("PASS %s/%s/%s: responsive Overview, core management and focus, proxy settings and shared bypass rules, draft cancellation; %s" %
              (language, profile, scenario, json.dumps(calls)), flush=True)
    except Exception:
        preview.capture_failure(terminal, output, args)
        raise
    finally:
        terminal.cleanup()


def main():
    import test_artifacts

    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--binary", type=Path, help="Use an existing TUI test binary (default: build a temporary one)")
    parser.add_argument("--lang", choices=["en", "zh-Hans"], action="append")
    parser.add_argument("--profile", choices=["truecolor", "256", "no-color"], action="append")
    parser.add_argument("--scenario", choices=["running", "desktop", "stopped", "start-limit", "tun-notices", "unavailable", "mode-read-error", "drift", "pending", "direct", "ip-route", "websites", "manage-websites", "website-diagonal", "website-list", "manual-dash", "manual-nu", "manual-credentials", "activation-command", "terminal-integration", "terminal-settings", "terminal-toggle", "terminal-start", "temporary-bash", *PROFILE_SCENARIOS], action="append")
    sys.dont_write_bytecode = True
    import pty_driver as preview
    preview.capture_arguments(parser)
    test_artifacts.run_pty(parser, run_suite, preview)


def run_suite(args, parser, preview):
    preview.configure_fonts(parser, args)
    output = args.output.resolve() / (time.strftime("%Y%m%d-%H%M%S") + "-" + uuid.uuid4().hex[:6])
    for language in args.lang or ("en", "zh-Hans"):
        for profile in args.profile or ("truecolor", "256", "no-color"):
            for scenario in args.scenario or ("running",):
                exercise(preview, args.binary, output / language / profile / scenario, language, profile, scenario, args)


if __name__ == "__main__":
    main()

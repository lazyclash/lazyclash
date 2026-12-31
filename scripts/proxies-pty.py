#!/usr/bin/env python3
"""Verify Proxies using a real controlling PTY and an explicit Go test fixture.

All backend state is in memory: no network, core installation, managed files,
system services or real proxy traffic are used. Optional PNGs redraw actual
PTY cells and attributes; they are not native terminal-app screenshots.
"""
import argparse
import json
from pathlib import Path
import re
import sys
import time

from tui_layout import SIDEBAR_MIN_WIDTH, sidebar_visible

from pty_checks import check_color_profile, check_segmented_selection, load_labels, segment_focused, segmented_faces


MEMBERS = ("AUTO", "HK 01", "HK 02", "JP 01", "SG 01", "US 01", "DIRECT", "REJECT")
MODES = ("rule", "global", "direct")
DISCLOSURE_COLLAPSED = "⌄"
DISCLOSURE_EXPANDED = "⌃"
GROUP_BACK = "←"
ENTER_PROXY_GROUP = "→"
LOCATE_CURRENT_ICON = "⌖"
SORT_GROUP_ICONS = {"default": "≡", "delay": "ms", "name": "A-Z"}
TEST_GROUP_ICON = "⚡︎"
MINI_DOT_SPINNER_FRAMES = "⠋⠙⠹⠸⠼⠴⠦⠧⠇⠏"
QUEUED_DELAY_MARKER = "·"
GROUP_ICONS = DISCLOSURE_COLLAPSED + DISCLOSURE_EXPANDED
CARD_INSET = 2
CARD_ICON_WIDTH = 2
GROUP_TRAILING = re.compile(rf"(?P<count>\d+)[ \t]+(?P<icon>[{GROUP_ICONS}])[ \t]*$")
MEMBER_HEADER = re.compile(rf"^\s*(?:›\s*)?(?P<icon>{GROUP_BACK}) (?P<name>.+?)\s{{2,}}.*?(?P<count>\d+)$")
GROUP_TYPE = r"(?:Selector|URLTest|Fallback|LoadBalance|Relay)"
WIDE_GROUP_TYPE = re.compile(rf"\s{{2,}}{GROUP_TYPE}\s{{2,}}")
CARD_META = re.compile(r"Shadowsocks|Trojan|VLESS|Hysteria2|VMess|\bDirect\b|\bReject\b")
REFERENCE_TITLE = re.compile(rf"\s{{2,}}{GROUP_TYPE}\b")


def wait_until(terminal, predicate, label, timeout=12):
    terminal.wait_until(predicate, label, timeout, interval=0.05, require_complete=False)


def wait_tooltip(terminal, label):
    # The contextual footer can repeat the exact tooltip on a bound key.
    terminal.wait_until(lambda: terminal.screen.find_text(label, last_row=-1) is not None,
                        "Missing tooltip above the footer: " + label)


def labels(language):
    return load_labels(language)


def control_position(terminal, label, *, max_rows=8):
    # Keep page controls in the header; callers locating stacked notifications
    # explicitly search the full screen height.
    return terminal.screen.require_text(label, last_row=max_rows,
                                        description="Missing proxy control: " + label)


def proxy_mode_titles(terminal, words):
    titles = {}
    for mode in MODES:
        label = words["dashboard.mode." + mode]
        x, y = control_position(terminal, label)
        width = terminal.screen.cell_offset(terminal.screen.cells[y][x:], len(label))
        titles[mode] = (x, y, width)
    return titles


def proxy_mode_faces(terminal, words):
    return list(segmented_faces(proxy_mode_titles(terminal, words), screen=terminal.screen).values())


def proxy_header_positions(terminal, words):
    title = control_position(terminal, words["dashboard.page.proxies"])
    # The compact action keeps the collection icon. The sort icon in
    # the first directory row is not a provider action.
    provider = control_position(terminal, "▦")
    modes = []
    bottom = max(title[1], provider[1])
    if terminal.screen.columns >= 50:
        modes = [control_position(terminal, words["dashboard.mode." + mode]) for mode in MODES]
        bottom = max(bottom, *(y for _, y in modes))
    return title, modes, provider, bottom


def provider_right_edge(terminal, words, position):
    if position is None:
        return None
    x, y = position
    label = "▦"
    if terminal.screen.columns >= 90:
        label += " " + words["providers.title.proxies"]
    cells = terminal.screen.cells[y][x:]
    if not "".join(cells).startswith(label):
        return None
    return x + terminal.screen.cell_offset(cells, len(label))


def provider_aligned(terminal, words):
    provider = terminal.screen.find_text("▦", last_row=8)
    end = provider_right_edge(terminal, words, provider)
    return end is not None and 0 < terminal.screen.columns - end <= 4


def assert_proxy_header(terminal, words, direct=False):
    rows = terminal.screen.text().splitlines()
    _, modes, provider, bottom = proxy_header_positions(terminal, words)
    header = "\n".join(rows[:bottom + 1])
    title = words["dashboard.page.proxies"]
    assert title in header, "proxy header lost its page title"
    if terminal.screen.columns == 80:
        assert f"lazyClash ▎ {title}" in header, "compact proxy title lost the marker or retained the slash"
    assert words["header.refresh"] not in header and "↻" not in header, "proxy header retained a manual refresh action"
    assert not re.search(r"\b\d+\s+groups\b|\d+\s*个代理组", header), "proxy header retained the group total"
    assert words["proxies.search_placeholder"] not in terminal.screen.text(), "browsing the directory opened search"
    if direct:
        search_hint = words["navigation.proxies.searchKey"]
        assert search_hint not in rows[-1], "Direct mode retained the footer search hint"
    if terminal.screen.columns >= 50:
        assert len({y for _, y in modes + [provider]}) == 1, "mode choices and provider action do not share a header row"
        faces = proxy_mode_faces(terminal, words)
        assert all(x + width == next_x for (x, _, width), (next_x, _, _) in zip(faces, faces[1:])), (
            "mode segments must be contiguous: %r" % (faces,))
        # The rectangular action has two focus cells and one padding cell.
        x, _, width = faces[-1]
        assert provider[0] - 3 - (x + width) == 4, "mode/provider spacing changed"
        end = provider_right_edge(terminal, words, provider)
        assert end is not None, "provider button is truncated"
        assert 0 < terminal.screen.columns - end <= 4, "mode/provider cluster is not right-aligned"
        row = terminal.screen.cells[provider[1]]
        edges = row[provider[0] - 1], row[end]
        assert edges in ((" ", " "), ("[", "]")), "provider button must have square edges"


def assert_compact_proxy_body(terminal, words, first_group):
    _, _, _, header_bottom = proxy_header_positions(terminal, words)
    x, first_y, _, _ = group_header(terminal, first_group)
    body = ["".join(row[max(0, x - 2):]).strip()
            for row in terminal.screen.cells[header_bottom + 1:-2]]
    assert "›" not in body, "proxy body retained a standalone focus-arrow row"
    assert not any(prefix in row for row in body for prefix in ("Direct mode:", "Direct 模式：")), "Direct explanation still occupies the proxy body"
    return first_y


def assert_direct_empty(terminal, words):
    assert_proxy_header(terminal, words, direct=True)
    description = words["proxies.direct.description"]
    title, _, _, header_bottom = proxy_header_positions(terminal, words)
    columns, rows = terminal.screen.columns, terminal.screen.rows
    sidebar = sidebar_visible(columns, rows)
    left = title[0] - 2 if sidebar else 2
    right = columns - (3 if sidebar else 2)
    # The content uses the full height below the fixed header and above the
    # one-line key hints. A header divider, when present, is outside that area.
    top = max(3 if rows >= 24 or columns < SIDEBAR_MIN_WIDTH else 2, header_bottom + 1)
    bottom = rows - 1
    for y in range(header_bottom + 1, min(5, bottom)):
        value = "".join(terminal.screen.cells[y][left:right]).strip()
        if value and set(value) == {"━"}:
            top = max(top, y + 1)

    content = []
    state = None
    for y in range(top, bottom):
        row = terminal.screen.cells[y]
        value = "".join(row[left:right]).strip()
        if not value:
            continue
        if columns < 50 and all(words["dashboard.mode." + mode] in value for mode in ("rule", "global", "direct")):
            top = y + 1  # Narrow modes remain outside the centered message area.
            continue
        if columns < 50 and y == top and "▔" in value:
            # A single line of modes can draw a rim in the spare cells.
            # Check both edges without changing the message's centering area.
            faces = proxy_mode_faces(terminal, words)
            assert all(fy == y - 1 for _, fy, _ in faces), "detached mode rim"
            start = faces[0][0] + 1
            end = faces[-1][0] + faces[-1][2] - 1
            for edge, glyph in ((y - 2, "▁"), (y, "▔")):
                expected = " " * (start - left) + glyph * (end - start) + " " * (right - end)
                assert "".join(terminal.screen.cells[edge][left:right]) == expected, "unexpected mode rim"
            continue
        content.append(value)
        for x in range(left, right):
            cell = row[x]
            if cell and "".join(row[x:]).startswith(description):
                assert state is None, "Direct empty state is duplicated"
                state = (x, y, terminal.screen.cell_offset(row[x:], len(description)))
                break
    assert content == [description], "Direct body retained groups, nodes or extra controls: " + repr(content)
    assert state is not None, "Direct empty state is missing\n" + terminal.screen.text()
    state_x, state_y, state_width = state
    horizontal_error = abs(2 * state_x + state_width - left - right) / 2
    vertical_error = abs(2 * state_y + 1 - top - bottom) / 2
    assert horizontal_error <= 1, (
        "Direct message is not horizontally centered: message=%s, body=%s" %
        (state, (left, top, right, bottom)))
    assert vertical_error <= 1, (
        "Direct message is not vertically centered below fixed controls: message=%s, body=%s" %
        (state, (left, top, right, bottom)))
    return {"body": [left, top, right, bottom], "message": list(state),
            "horizontal_error_cells": horizontal_error, "vertical_error_rows": vertical_error}


def chosen(terminal, name):
    rows = terminal.screen.text().splitlines()
    return any(re.search(r"▌[ ›]" + re.escape(name) + r"(?:\s|$)", line) and is_candidate_row(line, following)
               for line, following in zip(rows, rows[1:]))


def wait_mode(terminal, words, mode):
    def selected():
        titles = proxy_mode_titles(terminal, words)
        x, y, _ = titles[mode]
        left, _, _ = segmented_faces(titles, screen=terminal.screen)[mode]
        return terminal.screen.cells[y][left] in ("*", "+") or terminal.screen.styles[y][x][2]
    wait_until(terminal, selected, "routing mode was not confirmed: " + mode)


def member_header(line):
    # A wide back button may end in over a hundred padding cells. Only
    # compact group headings end with a count. Preserve the icon column.
    line = line.rstrip()
    return MEMBER_HEADER.match(line) if line and line[-1].isdecimal() else None


def is_candidate_row(line, following):
    line = group_line(line)
    if GROUP_TRAILING.search(line) or member_header(line):
        return False
    return CARD_META.search(following) or (REFERENCE_TITLE.search(line) and ENTER_PROXY_GROUP in following)


def candidate_rows(terminal):
    rows = terminal.screen.text().splitlines()
    result = []
    for index, line in enumerate(rows[:-1]):
        if not is_candidate_row(line, rows[index + 1]):
            continue
        found = [(line.index(name), name) for name in MEMBERS if name in line]
        result.extend((index, name) for _, name in sorted(found))
    return result


def candidate_order(terminal):
    return [name for _, name in candidate_rows(terminal)]


def candidate_position(terminal, name, start_row=0):
    rows = terminal.screen.cells
    for y in range(start_row, len(rows) - 1):
        row = rows[y]
        following = "".join(rows[y + 1])
        if not is_candidate_row("".join(row), following):
            continue
        for x, cell in enumerate(row):
            if cell and "".join(row[x:]).startswith(name):
                return x, y
    raise AssertionError("Candidate is not visible: " + name + "\n" + terminal.screen.text())


def click_cell(terminal, x, y):
    terminal.click(x, y)


def hover_cell(terminal, x, y, *, ready=None, settle=True):
    terminal.hover(x, y)
    if ready is not None:
        terminal.wait_until(ready, "group did not respond to hover", read_first=False)
    if settle:
        terminal.settle()


def hover_route(terminal, x, y):
    hover_cell(terminal, x, y, ready=lambda: "AUTO → HK 02" in "".join(terminal.screen.cells[y]))


def terminal_color(preview, profile, rgb, ansi256):
    return preview.palette(ansi256) if profile == "256" else tuple(bytes.fromhex(rgb))


def wheel_body(terminal, down=True):
    # In a tall search view the same cards can move up several rows
    # without any entering or leaving the viewport.
    before = candidate_rows(terminal)
    button = 65 if down else 64
    terminal.mouse_event(button, terminal.screen.columns - 6, terminal.screen.rows // 2 - 1)
    terminal.wait_until(lambda: candidate_rows(terminal) != before,
                        "proxy cards did not scroll", timeout=4, interval=0.03, read_first=False)
    terminal.settle()


def group_line(row):
    # The dashboard scrollbar occupies the outer gutter. Only drop a
    # trailing rail cell, never punctuation inside a group or node name.
    return re.sub(r"[│┃↑↓↕] *$", "", "".join(row))


def group_header(terminal, name):
    for y, row in enumerate(terminal.screen.cells):
        line = group_line(row)
        match = re.search(r"(?<!\S)" + re.escape(name) + r"(?=[ \t]{2,}|[ \t]›)", line)
        if match and terminal.screen.columns >= SIDEBAR_MIN_WIDTH:
            # Only the first field in the body names this group. The next
            # field can be the name of another group selected as a member.
            left = 20 if sidebar_visible(terminal.screen.columns, terminal.screen.rows) else 0
            if line[len("".join(row[:left])):match.start()].strip(" ›") or not WIDE_GROUP_TYPE.search(line, match.end()):
                continue
        arrow = GROUP_TRAILING.search(line)
        if member := member_header(line):
            if member["name"] != name:
                continue
            arrow = member
        if match and arrow:
            return terminal.screen.cell_offset(row, match.start()), y, terminal.screen.cell_offset(row, arrow.start("icon")), line
    raise AssertionError("Group header is not visible: " + name + "\n" + terminal.screen.text())


def group_disclosure(terminal, name):
    try:
        _, y, arrow_x, _ = group_header(terminal, name)
        return terminal.screen.cells[y][arrow_x]
    except AssertionError:
        return None  # The group can be off-screen or between frames.


def wait_group_disclosure(terminal, name, *expected):
    # A quiet PTY can still show the previous heading. After the heading
    # changes, the cards below it may arrive in a separate read.
    terminal.wait_until(lambda: group_disclosure(terminal, name) in expected,
                        f"Group {name} did not show {expected}", timeout=4, interval=0.03, read_first=False)
    terminal.settle()


def resize_with_group(terminal, columns, rows, name, disclosure, expected_row=None):
    # A quiet PTY can still show the clipped pre-resize frame. When only
    # the height changes, even the full heading may still be on its old row.
    def reflowed():
        if group_disclosure(terminal, name) != disclosure:
            return False
        _, row, arrow, _ = group_header(terminal, name)
        return arrow >= columns - 5 and (expected_row is None or row == expected_row)

    terminal.resize(columns, rows)
    terminal.wait_until(reflowed, f"Group did not reflow after resize: {name}", timeout=4, interval=0.03)


def resize_directory(terminal, columns, rows, spacing):
    # The same spacing can be used at different widths. An old hover
    # update can arrive before the new right-aligned disclosure.
    def reflowed():
        try:
            _, first, arrow, _ = group_header(terminal, "PROXY")
            return arrow >= columns - 5 and group_header(terminal, "AUTO")[1] == first + spacing
        except AssertionError:
            return False

    terminal.resize_until(columns, rows, reflowed, f"Group spacing did not update at {columns}x{rows}")


def open_group(terminal, name):
    terminal.settle()
    x, y, _, line = group_header(terminal, name)
    assert not any(icon in terminal.screen.cells[y][:x] for icon in GROUP_ICONS), "group retained a left disclosure arrow"
    if line.rstrip().endswith(DISCLOSURE_COLLAPSED):
        click_cell(terminal, x, y)
        wait_group_disclosure(terminal, name, DISCLOSURE_EXPANDED, GROUP_BACK)
    assert group_disclosure(terminal, name) in (DISCLOSURE_EXPANDED, GROUP_BACK), "group did not open: " + name


def collapse_all(terminal, words):
    # Completed selection notices can cover the toolbar's right-hand action.
    # Close their visible controls before deciding that no action is present.
    for _ in range(8):
        terminal.settle()
        if "×" not in terminal.screen.text():
            break
        terminal.click_text("×")
    else:
        raise AssertionError("selection notices still obstruct the toolbar")
    action = words["proxies.collapse_all"]
    if action in terminal.screen.text():
        def collapsed():
            # The toolbar and the updated group arrows can arrive separately.
            if action in terminal.screen.text():
                return False
            lines = [group_line(row).rstrip() for row in terminal.screen.cells]
            return (any(line.endswith(DISCLOSURE_COLLAPSED) for line in lines)
                    and not any(line.endswith(DISCLOSURE_EXPANDED) for line in lines))

        terminal.click_text(action)
        terminal.wait_until(collapsed, "Groups did not collapse", timeout=4, interval=0.03, read_first=False)
        terminal.settle()
    assert action not in terminal.screen.text(), "collapse-all action did not clear expansion state"
    assert not any(group_line(row).rstrip().endswith(DISCLOSURE_EXPANDED) for row in terminal.screen.cells), "collapse-all left a visible group open"


def focus_first_group(terminal, name="PROXY"):
    # A quiet read can still show a member's shortcuts after Home. Match
    # the group row, not a card that references the same group.
    def focused():
        try:
            line = group_header(terminal, name)[3]
        except AssertionError:
            return False
        return re.search(r"›\s*(?:←\s*)?" + re.escape(name) + r"\b", line)

    terminal.key(b"\x1b[H")
    terminal.wait_until(focused, "Home did not focus the first group: " + name,
                        timeout=4, interval=0.03, read_first=False)
    terminal.settle()


def browse_group(terminal, words, name):
    collapse_all(terminal, words)
    terminal.key(b"\x1b[H")
    terminal.settle()
    # Move through collapsed headers so the viewport reveals off-screen groups.
    for _ in range(12):
        try:
            group_header(terminal, name)
        except AssertionError:
            terminal.key(b"\x1b[B")
            terminal.settle()
            continue
        open_group(terminal, name)
        return
    raise AssertionError("Group could not be reached: " + name + "\n" + terminal.screen.text())


def group_action_line(terminal, name):
    name_x, y, _, line = group_header(terminal, name)
    if terminal.screen.columns < SIDEBAR_MIN_WIDTH:
        y += 1
        assert y < terminal.screen.rows, "group actions are off-screen: " + name
        cells = terminal.screen.cells[y]
        prefix = "".join(cells[:name_x])
        kind = re.match(rf"{GROUP_TYPE}(?=\s)", "".join(cells[name_x:]))
        assert kind, "missing group type on action row: " + name
        start = len(prefix) + kind.end()
        line = "".join(cells)
    else:
        line = line[:GROUP_TRAILING.search(line).start()]
        kind = WIDE_GROUP_TYPE.search(line)
        assert kind, "missing group type before controls: " + name
        start = kind.end()
    # Preserve text offsets for mapping clicks to terminal cells.
    return y, " " * start + line[start:]


def group_action_position(terminal, name, label):
    terminal.settle()
    y, line = group_action_line(terminal, name)
    offset = line.find(label)
    assert offset >= 0, "group action is absent: " + name + "/" + label
    return terminal.screen.cell_offset(terminal.screen.cells[y], offset), y


def group_action(terminal, name, label):
    click_cell(terminal, *group_action_position(terminal, name, label))


def group_has_action(terminal, name, label):
    try:
        return label in group_action_line(terminal, name)[1]
    except AssertionError:
        return False  # A resize/update can temporarily clear a header mid-frame.


def group_progress(terminal, words, name, total):
    try:
        line = group_action_line(terminal, name)[1]
    except AssertionError:
        return False
    return re.search(r"(?<!\S)" + re.escape(words["proxies.cancel_test"]) + r"\s+\d+/" + str(total) + r"\b", line)


def wait_group_finished(terminal, words, name):
    # An incremental frame can paint the bolt before its variation selector,
    # or restore one group header while still redrawing another group's cards.
    def finished():
        try:
            line = group_action_line(terminal, name)[1]
        except AssertionError:
            return False
        if words["proxies.cancel_test"] in line or TEST_GROUP_ICON not in line:
            return False
        return not re.search(r"\d+/\d+", line)

    wait_until(terminal, finished, "group test did not finish: " + name)


def cycle_group_sort(terminal, name, current, next_order):
    group_action(terminal, name, SORT_GROUP_ICONS[current])
    wait_until(terminal, lambda: group_has_action(terminal, name, SORT_GROUP_ICONS[next_order]),
               "%s sort did not advance from %s to %s" % (name, current, next_order))
    terminal.settle()


def assert_header_hover(preview, terminal, name, profile, action_tips):
    terminal.key(b"\x1b[H")
    terminal.settle()
    x, y, arrow, line = group_header(terminal, name)
    left, right = x - 2, arrow + 2
    trailing = GROUP_TRAILING.search(line)
    assert trailing and y > 0, "header lacks right-aligned count and disclosure"
    cells = terminal.screen.cells[y]
    points = [(left, y), (right - 1, y), (x + len(name) + 2, y), (terminal.screen.cell_offset(cells, trailing.start("count")), y)]
    icon_columns = [group_action_position(terminal, name, label)[0] for label in
                    (TEST_GROUP_ICON, LOCATE_CURRENT_ICON, SORT_GROUP_ICONS["delay"])]
    # Enter each action on the icon. A tooltip over the previous action
    # can legitimately shield its neighbor's padding until the mouse moves.
    points.extend((column, row) for column in icon_columns for row in (y, y - 1, y + 1))
    points.extend([(left, y - 1), (right - 1, y + 1)])
    hover_cell(terminal, 0, 0)
    normal = terminal.screen.styles[y][left][1]
    idle_color = terminal_color(preview, profile, "a9afbc", 249)
    hover_color = terminal_color(preview, profile, "85b3e0", 110)
    if profile != "no-color":
        assert terminal.screen.styles[y][x][0] == hover_color, "expanded title lost its accent"
        assert all(terminal.screen.styles[y][column][0] == idle_color for column in icon_columns), (
            "idle group icons do not use the summary color")
    first_x, first_y = min((candidate_position(terminal, member) for member in MEMBERS), key=lambda p: (p[1], p[0]))
    assert first_y == y + (2 if profile == "no-color" else 3), "unexpected distance from heading to first node"
    if profile == "no-color":
        assert not "".join(terminal.screen.cells[y + 1][left:right]).strip(), "plain header-to-card gap contains text"
    else:
        assert terminal.screen.cells[y + 2][first_x] == "▄", "first card edge does not follow the header"
    # This cell sits outside the card grid, on the same row as its top edge.
    click_cell(terminal, left, y + 2)
    terminal.settle()
    assert group_header(terminal, name)[3].rstrip().endswith(DISCLOSURE_EXPANDED), "clicking the gutter folded the group"
    click_cell(terminal, x, y + 1)
    wait_group_disclosure(terminal, name, DISCLOSURE_COLLAPSED)
    click_cell(terminal, x, y - 1)
    wait_group_disclosure(terminal, name, DISCLOSURE_EXPANDED)
    assert group_header(terminal, name)[1] == y, "reopening the group moved its heading"

    def idle():
        return (terminal.screen.styles[y][left][1] == normal and
                all(terminal.screen.styles[y][column][0] == idle_color for column in icon_columns))

    def check_highlight(hx, hy):
        def highlighted():
            if hx in icon_columns:
                return terminal.screen.styles[y][hx][0] == hover_color
            return terminal.screen.styles[y][left][1] != normal

        # Start each padding check outside the group so the previous
        # highlight cannot satisfy the check for the new mouse position.
        if hx not in icon_columns or hy != y:
            hover_cell(terminal, 0, 0, ready=idle, settle=False)
        hover_cell(terminal, hx, hy, ready=highlighted, settle=False)
        # A slow reader may get both the highlight and its delayed
        # tooltip together. Re-enter once to expose the padding again.
        if hx in icon_columns and any(terminal.screen.find_text(tip, last_row=-1) for tip in action_tips):
            hover_cell(terminal, 0, 0, ready=idle, settle=False)
            hover_cell(terminal, hx, hy, ready=highlighted, settle=False)

    for hx, hy in points:
        if profile == "no-color":
            hover_cell(terminal, hx, hy)
        else:
            check_highlight(hx, hy)
        assert group_header(terminal, name)[3].rstrip().endswith(DISCLOSURE_EXPANDED), "hover folded its group"
        if profile == "no-color":
            continue
        hover = terminal.screen.styles[y][left][1]
        assert (hover != normal) == (hx not in icon_columns), "group and action hover backgrounds overlapped"
        for column in icon_columns:
            expected = hover_color if column == hx else idle_color
            assert terminal.screen.styles[y][column][0] == expected, "hover did not accent only its icon"
        assert all(style[1] == hover for style in terminal.screen.styles[y][left:right]), "group icon added a fill"
        for row in (y - 1, y + 1):
            assert all(style[1] == hover for style in terminal.screen.styles[row][left:right]), "incomplete hover padding"
        assert terminal.screen.styles[y + 2][first_x][1] == normal, "card edge shares header hover"


def group_fields(terminal, name, label, summary):
    name_x, y, arrow_x, line = group_header(terminal, name)
    assert "✓" not in line, "redundant group checkmark: " + line
    trailing = GROUP_TRAILING.search(line) or member_header(line)
    assert trailing, "missing member count: " + line
    narrow = terminal.screen.columns < SIDEBAR_MIN_WIDTH
    type_y = y + int(narrow)
    node_y = type_y
    type_x = terminal.screen.require_text(label, first_row=type_y, last_row=type_y + 1)[0]
    summary_x = terminal.screen.require_text(summary, first_row=node_y, last_row=node_y + 1)[0]
    count_end = terminal.screen.cell_offset(terminal.screen.cells[y], trailing.end("count"))
    assert terminal.screen.styles[y][count_end - 1][1] == terminal.screen.styles[y][name_x][1], "count has a separate panel: " + name
    if narrow:
        assert label not in line and summary not in line, "first row must keep the name and count: " + name
        assert type_x == name_x and type_x + len(label) < summary_x < count_end, "type and current member must share the second row: " + name
    else:
        assert name_x < summary_x < type_x < count_end, "type must follow the node: " + name
    return name_x, type_x, summary_x, count_end, arrow_x


def assert_group_types(terminal, words, narrow, profile):
    columns = []
    distributed = words["proxies.distributed"]
    for name, label, summary in (("PROXY", "Selector", "AUTO → HK 02" if narrow else "AUTO"), ("Hong Kong", "Fallback", "HK 01"),
                                 ("BALANCE", "LoadBalance", distributed), ("CHAIN", "Relay", distributed),
                                 ("AUTO", "URLTest", "HK 02")):
        name_x, y, arrow, _ = group_header(terminal, name)
        fields = group_fields(terminal, name, label, summary)
        columns.append(fields)
        left, right = name_x - 2, arrow + 2
        top, bottom = y, y + (2 if narrow else 1)
        normal = terminal.screen.styles[top][left][1]
        # The first column of the group includes its keyboard focus marker.
        before = [row[left:right] for row in terminal.screen.cells[top:bottom]]
        # A quiet PTY may still show the old group. Wait for the route or
        # highlight when this move has a visible effect.
        if not narrow and name == "PROXY":
            hover_route(terminal, name_x, y)
        else:
            def highlighted():
                return terminal.screen.styles[top][left][1] != normal

            hover_cell(terminal, fields[1] if narrow else name_x, y + int(narrow),
                       ready=highlighted if profile != "no-color" else None)
        after = [row[left:right] for row in terminal.screen.cells[top:bottom]]
        if not narrow and name == "PROXY":
            assert "→" not in "".join(before[0]) and "AUTO → HK 02" in "".join(after[0]), "hover lost the route"
        else:
            assert before == after, "hovering %s changed the visible text or keyboard focus" % label
        if profile != "no-color":
            hover = terminal.screen.styles[top][left][1]
            assert hover != normal, "hovering %s did not highlight its group" % label
            for row in terminal.screen.styles[top:bottom]:
                assert all(style[1] == hover for style in row[left:right]), "incomplete group highlight for " + label
            for edge, glyph in ((top - 1, "▄"), (bottom, "▀")):
                if not narrow and terminal.screen.rows >= 36:
                    assert all(style[1] == hover for style in terminal.screen.styles[edge][left:right]), label
                    continue
                assert all(c == glyph for c in terminal.screen.cells[edge][left:right]), "missing half-row for " + label
                assert all(style[:2] == (hover, normal) for style in terminal.screen.styles[edge][left:right]), label
    assert len(set(columns)) == 1, "group columns do not align: " + repr(columns)


def wait_candidate_focus(terminal, name, description, start_row=0):
    # A quiet reader can still hold the previous card's focus marker.
    def focused():
        try:
            x, y = candidate_position(terminal, name, start_row)
        except AssertionError:
            return False
        return terminal.screen.cells[y][x - 1] == "›"

    terminal.wait_until(focused, description)
    terminal.settle()
    assert focused(), description


def click_candidate(terminal, name):
    terminal.settle()
    x, y = candidate_position(terminal, name)
    click_cell(terminal, x, y)


def card_bounds(terminal, name):
    x, y = candidate_position(terminal, name)
    left = x - CARD_INSET
    columns = set()
    for member in MEMBERS:
        try:
            columns.add(candidate_position(terminal, member)[0])
        except AssertionError:
            pass
    slots = sorted(columns)
    # All calling scenarios show at least two neighbouring slots. Infer their
    # width from the observed grid even in NO_COLOR.
    assert len(slots) >= 2, "cannot measure neighbouring node slots: " + name
    width = min(b - a for a, b in zip(slots, slots[1:])) - 1
    return left, y, left + width


def delay_position(terminal, name, label):
    left, y, right = card_bounds(terminal, name)
    row = terminal.screen.cells[y]
    start, end = left + CARD_INSET, right - CARD_INSET
    cells = row[start:end]
    line = "".join(cells)
    assert row[end:right] == [" "] * (right - end) and line.endswith(" " + label), (
        "delay does not end in its expected column: %s %r, expected %r" % (name, row[left:right], label))
    # Map text back to terminal columns, retaining wide glyph continuation cells.
    x = start + terminal.screen.cell_offset(cells, len(line) - len(label))
    return x, y, end


def assert_delay_color(terminal, name, label, expected):
    if len(label) == 1 and label in MINI_DOT_SPINNER_FRAMES:
        label = delay_spinner_label(terminal, name, label)
    left, y, right = delay_position(terminal, name, label)
    foregrounds = {terminal.screen.styles[y][x][0] for x in range(left, right) if terminal.screen.cells[y][x].strip()}
    assert foregrounds == {expected}, "%s delay %r has colors %r, expected %r" % (name, label, foregrounds, expected)


def wait_delay(terminal, name, expected):
    def ready():
        try:
            delay_position(terminal, name, expected)
        except AssertionError:
            return False  # Incremental redraw can briefly clear a card row.
        return True
    wait_until(terminal, ready, "delay did not become %r for %s" % (expected, name))


def delay_spinner_label(terminal, name, frame=None):
    _, y, right = card_bounds(terminal, name)
    end = right - CARD_INSET
    value = "".join(terminal.screen.cells[y][end - 10:end])
    pattern = "([" + re.escape("".join(MINI_DOT_SPINNER_FRAMES)) + r"])(?: [0-9]+)?$"
    match = re.search(pattern, value)
    assert match and (frame is None or match.group(1) == frame), (
        "%s has no matching MiniDot spinner: %r" % (name, value))
    delay_position(terminal, name, match[0])
    return match[0]


def delay_spinner_frame(terminal, name):
    return delay_spinner_label(terminal, name)[0]


def wait_delay_spinner(terminal, name, previous=None, *, shared_with=()):
    frame = None

    def ready():
        nonlocal frame
        try:
            frame = delay_spinner_frame(terminal, name)
            return frame != previous and all(delay_spinner_frame(terminal, member) == frame for member in shared_with)
        except AssertionError:
            return False

    names = ", ".join((name, *shared_with))
    wait_until(terminal, ready, "%s did not display the expected MiniDot spinner frame" % names, timeout=3)
    return frame


def click_delay(terminal, name, label):
    terminal.settle()
    x, y, right = delay_position(terminal, name, label)
    click_cell(terminal, (x + right) // 2, y)


def resize_selected_cards(terminal, words, width, height, columns):
    def ready():
        # A four-column grid can remain four columns after a resize.
        # The provider button must also be whole and aligned to the new edge.
        if width >= 50 and not provider_aligned(terminal, words):
            return False
        cards = candidate_rows(terminal)
        # A clipped old layout can still show the selected card, with the
        # correct delay but the wrong number of cards on its first row.
        return (len(cards) > columns and sum(y == cards[0][0] for y, _ in cards) == columns
                and re.search(r"▌[ ›]HK 01 +45\b", terminal.screen.text()))

    terminal.resize_until(width, height, ready,
                          f"Missing {columns}-column layout or latest HK 01 latency at {width}x{height}")


def assert_four_columns(terminal):
    positions = [candidate_position(terminal, name) for name in MEMBERS]
    xs = sorted({x for x, _ in positions})
    assert len(xs) == 4, "wide grid did not keep four columns: " + repr(positions)
    return xs


def assert_card_spacing(terminal, profile, spacing):
    positions = []
    for name in MEMBERS:
        try:
            positions.append(candidate_position(terminal, name))
        except AssertionError:
            continue  # A short view may clip cards that are not focused.
    ys = sorted({y for _, y in positions})
    spacious = spacing == "padded"
    edges = spacious and profile != "no-color"
    half_gap = spacing == "spaced" and profile != "no-color"
    stride = {"padded": 4, "spaced": 3, "compact": 2}[spacing]
    assert len(ys) >= 2 and all(b - a == stride for a, b in zip(ys, ys[1:])), (
        "unexpected spacing between card rows: " + repr(positions))
    if spacing == "compact":
        _, heading_y, _, _ = group_header(terminal, "PROXY")
        header_tail = int(terminal.screen.columns < SIDEBAR_MIN_WIDTH)
        assert ys[0] == heading_y + 1 + header_tail, "compact grid retained a blank row before its first card"
    elif not edges:
        first = min(x for x, _ in positions) - 2
        gap_row = terminal.screen.cells[ys[0] - 1]
        assert not group_line(gap_row[first:]).strip(), "group header touches the first card row"
    cells, styles = terminal.screen.cells, terminal.screen.styles
    xs = sorted({x for x, _ in positions})
    if edges:
        card_width = xs[1] - xs[0] - 1
        assert ys[0] == group_header(terminal, "PROXY")[1] + 3, "first card edge does not follow the header"
    elif not half_gap:
        assert not any(c in ("▆", "▂", "▄", "▀", "▗", "▝", "▘") for row in cells[ys[0] - 1:ys[-1] + 3] for c in row[xs[0] - 2:]), (
            "plain or compact cards contain block edges")
    for x, y in positions:
        assert cells[y + 1][x].strip(), "metadata is missing below the node name"
        if profile != "no-color":
            card = styles[y][x][1]
            assert styles[y + 1][x][1] == card, "metadata and name do not share the card background"
            left = x - 2
            selected = cells[y][left] == "▌"
            page = styles[y][left - 1][1]
            if selected and (edges or half_gap):
                ink, accent = styles[y][left][:2]
                assert ink == page and accent not in (page, card), "selection rail is not half a column wide"
                assert cells[y + 1][left] == "▌" and styles[y + 1][left][:2] == (page, accent), "rail changes between text rows"
            if edges:
                assert card != page, "card has the same background as its gutter"
                for c in range(left + int(selected), left + card_width):
                    assert cells[y - 1][c] == "▄" and styles[y - 1][c][:2] == (card, page), "top edge has a seam"
                    assert cells[y + 2][c] == "▀" and styles[y + 2][c][:2] == (card, page), "bottom edge does not mirror the top edge"
                if selected:
                    assert cells[y - 1][left] == "▗" and styles[y - 1][left][:2] == (accent, page), "short top rail cap"
                    assert cells[y + 2][left] == "▝" and styles[y + 2][left][:2] == (accent, page), "short bottom rail cap"
            else:
                if selected and not half_gap:
                    assert styles[y][left][1] == card and styles[y][left][0] != card, "compact rail lost its half-cell marker"
                if half_gap and y < ys[-1]:
                    assert cells[y + 2][x] == "▀" and styles[y + 2][x][:2] == (card, page), "missing half-row gutter"
                    cap = ("▝", (accent, page)) if selected else ("▀", (card, page))
                    assert (cells[y + 2][left], styles[y + 2][left][:2]) == cap, "compact edge has a seam"
    return len(xs)


def enter_reference(terminal, name):
    terminal.settle()
    x, y = candidate_position(terminal, name)
    row = terminal.screen.cells[y + 1]
    assert ENTER_PROXY_GROUP in row[x:], "reference arrow is not visible: " + name + "\n" + terminal.screen.text()
    click_cell(terminal, row.index(ENTER_PROXY_GROUP, x), y + 1)
    # The parent directory can already show the same name and group type.
    wait_group_disclosure(terminal, name, DISCLOSURE_EXPANDED, GROUP_BACK)


def enter_proxies(terminal):
    terminal.wait("PTY example")
    terminal.key(b"2")
    # The overview already contains PROXY in the current route.
    terminal.wait_until(lambda: group_disclosure(terminal, "PROXY") is not None,
                        "missing PROXY group after switching pages")


def fixture_terminal(preview, binary, report, language, profile, width=160, height=45, extra_environment=None):
    environment = {"LAZYCLASH_PROXIES_PTY_REPORT": str(report),
                   "LAZYCLASH_PROXIES_PTY_LANGUAGE": language}
    environment.update(extra_environment or {})
    return preview.Terminal.fixture(
        binary, "TestProxiesPTYFixture", environment=environment, language=language,
        profile=profile, screen_type=preview.StyledScreen,
        columns=width, rows=height, report_sync=True)


def exercise(preview, binary, output, language, profile, args):
    output.mkdir(parents=True, exist_ok=True)
    report = output / "calls.json"
    words = labels(language)
    terminal = fixture_terminal(preview, binary, report, language, profile,
                                extra_environment={"LAZYCLASH_PROXIES_PTY_SYNC_DELAY": "1"})
    try:
        enter_proxies(terminal)
        terminal.settle()
        assert_proxy_header(terminal, words)
        first_group_y = assert_compact_proxy_body(terminal, words, "PROXY")
        # The old page refresh shortcuts must neither read state nor fall
        # through to the global service-restart shortcut. Model tests count
        # backend calls; the real terminal must also retain the current view.
        before = terminal.screen.text()
        terminal.key(b"rg\x12")
        terminal.settle()
        assert terminal.screen.text() == before, "removed refresh shortcuts changed the proxy page"
        # Clicking expands candidates without moving the heading.
        assert_group_types(terminal, words, narrow=False, profile=profile)
        _, type_x, _, _, _ = group_fields(terminal, "PROXY", "Selector", "AUTO")
        hover_route(terminal, type_x, first_group_y)
        assert "AUTO → HK 02" in "".join(terminal.screen.cells[first_group_y]), "type hover lost the route"
        preview.capture(terminal, output, "group-type-hover-160x45", args)
        hover_cell(terminal, 0, 0)
        name_x, type_x, summary_x, _, _ = group_fields(terminal, "Hong Kong", "Fallback", "HK 01")
        assert summary_x - name_x - len("Hong Kong") >= 2, "the longest group name crowds the current node"
        preview.capture(terminal, output, "directory-wide-160x45", args)
        resize_directory(terminal, 80, 32, 3)
        assert_group_types(terminal, words, narrow=True, profile=profile)
        preview.capture(terminal, output, "group-type-hover-80x32", args)
        hover_cell(terminal, 0, 0)
        name_x, first_y, _, _ = group_header(terminal, "PROXY")
        assert group_header(terminal, "AUTO")[1] == first_y + 3, "tall narrow headers need a row between groups"
        gap_y = first_y + 2
        assert not "".join(terminal.screen.cells[gap_y]).strip(), "narrow group separator contains text"
        click_cell(terminal, name_x, gap_y)
        terminal.settle()
        assert group_header(terminal, "PROXY")[3].rstrip().endswith(DISCLOSURE_COLLAPSED), "clicking the gap expanded the previous group"
        assert group_header(terminal, "AUTO")[3].rstrip().endswith(DISCLOSURE_COLLAPSED), "clicking the gap expanded the next group"
        preview.capture(terminal, output, "directory-narrow-80x32", args)
        resize_directory(terminal, 80, 20, 2)
        group_fields(terminal, "PROXY", "Selector", "HK 02")
        assert group_header(terminal, "AUTO")[1] == group_header(terminal, "PROXY")[1] + 2, "short narrow headers need consecutive two-line groups"
        preview.capture(terminal, output, "directory-short-80x20", args)
        resize_directory(terminal, 160, 45, 3)
        closed_fields = group_fields(terminal, "PROXY", "Selector", "AUTO")
        sort_slot = group_action_position(terminal, "PROXY", SORT_GROUP_ICONS["default"])
        cycle_group_sort(terminal, "AUTO", "default", "name")
        assert group_header(terminal, "AUTO")[3].rstrip().endswith(DISCLOSURE_COLLAPSED), "clicking sort expanded the folded group"
        group_action(terminal, "EMPTY", SORT_GROUP_ICONS["default"])
        terminal.settle()
        empty_heading = group_header(terminal, "EMPTY")[3]
        assert SORT_GROUP_ICONS["default"] in empty_heading and empty_heading.rstrip().endswith(DISCLOSURE_COLLAPSED), (
            "disabled sort changed the empty group")
        open_group(terminal, "PROXY")
        terminal.wait("Shadowsocks")
        terminal.wait("Hysteria2")
        terminal.wait("UDP")
        _, group_y, _, heading = group_header(terminal, "PROXY")
        assert group_y == first_group_y and not re.search(r"›\s*PROXY\b", heading), "click moved the group or left a keyboard marker"
        assert candidate_position(terminal, "HK 01")[1] > group_y, "members are not below their heading"
        assert words["proxies.search_group"] % "PROXY" not in terminal.screen.text(), "visible heading has a duplicate group label"
        title, _, _, _ = proxy_header_positions(terminal, words)
        assert words["proxies.collapse_all"] in "".join(terminal.screen.cells[title[1]]), "collapse all is not on the title row"
        assert SORT_GROUP_ICONS["default"] in heading and words["proxies.sort.default"] not in heading, "expanded group does not use an icon-only sort action"
        assert group_action_position(terminal, "PROXY", SORT_GROUP_ICONS["default"]) == sort_slot, "expanding moved the sort icon"
        open_fields = group_fields(terminal, "PROXY", "Selector", "AUTO")
        assert open_fields == closed_fields, "expansion moved a group header field"
        ref_x, ref_y = candidate_position(terminal, "AUTO")
        _, _, ref_right = card_bounds(terminal, "AUTO")
        row = terminal.screen.cells[ref_y + 1]
        link_x = ref_right - CARD_INSET - 1
        assert "".join(terminal.screen.cells[ref_y][ref_x:ref_right]).rstrip() == "AUTO  URLTest", "group type must follow its name"
        assert "".join(row[ref_x:link_x]).rstrip() == "HK 02", "reference member must align with the group name"
        assert row[link_x - 1:ref_right] == [" ", ENTER_PROXY_GROUP] + [" "] * (ref_right - link_x - 1), (
            "reference arrow is missing its separator or right inset")
        node_left, node_y, node_right = card_bounds(terminal, "HK 01")
        assert "".join(terminal.screen.cells[node_y + 1][node_left + CARD_INSET:node_right]).rstrip() == "Shadowsocks · UDP"
        assert ENTER_PROXY_GROUP not in terminal.screen.cells[node_y + 1][node_left:node_right], "ordinary node has a group arrow"
        if profile != "no-color":
            arrow = terminal_color(preview, profile, "737f8c", 244)
            assert terminal.screen.styles[ref_y + 1][link_x][0] == arrow, "idle reference arrow lost its subdued color"
        assert not re.search(r"\d+–\d+ / 8", terminal.screen.text()), "all members fit, but the page shows a visible range"
        assert "0/0" not in terminal.screen.text(), "idle measurement progress is visible"
        if profile == "256":
            # Switch glyph discovery must leave the card edges in place.
            assert b"\x1b]7771;?;57526;57524\x1b\\" in terminal.raw
            terminal.key(b"\x1b]7771;!;57526;57524\x07")
            terminal.settle()
            assert candidate_position(terminal, "AUTO") == (ref_x, ref_y), "switch glyph reply moved the card"
            assert terminal.screen.cells[ref_y - 1][ref_x - 2] == "▗"
            assert terminal.screen.cells[ref_y + 2][ref_x - 2] == "▝"
        preview.capture(terminal, output, "groups-wide", args)

        # Traverse the four-column grid and return to the first row.
        terminal.key(b"\x1b[B")  # AUTO is the first card below the heading.
        terminal.key(b"\x1b[B")  # SG 01, below AUTO.
        terminal.key(b"\x1b[C")  # US 01, to its right.
        terminal.key(b"\x1b[A")  # HK 01, above US 01.
        wait_candidate_focus(terminal, "HK 01", "keyboard could not reach the right candidate column")
        # Selection goes through the asynchronous backend and snapshot readback.
        terminal.key(b"\r")
        wait_until(terminal, lambda: chosen(terminal, "HK 01"), "manual choice was not confirmed")
        terminal.settle()
        # Both outer rows select their own card, including the colored edges.
        edge_rows = int(profile != "no-color")
        x, y = candidate_position(terminal, "HK 02")
        click_cell(terminal, x - 2, y - edge_rows)
        wait_until(terminal, lambda: chosen(terminal, "HK 02"), "top edge did not select its card")
        terminal.settle()
        _, y, right = card_bounds(terminal, "HK 01")
        click_cell(terminal, right - 1, y + 1 + edge_rows)
        wait_until(terminal, lambda: chosen(terminal, "HK 01"), "bottom edge did not select its card")
        terminal.settle()
        x, y = candidate_position(terminal, "HK 01")
        rail = x - 2
        bottom = y + 1 + edge_rows
        expected_rail = "▗▌▌▝" if edge_rows else "▌▌"
        assert "".join(terminal.screen.cells[row][rail] for row in range(y - edge_rows, bottom + 1)) == expected_rail, "incorrect selection rail"
        assert terminal.screen.cells[bottom + 1][rail] != "▌", "selection rail extends below the card"
        if profile != "no-color":
            other_x, other_y = candidate_position(terminal, "JP 01")
            assert terminal.screen.styles[y][x][1] == terminal_color(preview, profile, "3d546b", 24), "selected surface lost its blue tint"
            assert terminal.screen.styles[y][rail][1] == terminal_color(preview, profile, "85b3e0", 110), "selection rail lost its accent"
            assert terminal.screen.styles[other_y][other_x][1] == terminal_color(preview, profile, "29323a", 235), "normal node lost its card background"
            assert terminal.screen.styles[y + 1][x][0] == terminal_color(preview, profile, "cfd5df", 188), "selected metadata lost its contrast"
            hover_cell(terminal, other_x, other_y)
            assert terminal.screen.styles[other_y][other_x][1] == terminal_color(preview, profile, "3a424a", 237), "hovered surface did not brighten"
            assert terminal.screen.styles[other_y + 1][other_x][0] == terminal_color(preview, profile, "cfd5df", 188), "hovered metadata lost its contrast"
            hover_cell(terminal, 0, 0)
        preview.capture(terminal, output, "selected", args)
        before = terminal.screen.text()
        terminal.key(b"io")
        terminal.settle()
        assert terminal.screen.text() == before, "an inactive shortcut changed the manually selected node's view"

        # The reference's independent action browses without selecting it.
        terminal.key(b"\x1b[H")
        enter_reference(terminal, "AUTO")
        terminal.wait(" URLTest ")
        terminal.settle()
        assert not any(re.search(r"(?<!\S)PROXY\s{2,}", line) and GROUP_TRAILING.search(line)
                       for line in map(group_line, terminal.screen.cells)), "reference view still renders the parent directory"
        auto_row = group_header(terminal, "AUTO")[1]
        jp_x, jp_y = candidate_position(terminal, "JP 01", auto_row + 1)
        click_cell(terminal, jp_x, jp_y)
        terminal.settle()
        assert candidate_position(terminal, "JP 01", auto_row + 1) == (jp_x, jp_y), "automatic member click left its group"
        assert not re.search(r"›\s*JP 01", "".join(terminal.screen.cells[jp_y])), "automatic member click left a keyboard marker"
        assert chosen(terminal, "HK 02"), "automatic member click changed the core's current node"
        footer = "".join(terminal.screen.cells[-1])
        assert not any(hint in footer for hint in ("Enter Details", "i Details", "Enter 详情", "i 详情")), "footer retained a node detail shortcut"
        before = terminal.screen.text()
        terminal.key(b"\r")
        wait_candidate_focus(terminal, "JP 01", "Enter did not reveal the clicked member", auto_row + 1)
        assert terminal.screen.cells[jp_y][jp_x - 1] == "›", "Enter moved the clicked member"
        assert terminal.screen.text().replace("›JP 01", " JP 01") == before, "Enter left the automatic group's member list"
        before = terminal.screen.text()
        terminal.key(b"i")
        terminal.settle()
        assert terminal.screen.text() == before, "retired detail shortcut changed the automatic group's view"
        preview.capture(terminal, output, "automatic-member-list", args)
        terminal.key(b"\x1b")
        terminal.wait("Hysteria2")
        wait_until(terminal, lambda: chosen(terminal, "HK 01"), "reference return lost parent choice")

        # Browsing a reference returns to the source group's expanded cards.
        browse_group(terminal, words, "ChatGPT")
        terminal.key(b"\x1b[B")
        terminal.wait(words["navigation.proxies.openKey"])
        terminal.key(b"o")
        terminal.wait("Hysteria2")
        terminal.settle()
        x, y, _, _ = group_header(terminal, "PROXY")
        click_cell(terminal, x, y)
        terminal.wait("ChatGPT")
        terminal.settle()
        assert group_header(terminal, "ChatGPT")[3].rstrip().endswith(DISCLOSURE_EXPANDED), "reference return lost the source group's expansion"
        preview.capture(terminal, output, "group-reference-return", args)
        collapse_all(terminal, words)
        terminal.key(b"\x1b[H")
        terminal.key(b"o")
        terminal.wait("Hysteria2")

        # Each input cycles immediately, and measurements keep the resulting order.
        sort_x, sort_y = group_action_position(terminal, "PROXY", SORT_GROUP_ICONS["default"])
        default_tip = words["proxies.sort.tooltip"] % words["proxies.sort.default"]
        locate_tip = words["proxies.locate.tooltip"]
        test_tip = words["proxies.test_group"]
        terminal.key(b"\t")
        wait_tooltip(terminal, test_tip)
        terminal.key(b"\t")
        terminal.wait(locate_tip)
        terminal.key(b"\t")
        terminal.wait(default_tip)
        wait_until(terminal, lambda: terminal.screen.cells[sort_y][sort_x - 2] == "›",
                   "Tab did not focus the sort button")
        terminal.key(b"\x1b[Z")
        terminal.wait(locate_tip)
        terminal.key(b"\x1b[Z")
        wait_tooltip(terminal, test_tip)
        terminal.key(b"\t\t")
        terminal.wait(default_tip)
        preview.capture(terminal, output, "group-sort-focus", args)
        terminal.key(b"\r")
        wait_until(terminal, lambda: group_has_action(terminal, "PROXY", SORT_GROUP_ICONS["name"]), "Enter did not sort by name")
        terminal.settle()
        assert candidate_order(terminal) == sorted(MEMBERS), "name sorting did not reorder the cards"
        assert group_action_position(terminal, "PROXY", SORT_GROUP_ICONS["name"]) == (sort_x - 1, sort_y), (
            "the name-sort label is not centered in its slot")
        terminal.key(b"\x1b[H")
        terminal.key(b"\x1b[B")
        terminal.key(b"s")
        wait_until(terminal, lambda: group_has_action(terminal, "PROXY", SORT_GROUP_ICONS["delay"]), "s did not sort by delay")
        terminal.settle()
        focus_x, focus_y = candidate_position(terminal, "AUTO")
        assert terminal.screen.cells[focus_y][focus_x - 1] == "›", "s moved focus off the member"
        cycle_group_sort(terminal, "PROXY", "delay", "default")
        assert candidate_order(terminal) == list(MEMBERS), "cycling past delay did not restore the core order"
        cycle_group_sort(terminal, "PROXY", "default", "name")
        assert candidate_order(terminal) == sorted(MEMBERS), "click did not sort by name"
        cycle_group_sort(terminal, "PROXY", "name", "delay")
        assert group_action_position(terminal, "PROXY", SORT_GROUP_ICONS["delay"]) == (sort_x, sort_y), "sorting moved the button"
        hover_cell(terminal, sort_x, sort_y)
        terminal.wait(words["proxies.sort.tooltip"] % words["proxies.sort.delay"])
        preview.capture(terminal, output, "group-sort-hover", args)
        terminal.key(b"\x1b[H")
        hover_cell(terminal, 0, 0)
        terminal.settle()
        before = candidate_order(terminal)
        assert before == ["HK 02", "HK 01", "JP 01", "AUTO", "SG 01", "US 01", "DIRECT", "REJECT"], (
            "delay sorting did not reorder the measured nodes: " + repr(before))
        header_row = group_header(terminal, "PROXY")[1]
        first_card = candidate_position(terminal, before[0])
        tip = words["proxies.test_group"]
        _, y, _, line = group_header(terminal, "PROXY")
        type_x = terminal.screen.require_text("Selector", first_row=y, last_row=y + 1)[0]
        bolt_x = terminal.screen.cell_offset(terminal.screen.cells[y], line.index(TEST_GROUP_ICON))
        hover_cell(terminal, bolt_x, y)
        wait_tooltip(terminal, tip)
        preview.capture(terminal, output, "group-test-tooltip", args)
        click_cell(terminal, bolt_x, y)
        wait_until(terminal, lambda: group_progress(terminal, words, "PROXY", 7), "missing inline group progress")
        assert terminal.screen.find_text(tip, last_row=-1) is None, "starting a group test kept its tooltip open"
        assert group_header(terminal, "PROXY")[1] == header_row and candidate_position(terminal, before[0]) == first_card, "starting a measurement shifted its heading or cards"
        # Cancel only after all seven fixture probes have actually started.
        terminal.wait_until(lambda: Path(str(report) + ".probing").exists(), "group probes did not start")
        terminal.key(b"T")
        wait_until(terminal, lambda: not group_progress(terminal, words, "PROXY", 7), "measurement did not cancel")
        terminal.settle()
        assert not re.search(r"(?<!\S)777(?!\S)", terminal.screen.text()), "canceled result reached current view"
        assert terminal.screen.require_text("Selector", first_row=header_row, last_row=header_row + 1)[0] == type_x, "type moved during canceled measurement"
        preview.capture(terminal, output, "measurement-canceled", args)
        terminal.key(b"\x1b[H\x1b[B")  # Focus the first member before starting its group.
        terminal.key(b"T")
        wait_until(terminal, lambda: group_progress(terminal, words, "PROXY", 7), "missing inline progress after retry")
        wait_delay(terminal, "HK 01", QUEUED_DELAY_MARKER + " 42")
        preview.capture(terminal, output, "measurement-queued", args)
        Path(str(report) + ".queued").touch()
        first_frame = wait_delay_spinner(terminal, "HK 01", shared_with=("HK 02", "DIRECT"))
        frame = wait_delay_spinner(terminal, "HK 01", previous=first_frame, shared_with=("HK 02", "DIRECT"))
        if profile != "no-color":
            active = terminal_color(preview, profile, "b8cfec", 153)
            for name in ("HK 01", "HK 02", "DIRECT"):
                # All three spinners are visible now. Another PTY read can
                # advance straight to the completed measurements.
                assert_delay_color(terminal, name, frame, active)
        assert terminal.screen.require_text("Selector", first_row=header_row, last_row=header_row + 1)[0] == type_x, "type moved during running measurement"
        preview.capture(terminal, output, "measurement-running", args)
        Path(str(report) + ".running").touch()
        wait_group_finished(terminal, words, "PROXY")
        wait_delay(terminal, "US 01", "211")
        terminal.wait(words["proxies.timeout"])
        wait_delay(terminal, "DIRECT", "23")
        terminal.settle()
        after = candidate_order(terminal)
        assert after == before, "measurement silently reordered candidates: %r -> %r" % (before, after)
        assert not re.search(r"(?<!\S)777(?!\S)", terminal.screen.text()), "late canceled value leaked into completed result"
        if profile != "no-color":
            soft_red = terminal_color(preview, profile, "f28d92", 210)
            assert_delay_color(terminal, "HK 01", "45", terminal_color(preview, profile, "b8dfb3", 157))
            assert_delay_color(terminal, "US 01", "211", terminal_color(preview, profile, "f9ae58", 215))
            assert_delay_color(terminal, "SG 01", words["proxies.timeout"], soft_red)
            assert_delay_color(terminal, "AUTO", words["proxies.test_failed"], soft_red)
        assert terminal.screen.require_text("Selector", first_row=header_row, last_row=header_row + 1)[0] == type_x, "type moved during complete measurement"
        preview.capture(terminal, output, "measurement-complete", args)
        assert words["proxies.test.no_latency"] % "PROXY" not in terminal.screen.text(), "mixed group results produced a failure notice"
        if profile != "no-color":
            left, row, _ = delay_position(terminal, "SG 01", words["proxies.timeout"])
            hover_color = terminal_color(preview, profile, "f8b5b8", 224)
            hover_cell(terminal, *candidate_position(terminal, "SG 01"),
                       ready=lambda: terminal.screen.styles[row][left][0] == hover_color)
            assert_delay_color(terminal, "SG 01", words["proxies.timeout"], hover_color)
            hover_cell(terminal, 0, 0)
        delay_tip = words["proxies.sort.tooltip"] % words["proxies.sort.delay"]
        assert_header_hover(preview, terminal, "PROXY", profile, (test_tip, locate_tip, delay_tip))
        preview.capture(terminal, output, "group-header-hover", args)
        terminal.hover(0, 0)

        # Keep a node focused across terminal geometry changes. Each frame is
        # captured from the PTY after redraw rather than directly from Model.View.
        click_candidate(terminal, "HK 01")
        # Card spacing follows terminal height across all column counts.
        for width, height, columns, spacing in [
                (160, 45, 4, "padded"), (150, 48, 4, "padded"), (200, 40, 4, "padded"),
                (240, 40, 4, "padded"), (120, 32, 3, "spaced"),
                (114, 40, 3, "padded"), (96, 40, 3, "padded"), (80, 24, 2, "spaced"),
                (60, 20, 1, "spaced"), (40, 16, 1, "compact"), (120, 18, 3, "spaced")]:
            resize_selected_cards(terminal, words, width, height, columns)
            assert_proxy_header(terminal, words)
            observed = assert_card_spacing(terminal, profile, spacing)
            assert observed == columns, "%dx%d grid shows %d columns, expected %d" % (width, height, observed, columns)
            if width == 200:
                click_candidate(terminal, "HK 01")
                terminal.key(b"\x1b[C")  # HK 01 -> JP 01 -> AUTO, the fourth slot.
                terminal.key(b"\x1b[C")
                wait_candidate_focus(terminal, "AUTO", "horizontal navigation missed the fourth card")
                terminal.key(b"\x1b[D")
                terminal.key(b"\x1b[D")
                wait_candidate_focus(terminal, "HK 01", "horizontal navigation did not return from the fourth card")
            preview.capture(terminal, output, "selected-%dx%d" % (width, height), args)

        # Short groups retain the same slots and card widths as a full grid.
        resize_selected_cards(terminal, words, 240, 40, 4)
        terminal.key(b"\x1b[H")
        terminal.key(b"o")
        terminal.settle()
        slots = assert_four_columns(terminal)
        left, _, right = card_bounds(terminal, "HK 01")
        card_width = right - left
        browse_group(terminal, words, "Hong Kong")
        terminal.wait("Trojan")
        terminal.settle()
        assert sorted(candidate_position(terminal, name)[0] for name in ("HK 01", "HK 02")) == slots[:2], "two-member group stretched its cards"
        assert not re.search(r"1–2 / 2", terminal.screen.text()), "fully visible short group retained a range"
        left, _, right = card_bounds(terminal, "HK 01")
        assert right - left == card_width, "short-group card width changed"
        preview.capture(terminal, output, "two-members-240x40", args)
        collapse_all(terminal, words)
        terminal.key(b"\x1b[H")
        terminal.key(b"o")
        terminal.resize(40, 16)
        terminal.settle()
        terminal.key(b"\x1b[6~")  # Continue scrolling within one group, no page switch.
        terminal.settle()
        range_pattern = re.escape(words["proxies.range.group"]).replace("%s", r"\d+–\d+ / 8")
        assert re.search(range_pattern, terminal.screen.text()), "scrolled group lost its member range"
        preview.capture(terminal, output, "continuous-scroll-range", args)
        terminal.resize_until(160, 45, lambda: provider_aligned(terminal, words),
                              "proxy toolbar did not move to the wide header")

        # Group strategies are not drawn as one manually chosen server.
        browse_group(terminal, words, "BALANCE")
        terminal.wait(words["proxies.distributed"])
        preview.capture(terminal, output, "load-balance", args)
        browse_group(terminal, words, "EMPTY")
        terminal.wait(words["proxies.empty_group"])
        preview.capture(terminal, output, "empty-group", args)
        # Direct hides the list without erasing its expansion, sort or choice.
        # Keep the original three mode writes by checking Direct before Global.
        browse_group(terminal, words, "PROXY")
        terminal.wait("Hysteria2")
        terminal.settle()
        order_before_direct = candidate_order(terminal)
        assert len(order_before_direct) == 8, "Direct restoration fixture lost its initial candidates"
        terminal.click_text(words["dashboard.mode.direct"])
        wait_mode(terminal, words, "direct")
        terminal.wait(words["proxies.direct.description"])
        terminal.settle()
        assert_direct_empty(terminal, words)
        terminal.key(b"stTi")
        terminal.settle()
        metrics = assert_direct_empty(terminal, words)
        (output / "direct-mode-centering.json").write_text(json.dumps(metrics, indent=2) + "\n")
        preview.capture(terminal, output, "direct-mode", args)
        terminal.resize(40, 16)
        terminal.settle()
        terminal.wait(words["proxies.direct.description"])
        metrics = assert_direct_empty(terminal, words)
        (output / "direct-mode-40x16-centering.json").write_text(json.dumps(metrics, indent=2) + "\n")
        preview.capture(terminal, output, "direct-mode-40x16", args)
        terminal.resize_until(160, 45, lambda: provider_aligned(terminal, words),
                              "proxy toolbar did not move to the wide header")
        terminal.click_text(words["dashboard.mode.rule"])
        wait_mode(terminal, words, "rule")
        terminal.wait("Hysteria2")
        terminal.settle()
        assert group_header(terminal, "PROXY")[3].rstrip().endswith(DISCLOSURE_EXPANDED), "Direct return lost the expanded group"
        assert candidate_order(terminal) == order_before_direct, "Direct return lost the candidate order"
        assert chosen(terminal, "HK 01"), "Direct return lost the selected node"
        assert group_has_action(terminal, "PROXY", SORT_GROUP_ICONS["delay"]), "Direct return lost the delay sort"
        preview.capture(terminal, output, "direct-return-expanded", args)
        collapse_all(terminal, words)
        assert assert_compact_proxy_body(terminal, words, "PROXY") == first_group_y, "returning to Rule moved the first group row"

        # All three nodes finish without a latency. The notice closes on its own.
        group_action(terminal, "Japan", TEST_GROUP_ICON)
        wait_until(terminal, lambda: group_progress(terminal, words, "Japan", 3), "Japan group test did not start")
        warning = words["proxies.test.no_latency"] % "Japan"
        terminal.wait(warning)
        terminal.settle()
        _, y = control_position(terminal, warning, max_rows=terminal.screen.rows)
        issues = " · ".join((words["proxies.test.timeouts"] % 2, words["proxies.test.failures"] % 1))
        assert issues in "".join(terminal.screen.cells[y + 1]), "all-failed notice omitted the breakdown"
        assert group_has_action(terminal, "Japan", TEST_GROUP_ICON), "notice displaced the group's retry action"
        preview.capture(terminal, output, "measurement-no-latency", args)
        terminal.wait_absent(warning)
        # Global exposes GLOBAL and allows following its references.
        terminal.click_text(words["dashboard.mode.global"])
        wait_mode(terminal, words, "global")
        terminal.wait("GLOBAL")
        terminal.settle()
        assert_proxy_header(terminal, words)
        assert assert_compact_proxy_body(terminal, words, "GLOBAL") == first_group_y, "Global moved the first group row"
        terminal.click_text("GLOBAL")
        terminal.key(b"\x1b[B")
        terminal.key(b"o")
        terminal.wait("Hysteria2")
        terminal.key(b"\x1b")
        terminal.wait("GLOBAL")
        preview.capture(terminal, output, "global-reference-return", args)
        terminal.exit()
        calls = json.loads(report.read_text())
        assert calls["selections"] == 3 and calls["selected"]["PROXY"] == "HK 01", calls
        assert calls["modes"] == 3, calls
        assert calls["tests"] > calls["canceled"] and 1 <= calls["max_tests"] <= 10, calls
        raw = bytes(terminal.raw)
        check_color_profile(raw, profile)
        (output / "pty.raw").write_bytes(raw)
        print("PASS %s/%s: plain page header, two-row selection, automatic node click/Enter stay in list, retired shortcuts, references, group navigation, sort, cancel/late results, strategies, centered Direct empty state/restoration, resize/four-column cap" % (language, profile), flush=True)
    except Exception:
        preview.capture_failure(terminal, output, args)
        raise
    finally:
        terminal.cleanup()


def exercise_locate_current(preview, binary, output, language, profile, args):
    output.mkdir(parents=True, exist_ok=True)
    report = output / "calls.json"
    words = labels(language)
    tip = words["proxies.locate.tooltip"]
    terminal = fixture_terminal(preview, binary, report, language, profile)

    def current_card(group, member):
        group_y = group_header(terminal, group)[1]
        wait_candidate_focus(terminal, member, "locate did not focus the current card: " + member, group_y + 1)
        x, y = candidate_position(terminal, member, group_y + 1)
        assert terminal.screen.cells[y][x - 2:x] == ["▌", "›"], "locate did not focus the current card: " + member

    try:
        enter_proxies(terminal)
        terminal.settle()
        for group in ("BALANCE", "EMPTY"):
            assert LOCATE_CURRENT_ICON not in group_header(terminal, group)[3], "group without a current member can locate: " + group

        x, y = group_action_position(terminal, "PROXY", LOCATE_CURRENT_ICON)
        hover_cell(terminal, x, y)
        terminal.wait(tip)
        preview.capture(terminal, output, "locate-tooltip-160x45", args)
        click_cell(terminal, x, y)
        wait_group_disclosure(terminal, "PROXY", DISCLOSURE_EXPANDED)
        assert tip not in terminal.screen.text(), "locating kept its tooltip open"
        _, heading_y, _, heading = group_header(terminal, "PROXY")
        assert heading_y == y and heading.rstrip().endswith(DISCLOSURE_EXPANDED), "locating did not open the group in place"
        test_x, locate_x, sort_x = (group_action_position(terminal, "PROXY", label)[0] for label in
                                    (TEST_GROUP_ICON, LOCATE_CURRENT_ICON, SORT_GROUP_ICONS["default"]))
        assert (locate_x - test_x, sort_x - locate_x) == (5, 5), "group actions are out of order or have uneven spacing"
        current_card("PROXY", "AUTO")

        resize_with_group(terminal, 120, 25, "PROXY", DISCLOSURE_EXPANDED)
        # The heading and the cards can arrive in different reads.
        terminal.wait_until(lambda: "AUTO" in candidate_order(terminal),
                            "current proxy was not visible after resize", timeout=4, interval=0.03)
        heading_y = group_header(terminal, "PROXY")[1]
        for _ in range(3):
            if "AUTO" not in candidate_order(terminal):
                break
            wheel_body(terminal)
        assert "AUTO" not in candidate_order(terminal) and group_header(terminal, "PROXY")[1] == heading_y - 1, "fixture did not scroll under its pinned heading"
        group_action(terminal, "PROXY", LOCATE_CURRENT_ICON)
        terminal.settle()
        current_card("PROXY", "AUTO")
        preview.capture(terminal, output, "located-from-pinned-heading-120x25", args)

        collapse_all(terminal, words)
        resize_directory(terminal, 80, 24, 2)
        terminal.key(b"\x1b[H")
        terminal.settle()
        terminal.key(b"\t")
        wait_tooltip(terminal, words["proxies.test_group"])
        terminal.key(b"\t")
        terminal.wait(tip)
        preview.capture(terminal, output, "locate-tab-focus-80x24", args)
        terminal.key(b"\r")
        terminal.wait("← PROXY")
        terminal.settle()
        current_card("PROXY", "AUTO")
        terminal.key(b"\x1b")
        # ESC followed by an arrow in one terminal read encodes Alt+Arrow.
        wait_group_disclosure(terminal, "PROXY", DISCLOSURE_COLLAPSED)
        terminal.key(b"\x1b[B")
        terminal.key(b"f")
        terminal.wait("← AUTO")
        terminal.settle()
        current_card("AUTO", "HK 02")
        terminal.key(b"\x1b[D")  # Move from HK 02 to HK 01 within the automatic group.
        wait_candidate_focus(terminal, "HK 01", "fixture did not focus a different member",
                             group_header(terminal, "AUTO")[1] + 1)
        terminal.key(b"f")
        terminal.settle()
        current_card("AUTO", "HK 02")
        assert words["navigation.proxies.locateKey"] in terminal.screen.text().splitlines()[-1], "narrow footer omitted the locate shortcut"
        preview.capture(terminal, output, "located-automatic-member-80x24", args)

        terminal.key(b"\x1b")
        wait_group_disclosure(terminal, "AUTO", DISCLOSURE_COLLAPSED)
        # The wide directory restores both groups opened in the compact view.
        resize_with_group(terminal, 160, 45, "AUTO", DISCLOSURE_EXPANDED)
        terminal.key(b"\x1b[H")
        terminal.key(b"/US 01\r")

        def filtered():
            # During a resize the old rows can briefly show US 01 without AUTO.
            if terminal.screen.find_text("US 01", last_row=7) is None:
                return False
            order = candidate_order(terminal)
            return "US 01" in order and "AUTO" not in order

        terminal.wait_until(filtered, "fixture did not filter the current member")
        terminal.settle()
        assert filtered(), "fixture lost the active filter"
        assert LOCATE_CURRENT_ICON not in group_header(terminal, "PROXY")[3], "locate is visible with its current member filtered out"
        terminal.key(b"f")
        terminal.settle()
        assert LOCATE_CURRENT_ICON not in group_header(terminal, "PROXY")[3] and "AUTO" not in candidate_order(terminal), "locate cleared the active search"

        terminal.exit()
        calls = json.loads(report.read_text())
        assert calls["selections"] == calls["modes"] == calls["tests"] == 0, calls
        assert calls["selected"]["PROXY"] == "AUTO", calls
        print("PASS %s/%s: locate via mouse, pinned heading, Tab and shortcut; narrow hint, hidden when filtered, zero backend writes" % (language, profile), flush=True)
    except Exception:
        preview.capture_failure(terminal, output, args)
        raise
    finally:
        terminal.cleanup()


def exercise_mode_positions(preview, binary, output, language, profile, args):
    output.mkdir(parents=True, exist_ok=True)
    words = labels(language)
    report = output / "calls.json"
    terminal = fixture_terminal(preview, binary, report, language, profile)
    sizes = ((160, 45), (53, 20), (40, 16), (20, 16), (40, 10))
    sequence = ("global", "direct", "rule", "direct", "global", "rule")
    geometry = {}
    try:
        enter_proxies(terminal)
        for width, height in sizes:
            terminal.resize(max(40, width), max(16, height))
            terminal.settle()
            open_group(terminal, "PROXY")
            if width < 50:
                terminal.wait("← PROXY")
            terminal.resize(width, height)
            terminal.settle()
            faces = proxy_mode_faces(terminal, words)
            if width == 20:
                assert len({y for _, y, _ in faces}) > 1, "narrow fixture did not wrap its mode segments"
            geometry["%dx%d" % (width, height)] = dict(zip(MODES, faces))
            check_segmented_selection(terminal, proxy_mode_titles(terminal, words), "rule", profile)
            if width in (160, 40):
                preview.capture(terminal, output, "rule-%dx%d" % (width, height), args)
            for i, mode in enumerate(sequence):
                x, y, w = faces[MODES.index(mode)]
                keyboard = i == 1 and width in (160, 40)
                if keyboard:
                    titles = proxy_mode_titles(terminal, words)
                    terminal.key(b"\t")
                    terminal.wait_until(lambda: segment_focused(terminal, titles, mode, profile),
                                        f"Tab did not focus {mode}", read_first=False)
                    check_segmented_selection(terminal, proxy_mode_titles(terminal, words), "global", profile, focused=mode)
                    terminal.key(b"\r")
                else:
                    # Use the original left and right edges without locating
                    # the control again or dismissing a notification.
                    click_cell(terminal, x if i < 3 else x + w - 1, y)
                wait_mode(terminal, words, mode)
                terminal.settle()
                observed = proxy_mode_faces(terminal, words)
                assert observed == faces, "mode controls moved at %dx%d after %s: %r -> %r" % (
                    width, height, mode, faces, observed)
                check_segmented_selection(terminal, proxy_mode_titles(terminal, words), mode, profile, focused=mode if keyboard else "")
                if width in (160, 40, 20) and i in (0, 1):
                    preview.capture(terminal, output, "%s-%dx%d" % (mode, width, height), args)
        terminal.exit()
        calls = json.loads(report.read_text())
        assert calls["mode_writes"] == list(sequence) * len(sizes), calls
        assert calls["selections"] == calls["tests"] == 0, calls
        (output / "faces.json").write_text(json.dumps(geometry, indent=2) + "\n")
        print("PASS %s/%s: %d mode writes using mouse or keyboard, with stable targets and wrapped segments" %
              (language, profile, len(calls["mode_writes"])), flush=True)
    except Exception:
        preview.capture_failure(terminal, output, args)
        raise
    finally:
        terminal.cleanup()


def wait_probes(terminal, report, count):
    terminal.wait_until(lambda: Path(f"{report}.probe.{count}").exists(),
                        f"Only part of the expected {count} requests started", read_first=False)


def exercise_groups(preview, binary, output, args):
    output.mkdir(parents=True, exist_ok=True)
    language, profile = "zh-Hans", "truecolor"
    words = labels(language)
    report = output / "calls.json"
    terminal = fixture_terminal(preview, binary, report, language, profile, 200, 50,
                                extra_environment={"LAZYCLASH_PROXIES_PTY_SYNC_DELAY": "groups"})

    def finish_round(name, attempt):
        Path(f"{report}.{name}.{attempt}").touch()

    try:
        enter_proxies(terminal)
        resize_with_group(terminal, 120, 25, "PROXY", DISCLOSURE_COLLAPSED)
        first_y = group_header(terminal, "PROXY")[1]
        terminal.key(b"\r")
        wait_group_disclosure(terminal, "PROXY", DISCLOSURE_EXPANDED)
        _, open_y, icon_x, heading = group_header(terminal, "PROXY")
        assert open_y == first_y and heading.rstrip().endswith(DISCLOSURE_EXPANDED), "Enter moved the heading or did not expand it"
        terminal.key(b"o")
        terminal.settle()
        assert group_header(terminal, "PROXY")[3] == heading, "o changed the expanded heading or focus"
        terminal.key(b"\x1b")
        wait_group_disclosure(terminal, "PROXY", DISCLOSURE_COLLAPSED)
        _, closed_y, closed_icon_x, closed_heading = group_header(terminal, "PROXY")
        assert (closed_y, closed_icon_x) == (open_y, icon_x) and closed_heading.rstrip().endswith(DISCLOSURE_COLLAPSED), "Esc did not collapse the root group in place"
        terminal.key(b"o")
        wait_group_disclosure(terminal, "PROXY", DISCLOSURE_EXPANDED)
        assert group_header(terminal, "PROXY")[3].rstrip().endswith(DISCLOSURE_EXPANDED), "o did not open the root group"
        group_label = words["proxies.search_group"] % "PROXY"
        assert group_label not in terminal.screen.text(), "keyboard expansion displayed a duplicate group label"
        preview.capture(terminal, output, "expanded-in-place-120x25", args)

        wheel_body(terminal)
        _, sticky_y, sticky_icon_x, sticky_heading = group_header(terminal, "PROXY")
        assert (sticky_y, sticky_icon_x) == (open_y - 1, icon_x), "scrolling moved the pinned header"
        assert sticky_heading.endswith(heading[heading.index("PROXY"):]), "the pinned header lost group fields or actions"
        assert candidate_position(terminal, "DIRECT")[1] > sticky_y, "group members did not scroll below their header"
        assert group_label not in terminal.screen.text(), "the pinned header has a duplicate text label"
        preview.capture(terminal, output, "sticky-scrolled-120x25", args)
        cycle_group_sort(terminal, "PROXY", "default", "name")
        assert group_header(terminal, "PROXY")[1] == sticky_y, "cycling from the pinned sort button moved its heading"
        wheel_body(terminal, down=False)
        assert group_header(terminal, "PROXY")[1] == first_y, "scrolling back did not restore the heading"
        assert group_label not in terminal.screen.text(), "sticky group label remained when the heading returned"

        # Leave fewer rows than the remaining groups so the first grid can
        # scroll completely off screen even with compact directory spacing.
        terminal.resize(120, 12)
        terminal.settle()
        terminal.key(b"\x1b[F")
        terminal.settle()
        assert group_header(terminal, "EMPTY")[3].rstrip().endswith(DISCLOSURE_COLLAPSED), "fixture did not scroll to later groups"
        assert not candidate_order(terminal), "fixture still contains nodes from the first group"
        assert group_disclosure(terminal, "PROXY") != DISCLOSURE_EXPANDED, "pinned header remained after the last node"
        collapse_all(terminal, words)
        resize_with_group(terminal, 120, 25, "PROXY", DISCLOSURE_COLLAPSED, expected_row=first_y)

        resize_directory(terminal, 80, 24, 2)
        group_action(terminal, "PROXY", TEST_GROUP_ICON)
        terminal.wait("← PROXY")
        wait_until(terminal, lambda: group_progress(terminal, words, "PROXY", 7) and "HK 02" in candidate_order(terminal),
                   "starting the group test did not reveal its members and progress")
        assert proxy_header_positions(terminal, words)[3] < group_header(terminal, "PROXY")[1], "narrow group heading is missing from the member view"
        assert words["proxies.collapse_all"] not in terminal.screen.text(), "narrow member view has a collapse-all action"
        preview.capture(terminal, output, "test-opens-members-80x24", args)
        hover_cell(terminal, 0, 0)
        terminal.key(b"\x1b")
        wait_until(terminal, lambda: group_label not in terminal.screen.text() and
                   group_disclosure(terminal, "PROXY") == DISCLOSURE_COLLAPSED,
                   "leaving the member view kept its group label or expansion")
        finish_round("PROXY", 1)
        wait_group_finished(terminal, words, "PROXY")
        preview.capture(terminal, output, "test-complete-80x24", args)

        resize_directory(terminal, 40, 16, 2)
        open_group(terminal, "PROXY")
        terminal.wait("← PROXY")
        assert group_label not in terminal.screen.text() and words["proxies.directory"] not in terminal.screen.text()
        assert len(candidate_order(terminal)) == 4, "expected four full node cards at 40x16"
        _, title_y, arrow_x, title = group_header(terminal, "PROXY")
        assert "AUTO" not in title and title.rstrip().endswith("8"), "first row lost its group count"
        assert re.search(r"Selector\s+AUTO\b", "".join(terminal.screen.cells[title_y + 1])), "missing type or direct choice"
        wheel_body(terminal)
        _, pinned_y, pinned_arrow, pinned = group_header(terminal, "PROXY")
        assert (pinned_y, pinned_arrow, pinned) == (title_y, arrow_x, title), "compact heading moved on scroll"
        assert LOCATE_CURRENT_ICON not in terminal.screen.text(), "compact header pinned the actions"
        preview.capture(terminal, output, "member-scrolled-40x16", args)
        hover_cell(terminal, arrow_x, title_y)
        wait_tooltip(terminal, words["proxies.back"])
        click_cell(terminal, arrow_x, title_y)
        terminal.wait_absent("← PROXY")
        open_group(terminal, "PROXY")
        locate_position = group_action_position(terminal, "PROXY", LOCATE_CURRENT_ICON)
        group_action(terminal, "PROXY", TEST_GROUP_ICON)
        wait_until(terminal, lambda: group_progress(terminal, words, "PROXY", 7),
                   "narrow group did not show its measurement progress")
        assert group_action_position(terminal, "PROXY", LOCATE_CURRENT_ICON) == locate_position, (
            "narrow group measurement moved the locate action")
        preview.capture(terminal, output, "test-keeps-locate-position-40x16", args)
        finish_round("PROXY", 2)
        wait_group_finished(terminal, words, "PROXY")
        terminal.key(b"\x1b")
        terminal.wait_absent("← PROXY")

        resize_with_group(terminal, 200, 50, "AUTO", DISCLOSURE_COLLAPSED)
        open_group(terminal, "PROXY")
        _, auto_y, _, _ = group_header(terminal, "AUTO")
        open_group(terminal, "AUTO")
        assert group_header(terminal, "AUTO")[1] == auto_y, "opening a second group moved its heading"
        assert all(group_header(terminal, name)[3].rstrip().endswith(DISCLOSURE_EXPANDED) for name in ("PROXY", "AUTO")), "opening a second group collapsed the first"
        assert not any(words["proxies.search_group"] % name in terminal.screen.text() for name in ("PROXY", "AUTO")), "visible groups retained a sticky label"
        prefix, suffix = (words["proxies.range.expanded"] % (2, "@")).split("@")
        combined = re.compile(re.escape(prefix) + r"\d+–\d+ / 12" + re.escape(suffix))
        terminal.resize_until(120, 13, lambda: combined.search(terminal.screen.text()),
                              "combined range omits its two groups")
        assert combined.search(terminal.screen.text()), "combined range disappeared after resize"
        preview.capture(terminal, output, "two-group-member-range", args)
        resize_with_group(terminal, 200, 50, "AUTO", DISCLOSURE_EXPANDED)
        cycle_group_sort(terminal, "AUTO", "default", "name")
        terminal.key(b"\x1b[H")
        terminal.settle()
        cycle_group_sort(terminal, "PROXY", "name", "delay")
        assert group_has_action(terminal, "AUTO", SORT_GROUP_ICONS["name"]), "sorting PROXY changed the order of AUTO"
        hover_cell(terminal, *group_action_position(terminal, "AUTO", SORT_GROUP_ICONS["name"]))
        terminal.wait(words["proxies.sort.tooltip"] % words["proxies.sort.name"])
        preview.capture(terminal, output, "group-sort-name", args)
        hover_cell(terminal, 0, 0)
        preview.capture(terminal, output, "multiple-expanded-independent-sort", args)

        group_action(terminal, "PROXY", TEST_GROUP_ICON)
        wait_until(terminal, lambda: group_progress(terminal, words, "PROXY", 7), "PROXY test did not start")
        wait_probes(terminal, report, 21)  # AUTO must join the third seven-request PROXY round.
        group_action(terminal, "AUTO", TEST_GROUP_ICON)
        wait_until(terminal, lambda: group_progress(terminal, words, "AUTO", 4) and group_progress(terminal, words, "PROXY", 7),
                   "both test groups did not remain active")
        preview.capture(terminal, output, "cross-group-testing", args)
        group_action(terminal, "PROXY", words["proxies.cancel_test"])
        wait_until(terminal, lambda: not group_progress(terminal, words, "PROXY", 7)
                   and group_progress(terminal, words, "AUTO", 4),
                   "canceling PROXY also canceled AUTO")
        finish_round("PROXY", 3)
        wait_group_finished(terminal, words, "AUTO")
        wait_group_finished(terminal, words, "PROXY")
        terminal.settle()
        assert not re.search(r"(?<!\S)777(?!\S)", terminal.screen.text()), "old group test generation published a late result"

        collapse_all(terminal, words)
        heading_y = group_header(terminal, "PROXY")[1]
        group_action(terminal, "PROXY", TEST_GROUP_ICON)
        wait_until(terminal, lambda: group_progress(terminal, words, "PROXY", 7) and "US 01" in candidate_order(terminal),
                   "testing the folded group did not reveal its nodes and progress")
        _, test_y, _, test_heading = group_header(terminal, "PROXY")
        assert test_y == heading_y and test_heading.rstrip().endswith(DISCLOSURE_EXPANDED), "testing did not expand the group in place"
        preview.capture(terminal, output, "test-expands-in-place-200x50", args)
        collapse_all(terminal, words)
        assert all(group_header(terminal, name)[3].rstrip().endswith(DISCLOSURE_COLLAPSED) for name in ("PROXY", "AUTO")), "collapse all left a group open"
        finish_round("PROXY", 4)
        wait_group_finished(terminal, words, "PROXY")
        terminal.settle()
        assert not re.search(r"(?<!\S)777(?!\S)", terminal.screen.text()), "collapse all admitted an old generation's result"
        preview.capture(terminal, output, "all-collapsed-testing-complete", args)
        group_action(terminal, "AUTO", TEST_GROUP_ICON)
        wait_until(terminal, lambda: group_progress(terminal, words, "AUTO", 4), "collapsed group's test button did not start a round")
        x, y, _, heading = group_header(terminal, "AUTO")
        assert heading.rstrip().endswith(DISCLOSURE_EXPANDED), "starting the test left the group collapsed"
        click_cell(terminal, x, y)
        wait_until(terminal, lambda: group_disclosure(terminal, "AUTO") == DISCLOSURE_COLLAPSED and group_progress(terminal, words, "AUTO", 4),
                   "manually folding the group lost its running test")
        wait_probes(terminal, report, 32)  # The last four requests belong only to AUTO.
        group_action(terminal, "AUTO", words["proxies.cancel_test"])
        canceled = words["proxies.test.canceled"].split("%d", 1)[0]
        wait_until(terminal, lambda: group_has_action(terminal, "AUTO", canceled), "could not cancel from the collapsed header")
        assert group_header(terminal, "AUTO")[3].rstrip().endswith(DISCLOSURE_COLLAPSED), "canceling expanded the group"
        finish_round("AUTO", 1)
        terminal.exit()
        calls = json.loads(report.read_text())
        assert calls["selections"] == 0 and calls["modes"] == 0, calls
        # Four 7-target rounds plus the final 4-target AUTO round. The
        # overlapping AUTO run joins four of PROXY's existing requests.
        assert calls["tests"] == 32 and calls["max_tests"] == 7, calls
        assert calls["selected"]["PROXY"] == "AUTO", calls
        (output / "pty.raw").write_bytes(terminal.raw)
        print("PASS independent multi-group fixture: interactive pinned header, narrow group context, sort, cross-group cancellation/stale isolation, collapse-all preserves testing; " + json.dumps(calls, ensure_ascii=False), flush=True)
    except Exception:
        preview.capture_failure(terminal, output, args)
        raise
    finally:
        terminal.cleanup()


def exercise_node_delay(preview, binary, output, args):
    output.mkdir(parents=True, exist_ok=True)
    language, profile = "zh-Hans", "truecolor"
    words = labels(language)
    report = output / "calls.json"
    terminal = fixture_terminal(preview, binary, report, language, profile,
        extra_environment={"LAZYCLASH_PROXIES_PTY_RETEST": "1", "LAZYCLASH_PROXIES_PTY_SYNC_DELAY": "nodes"})

    def finish_probe(request):
        Path(f"{report}.node.{request}").touch()

    try:
        enter_proxies(terminal)
        open_group(terminal, "PROXY")
        terminal.wait("Hysteria2")
        terminal.settle()
        untested = " " * CARD_ICON_WIDTH
        failed = words["proxies.test_failed"]
        values = {"AUTO": untested, "HK 01": "42", "HK 02": "36", "JP 01": "81",
                  "SG 01": untested, "US 01": untested, "DIRECT": untested, "REJECT": "—"}
        for name, label in values.items():
            delay_position(terminal, name, label)
        idle = terminal_color(preview, profile, "a9afbc", 249)
        hovered = terminal_color(preview, profile, "85b3e0", 110)
        bolt_x, bolt_y = group_action_position(terminal, "PROXY", TEST_GROUP_ICON)
        assert terminal.screen.styles[bolt_y][bolt_x][0] == idle, "idle group test icon does not match the summary color"
        preview.capture(terminal, output, "edge-aligned-initial-values-statuses", args)

        x, y, end = delay_position(terminal, "AUTO", untested)
        hover_cell(terminal, *candidate_position(terminal, "AUTO"))
        wait_delay(terminal, "AUTO", TEST_GROUP_ICON)
        assert_delay_color(terminal, "AUTO", TEST_GROUP_ICON, idle)
        assert delay_position(terminal, "AUTO", TEST_GROUP_ICON)[:2] == (x, y)
        delay_position(terminal, "SG 01", untested)
        preview.capture(terminal, output, "node-card-hover-160x45", args)
        arrow_x = end - 1
        assert terminal.screen.cells[y + 1][arrow_x] == ENTER_PROXY_GROUP, "reference arrow and node bolt end in different columns"
        name_x, _ = candidate_position(terminal, "AUTO")
        arrow_y = y + 1
        for point in ((name_x, arrow_y), (arrow_x, arrow_y), (x, y)):
            hover_cell(terminal, *point)
            assert_delay_color(terminal, "AUTO", TEST_GROUP_ICON, hovered if point == (x, y) else idle)
            arrow_color = hovered if point == (arrow_x, arrow_y) else idle
            assert terminal.screen.styles[arrow_y][arrow_x][0] == arrow_color, "card hover did not update the reference arrow"
        hover_cell(terminal, 0, 0)
        wait_delay(terminal, "AUTO", untested)
        assert terminal.screen.styles[arrow_y][arrow_x][0] == terminal_color(preview, profile, "737f8c", 244), (
            "leaving a selected card did not restore its idle arrow")
        terminal.key(b"\x1b[H\x1b[B")
        wait_candidate_focus(terminal, "AUTO", "keyboard did not focus the reference")
        marker = terminal_color(preview, profile, "f9ae58", 215)
        assert terminal.screen.cells[y][name_x - 1] == "›" and terminal.screen.styles[y][name_x - 1][0] == marker, (
            "the keyboard marker did not stay orange")
        focused = terminal.screen.styles[y][name_x][0]
        assert focused != idle, "focused card name must contrast with idle icons"
        for point, bolt_color, arrow_color, capture in (
            ((0, 0), idle, focused, "node-icons-keyboard-focus"),
            ((x, y), hovered, focused, "node-lightning-hover"),
            ((arrow_x, arrow_y), idle, hovered, "node-arrow-hover"),
            ((x - 1, y), hovered, focused, None),
            ((x - 1, arrow_y), idle, hovered, None),
            ((x + 3, y - 1), hovered, focused, None),
            ((x + 3, arrow_y + 1), idle, hovered, None),
        ):
            hover_cell(terminal, *point, ready=lambda: (
                terminal.screen.styles[y][x][0] == bolt_color and
                terminal.screen.styles[arrow_y][arrow_x][0] == arrow_color))
            assert_delay_color(terminal, "AUTO", TEST_GROUP_ICON, bolt_color)
            assert terminal.screen.styles[arrow_y][arrow_x][0] == arrow_color, "reference arrow has the wrong color under hover"
            for row in (y, arrow_y):
                card = terminal.screen.styles[row][name_x][1]
                for column in range(end - 3, end + 2):
                    assert terminal.screen.styles[row][column][1] == card, "node icon changed the card background"
            if capture:
                preview.capture(terminal, output, capture, args)
        hover_cell(terminal, 0, 0)

        # Cells just left of the five-column actions still select the card.
        click_cell(terminal, x - 2, y)
        terminal.settle()
        delay_position(terminal, "AUTO", TEST_GROUP_ICON)
        click_cell(terminal, x - 2, y + 1)
        terminal.settle()
        assert group_header(terminal, "AUTO")[3].rstrip().endswith(DISCLOSURE_COLLAPSED), "click beside the arrow entered its group"

        hover_cell(terminal, 0, 0)
        wait_delay(terminal, "AUTO", untested)

        # The group header advertises group testing. The member shortcut uses
        # keyboard focus, even though the core still selects AUTO.
        focus_first_group(terminal)
        footer = terminal.screen.text().splitlines()[-1]
        assert words["navigation.proxies.testKey"] in footer, "group footer omitted the group test shortcut"
        assert words["navigation.proxies.testNodeKey"] not in footer, "group footer advertised the node test shortcut"
        terminal.key(b"t")
        terminal.key(b"\x1b[B\x1b[C")  # AUTO, then HK 01.
        wait_candidate_focus(terminal, "HK 01", "keyboard did not focus the node to test")
        footer = terminal.screen.text().splitlines()[-1]
        assert words["navigation.proxies.testNodeKey"] in footer, "node footer omitted the node test shortcut"
        assert words["navigation.proxies.testKey"] in footer, "node footer omitted the group test shortcut"
        preview.capture(terminal, output, "node-test-shortcuts-160x45", args)

        # Keyboard and mouse share the same independent, repeatable action.
        for request, expected in enumerate(("45", "46"), start=1):
            if expected == "45":
                terminal.key(b"t")
            else:
                click_delay(terminal, "HK 01", values["HK 01"])
            first_frame = wait_delay_spinner(terminal, "HK 01")
            spinner_label = delay_spinner_label(terminal, "HK 01", first_frame)
            assert spinner_label.endswith(" " + values["HK 01"]), "retest hid the last valid sample"
            _, _, spinner_right = delay_position(terminal, "HK 01", spinner_label)
            if expected == "45":
                frame = wait_delay_spinner(terminal, "HK 01", previous=first_frame)
                assert_delay_color(terminal, "HK 01", frame, terminal_color(preview, profile, "b8cfec", 153))
                delay_position(terminal, "AUTO", untested)
                preview.capture(terminal, output, "individual-test-spinner", args)
            finish_probe(request)
            wait_delay(terminal, "HK 01", expected)
            start, row, right = delay_position(terminal, "HK 01", expected)
            assert right == spinner_right, "completed latency moved the last digit"
            name_x, _ = candidate_position(terminal, "HK 01")
            assert not "".join(terminal.screen.cells[row][name_x+len("HK 01"):start]).strip(), "unexpected latency history on the card"
            values["HK 01"] = expected
            hover_cell(terminal, start, row)
            wait_tooltip(terminal, words["tooltip.latencyHistory"])
            wait_tooltip(terminal, "42  45" if expected == "45" else "42  45  46")
            delay_position(terminal, "HK 01", expected)
            if expected == "46":
                preview.capture(terminal, output, "node-delay-history", args)
        hover_cell(terminal, *candidate_position(terminal, "US 01"))
        click_delay(terminal, "US 01", TEST_GROUP_ICON)
        wait_delay_spinner(terminal, "US 01")
        finish_probe(3)
        wait_delay(terminal, "US 01", "211")
        values["US 01"] = "211"

        # A reference's delay retries failures without browsing or selecting it.
        hover_cell(terminal, *candidate_position(terminal, "AUTO"))
        values["AUTO"] = TEST_GROUP_ICON
        for attempt in range(2):
            if attempt == 0:
                click_cell(terminal, x + 3, y - 1)
            else:
                click_delay(terminal, "AUTO", values["AUTO"])
            frame = wait_delay_spinner(terminal, "AUTO")
            spinner_x, row, _ = delay_position(terminal, "AUTO", frame)
            assert_delay_color(terminal, "AUTO", frame, terminal_color(preview, profile, "b8cfec", 153))
            assert spinner_x == arrow_x and terminal.screen.cells[row + 1][arrow_x] == ENTER_PROXY_GROUP, (
                "reference arrow and spinner start in different columns")
            finish_probe(4 + attempt)
            wait_delay(terminal, "AUTO", failed)
            values["AUTO"] = failed
        hover_cell(terminal, *candidate_position(terminal, "DIRECT"))
        click_delay(terminal, "DIRECT", TEST_GROUP_ICON)
        wait_delay_spinner(terminal, "DIRECT")
        finish_probe(6)
        wait_delay(terminal, "DIRECT", "23")
        values["DIRECT"] = "23"
        click_delay(terminal, "REJECT", values["REJECT"])
        terminal.settle()
        assert chosen(terminal, "AUTO"), "delay click changed the selected proxy"
        assert group_header(terminal, "AUTO")[3].rstrip().endswith(DISCLOSURE_COLLAPSED), "reference delay click entered its group"
        assert group_header(terminal, "PROXY")[3].rstrip().endswith(DISCLOSURE_EXPANDED), "delay click left its parent group"
        for name, label in values.items():
            delay_position(terminal, name, label)
        preview.capture(terminal, output, "edge-aligned-retested-values-failed-reference", args)

        # Individually started tests share the same animation. Successful
        # samples remain visible while the same targets are tested again.
        for name in ("HK 01", "HK 02", "JP 01", "US 01", "AUTO", "DIRECT"):
            x, y, right = delay_position(terminal, name, values[name])
            click_cell(terminal, (x + right) // 2, y)
        hover_cell(terminal, 0, 0)
        frame = wait_delay_spinner(terminal, "DIRECT", shared_with=("AUTO", "HK 01"))
        assert_delay_color(terminal, "HK 01", frame, terminal_color(preview, profile, "b8cfec", 153))
        assert_delay_color(terminal, "AUTO", frame, terminal_color(preview, profile, "b8cfec", 153))
        assert_delay_color(terminal, "DIRECT", frame, terminal_color(preview, profile, "b8cfec", 153))
        preview.capture(terminal, output, "individual-tests-running", args)
        wait_probes(terminal, report, 12)
        for request in range(7, 13):
            finish_probe(request)
        for name, expected in (("HK 01", "47"), ("HK 02", "38"), ("JP 01", "79"),
                               ("US 01", "212"), ("DIRECT", "24"), ("AUTO", failed)):
            wait_delay(terminal, name, expected)
        assert_delay_color(terminal, "AUTO", failed, terminal_color(preview, profile, "f8b5b8", 224))
        terminal.exit()
        calls = json.loads(report.read_text())
        assert calls["requests"] == {"PROXY/HK 01": 3, "PROXY/HK 02": 1, "PROXY/JP 01": 1, "PROXY/US 01": 2, "PROXY/AUTO": 3, "PROXY/DIRECT": 2}, calls
        assert calls["tests"] == 12 and calls["canceled"] == 0 and calls["max_tests"] == 6, calls
        assert calls["selections"] == 0 and calls["modes"] == 0 and calls["selected"]["PROXY"] == "AUTO", calls
        (output / "pty.raw").write_bytes(terminal.raw)
        print("PASS independent node-delay fixture: edge-aligned values/statuses, lightning and animated spinner, repeat test, failed actions, reference isolation, testable DIRECT and inert REJECT; " + json.dumps(calls, ensure_ascii=False), flush=True)
    except Exception:
        preview.capture_failure(terminal, output, args)
        raise
    finally:
        terminal.cleanup()


def exercise_node_graphemes(preview, binary, output, args):
    output.mkdir(parents=True, exist_ok=True)
    report = output / "calls.json"
    glyphs = ("🇭🇰", "👩‍💻", "👍🏽", "✈️")
    name = "HK " + " ".join(glyphs) + " 节点"
    terminal = fixture_terminal(preview, binary, report, "zh-Hans", "truecolor",
        extra_environment={"LAZYCLASH_PROXIES_PTY_LONG_NODE": name, "LAZYCLASH_PROXIES_PTY_RETEST": "1"})
    try:
        enter_proxies(terminal)
        open_group(terminal, "PROXY")
        # This screen measures individual codepoints, so the modifiers and
        # ZWJ sequence overshoot while the airplane undershoots. Replay with
        # uniformly narrow and wide glyphs to cover cluster-aware terminals.
        prefix = "HK 🇭🇰"
        left, y, right = card_bounds(terminal, prefix)
        hover_cell(terminal, left + CARD_INSET, y)
        wait_delay(terminal, prefix, TEST_GROUP_ICON)
        bolt, _, _ = delay_position(terminal, prefix, TEST_GROUP_ICON)
        x = left + CARD_INSET + len("HK ") + 3 * len(glyphs)
        assert terminal.screen.cells[y][x] == "节", "emoji shifted the node's suffix"
        assert all(glyph.encode() in terminal.raw for glyph in glyphs)
        for replacement in ("!", "界"):
            raw = bytes(terminal.raw)
            for glyph in glyphs:
                raw = raw.replace(glyph.encode(), replacement.encode())
            replay = preview.StyledScreen(terminal.screen.columns, terminal.screen.rows)
            replay.feed(raw)
            assert replay.cells[y][x:] == terminal.screen.cells[y][x:], "emoji shifted the delay"
            assert replay.styles[y] == terminal.screen.styles[y], "emoji shifted the card background"
        assert bolt == right - CARD_INSET - CARD_ICON_WIDTH
        click_cell(terminal, bolt, y)
        wait_delay(terminal, prefix, labels("zh-Hans")["proxies.test_failed"])
        terminal.exit()
        calls = json.loads(report.read_text())
        assert calls["requests"] == {"PROXY/" + name: 1} and calls["selections"] == 0, calls
        (output / "pty.raw").write_bytes(terminal.raw)
        print("PASS mixed emoji node: stable suffix, background and clickable delay at 160x45", flush=True)
    except Exception:
        preview.capture_failure(terminal, output, args)
        raise
    finally:
        terminal.cleanup()


def exercise_node_name_tooltip(preview, binary, output, args, *, wrapped=False):
    output.mkdir(parents=True, exist_ok=True)
    lines = ("香港电讯 全天候优选线路 Alpha 01",)
    if wrapped:
        lines += ("WrappedLineB" * 4, "WrappedLineC" * 4)
    name = " ".join(lines)
    report = output / "calls.json"
    terminal = fixture_terminal(preview, binary, report, "zh-Hans", "truecolor",
        extra_environment={"LAZYCLASH_PROXIES_PTY_LONG_NODE": name})
    try:
        enter_proxies(terminal)
        open_group(terminal, "PROXY")

        sizes = ((160, 45, 1),) if wrapped else ((160, 45, -1), (80, 24, -1), (80, 18, -1))
        for width, height, offset in sizes:
            if (terminal.screen.columns, terminal.screen.rows) != (width, height):
                terminal.resize_until(width, height,
                                      lambda: group_disclosure(terminal, "PROXY") == GROUP_BACK,
                                      "narrow group heading did not reflow")
            if height == 18:
                # Five spaced rows no longer fit below the heading.
                terminal.key(b"\x1b[F")
                terminal.wait("›香港电讯")
                terminal.settle()
            x, y = candidate_position(terminal, "香港电讯")
            assert "…" in "".join(terminal.screen.cells[y][x:]), "long node name was not truncated"
            assert lines[-1] not in terminal.screen.text(), "full node name was exposed before hover"
            previous_row = terminal.screen.cells[y - 1].copy()
            hover_cell(terminal, x, y)
            terminal.wait(lines[-1])
            for i, line in enumerate(lines):
                assert "".join(terminal.screen.cells[y + offset + i][x:]).startswith(line), (
                    f"tooltip at {width}x{height} must align with the card name at row offset {offset}")
            if offset > 0:
                assert terminal.screen.cells[y - 1] == previous_row, "tooltip covered the previous card row"
            assert "".join(terminal.screen.cells[y][x:]).startswith("香港电讯"), "tooltip covered the card name"
            preview.capture(terminal, output, f"truncated-node-name-tooltip-{width}x{height}", args)
            hover_cell(terminal, 0, 0)
            terminal.wait_absent(lines[-1])

        if not wrapped:
            terminal.resize_until(240, 40, lambda: terminal.screen.find_text(name) is not None,
                                  "full node name did not appear in the wider card")
            hover_cell(terminal, *candidate_position(terminal, name))
            # Allow the 500 ms hover delay and a terminal repaint.
            deadline = time.monotonic() + 0.7
            while time.monotonic() < deadline:
                terminal.read(0.05)
            assert terminal.screen.text().count(name) == 1, "hover duplicated a node name that already fit"
            preview.capture(terminal, output, "complete-node-name-240x40", args)

        terminal.exit()
        calls = json.loads(report.read_text())
        assert calls["selections"] == calls["modes"] == calls["tests"] == 0, calls
        (output / "pty.raw").write_bytes(terminal.raw)
        if wrapped:
            print("PASS three-line tooltip opens below the name at 160x45", flush=True)
        else:
            print("PASS tooltip above the name at 160x45, 80x24 and scrolled 80x18; full name at 240x40", flush=True)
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
    sys.dont_write_bytecode = True
    import pty_driver as preview
    preview.capture_arguments(parser)
    test_artifacts.run_pty(parser, run_suite, preview)


def run_suite(args, parser, preview):
    preview.configure_fonts(parser, args)
    for language in args.lang or ("en", "zh-Hans"):
        for profile in args.profile or ("truecolor", "256", "no-color"):
            output = args.output.resolve() / language / profile
            exercise_locate_current(preview, args.binary, output / "locate-current", language, profile, args)
            exercise(preview, args.binary, output, language, profile, args)
            exercise_mode_positions(preview, args.binary, output / "mode-switches", language, profile, args)
    exercise_groups(preview, args.binary, args.output.resolve() / "multi-group", args)
    exercise_node_delay(preview, args.binary, args.output.resolve() / "node-delay", args)
    exercise_node_graphemes(preview, args.binary, args.output.resolve() / "node-graphemes", args)
    tooltip_output = args.output.resolve() / "node-name-tooltip"
    exercise_node_name_tooltip(preview, args.binary, tooltip_output, args)
    exercise_node_name_tooltip(preview, args.binary, tooltip_output / "wrapped", args, wrapped=True)


if __name__ == "__main__":
    main()

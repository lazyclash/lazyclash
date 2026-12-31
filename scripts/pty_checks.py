"""Shared locale loading and terminal color-protocol checks for PTY suites."""
import json
from pathlib import Path
import re


LOCALES = Path(__file__).resolve().parents[1] / "internal" / "i18n" / "locales"
SGR = re.compile(rb"\x1b\[([0-9;:]*)m")
RGB = re.compile(rb"\x1b\[[0-9;:]*[34]8[;:]2[;:]")
INDEXED = re.compile(rb"\x1b\[[0-9;:]*[34]8[;:]5[;:]")
OSC_SET = re.compile(rb"\x1b\](?:10|11);(?!\?)")
CAPSULE_EDGES = str.maketrans("\ue0b6\ue0b4", "[]")


def button_text(row):
    """Match rounded and plain button labels without moving the cell coordinates."""
    return row.translate(CAPSULE_EDGES)


def load_labels(language):
    labels = {}
    for path in LOCALES.glob(language + ".*.json"):
        labels.update(json.loads(path.read_text()))
    return labels


def segmented_faces(titles, counts=None, *, screen=None):
    """Locate each segment's first cell, including its marker and title padding."""
    # Trailing spaces reserve room for growing counts without shifting the face.
    counts = {mode: str(value) for mode, value in (counts or {}).items()}
    reserve = {mode: 1 + max(2, len(count)) for mode, count in counts.items()}
    visible = {mode: 1 + len(count.rstrip()) for mode, count in counts.items()}
    widest = max(width + reserve.get(mode, 0) for mode, (_, _, width) in titles.items())
    compact = {
        mode: (x - 1 - (widest - width - visible.get(mode, 0)) // 2, y)
        for mode, (x, y, width) in titles.items()
    }
    # Measure the equal padding from adjacent label centers. When every
    # item wraps onto its own line only the normal one-cell pad is possible.
    positions = list(compact.values())
    for (x, y), (nx, ny) in zip(positions, positions[1:]):
        if y == ny:
            extra = nx - x - widest - 2
            assert extra in (0, 2, 4, 6), "unexpected segment spacing"
            pad = extra // 2
            break
    else:
        pad = int(screen is not None and any(
            x > 0 and screen.cells[y][x - 1] in ("\ue0b6", "*", "+", "›") for x, y in positions))
    return {mode: (x - pad, y, widest + 2 + 2 * pad) for mode, (x, y) in compact.items()}


def segment_focused(terminal, titles, segment, profile, counts=None):
    x, y, width = titles[segment]
    if profile == "no-color":
        left, _, _ = segmented_faces(titles, counts, screen=terminal.screen)[segment]
        return terminal.screen.cells[y][left] in ("›", "+")
    return all(style[3] == 1 for style in terminal.screen.styles[y][x:x + width])


def check_segment_rim(screen, positions, profile):
    """The two thin rows fade at the ends of the group, never between segments."""
    left, y, _ = positions[0]
    last, last_y, width = positions[-1]
    if y != last_y or not 0 < y < len(screen.cells) - 1:
        return None
    start, end = left + 1, last + width - 1
    if "▁" not in screen.cells[y - 1][start:end] and "▔" not in screen.cells[y + 1][start:end]:
        return None
    track, surface = screen.styles[y][left][:2]
    colors = [style[0] for style in screen.styles[y - 1][start:end]]
    for row, glyph in ((y - 1, "▁"), (y + 1, "▔")):
        assert screen.cells[row][start:end] == [glyph] * len(colors), "incomplete track rim"
        for col, color in enumerate(colors, start):
            assert screen.styles[row][col][:2] == (color, surface), "uneven track color"
    assert colors == colors[::-1], "asymmetric track rim"
    n = min(3, (len(colors) - 1) // 2)
    assert all(c == track for c in colors[n:len(colors) - n]), "interrupted track rim"
    if profile == "truecolor" and surface != track:
        assert len(set(colors[:n] + [surface, track])) == n + 2, "abrupt track corner"
    return track


def check_segmented_selection(terminal, titles, selected, profile, counts=None, *, focused=None):
    """Check selection and keyboard focus independently, including wrapped rows."""
    segments = segmented_faces(titles, counts, screen=terminal.screen)
    backgrounds = {}
    positions = list(segments.values())
    for (x, y, width), (next_x, next_y, _) in zip(positions, positions[1:]):
        if y == next_y:
            assert x + width == next_x, "adjacent segments must touch without a divider"
    track = None if profile == "no-color" else check_segment_rim(terminal.screen, positions, profile)
    for segment, (x, y, width) in titles.items():
        left, _, face_width = segments[segment]
        has_focus = segment_focused(terminal, titles, segment, profile, counts)
        if focused is not None:
            assert has_focus == (segment == focused), (segment, "wrong segment focus", focused)
        if profile == "no-color":
            marker = terminal.screen.cells[y][left]
            assert (marker in ("*", "+")) == (segment == selected), (segment, marker)
            continue
        styles = terminal.screen.styles[y]
        background = styles[x][1]
        right = left + face_width - 1
        cells = terminal.screen.cells[y]
        if track is not None:
            first, last = left == positions[0][0], left == positions[-1][0]
            for col, outer in ((left, first), (right, last)):
                assert styles[col][0 if outer else 1] == track, "inner capsule touches the parent"
            if segment == selected or cells[left + 1] == "\ue0b6":
                left, right = left + 1, right - 1
                assert styles[left][1] == styles[right][1] == track, "inner caps must sit on the track"
        if segment == selected:
            assert (cells[left], cells[right]) == ("\ue0b6", "\ue0b4"), "selected capsule lost an end cap"
        for col in range(left, right + 1):
            glyph = cells[col]
            assert glyph != "›", "capsule focus replaced a rail cell"
            assert styles[col][3] == int(has_focus and x <= col < x + width), "focus must underline only the title"
            # Powerline end caps draw the segment fill in the foreground.
            cap = (col == left and glyph == "\ue0b6") or (col == right and glyph == "\ue0b4")
            assert styles[col][0 if cap else 1] == background, (segment, col, "incomplete segment fill")
        assert all(bool(style[2]) == (segment == selected)
                   for style in styles[x:x + width]), "wrong segment label emphasis"
        backgrounds[segment] = background
    if backgrounds:
        chosen = backgrounds.pop(selected)
        assert all(other != chosen for other in backgrounds.values()), "selected segment has no distinct fill"


def check_color_profile(raw, profile, *, require_rgb=False, require_indexed=False, check_palette=True, allow_combined_resets=False):
    if check_palette:
        assert not OSC_SET.search(raw), "application changed the terminal palette"
    if profile in ("256", "ansi256"):
        assert not RGB.search(raw), "ANSI256 emitted RGB styling"
    if profile == "no-color":
        values = SGR.findall(raw)
        if allow_combined_resets:
            values = [part for value in values for part in value.split(b";")]
        styled = [value for value in values if value not in (b"", b"0")]
        assert not styled, "NO_COLOR emitted styling: " + repr(styled[:4])
    if require_rgb:
        assert RGB.search(raw), "True Color profile emitted no RGB styling"
    if require_indexed:
        assert INDEXED.search(raw), "ANSI256 emitted no indexed styling"


def palette(index):
    base = ["#000000", "#800000", "#008000", "#808000", "#000080", "#800080", "#008080", "#c0c0c0",
            "#808080", "#ff0000", "#00ff00", "#ffff00", "#0000ff", "#ff00ff", "#00ffff", "#ffffff"]
    if index < 16:
        return base[index]
    if index >= 232:
        return (8 + (index - 232) * 10,) * 3
    index -= 16
    cube = [0, 95, 135, 175, 215, 255]
    return cube[index // 36], cube[index // 6 % 6], cube[index % 6]

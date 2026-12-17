"""Render guide screenshots from the TUI's isolated in-memory fixtures."""
import argparse
import json
from pathlib import Path
import runpy
import subprocess
import sys
import tempfile

ROOT = Path(__file__).resolve().parents[2]
SCRIPTS = ROOT / "scripts"
OUTPUT = ROOT / "website/src/assets/guides"
sys.path.insert(0, str(SCRIPTS))
import pty_driver as pty


def build(work, lang):
    binary = work / (lang + ".test")
    command = ["./scripts/project-go", "test", "-c", "-o", binary]
    if lang == "en":
        # Translate example data before rendering. Don't edit the fixture or its assertions.
        source = ROOT / "internal/tui/overview_pty_test.go"
        fixture = work / source.name
        fixture.write_text(source.read_text().replace("日常订阅 · 工作与生活.yaml", "Everyday.yaml")
                           .replace("新加坡 02", "Singapore 02").replace("香港 01 · 日常线路", "Hong Kong 01"))
        overlay = work / "overlay.json"
        overlay.write_text(json.dumps({"Replace": {str(source): str(fixture)}}))
        command.append("-overlay=" + str(overlay))
    subprocess.run([*command, "./internal/tui"], check=True, cwd=ROOT)
    return binary


def capture(work, binary, lang, name, args):
    module = runpy.run_path(str(SCRIPTS / (name + "-pty.py")))
    extra = ["desktop"] if name == "overview" else []
    term = module["fixture_terminal"](pty, binary, work / (name + ".json"), lang, "truecolor", *extra)

    def save(page):
        term.settle()
        pty.png(term.screen, OUTPUT / f"{page}-{lang}.png", args.font, args.cjk_font, args.font_size)

    try:
        term.wait({"overview": "subscription.example", "connections": "Connections preview",
                   "proxies": "PTY example"}[name])
        term.resize(110, {"overview": 21, "connections": 30, "proxies": 21}[name])
        term.settle()
        if name == "overview":
            term.key(b"\x1b[B")
            term.key(b"\x1b[B")
            save("proxy")
            term.key(b"3")
            term.resize(110, 15)
            term.wait("travel")
            save("subscriptions")
        elif name == "connections":
            term.key(b"c")
            term.wait("api.github.com")
            module["search"](term, "github")
            term.settle()
            term.click_text("api.github.com")
            term.wait("RuleSet(github)")
            save("troubleshoot")
        else:
            term.key(b"2")
            term.wait("PROXY")
            term.settle()
            module["open_group"](term, "PROXY")
            term.wait("Shadowsocks")
            term.key(b"T")
            term.wait("211ms")
            term.wait("23ms")
            term.key(b"\x1b[C")
            term.key(b"\x1b[C")
            save("shortcuts")
    finally:
        term.cleanup()


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    pty.capture_arguments(parser)
    parser.set_defaults(png=True, font_size=20)
    options = parser.parse_args()
    pty.configure_fonts(parser, options)
    OUTPUT.mkdir(exist_ok=True)
    with tempfile.TemporaryDirectory() as folder:
        work = Path(folder)
        for language in ("zh-Hans", "en"):
            binary = build(work, language)
            for fixture in ("overview", "connections", "proxies"):
                capture(work, binary, language, fixture, options)

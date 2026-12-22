package tui

import (
	"context"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"

	"github.com/nelvko/lazyclash/internal/prefs"
)

func sunsetModel(height int) Model {
	m := ready(&fakeBackend{snapshot: settingsTestSnapshot()})
	m.page, m.noColor, m.colorProfile = "settings", false, colorprofile.TrueColor
	m.applyThemePreference(prefs.ThemeGTAVI)
	m, _ = update(m, tea.WindowSizeMsg{Width: 177, Height: height})
	return m
}

func TestGTAVISunsetMotion(t *testing.T) {
	for _, height := range []int{40, 41, 42, 43} {
		m := sunsetModel(height)
		focus, scroll, hits := m.focus, m.scroll, slices.Clone(m.targets)
		start := strings.Split(m.screen, "\n")
		s := m.sidebar.sunset
		star := false
		waves := make(map[int]bool)
		for range sunsetPeriod {
			tick := m.sidebar.sunset.pending
			if tick == nil || m.syncSunset() != nil {
				t.Fatal("expected exactly one pending tick")
			}
			last := m.screen
			m, _ = update(m, tick)
			if m.screen == last {
				t.Fatalf("height %d: woke up for an invisible change at phase %d", height, tick.phase)
			}
			for y, row := range strings.Split(m.screen, "\n") {
				if row == start[y] {
					continue
				}
				i := y - s.top
				switch {
				case i < 0 || i >= s.height:
					t.Fatalf("changed dashboard row %d outside sunset", y)
				case s.first+i < 2:
					star = true
				case s.first+i >= firstRipple:
					waves[s.first+i] = true
				default:
					t.Fatalf("moved the palm or sunset at row %d", y)
				}
				tail, ok := strings.CutPrefix(start[y], s.lines(s.phase)[i])
				if !ok || row != s.lines(tick.phase)[i]+tail {
					t.Fatalf("overwrote adjacent page content at row %d", y)
				}
			}
		}
		if !star || len(waves) != s.first+s.height-firstRipple || focus != m.focus || scroll != m.scroll || !slices.Equal(hits, m.targets) {
			t.Fatalf("height %d: missing motion or moved controls", height)
		}
	}
}

func TestGTAVISunsetLifecycle(t *testing.T) {
	m := sunsetModel(43)
	first := m.sidebar.sunset.pending
	check := func(want bool) {
		t.Helper()
		if (m.sidebar.sunset.pending != nil) != want {
			t.Fatalf("pending timer = %t, want %t", !want, want)
		}
	}
	check(true)
	m, _ = update(m, tea.BlurMsg{})
	check(false)
	m, _ = update(m, tea.FocusMsg{})
	check(true)
	resumed := m.sidebar.sunset
	m, _ = update(m, first)
	if m.sidebar.sunset != resumed {
		t.Fatal("stale tick advanced a resumed animation")
	}
	m, _ = clickTarget(t, m, "logo")
	check(false)
	m, _ = update(m, key("q"))
	check(true)
	m, _ = update(m, tea.WindowSizeMsg{Width: 114, Height: 43})
	check(false)
	m, _ = update(m, tea.WindowSizeMsg{Width: 177, Height: 38})
	check(false)
	m, _ = update(m, tea.WindowSizeMsg{Width: 177, Height: 40})
	check(true)
	m, _ = update(m, tea.ColorProfileMsg{Profile: colorprofile.ANSI})
	check(false)
	m, _ = update(m, tea.ColorProfileMsg{Profile: colorprofile.ANSI256})
	check(true)
	m.applyThemePreference(prefs.ThemeDark)
	m, _ = update(m, tea.WindowSizeMsg{Width: 177, Height: 43})
	check(false)
}

func TestGTAVISunsetLeavesOverlayAndCancelledFrameAlone(t *testing.T) {
	m := sunsetModel(43)
	s := m.sidebar.sunset
	rows := strings.Split(m.screen, "\n")
	y := s.top + s.height - 1
	rows[y] = "tooltip" + rows[y]
	m.screen = strings.Join(rows, "\n")
	m, _ = update(m, s.pending)
	if strings.Split(m.screen, "\n")[y] != rows[y] {
		t.Fatal("ripple painted over tooltip")
	}
	ctx, cancel := context.WithCancel(m.ctx)
	m.ctx = ctx
	cancel()
	before := m.screen
	m, cmd := update(m, m.sidebar.sunset.pending)
	if cmd != nil || m.screen != before || m.sidebar.sunset.pending != nil {
		t.Fatal("cancelled model kept animating")
	}
}

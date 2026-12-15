package tui

import (
	"strings"
	"testing"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/profile"
	"github.com/nelvko/lazyclash/internal/tui/components"
	"github.com/nelvko/lazyclash/internal/tui/internal/profileview"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

func TestProgressByUsageAndDownloadCapability(t *testing.T) {
	m := Model{colorProfile: colorprofile.TrueColor, switchGlyphs: switchGlyphs{left: true, right: true}}
	for _, tc := range []struct {
		used  uint64
		color string
	}{{25, theme.Success}, {80, theme.Warning}, {95, theme.Error}, {101, theme.Error}} {
		info := app.ProfileInfo{Quota: &profile.Quota{UsedBytes: tc.used, TotalBytes: 100}}
		usage := profileview.Details(info, time.Now(), i18n.New("en"), 24, profileview.DetailOptions{
			Surface: theme.Panel,
		})[2]
		color, _, _ := strings.Cut(lipgloss.NewStyle().Foreground(lipgloss.Color(tc.color)).Render("━"), "━")
		if !strings.Contains(usage, color+"━") || ansi.StringWidth(usage) != 24 || strings.ContainsAny(usage, "%\ue0b4\ue0b6") {
			t.Fatalf("unexpected usage track at %d%%: %q", tc.used, usage)
		}
	}
	bar := func() components.Progress { return m.downloadBar(24, theme.Panel, components.ProgressStrip) }
	if bar().Style != components.ProgressRounded {
		t.Fatal("capable terminal did not select the rounded bar")
	}
	transfer := installTransferRow{fraction: 1, meterColor: theme.Info}
	staged := transfer.progress(bar())
	transfer.ready = true
	if transfer.progress(bar()) == staged {
		t.Fatal("download completion was mistaken for a committed file")
	}
	m.switchGlyphs.left = false
	if bar().Style != components.ProgressStrip {
		t.Fatal("missing glyph did not retain existing strip")
	}
	m.switchGlyphs.left = true
	m.colorProfile = colorprofile.ANSI
	if ansi.Strip(bar().ViewAs(.5)) != "━━━━━━━━━━━━────────────" {
		t.Fatal("low-color download should have a visible track")
	}
}

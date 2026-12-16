package components

import (
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func TestLatencyStylesKeepLastEightAndPrioritizeValue(t *testing.T) {
	l := Latency{Label: "45ms", Style: LatencyTrend}
	l.History.Add(42)
	if got := ansi.Strip(l.View(30)); got != "45ms" {
		t.Fatalf("invented a trend from one sample %q", got)
	}
	for _, ms := range []int{180, 1, 30, 60, 90, 120, 150, 0, 45} {
		l.History.Add(ms)
	}
	for _, tc := range []struct {
		width int
		want  string
	}{
		{22, "▁▂▃▄▅▆·▂ 45ms"}, {13, "▁▂▃▄▅▆·▂ 45ms"}, {8, "▆·▂ 45ms"}, {7, "·▂ 45ms"}, {6, "45ms"}, {4, "45ms"}, {0, ""},
	} {
		got := ansi.Strip(l.View(tc.width))
		if got != tc.want || l.Width(tc.width) != ansi.StringWidth(got) {
			t.Errorf("width %d got %q, want %q", tc.width, got, tc.want)
		}
	}
	l.Style = LatencyValue
	if got := ansi.Strip(l.View(25)); got != "45ms" {
		t.Fatalf("number-only variant showed past samples %q", got)
	}
}

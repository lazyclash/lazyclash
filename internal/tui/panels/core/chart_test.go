package core

import (
	"math"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/download"
	"github.com/nelvko/lazyclash/internal/i18n"
)

func TestInstallChartUsesOnlyBytesReceivedInThisAttempt(t *testing.T) {
	start := time.Unix(100, 0)
	var s Transfers
	sample := func(ms, n int64) {
		s = s.Observe(download.Progress{Stage: "download", Downloaded: n}, start.Add(time.Duration(ms)*time.Millisecond))
	}
	sample(0, 100000)
	sample(100, 100010)
	before := s
	sample(120, 100012)
	sample(300, 100060)
	sample(600, 100060)
	if h := s.Rates; len(h) != 3 || h[0].rate != 0 || h[1].rate != 100 || h[2].rate != 250 {
		t.Fatalf("offset, duplicate or fractional interval affected the graph: %+v", h)
	}
	sample(3100, 100090)
	sample(3200, 100100)
	dots, tip := s.Rates.plot(16, 2)
	for _, column := range []int{3, 4, 5, 6, 7, 8, 9, 10, 11, 12} {
		if dots[column]|dots[column+16] != 0 {
			t.Fatalf("graph connected a gap: %v", dots)
		}
	}
	if tip < 0 || dots[tip*16+15] == 0 {
		t.Fatalf("missing tip after the gap: %d, %v", tip, dots)
	}
	if !slices.Equal(before.Rates, s.Rates[:2]) || len(before.Rates) != 2 {
		t.Fatal("earlier progress snapshot changed")
	}
	s = s.Observe(download.Progress{Stage: "geodata", Detail: "GeoSite.dat", Downloaded: 2}, start.Add(4*time.Second))
	if len(s.Rates) != 5 {
		t.Fatal("GeoData contaminated the archive graph")
	}
	if len(s.Start(app.InstallPlan{}, start).Rates) != 0 {
		t.Fatal("retry carried over rates")
	}
	sample(4000, 0)
	if len(s.Rates) != 1 {
		t.Fatal("server restart carried over rates")
	}
	for i := int64(1); i <= 100; i++ {
		sample(4000+100*i, i)
	}
	if len(s.Rates) != 81 || s.Rates[0].bytes != 20 {
		t.Fatalf("window retained %d samples, first %v", len(s.Rates), s.Rates[0])
	}
}

func TestInstallChartRendersRealSamplesAndFreezesOnInterruption(t *testing.T) {
	locale := i18n.New("zh-Hans")
	sky := []string{"#112255", "#223366", "#334477"}
	h := Rates{{At: time.Unix(0, 0)}, {At: time.Unix(2, 0), rate: 100}}
	for _, width := range []int{12, 46} {
		for _, interrupted := range []bool{false, true} {
			view := ansi.Strip(h.Chart(locale, width, sky, !interrupted, interrupted))
			lines := strings.Split(view, "\n")
			if len(lines) != len(sky) || !strings.Contains(view, "下载速度") ||
				strings.Contains(view, "最近 2.0 秒") != (width > 12 && !interrupted) || strings.Contains(view, "Z") == interrupted {
				t.Fatalf("width %d, interrupted %v:\n%s", width, interrupted, view)
			}
			for _, line := range lines {
				if ansi.StringWidth(line) != width {
					t.Fatalf("overflow: %q", line)
				}
			}
		}
	}
	if strings.Contains(h[:1].Chart(locale, 42, sky, false, false), "Z") {
		t.Fatal("a resumed offset was plotted as a sample")
	}
	for _, rate := range []float64{math.NaN(), math.Inf(1), -1} {
		invalid := Rates(nil).observe(download.Progress{BytesPerSecond: rate}, time.Unix(1, 0))
		if _, tip := invalid.plot(8, 3); tip >= 0 {
			t.Fatal("an invalid initial speed was plotted")
		}
	}
}

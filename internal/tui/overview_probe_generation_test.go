package tui

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/netprobe"
	"github.com/nelvko/lazyclash/internal/prefs"
	"github.com/nelvko/lazyclash/internal/tui/pages/overview"
)

func TestOverviewProbesWhileGenerationReadFails(t *testing.T) {
	for _, tc := range []struct {
		name, generation, restored, mode, locale string
		manual, late                             bool
	}{
		{"route changed", "B", "B", "global", "en", false, false},
		{"settings only", "B", "B", "rule", "en", false, false},
		{"rolled back", "B", "A", "rule", "zh-Hans", false, false},
		{"same source", "A", "A", "rule", "en", false, false},
		{"another hot reload", "B", "C", "rule", "en", false, false},
		{"delayed manual result after rollback", "B", "A", "rule", "en", false, true},
		{"manual probes", "B", "B", "rule", "en", true, false},
		{"manual probes then rollback", "B", "A", "rule", "zh-Hans", true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := newProxiesPTYBackend().snapshot
			pinListSource(&s, "A")
			s.MixedPort = 7890
			ip := "203.0.113.10"
			site := netprobe.WebsiteResult{StatusCode: 200, Duration: 237 * time.Millisecond}
			b := &fakeBackend{snapshot: s,
				lookupIPInfo: func(ctx context.Context) (netprobe.IPInfo, error) { return netprobe.IPInfo{IP: ip}, ctx.Err() },
				testWebsite:  func(ctx context.Context, _ prefs.Website) (netprobe.WebsiteResult, error) { return site, ctx.Err() },
			}
			m := newTestModel(t.Context(), b, tc.locale)
			defer func() {
				m.stopCoreStatus()
				m.stopRuntime()
				m.overview.Stop()
			}()
			m.busy, m.width, m.height = false, 160, 45
			m.noColor, m.colorProfile = false, colorprofile.TrueColor
			m.adoptSnapshot(s)
			startListRuntime(&m)
			m.overview.AcceptIP(m.syncIPInfo(false)().(overview.IPResult))
			sites := m.overview.Sites()
			setWebsiteResult(&m, sites[0], site)
			m.layout()
			ip = "203.0.113.11"
			m, cmd := clickTarget(t, m, "ip.refresh")
			oldIP := profileJobMessage(t, cmd).(overview.IPResult)
			oldSite := m.testWebsites(overview.WebsiteActionID(sites[1]))().(overview.WebsiteTestResult)

			// A heartbeat reports the new generation before its route is available.
			next := s
			pinListSource(&next, tc.generation)
			at := time.Now().Add(-10 * time.Second)
			if tc.generation == "A" {
				m.listSourceChanged()
			}
			m, _ = update(m, heartbeatFor(m, next, at))
			if !m.listsStale() || m.statusCancel == nil {
				t.Fatal("missing follow-up read")
			}
			m, _ = update(m, coreStatusMsg{generation: m.statusGeneration, err: context.DeadlineExceeded})
			shown := func(address string, n int) {
				t.Helper()
				view := ansi.Strip(m.screen)
				list := m.overviewFrame().WebsiteList(74, modalBackground)
				if strings.Count(ansi.Strip(strings.Join(list.Lines, "\n")), "237 ms") != n {
					t.Error("all sites list did not match the current generation")
				}
				if (address == "" && strings.Contains(view, "203.0.113.")) ||
					(address != "" && !strings.Contains(view, address)) || strings.Count(view, "237 ms") != n {
					t.Errorf("cached IP=%t, queued IP=%t, timings=%d; want IP=%q timings=%d",
						strings.Contains(view, "203.0.113.10"), strings.Contains(view, "203.0.113.11"), strings.Count(view, "237 ms"), address, n)
				}
			}
			if tc.generation != "A" {
				shown("", 0)
			} else {
				shown("203.0.113.10", 1)
			}
			m, _ = update(m, oldIP, oldSite, heartbeatFor(m, next, at.Add(time.Second)))
			if m.statusCancel != nil || m.runtime.refreshNeeded || m.overview.ProbesPending() || m.snapshotReadError == nil {
				t.Fatal("failed read started another request or lost its error")
			}
			if tc.generation != "A" {
				shown("", 0)
			} else {
				shown(ip, 2)
			}

			if tc.manual {
				if !strings.Contains(ansi.Strip(m.screen), m.tr("dashboard.ip.refreshRequired")) {
					t.Fatal("missing refresh control")
				}
				ip = "203.0.113.12"
				site.Duration = 151 * time.Millisecond
				m, cmd = clickTarget(t, m, "ip.refresh")
				m, _ = update(m, profileJobMessage(t, cmd))
				id := overview.WebsiteActionID(sites[0])
				m, cmd = clickTarget(t, m, id)
				m, _ = update(m, profileJobMessage(t, cmd))
				shown(ip, 0)
				if !strings.Contains(ansi.Strip(m.screen), "151 ms") || findTarget(t, m, id).Tooltip.Text != "" {
					t.Fatal("manual retest missing or mixed with old history")
				}
			}
			var late overview.IPResult
			if tc.late {
				ip = "203.0.113.12"
				m, cmd = clickTarget(t, m, "ip.refresh")
				late = profileJobMessage(t, cmd).(overview.IPResult)
				ip = "203.0.113.11"
			}
			pinListSource(&next, tc.restored)
			if tc.restored == "C" {
				m, _ = update(m, heartbeatFor(m, next, at.Add(2*time.Second)))
				if m.statusCancel == nil {
					t.Fatal("new generation was not checked")
				}
				shown("", 0)
			}
			next.Mode.Actual, next.Mode.Desired = tc.mode, tc.mode
			next.ServiceObservedAt = time.Now()
			b.snapshot = next
			m, cmd = update(m, key("g"))
			m, _ = update(m, profileJobMessage(t, cmd))
			if tc.late {
				m, _ = update(m, late)
			}
			if m.listsStale() || m.snapshotReadError != nil || m.overview.ProbesPending() != (tc.mode == "global") {
				t.Fatal("incorrect refresh after recovery")
			}
			switch {
			case tc.mode == "global":
				shown("", 0)
			case tc.manual && tc.restored == "A":
				shown("", 1)
				if strings.Contains(ansi.Strip(m.screen), "151 ms") {
					t.Fatal("rolled-back measurement still visible")
				}
			case tc.manual:
				shown(ip, 1)
				if !strings.Contains(ansi.Strip(m.screen), "151 ms") {
					t.Fatal("manual result lost after recovery")
				}
			default:
				shown(ip, 2)
			}
		})
	}
}

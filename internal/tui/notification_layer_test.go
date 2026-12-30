package tui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/tui/internal/notice"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/panels/providers"
)

// drainProviderUpdates feeds every provider completion back into the model,
// including the follow-up requests started by the shared queue.
func drainProviderUpdates(t *testing.T, m *Model, cmd tea.Cmd) {
	t.Helper()
	for range 20 {
		var next []tea.Cmd
		for _, message := range providerMessages(cmd) {
			if result, ok := message.(providers.UpdateResult); ok {
				next = append(next, m.updateProviders(result))
			}
		}
		if len(next) == 0 {
			return
		}
		cmd = tea.Batch(next...)
	}
	t.Fatal("provider queue did not drain")
}

func TestProviderSuccessIsVisibleAboveTheOpenPanel(t *testing.T) {
	m, b := proxyProviderPanelModel(t)
	name := b.proxies[0].Name
	m.focus = "provider.update." + name
	cmd, _ := m.handleKey(special(tea.KeyEnter))
	drainProviderUpdates(t, &m, cmd)
	m.layout()
	m.syncNotificationTimers(time.Now())
	if !m.providersOpen || len(m.notification.Overlays) != 1 {
		t.Fatalf("success notification was not drawn above the panel: overlays=%d", len(m.notification.Overlays))
	}
	item := m.notification.Items[len(m.notification.Items)-1]
	if !strings.Contains(ansi.Strip(m.screen), m.tr("providers.success")+" · "+name) || item.Started.IsZero() {
		t.Fatalf("success notification was hidden or paused behind the panel: %+v", item)
	}
	if layout.Overlap(m.notification.Overlays[0].Bounds, findTarget(t, m, "providers.search")) {
		t.Fatal("notification covered the panel search field")
	}
}

func TestProviderSuccessLeavesHeaderActionVisible(t *testing.T) {
	for _, kind := range []providers.Kind{providers.Rules, providers.Proxies} {
		for _, size := range [][2]int{{160, 45}, {120, 32}, {80, 24}, {40, 16}} {
			t.Run(fmt.Sprintf("%s/%dx%d", kind, size[0], size[1]), func(t *testing.T) {
				var m Model
				if kind == providers.Rules {
					m, _ = ruleProvidersModel(t, 6)
				} else {
					m, _ = proxyProviderPanelModel(t)
					setProxyTestGroup(&m, "")
				}
				m.width, m.height = size[0], size[1]
				m.notification.Items = nil
				m.layout()
				// This name also exercises the space between the action and
				// the search field when a single line isn't enough.
				m.publishProviderSuccess(kind, strings.Repeat("global-", 5))
				m.layout()
				m.closeProviders()
				m.layout()
				m.syncNotificationTimers(time.Now())

				id := string(kind) + ".providers"
				if m.focus != id || !m.targetVisible(id) {
					t.Fatalf("lost the panel entry on return, focus=%q", m.focus)
				}
				if len(m.notification.Overlays) != 1 || len(m.notification.Overlays[0].IDs) != 1 || m.notification.Items[0].Started.IsZero() {
					t.Fatal("a complete, timed confirmation should remain visible")
				}
				if kind == providers.Proxies && m.width >= 80 {
					for _, action := range []string{"proxies.locate.0", "proxies.sort.0"} {
						if !hasAction(m.targets, action) {
							t.Errorf("success notification hid the first group's %s button", action)
						}
					}
				}
				m, _ = update(m, special(tea.KeyEnter))
				if !m.providersOpen {
					t.Fatal("Enter did not reopen providers")
				}
				m.closeProviders()
				m.layout()
				m, _ = update(m, key("/"))
				search := findTarget(t, m, string(kind)+".search")
				if m.focus != search.ID || len(m.notification.Overlays) != 1 || layout.Overlap(search, m.notification.Overlays[0].Bounds) {
					t.Fatal("confirmation should leave search accessible")
				}
			})
		}
	}
}

func TestProviderBatchPublishesOneSummary(t *testing.T) {
	m, _ := proxyProviderPanelModel(t)
	m.focus = "providers.all"
	cmd, _ := m.handleKey(special(tea.KeyEnter))
	drainProviderUpdates(t, &m, cmd)
	var summaries []notice.Item
	for _, item := range m.notification.Items {
		if strings.HasPrefix(item.Key, "provider-update") {
			summaries = append(summaries, item)
		}
	}
	// HTTP and File collections are managed; Inline, Compatible and unknown are not.
	if want := m.tr("providers.success_count.proxies", 5); len(summaries) != 1 || summaries[0].Message != want {
		t.Fatalf("batch update should publish one summary %q, got %+v", want, summaries)
	}
	if m.providerBatch.operation != 0 {
		t.Fatal("a finished batch kept collecting later updates")
	}
}

func openProviderNotice(t *testing.T, m Model) Model {
	t.Helper()
	id := publishNotice(&m, "independent-operation", "error", strings.Repeat("Independent failure. ", 80))
	m, _ = click(m, noticeTarget(t, m, fmt.Sprintf("notification.details.%d", id)))
	if !m.notification.Panel.Open {
		t.Fatal("notification details did not open above the provider panel")
	}
	return m
}

func TestProviderBatchContinuesBehindNotificationDetails(t *testing.T) {
	for _, kind := range []providers.Kind{providers.Rules, providers.Proxies} {
		t.Run(string(kind), func(t *testing.T) {
			var m Model
			if kind == providers.Rules {
				m, _ = ruleProvidersModel(t, 6)
			} else {
				m, _ = proxyProviderPanelModel(t)
			}
			defer m.providers.Stop()
			defer m.stopRuntime()
			defer m.stopCoreStatus()
			m.focus = "providers.all"
			cmd, _ := m.handleKey(special(tea.KeyEnter))
			m = openProviderNotice(t, m)
			if !m.providers.HasActiveUpdates() {
				t.Fatal("viewing notification details canceled the batch")
			}
			// Both fixtures have three running requests and two waiting for a slot.
			drainProviderUpdates(t, &m, cmd)
			m.layout()
			if !m.notification.Panel.Open || m.focus != "notification.panel" {
				t.Fatalf("batch completion stole focus from notification details: %q", m.focus)
			}
			var summaries []string
			for _, item := range m.notification.Items {
				if item.Key == providerUpdateKey(string(kind)) {
					summaries = append(summaries, item.Message)
				}
			}
			if want := m.tr("providers.success_count."+string(kind), 5); len(summaries) != 1 || summaries[0] != want {
				t.Fatalf("want one complete summary %q, got %q", want, summaries)
			}
			m, _ = update(m, special(tea.KeyEscape))
			if !m.providersOpen || m.providers.HasActiveUpdates() || m.providerBatch.operation != 0 {
				t.Fatal("expected to return to the open panel with the batch finished")
			}
		})
	}
}

func TestProviderSearchResumesAfterNotificationDetails(t *testing.T) {
	m, _ := proxyProviderPanelModel(t)
	m, _ = update(m, key("/"), key("p"))
	m = openProviderNotice(t, m)
	m, _ = update(m, paste("ignored"), special(tea.KeyEscape), key("r"))
	input, editing := m.providers.Input()
	if !editing || !input.Focused() || input.Value() != "pr" || m.focus != "providers.search" {
		t.Fatalf("search lost focus or received covered input: focus=%q editing=%t query=%q", m.focus, editing, input.Value())
	}
}

func TestProviderReadReconcilesSelectionBehindNotificationDetails(t *testing.T) {
	m, b := ruleProvidersModel(t, 6)
	defer m.providers.Stop()
	defer m.stopRuntime()
	read, _ := m.handleKey(key("g"))
	m = openProviderNotice(t, m)
	b.providers = b.providers[1:]
	m, _ = update(m, read())
	if !m.notification.Panel.Open || m.focus != "notification.panel" {
		t.Fatalf("metadata refresh stole focus from notification details: %q", m.focus)
	}
	m, _ = update(m, special(tea.KeyEscape))
	assertFocus(t, m, "provider.row."+b.providers[0].Name)
}

func TestDialogNotificationOwnsItsCells(t *testing.T) {
	m, b := proxyProviderPanelModel(t)
	m.focus = "provider.update." + b.proxies[0].Name
	cmd, _ := m.handleKey(special(tea.KeyEnter))
	drainProviderUpdates(t, &m, cmd)
	m.layout()
	card := m.notification.Overlays[0]
	focus := m.focus
	// A click on the card body must not reach the dialog beneath it.
	m, _ = update(m, tea.MouseClickMsg{X: card.Bounds.X, Y: card.Bounds.Y, Button: tea.MouseLeft})
	if !m.providersOpen || m.focus != focus || len(m.notification.Items) == 0 {
		t.Fatal("a click on the notification reached the dialog or dismissed the card")
	}
	closeID := noticeCloseID(card.ItemID)
	m, _ = click(m, noticeTarget(t, m, closeID))
	if !m.providersOpen || len(m.notification.Items) != 0 || len(m.notification.Overlays) != 0 {
		t.Fatal("closing the notification above the dialog did not dismiss only the card")
	}
}

func TestDialogsDoNotPauseNotificationTimers(t *testing.T) {
	m, _ := proxyProviderPanelModel(t)
	m.notification.nextOperation++
	m.notification.Publish(notice.Item{Operation: m.notification.nextOperation, Key: "fixture", Page: m.page,
		Kind: "done", Message: "fixture result", Remaining: notice.SuccessDuration}, -1)
	m.layout()
	m.syncNotificationTimers(time.Now())
	item := m.notification.Items[len(m.notification.Items)-1]
	if item.Started.IsZero() || !strings.Contains(ansi.Strip(m.screen), "fixture result") {
		t.Fatal("an open dialog hid the notification or paused its timer")
	}
	m.closeProviders()
	m.layout()
	m.syncNotificationTimers(time.Now())
	if again := m.notification.Items[len(m.notification.Items)-1]; again.Started != item.Started {
		t.Fatal("closing the dialog restarted the notification timer")
	}
}

func TestNotificationCloseTooltipCentersOnTheIcon(t *testing.T) {
	m, b := proxyProviderPanelModel(t)
	m.focus = "provider.update." + b.proxies[0].Name
	cmd, _ := m.handleKey(special(tea.KeyEnter))
	drainProviderUpdates(t, &m, cmd)
	m.layout()
	hit := noticeTarget(t, m, noticeCloseID(m.notification.Overlays[0].ItemID))
	if hit.HoverInset == 0 {
		t.Fatal("close button should exclude its focus gutter from hover feedback")
	}
	// Hovering the focus gutter alone does not highlight or explain the icon.
	m, _ = update(m, tea.MouseMotionMsg{X: hit.X, Y: hit.Y})
	if m.hover != "" {
		t.Fatalf("focus gutter produced hover feedback for %q", m.hover)
	}
	m, _ = update(m, tea.MouseMotionMsg{X: hit.X + hit.W - 2, Y: hit.Y})
	m, _ = update(m, m.tooltip.generation)
	tip := m.tooltip.bounds
	face := hit.X + int(hit.HoverInset) + (hit.W-int(hit.HoverInset))/2
	if tip.W == 0 || abs(tip.X+tip.W/2-face) > 0 {
		t.Fatalf("close tooltip %+v is not centered on the icon at column %d", tip, face)
	}
	// Like other icon hints, it sits on the row directly above the icon.
	if tip.Y+tip.H != hit.Y {
		t.Fatalf("close tooltip %+v is not directly above the icon row %d", tip, hit.Y)
	}
}

func abs(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

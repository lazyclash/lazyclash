package tui

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/tui/internal/notice"
	"github.com/nelvko/lazyclash/internal/tui/layout"
)

func TestNotificationLeavesProxySearchVisible(t *testing.T) {
	for _, size := range [][2]int{{160, 45}, {120, 32}, {80, 24}, {60, 18}, {40, 9}, {20, 7}} {
		t.Run(fmt.Sprintf("%dx%d", size[0], size[1]), func(t *testing.T) {
			m, _ := proxiesModel(t, size[0], size[1])
			m, _ = update(m, key("/"))
			search := findTarget(t, m, "proxies.search")
			m.notification.Items = []notice.Item{{ID: 1, Page: "proxies", Kind: "error", Message: strings.Repeat("Proxy test failed. ", 8)}}
			o := m.navigationOptions()
			o.Scroll = m.scroll
			m.populatePageBody(&o)
			inputs := notificationInputs(o, dashboardGeometry(o))
			if len(inputs) != 1 || inputs[0] != search {
				t.Fatalf("proxy search lost notification protection: got %+v, want %+v", inputs, search)
			}
			for _, operation := range []string{"proxy.test", "mode.direct"} {
				m.notification.Items[0].Key = operation
				layers := notificationLayout(o)
				if len(layers) == 0 {
					t.Fatal("failure lost its notification entry point")
				}
				for _, layer := range layers {
					if layout.Overlap(layer.Bounds, search) {
						t.Fatalf("%s notification covers proxy search: %+v", operation, layer.Bounds)
					}
				}
				m.layout()
				if got := findTarget(t, m, "proxies.search"); got != search {
					t.Fatalf("%s notification moved or removed proxy search: %+v", operation, got)
				}
			}
		})
	}
}

func TestProxySearchRefreshBehindNotificationDetails(t *testing.T) {
	for _, width := range []int{80, 160} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			m, backend := proxiesModel(t, width, 28)
			m, _ = update(m, key("/"), paste("HK"), special(tea.KeyEnter))
			assertFocus(t, m, "node.0.1")

			m.reportProxyDelayError(errors.New(strings.Repeat("Delay test failed. ", 60)))
			m.layout()
			read := m.requestCoreRefresh()
			id := m.notification.Items[0].ID
			m, _ = click(m, noticeTarget(t, m, fmt.Sprintf("notification.details.%d", id)))
			if !m.notification.Panel.Open || m.notification.restoreFocus != "node.0.1" {
				t.Fatal("notification did not cover the focused result")
			}

			members := backend.snapshot.Groups[0].All
			members[1], members[2] = members[2], members[1]
			m, _ = update(m, read())
			if !m.notification.Panel.Open || m.focus != "notification.panel" || backend.selections != 0 {
				t.Fatal("refresh interrupted notification details or selected a node")
			}
			m, _ = update(m, special(tea.KeyEscape))
			if m.proxies.Search.Value() != "HK" || m.focus != "node.0.2" {
				t.Errorf("after reorder: query %q, focus %q", m.proxies.Search.Value(), m.focus)
			}
			m, cmd := update(m, special(tea.KeyEnter))
			if cmd == nil || m.proxies.PendingGroup != "PROXY" || m.proxies.PendingNode != "HK 01" {
				t.Fatalf("Enter targeted %s/%s after reorder", m.proxies.PendingGroup, m.proxies.PendingNode)
			}
		})
	}
}

func TestProxyModeErrorKeepsTheNextModeClickable(t *testing.T) {
	for _, size := range [][2]int{{160, 40}, {80, 24}, {40, 16}, {20, 7}} {
		t.Run(fmt.Sprintf("%dx%d", size[0], size[1]), func(t *testing.T) {
			m, backend := proxyDirectModel(t, size[0])
			m.height = size[1]
			m.layout()
			ids := []string{"mode.rule", "mode.global", "mode.direct", "proxies.providers"}
			var anchors []layout.Region
			for _, id := range ids {
				anchors = append(anchors, findTarget(t, m, id))
			}
			m, _ = click(m, anchors[2])
			m, _ = update(m, resultMsg{id: m.id, err: errors.New("mode switch failed"), hasSnapshot: true, snapshot: m.snapshot})
			o := m.navigationOptions()
			m.populatePageBody(&o)
			if layers := notificationLayout(o); len(layers) == 0 {
				t.Fatal("mode failure should remain available")
			}
			for _, anchor := range anchors {
				if got := findTarget(t, m, anchor.ID); got != anchor {
					t.Fatalf("mode feedback displaced or covered %s: got %+v, want %+v", anchor.ID, got, anchor)
				}
			}
			m, cmd := click(m, anchors[1])
			if !m.busy || cmd == nil {
				t.Fatal("could not switch mode while its previous failure remained visible")
			}
			m, _ = update(m, actionCmd(t, cmd)())
			if m.snapshot.Mode.Actual != "global" || backend.modes != 1 {
				t.Fatalf("the next click changed the wrong mode: %+v", m.snapshot.Mode)
			}
		})
	}
}

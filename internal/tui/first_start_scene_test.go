package tui

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/tui/internal/sleepcat"
	"github.com/nelvko/lazyclash/internal/tui/pages/overview"
	"github.com/nelvko/lazyclash/internal/tui/panels/core"
)

func firstStartScene(t *testing.T) (Model, *coreToggleTestBackend) {
	t.Helper()
	m, b := coreToggleTestModel(t, false)
	m.width, m.height = 80, 24
	m.snapshot.HasRun, b.snapshot.HasRun = false, false
	m.noColor, m.colorProfile = false, colorprofile.TrueColor
	b.control = func(ctx context.Context, action string) error {
		if action != "start" {
			t.Fatal(action)
		}
		b.snapshot.Service.Active, b.snapshot.Service.State = true, "active"
		b.snapshot.Desired.Running, b.snapshot.HasRun = true, true
		b.snapshot.ServiceObservedAt = time.Now()
		return nil
	}
	m.layout()
	return m, b
}

func TestFirstStartSceneFollowsConfirmedRunAndSettles(t *testing.T) {
	m, _ := firstStartScene(t)
	defer func() { m.stopRuntime() }()
	m.completedInstall = &core.Model{Step: core.Result, Result: app.InstallResult{InstalledVersion: "v1.19.33"}}
	m.focus = "setup.start"
	m.layout()
	m, cmd := update(m, special(tea.KeyEnter))
	if m.scene.waking || !m.inlineInstallVisible() || m.scene.phase != sleepcat.Installed {
		t.Fatal("unconfirmed request woke the cat")
	}
	v := inlineOperationMsg(t, cmd).(resultMsg)
	// An overlapping runtime observation must not consume the first start.
	m.snapshot.HasRun = true
	m, _ = update(m, v)
	if !m.scene.waking || !m.scene.armed || m.scene.phase != sleepcat.Awake || m.scene.frame != 0 || m.completedInstall != nil ||
		!m.targetVisible("core.toggle") || m.targetVisible(installCat) || !strings.Contains(ansi.Strip(m.screen), "Running") {
		t.Fatalf("confirmed first start did not immediately expose the overview: %+v\n%s", m.scene, ansi.Strip(m.screen))
	}
	focus := m.focus
	initial := m.screen
	for range 5 {
		m, _ = update(m, installSceneTick(m.scene.generation))
	}
	if initial == m.screen || !m.scene.waking || m.focus != focus {
		t.Fatal("stretch did not animate independently of focus")
	}
	previous := m.scene.cache.options.Fade
	for range 8 {
		m, _ = update(m, installSceneTick(m.scene.generation))
		if !m.scene.waking || m.scene.cache == nil || m.scene.cache.options.Fade <= previous {
			t.Fatal("first start did not fade smoothly after the stretch")
		}
		previous = m.scene.cache.options.Fade
	}
	if previous != sleepcat.FadeSteps || strings.Contains(strings.Join(m.scene.cache.lines, ""), "▀") {
		t.Fatal("the landscape did not fade to the dashboard before leaving")
	}
	m, _ = update(m, installSceneTick(m.scene.generation))
	if m.scene.waking || m.scene.armed || m.scene.cache != nil || m.focus != focus || !m.targetVisible("core.toggle") || strings.Contains(m.screen, "▀") {
		t.Fatal("awake banner did not leave a stable overview")
	}
	m.confirmFirstStart(v)
	if m.scene.waking {
		t.Fatal("late result repeated the first start")
	}
}

func TestFirstStartSceneRejectsUnconfirmedAndUnrelatedChanges(t *testing.T) {
	for _, kind := range []string{"failed", "unconfirmed", "unknown", "unrecorded", "readback", "noop", "cancelled", "later", "hidden", "plain", "small", "background", "stale"} {
		t.Run(kind, func(t *testing.T) {
			m, b := firstStartScene(t)
			defer func() { m.stopRuntime() }()
			switch kind {
			case "noop":
				b.snapshot.Service.Active, b.snapshot.Service.State = true, "active"
				b.control = func(context.Context, string) error { t.Fatal("already running core was started again"); return nil }
			case "later":
				b.snapshot.HasRun = true
			case "plain":
				m.scene.simple = true
			case "small":
				m.width, m.height = 48, 16
			case "hidden":
				m.noColor = true
			}
			cmd := m.setCoreRunning(true)
			v := actionCmd(t, cmd)().(resultMsg)
			switch kind {
			case "failed":
				v.err = errors.New("launch failed")
				v.actionSucceeded = false
			case "unconfirmed":
				v.snapshot.Service.Active = false
				v.snapshot.Service.State = "activating"
			case "unknown":
				v.snapshot.ServiceError = "service status unavailable"
			case "unrecorded":
				v.snapshot.HasRun = false
			case "readback":
				v.hasSnapshot = false
				v.snapshotErr = errors.New("readback failed")
			case "cancelled":
				m.cancel()
			case "background":
				m.navigate("profiles")
			case "stale":
				v.id--
			}
			m, _ = update(m, v)
			if m.scene.waking || m.scene.phase == sleepcat.Awake {
				t.Fatal("unexpected stretch")
			}
		})
	}
}

func TestFirstStartSceneRespectsPortConfirmationAndInput(t *testing.T) {
	m, b := firstStartScene(t)
	defer func() { m.stopRuntime() }()
	start := b.control
	b.control = func(context.Context, string) error { return testStartConflict(7897, 7898) }
	b.startWithPort = func(ctx context.Context, _ *app.StartPortConflict, port int) error {
		if port != 7898 {
			t.Fatal(port)
		}
		return start(ctx, "start")
	}
	cmd := m.setCoreRunning(true)
	m, _ = update(m, inlineOperationMsg(t, cmd))
	if m.scene.waking || !m.network.Open || m.network.Focus != "ports.cancel" {
		t.Fatal("port conflict was treated as success")
	}
	m, cmd = click(m, findTarget(t, m, "ports.start"))
	m, _ = update(m, inlineOperationMsg(t, cmd))
	if !m.scene.waking || m.network.Open {
		t.Fatal("confirmed port retry did not wake the cat")
	}
	tick := installSceneTick(m.scene.generation)
	m, _ = update(m, key("3"))
	m, _ = update(m, tick)
	if m.scene.waking || m.scene.armed || m.page != "profiles" || strings.Contains(m.screen, "▀") {
		t.Fatal("first start consumed navigation or leaked across pages")
	}
}

func TestFirstStartSceneChecksForOtherClients(t *testing.T) {
	for _, state := range []string{"running", "stopped", "port"} {
		t.Run(state, func(t *testing.T) {
			m, b := firstStartScene(t)
			defer func() { m.stopRuntime() }()
			m.navigate("proxies")
			m.layout()
			if state == "port" {
				start := b.control
				b.control = func(context.Context, string) error { return testStartConflict(7897, 7898) }
				b.startWithPort = func(ctx context.Context, _ *app.StartPortConflict, _ int) error { return start(ctx, "start") }
			} else {
				b.snapshot.HasRun = true
				if state == "running" {
					b.snapshot.Service.Active, b.snapshot.Service.State = true, "active"
					b.control = func(context.Context, string) error { t.Fatal("started a running service"); return nil }
				}
			}
			cmd := m.serviceAction("start")
			m, _ = update(m, inlineOperationMsg(t, cmd))
			if state == "port" {
				b.prefs.HasRun = true
				m, cmd = click(m, findTarget(t, m, "ports.start"))
				m, _ = update(m, inlineOperationMsg(t, cmd))
			}
			if !m.snapshot.Service.Active || m.scene.waking {
				t.Fatal("a previous start in another terminal was missed")
			}
		})
	}
}

func TestFirstStartSceneOnLivePageAndOverviewClick(t *testing.T) {
	m, _ := firstStartScene(t)
	defer func() { m.stopRuntime() }()
	m.navigate("proxies")
	m.layout()
	start := m.serviceAction("start")
	m, _ = update(m, inlineOperationMsg(t, start))
	if !m.scene.waking || m.scene.phase != sleepcat.Awake || m.page != "proxies" {
		t.Fatal("a first start from the current page lost the response")
	}
	m, _ = update(m, tea.BlurMsg{})
	if m.scene.waking || m.scene.armed {
		t.Fatal("stretch remained active in the background")
	}

	overview, _ := firstStartScene(t)
	defer func() { overview.stopRuntime() }()
	cmd := overview.setCoreRunning(true)
	overview, _ = update(overview, inlineOperationMsg(t, cmd))
	if !overview.scene.waking {
		t.Fatal("missing first start response")
	}
	overview, _ = click(overview, findTarget(t, overview, "core.toggle"))
	if overview.scene.waking || !overview.busy || overview.notification.operation.Key != "service.stop" {
		t.Fatal("stretch swallowed the next click")
	}
	overview.cancel()
}

func TestFirstStartSceneKeepsDragCoordinatesUntilRelease(t *testing.T) {
	m, _ := overviewWebsiteDragModel(t, 3)
	defer func() { m.stopRuntime() }()
	m.height, m.noColor, m.colorProfile = 60, false, colorprofile.TrueColor
	m.scene.waking = true
	m.layout()
	m.scene.frame = 13
	m.syncInstallScene()
	from := websitePointer(t, m, overview.WebsiteDragID(m.overview.Sites()[0]))
	to := websitePointer(t, m, overview.WebsiteDragID(m.overview.Sites()[1]))
	m, _ = update(m, tea.MouseClickMsg(from))
	m, _ = update(m, installSceneTick(m.scene.generation))
	if !m.overview.Dragging() || !m.scene.waking || m.scene.armed || websitePointer(t, m, overview.WebsiteDragID(m.overview.Sites()[1])) != to {
		t.Fatal("stretch moved the drop target during drag")
	}
	m, _ = update(m, tea.MouseMotionMsg(to))
	m, cmd := update(m, tea.MouseReleaseMsg(to))
	if cmd == nil || !m.busy || m.overview.Dragging() || m.scene.waking || m.scene.armed {
		t.Fatal("drop did not finish before dismissing the stretch")
	}
	m.cancel()
}

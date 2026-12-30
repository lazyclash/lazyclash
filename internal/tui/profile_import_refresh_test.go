package tui

import (
	"context"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/service"
)

func TestFirstImportDuringStatusRefresh(t *testing.T) {
	for _, scenario := range []string{
		"first heartbeat during save", "read pending", "read before selection",
		"repeated heartbeat", "selection changed then cleared", "newer read failed",
	} {
		t.Run(scenario, func(t *testing.T) {
			at := func(n int64) time.Time { return time.Unix(1_700_000_000+n, 0) }
			stopped := service.Status{Scope: service.User, State: "inactive", SubState: "dead", EnableState: "unsupported"}
			b := &fakeBackend{snapshot: app.Snapshot{
				Installed: true, ConfigReady: true, Generation: "initial", Service: stopped, ServiceObservedAt: at(1),
			}}
			saved := app.ProfileSaveResult{ProfileInfo: app.ProfileInfo{ID: "Office", Name: "Office"}, AutoActivate: true}
			b.saveProfile = func(context.Context, app.ProfileDraft) (app.ProfileSaveResult, error) {
				b.snapshot.Profiles = []string{saved.ID}
				b.snapshot.ProfileDetails = []app.ProfileInfo{saved.ProfileInfo}
				b.snapshot.ServiceObservedAt = at(4)
				return saved, nil
			}
			b.completeImport = func(context.Context, app.ProfileSaveResult) error {
				b.snapshot.Applied, b.snapshot.Generation = saved.ID, "selected"
				b.snapshot.ProfileDetails = profileFixtures(saved.ID)
				b.snapshot.ServiceObservedAt = at(5)
				return nil
			}
			m := profileInteractionsModel(b, 160, 40)
			defer func() { m.stopRuntime(); m.stopCoreStatus() }()
			heartbeat := func(n int64) {
				s := app.RuntimeSnapshot{State: "stopped", Service: stopped, ObservedAt: at(n)}
				m, _ = update(m, runtimeResultMsg{generation: m.runtime.generation, events: fixtureRuntimeEvents(s, 1)})
			}
			refresh := func() {
				read := m.refreshCoreStatus()
				m, _ = update(m, read())
			}
			if scenario == "repeated heartbeat" {
				heartbeat(2)
				b.snapshot.ServiceObservedAt = at(3)
				m, _ = update(m, coreStatusMsg{generation: m.statusGeneration, snapshot: b.snapshot})
			}

			m.activate("profiles.url")
			m, cmd := update(m, paste("https://example.invalid/office"), special(tea.KeyEnter))
			if scenario == "first heartbeat during save" {
				heartbeat(2)
			}
			m, cmd = update(m, profileJobResult(t, cmd))
			switch scenario {
			case "read pending":
				m.refreshCoreStatus() // Leave the read in flight until the check completes.
			case "read before selection":
				refresh()
			case "repeated heartbeat":
				heartbeat(4)
			}

			// Hold the completion so a later observation can reach Update first.
			done := profileJobMessage(t, cmd).(profileCheckDone)
			if done.err != nil || !done.hasSnapshot || done.snapshot.Applied != saved.ID {
				t.Fatal("the import did not confirm its selection")
			}
			wantSelected := true
			switch scenario {
			case "selection changed then cleared":
				// Another session selects Other, then deletes it without a replacement.
				selected := b.snapshot
				b.snapshot.Profiles = []string{saved.ID, "Other"}
				b.snapshot.ProfileDetails = profileFixtures(b.snapshot.Profiles...)
				b.snapshot.Applied, b.snapshot.Generation, b.snapshot.ServiceObservedAt = "Other", "changed", at(6)
				refresh()
				b.snapshot = selected
				b.snapshot.Applied, b.snapshot.Generation, b.snapshot.ServiceObservedAt = "", "cleared", at(7)
				refresh()
				wantSelected = false
			case "newer read failed":
				b.snapshotErr = context.DeadlineExceeded
				refresh()
				wantSelected = false
			}
			m, _ = update(m, done)
			if len(m.notification.Items) != 1 || m.notification.Items[0].Operation != done.check.operation.ID {
				t.Fatal("expected a single notification for the import")
			}
			if !wantSelected && m.snapshot.Applied != "" {
				t.Fatal("the delayed import restored an unconfirmed selection")
			}
			message := m.notification.Items[0].Message
			screen := ansi.Strip(m.View().Content)
			for _, text := range []string{m.tr("profiles.imported_selected", saved.Name), m.tr("feedback.next_start")} {
				inNotice, visible := strings.Contains(message, text), strings.Contains(screen, text)
				if inNotice != wantSelected || visible != wantSelected {
					t.Errorf("%q: in notice=%v, visible=%v, want both %v (notice %q)", text, inNotice, visible, wantSelected, message)
				}
			}
		})
	}
}

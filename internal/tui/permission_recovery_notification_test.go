package tui

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/download"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/service/tun"
)

func TestUpgradeCancellationKeepsPermissionRecoveryUntilRetry(t *testing.T) {
	for _, language := range []string{i18n.Chinese, i18n.English} {
		t.Run(language, func(t *testing.T) {
			b := &fakeBackend{snapshot: settingsTestSnapshot()}
			b.upgradeCore = func(ctx context.Context, _ app.CoreUpdateCheck, _ download.Config, _ func(download.Progress)) (app.CoreUpgradeResult, error) {
				pending := diag.New("diagnostic.tun.permissionRecovery", "network authorization recovery remains pending: %w", tun.PendingApprovalError())
				return app.CoreUpgradeResult{}, errors.Join(ctx.Err(), pending)
			}
			m := ready(b)
			defer m.stopRuntime()
			m.locale = i18n.New(language)
			m, _ = update(m, tea.WindowSizeMsg{Width: 40, Height: 24})
			start := func() tea.Cmd {
				m.openManagementWizard(false)
				m.wizard.UpgradeCheck = app.CoreUpdateCheck{
					Status: mihomo.UpdateAvailable, Channel: mihomo.ChannelStable, CheckedAt: time.Now(),
					InstalledVersion: b.snapshot.Version, LatestVersion: "v1.20.0",
				}
				return actionCmd(t, m.wizardActivate("upgrade"))
			}
			run := start()
			m, _ = update(m, special(tea.KeyEscape))
			if !m.wizard.Cancelling {
				t.Fatal("upgrade was not cancelled")
			}
			m, _ = update(m, run())
			if m.wizard.UpgradeCancelled || !strings.Contains(m.wizard.Problem, "doctor --recover-permission") {
				t.Fatal("pending recovery was treated as a clean cancellation")
			}
			m, _ = update(m, special(tea.KeyEscape))
			if m.wizard.Open || len(m.notification.Items) != 1 {
				t.Fatal("closing the upgrade result lost the recovery notification")
			}
			item := m.notification.Items[0]
			if !item.Critical || item.Kind != "error" || item.Remaining != 0 ||
				!strings.Contains(item.Message+"\n"+item.Details, m.locale.Error(tun.PendingApprovalError())) {
				t.Fatal("notification did not retain the localized recovery instructions")
			}

			b.upgradeCore = nil
			retry := start()
			m.syncNotification()
			if len(m.notification.Items) != 1 || noticeByID(t, m, item.ID).Kind != "working" {
				t.Fatal("retry did not reuse the recovery notification")
			}
			m, _ = update(m, retry())
			resolved := noticeByID(t, m, item.ID)
			if len(m.notification.Items) != 1 || resolved.Critical || resolved.Kind != "done" || resolved.Details != "" {
				t.Fatal("successful retry left stale recovery instructions")
			}
		})
	}
}

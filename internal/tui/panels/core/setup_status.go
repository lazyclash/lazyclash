package core

import (
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/download"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/tui/internal/corestatus"
	"github.com/nelvko/lazyclash/internal/tui/internal/frame"
	"github.com/nelvko/lazyclash/internal/tui/internal/profileview"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

// SetupStatus describes the last service observation, independent of the
// wizard used for other operations while a completed card is visible.
type SetupStatus struct {
	TransferView
	Snapshot        *app.Snapshot
	Fresh, Starting bool
}

// Keep the completed transfer record, but choose the next action from the
// latest service observation. Start rechecks the same switch before acting.
func (s SetupStatus) ResultAction() string {
	if s.Starting {
		return "start"
	}
	if !s.Fresh || s.Snapshot.ServiceError != "" {
		return "refresh"
	}
	control, status := corestatus.Control(*s.Snapshot, s.Locale, "", false, false)
	if status == "?" {
		return "refresh"
	}
	if control.Toggle.Enabled() && !control.Toggle.On {
		return "start"
	}
	return "done"
}

func (s SetupStatus) CanImport() bool {
	return s.Fresh && s.Snapshot.Installed
}

func (s SetupStatus) ResultFocus() string {
	if s.CanImport() {
		return "setup.import"
	}
	return "setup." + s.ResultAction()
}

func Running(s app.Snapshot) bool {
	return s.Installed && s.ServiceError == "" && s.Service.Active && s.Service.State == "active"
}

func (w *Model) CanInstall(unavailable bool, route, saved download.Config) bool {
	if w.Problem != "" && w.FailedKind != "save-network" {
		return false
	}
	if w.Step == Confirm {
		return w.Plan.BlockedReason == ""
	}
	if w.Step != Source || !w.SourceReady(unavailable) {
		return false
	}
	return w.LocalMode || route.ValidateForSave() == nil && (w.Specific || w.UpdateCheck.LatestVersion != "" || route != saved.Normalized())
}

func CompactSetup(width, columns, rows int) bool {
	return width < 34 || columns < frame.MinInstallColumns || rows < 6
}

// These are milestones, not navigation controls. Import is optional. A
// pre-existing configuration can already satisfy the middle milestone.
func (s SetupStatus) Steps(width int, installed bool) string {
	labels := []string{s.Locale.T("dashboard.setup.stepInstall"), s.Locale.T("dashboard.setup.stepProfile"), s.Locale.T("dashboard.setup.stepStart")}
	configured := s.Fresh && profileview.HasSaved(s.Snapshot.Profiles)
	running := installed && s.Fresh && Running(*s.Snapshot)
	done := []bool{installed, configured, running}
	active := !running
	remaining := width
	for i, label := range labels {
		sign, color := s.Icons.Prefix(widget.IconOff), theme.Muted
		if done[i] {
			sign, color = s.Icons.Prefix(widget.IconCheck), theme.Success
		} else if active {
			sign, color, active = s.Icons.Prefix(widget.IconOn), theme.Accent, false
		}
		labels[i] = theme.Render(sign+label, color, theme.Panel, false)
		remaining -= ansi.StringWidth(labels[i])
	}
	if remaining < 4 {
		return ""
	}
	link := func(n int) string {
		return " " + theme.Render(strings.Repeat("─", n-2), theme.Divider, theme.Panel, false) + " "
	}
	return labels[0] + link(remaining/2) + labels[1] + link(remaining-remaining/2) + labels[2]
}

func (w *Model) CancelLabel(locale i18n.Localizer) string {
	if w.Transfers.GeoStarted {
		return locale.T("dashboard.setup.cancelGeo")
	}
	return locale.T("dashboard.setup.cancelInstall")
}

// EntryTarget resolves an old focus against the current step. Preflight
// can discover an existing core while the user is on another page.
func (s SetupStatus) EntryTarget(w *Model, saved string, targets []layout.Region) layout.Region {
	switch {
	case w.Step == Result && w.Problem == "":
		saved = s.ResultFocus()
	case w.Step == Confirm && w.Focus == "back":
		saved = "setup.back"
	case w.Step == Source && w.Problem != "" && saved == "setup.install":
		saved = "setup.resolve"
	}
	if saved == "content" {
		return layout.Region{ID: saved}
	}
	if hit, ok := layout.Find(targets, saved); ok {
		return hit
	}
	id := "setup.install"
	switch w.Step {
	case Source:
		if corestatus.InstallIssue(*s.Snapshot, s.Locale) != "" {
			return layout.Region{ID: "content"}
		}
		if w.Problem != "" {
			id = "setup.resolve"
		}
	case Installing:
		return layout.Region{} // The scrolling progress view starts at its heading.
	case Result:
		id = s.ResultFocus()
		if w.Problem != "" {
			id = "setup.retry"
		}
	case Confirm:
		if w.Plan.BlockedReason != "" {
			id = "setup.back"
		}
	}
	if hit, ok := layout.Find(targets, id); ok {
		return hit
	}
	// Pending lookups keep focus on the disabled install button.
	return layout.Region{ID: id}
}

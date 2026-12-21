package tui

import (
	"context"
	"errors"
	"slices"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/tui/pages/profiles/overrides"
)

func TestProfileCustomizationDirtyTracksRuleReversalsAndNewSavedBaseline(t *testing.T) {
	const alreadySaved = "DOMAIN,saved.example.invalid,DIRECT"
	const added = "DOMAIN,another.example.invalid,DIRECT"
	for _, loadChanges := range []bool{false, true} {
		name := "empty"
		if loadChanges {
			name = "existing edits"
		}
		t.Run(name, func(t *testing.T) {
			m, backend := customizationFixtureModel(t)
			if loadChanges {
				backend.saved.Edits.Rules.Prepend = []string{alreadySaved}
			}
			m, _ = update(m, tea.WindowSizeMsg{Width: 128, Height: 36})
			m = acceptCustomizationFixture(t, m, m.openProfileCustomizationPage(backend.snapshot.Applied, "", "rules"))
			clickJob := func(id string) {
				t.Helper()
				var cmd tea.Cmd
				m, cmd = click(m, findTarget(t, m, id))
				m = acceptCustomizationFixture(t, m, cmd)
			}
			checkDirty := func(want bool) {
				t.Helper()
				c := &m.profileDialogs.customization
				status, _ := m.customizationStatus()
				if c.Dirty != want || c.canSave() != want || hasAction(m.targets, customSave) != want || (status == m.tr("customization.dirty")) != want {
					t.Fatalf("dirty=%v canSave=%v status=%q, want dirty=%v", c.Dirty, c.canSave(), status, want)
				}
			}
			reverseDeletion := func(wantDirty bool) {
				t.Helper()
				index := slices.IndexFunc(m.profileDialogs.customization.Rules(), func(row mihomo.RuleRow) bool { return row.Text == "MATCH,DIRECT" })
				clickJob(overrides.RuleActions.ID("remove", index))
				checkDirty(true)
				clickJob(overrides.RuleActions.ID("restore", index))
				checkDirty(wantDirty)
			}
			checkDirty(false)
			reverseDeletion(false)
			m.profileDialogs.customization.incremental.rule.SetValue("another.example.invalid")
			m.layout()
			clickJob(incrementalPrepend)
			checkDirty(true)
			reverseDeletion(true)
			if got := m.profileDialogs.customization.Draft.Edits.Rules.Prepend; got[0] != added || backend.saveCount != 0 {
				t.Fatalf("restoring a rule discarded or saved another edit: %v", got)
			}
			clickJob(customSave)
			if m.form != "" {
				t.Fatal("saving should close the editor before reopening its new baseline")
			}
			m = acceptCustomizationFixture(t, m, m.openProfileCustomizationPage(backend.snapshot.Applied, "", "rules"))
			checkDirty(false)
			reverseDeletion(false)
			if got := backend.saved.Edits.Rules.Prepend; got[0] != added || backend.saveCount != 1 {
				t.Fatalf("preview changed the saved edit or needed another Save: %v, %d saves", got, backend.saveCount)
			}
		})
	}
}

func TestProfileCustomizationDirtyTracksAuthoredYAMLAndPreservesRuleOrder(t *testing.T) {
	const first = "DOMAIN,first.example.invalid,DIRECT"
	const second = "DOMAIN,second.example.invalid,REJECT"
	const remove1 = "DOMAIN,stale1.example.invalid,DIRECT"
	const remove2 = "DOMAIN,stale2.example.invalid,DIRECT"
	m, backend := customizationFixtureModel(t)
	backend.saved.Edits.Rules.Prepend = []string{first, second}
	backend.saved.Edits.Rules.Remove = []string{remove1, remove2}
	m, _ = update(m, tea.WindowSizeMsg{Width: 128, Height: 36})
	previewYAML := func(source string, wantDirty bool) {
		t.Helper()
		m, _ = click(m, otherIncrementalModeTab(t, m))
		m, _ = update(m, tea.KeyPressMsg{Code: 'g', Mod: tea.ModCtrl})
		m, _ = update(m, tea.PasteMsg{Content: source})
		if !m.profileDialogs.customization.hasUnstagedYAML() {
			t.Fatal("the text editor must retain its unstaged YAML until preview")
		}
		var cmd tea.Cmd
		m, cmd = click(m, otherIncrementalModeTab(t, m))
		m = acceptCustomizationFixture(t, m, cmd)
		if c := &m.profileDialogs.customization; c.hasUnstagedYAML() || c.Dirty != wantDirty || c.canSave() != wantDirty {
			t.Fatalf("dirty=%v, want %v after previewing %s", c.Dirty, wantDirty, source)
		}
	}
	const unorderedRemove = "remove: ['" + remove2 + "', '" + remove1 + "']\n"
	const samePrepend = "prepend: ['" + first + "', '" + second + "']\n"
	original := "# originally saved\n" + unorderedRemove + samePrepend + "append: []\n"
	// Start with real authored YAML, not a generated template.
	backend.saved.Documents.Rules = original
	m = acceptCustomizationFixture(t, m, m.openProfileCustomizationPage(backend.snapshot.Applied, "", "rules"))
	previewYAML("# changed comment, same recipe\n"+unorderedRemove+samePrepend+"append: []\n", true)
	previewYAML(unorderedRemove+"prepend: ['"+second+"', '"+first+"']\n", true)
	previewYAML(original, false)
	if got := m.profileDialogs.customization.Draft.Edits.Rules.Prepend; !slices.Equal(got, []string{first, second}) {
		t.Fatalf("authored rule order was not restored: %v", got)
	}
	if backend.saveCount != 0 {
		t.Fatal("previewing equivalent or reordered rules should not save")
	}
}

type customizationDirtyFailureBackend struct {
	*customizationFixtureBackend
	previewErr, saveErr error
}

func (b *customizationDirtyFailureBackend) PreviewProfileCustomization(ctx context.Context, draft app.ProfileCustomization) (app.ProfileCustomization, error) {
	if b.previewErr != nil {
		return app.ProfileCustomization{}, b.previewErr
	}
	return b.customizationFixtureBackend.PreviewProfileCustomization(ctx, draft)
}

func (b *customizationDirtyFailureBackend) SaveProfileCustomization(ctx context.Context, draft app.ProfileCustomization) (app.ProfileCustomization, error) {
	if b.saveErr != nil {
		return app.ProfileCustomization{}, b.saveErr
	}
	return b.customizationFixtureBackend.SaveProfileCustomization(ctx, draft)
}

func TestProfileCustomizationDirtySurvivesFailedJobsAndInvalidYAML(t *testing.T) {
	m, fixture := customizationFixtureModel(t)
	backend := &customizationDirtyFailureBackend{customizationFixtureBackend: fixture}
	m.backend = backend
	m, _ = update(m, tea.WindowSizeMsg{Width: 128, Height: 36})
	m = acceptCustomizationFixture(t, m, m.openProfileCustomizationPage(backend.snapshot.Applied, "", "rules"))
	m.profileDialogs.customization.incremental.rule.SetValue("unsaved.example.invalid")
	m.layout()
	m, cmd := click(m, findTarget(t, m, incrementalPrepend))
	m = acceptCustomizationFixture(t, m, cmd)
	saved := m.profileDialogs.customization.Saved
	failedClick := func(id string) {
		t.Helper()
		var cmd tea.Cmd
		m, cmd = click(m, findTarget(t, m, id))
		result, ok := profileJobMessage(t, cmd).(customizationResult)
		if !ok || result.err == nil {
			t.Fatal("expected the simulated job failure")
		}
		m, _ = update(m, result)
		c := &m.profileDialogs.customization
		if !c.Dirty || c.Saved != saved || len(c.Draft.Edits.Rules.Prepend) != 1 || len(c.Draft.Edits.Rules.Remove) != 0 || m.failure == "" || backend.saveCount != 0 {
			t.Fatal("a failed job changed the baseline or cleared the existing staged draft")
		}
	}
	backend.previewErr = errors.New("fixture preview failed")
	failedClick(overrides.RuleActions.ID("remove", 1))
	backend.previewErr = nil
	backend.saveErr = errors.New("fixture save failed")
	failedClick(customSave)

	m, _ = click(m, otherIncrementalModeTab(t, m))
	m, _ = update(m, tea.KeyPressMsg{Code: 'g', Mod: tea.ModCtrl})
	const invalidYAML = "remove: [null]\n"
	m, _ = update(m, tea.PasteMsg{Content: invalidYAML})
	m, _ = click(m, findTarget(t, m, customSave))
	c := &m.profileDialogs.customization
	if m.busy || m.failure == "" || !c.Dirty || c.Saved != saved || !c.hasUnstagedYAML() || c.incremental.yaml.Value() != invalidYAML || backend.saveCount != 0 {
		t.Fatal("invalid YAML should remain visible without changing the saved baseline or underlying staged draft")
	}
}

func TestProfileCustomizationLatePreviewCannotReplaceReopenedSession(t *testing.T) {
	m, b := customizationFixtureModel(t)
	open := func() {
		m = acceptCustomizationFixture(t, m, m.openProfileCustomization(b.snapshot.Applied, "profile.0"))
	}
	open()
	edits := m.profileDialogs.customization.Draft.Edits
	edits.Rules.Prepend = []string{"DOMAIN,late.invalid,DIRECT"}
	pending := profileJobMessage(t, m.updateCustomizationEdits(edits))
	// The same subscription can be reopened with the same token before delivery.
	open()
	m, _ = update(m, pending)
	c := &m.profileDialogs.customization
	if m.busy || c.Dirty || c.canSave() || len(c.Draft.Edits.Rules.Prepend) != 0 || b.saveCount != 0 {
		t.Fatal("a previous workspace's response replaced the new session")
	}
}

func TestProfileCustomizationCancelAndEscapeUseTheSameDiscardGuard(t *testing.T) {
	for _, tc := range []struct {
		page string
		esc  bool
	}{{"rules", true}, {"proxies", false}, {"groups", true}} {
		t.Run(tc.page, func(t *testing.T) {
			m, fixture := customizationFixtureModel(t)
			m, _ = update(m, tea.WindowSizeMsg{Width: 120, Height: 34})
			start := func() {
				m = acceptCustomizationFixture(t, m, m.openProfileCustomizationPage(fixture.snapshot.Applied, "", tc.page))
				m, _ = click(m, otherIncrementalModeTab(t, m))
			}
			cancel := func() {
				if tc.esc {
					m, _ = update(m, special(tea.KeyEscape))
				} else {
					m, _ = click(m, findTarget(t, m, customBack))
				}
			}
			start()
			cancel()
			if m.form != "" || fixture.saveCount != 0 {
				t.Fatal("clean Advanced should close without confirmation or persistence")
			}
			start()
			const raw = "append: [\n"
			m, _ = update(m, tea.KeyPressMsg{Code: 'g', Mod: tea.ModCtrl})
			m, _ = update(m, tea.PasteMsg{Content: raw})
			cancel()
			c := &m.profileDialogs.customization
			if c.Page.Name != "confirm" || c.Page.Focus != customBack || m.busy {
				t.Fatal("dirty Advanced should ask safely before discarding, without submitting its YAML")
			}
			m, _ = update(m, ctrlC())
			if m.ctrlQuit.hint != ctrlCDiscardHint {
				t.Fatal("Ctrl+C lost the YAML draft behind the discard confirmation")
			}
			m, _ = update(m, special(tea.KeyEnter))
			c = &m.profileDialogs.customization
			if c.Page.Name != tc.page || c.incremental.mode != incrementalYAMLMode || c.incremental.yaml.Value() != raw || !c.hasUnstagedYAML() {
				t.Fatal("canceling the confirmation should resume editing with the original draft")
			}
			cancel()
			m, _ = click(m, findTarget(t, m, customSave))
			if m.form != "" || fixture.saveCount != 0 || len(m.notification.Items) != 0 {
				t.Fatal("confirmed discard should close without persistence or a success notice")
			}
		})
	}
}

func TestProfileCustomizationProtectsUnaddedFormInput(t *testing.T) {
	for _, tc := range []struct{ page, field string }{
		{"rules", incrementalRuleContent}, {"proxies", incrementalLinks},
		{"groups", incrementalGroupName}, {"groups", incrementalMembers},
	} {
		t.Run(tc.field, func(t *testing.T) {
			m, b := customizationFixtureModel(t)
			m = acceptCustomizationFixture(t, m, m.openProfileCustomizationPage(b.snapshot.Applied, "", tc.page))
			m, _ = click(m, findTarget(t, m, tc.field))
			if tc.field == incrementalMembers {
				m, _ = update(m, special(tea.KeyTab))
				m, _ = update(m, special(tea.KeySpace))
				m, _ = update(m, special(tea.KeyEscape))
			} else {
				m, _ = update(m, tea.PasteMsg{Content: "draft"})
			}
			m, _ = update(m, special(tea.KeyEscape))
			for range 2 {
				c := &m.profileDialogs.customization
				if c.Page.Name != "confirm" || c.Page.Focus != customBack || c.Confirmation != "discard" {
					t.Fatal("unadded input was discarded without a safe confirmation")
				}
				m, _ = update(m, ctrlC())
				if m.ctrlQuit.hint != ctrlCDiscardHint {
					t.Fatal("Ctrl+C did not recognize the unsaved form")
				}
				m, _ = update(m, special(tea.KeyEnter))
				if c.Page.Name != tc.page || !c.incremental.hasUnaddedInput() {
					t.Fatal("returning to the form lost the input")
				}
				m, _ = click(m, findTarget(t, m, customBack))
			}
			m, _ = click(m, findTarget(t, m, customSave))
			if m.form != "" || b.saveCount != 0 {
				t.Fatal("confirmed discard should close without saving")
			}
		})
	}
}

func TestProfileCustomizationSaveKeepsUnaddedInputAcrossTabs(t *testing.T) {
	m, b := customizationFixtureModel(t)
	m = acceptCustomizationFixture(t, m, m.openProfileCustomizationPage(b.snapshot.Applied, "", "proxies"))
	m, _ = click(m, findTarget(t, m, incrementalLinks))
	m, _ = update(m, tea.PasteMsg{Content: "socks5://192.0.2.1:1080#A"})
	m, cmd := click(m, findTarget(t, m, incrementalAppend))
	m = acceptCustomizationFixture(t, m, cmd)
	const pending = "socks5://192.0.2.1:1081#B"
	m, _ = click(m, findTarget(t, m, incrementalLinks))
	m, _ = update(m, tea.PasteMsg{Content: pending})
	check := func(focus string) {
		t.Helper()
		c := &m.profileDialogs.customization
		if m.form != customizationForm || m.busy || b.saveCount != 0 || m.failure != m.incrementalLabel("pending_add") ||
			c.Page.Focus != focus || c.incremental.links.Value() != pending || len(c.Draft.Edits.Proxies) != 1 {
			t.Fatal("saving should preserve pending input and explain how to resolve it")
		}
	}
	m, _ = click(m, findTarget(t, m, customSave))
	check(incrementalLinks)
	m, _ = click(m, otherIncrementalModeTab(t, m))
	m.profileDialogs.customization.incremental.yaml.MoveToEnd()
	m, _ = update(m, tea.PasteMsg{Content: "# draft\n"})
	text := m.profileDialogs.customization.incremental.yaml.Value()
	m, _ = update(m, tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl})
	check(incrementalFormTab)
	if !m.profileDialogs.customization.hasUnstagedYAML() || m.profileDialogs.customization.incremental.yaml.Value() != text {
		t.Fatal("blocking the save discarded YAML changes")
	}
}

func TestProfileCustomizationDistinguishesTemplateFromNewDraft(t *testing.T) {
	m, b := customizationFixtureModel(t)
	m = acceptCustomizationFixture(t, m, m.openProfileCustomizationPage(b.snapshot.Applied, "", "rules"))
	m, _ = click(m, findTarget(t, m, incrementalRuleContent))
	m, _ = update(m, tea.PasteMsg{Content: "rule.example.invalid"})
	m, cmd := click(m, findTarget(t, m, incrementalPrepend))
	m = acceptCustomizationFixture(t, m, cmd)
	m, cmd = click(m, findTarget(t, m, overrides.RuleActions.ID("remove", 0)))
	m = acceptCustomizationFixture(t, m, cmd)
	e := &m.profileDialogs.customization.incremental
	if e.rule.Value() == "" || m.ctrlCHasDraft() {
		t.Fatal("a retained template counted as an unadded rule after undoing the addition")
	}
	m, _ = click(m, findTarget(t, m, incrementalRuleContent))
	m, _ = update(m, tea.PasteMsg{Content: ".new"})
	if !m.ctrlCHasDraft() {
		t.Fatal("modifying a retained template did not start a new draft")
	}
	m, _ = update(m, special(tea.KeyEscape))
	if m.profileDialogs.customization.Page.Name != "confirm" {
		t.Fatal("Escape dropped edits to the retained template")
	}
}

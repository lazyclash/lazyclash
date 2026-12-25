package tui

import (
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/profile"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/pages/profiles"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

func TestProfileFormsShareFieldAndActionLayout(t *testing.T) {
	for _, language := range []string{i18n.English, i18n.Chinese} {
		t.Run(language, func(t *testing.T) {
			var createWidth int
			for _, form := range []string{"profile-create", "profile-settings"} {
				t.Logf("checking %s", form)
				m := profilesPreview(false)
				m.locale, m.width, m.height = i18n.New(language), 160, 45
				title := m.tr("profiles.create_title")
				if form == "profile-create" {
					m.openProfileCreate()
				} else {
					m = openSettingsForTest(t, m, "Everyday")
					title = m.tr("profile_settings.title")
				}
				m.profileDialogs.fields.name.SetValue("Sample")
				m.profileDialogs.fields.description.SetValue("Work")
				m.profileDialogs.fields.source.SetValue("https://example.invalid/sub")
				m.profileDialogs.fields.userAgent.SetValue("Test/1.0")
				m.layout()
				source := findTarget(t, m, "profile-create.source")
				description := findTarget(t, m, "profile-create.description")
				right := source.X + source.W
				fields := []string{"profile-create.name", description.ID, source.ID, "profile-create.user-agent", "profile-create.timeout"}
				nameLabel := m.tr("profile_settings.name")
				descriptionLabel, agentLabel := m.tr("profiles.description"), "User-Agent"
				nextY := 0
				for _, id := range fields {
					field := findTarget(t, m, id)
					if field.X != source.X || field.W != source.W || field.Y < nextY {
						t.Fatalf("editor did not occupy its full row in visual order: %+v, minimum Y %d", field, nextY)
					}
					nextY = field.Y + field.H
				}
				if form == "profile-create" {
					createWidth = source.W
				} else if source.W != createWidth {
					t.Fatalf("settings field width %d differs from creation width %d", source.W, createWidth)
				}
				save := findTarget(t, m, "profile-create.save")
				cancel := findTarget(t, m, "profile-create.cancel")
				if save.Y != cancel.Y || save.X+save.W != right {
					t.Fatalf("primary action did not end the footer row: %+v / %+v", cancel, save)
				}
				if cancel.X+cancel.W != save.X {
					t.Fatalf("unexpected button before submit: %+v / %+v", cancel, save)
				}

				view, _ := m.renderProfileForm("")
				rows := strings.Split(ansi.Strip(view), "\n")
				titleY := slices.IndexFunc(rows, func(row string) bool { return strings.TrimSpace(row) == title })
				if titleY < 0 {
					t.Fatal("missing dialog title")
				}
				agent := findTarget(t, m, "profile-create.user-agent")
				name := findTarget(t, m, "profile-create.name")
				for _, tc := range []struct {
					hit   layout.Region
					label string
				}{
					{name, nameLabel},
					{description, descriptionLabel},
					{source, m.tr("profile_settings.address") + " * ⓘ"},
					{agent, agentLabel + " ⓘ"},
				} {
					top := strings.TrimSpace(rows[tc.hit.Y])
					left := "╭─ " + tc.label + " "
					want := left + strings.Repeat("─", tc.hit.W-ansi.StringWidth(left)-1) + "╮"
					if tc.hit.H != 3 || top != want {
						t.Fatalf("unexpected %s field heading for %s: %q", form, tc.hit.ID, top)
					}
				}
				for _, hit := range []layout.Region{source, agent} {
					icon := findTarget(t, m, layout.TooltipPrefix+hit.ID)
					if icon.Y != hit.Y || ansi.Cut(rows[icon.Y], icon.X, icon.X+icon.W) != "ⓘ" {
						t.Fatalf("help target missed the embedded icon for %s", hit.ID)
					}
				}
				if strings.Contains(view, "Tab") || strings.Contains(view, "Esc") {
					t.Fatal("dialog repeats keyboard shortcuts from the global hint bar")
				}
				if !strings.Contains(rows[save.Y-1], "──") {
					t.Fatal("missing separator above the action bar")
				}
				screen := uv.NewScreenBuffer(m.width, m.height)
				uv.NewStyledString(m.View().Content).Draw(screen, screen.Bounds())
				for y := titleY; y < save.Y; y++ {
					for x := source.X; x < right; x++ {
						cell := screen.CellAt(x, y)
						if cell.Content == " " {
							want := cell.Style
							want.Bg = lipgloss.Color(modalBackground)
							if !cell.Style.Equal(&want) {
								t.Fatalf("blank cell at %d,%d lost the modal surface", x, y)
							}
						}
					}
				}
				m, _ = click(m, description)
				if m.focus != description.ID {
					t.Fatalf("clicking description focused %q", m.focus)
				}
				m, _ = click(m, cancel)
				if m.form != "" || m.busy {
					t.Fatal("clicking Cancel should dismiss the draft")
				}
			}
		})
	}
}

func TestProfileFloatingLabels(t *testing.T) {
	for _, language := range []string{i18n.English, i18n.Chinese} {
		for _, form := range []string{"profile-create", "profile-settings"} {
			t.Run(language+"/"+form, func(t *testing.T) {
				m := profilesPreview(false)
				m.locale = i18n.New(language)
				if form == "profile-create" {
					m.openProfileCreate()
				} else {
					m = openSettingsForTest(t, m, "Everyday")
				}
				m.profileDialogs.fields.source.SetValue("https://example.invalid/sub")
				for _, tc := range []struct {
					field     int
					key, hint string
				}{
					{profileCreateName, "profile_settings.name", ""},
					{profileCreateDescription, "profiles.description", ""},
					{profileCreateUserAgent, "profile_settings.user_agent", profile.DefaultSourceUserAgent()},
					{profileCreateSource, "profile_settings.address", ""},
				} {
					input := m.profileDialogs.fields.input(tc.field)
					input.Reset()
					label := m.tr(tc.key)
					if tc.field == profileCreateSource {
						label += " *"
					}
					check := func(floating bool, hint string) {
						t.Helper()
						block := m.profileFormField(tc.field, 60, 12)
						top := ansi.Strip(block.Lines[0])
						row := strings.TrimSpace(strings.Trim(ansi.Strip(block.Lines[1]), "│"))
						if len(block.Lines) != 3 || strings.Contains(top, label) != floating || row != hint {
							t.Fatalf("%s floating=%t, want hint %q, got %q / %q", label, floating, hint, top, row)
						}
						if strings.HasSuffix(label, " *") {
							screen := uv.NewScreenBuffer(60, 3)
							uv.NewStyledString(strings.Join(block.Lines, "\n")).Draw(screen, screen.Bounds())
							x, y := 2, 1
							if floating {
								x, y = 3, 0
							}
							star := screen.CellAt(x+ansi.StringWidth(label)-1, y)
							if star.Content != "*" || star.Style.Fg != lipgloss.Color(theme.Error) {
								t.Fatalf("missing red marker for %s, floating=%v", label, floating)
							}
						}
						if !floating && (top != "╭"+strings.Repeat("─", 58)+"╮" || hasAction(block.Targets, layout.TooltipPrefix+profileCreateFieldID(tc.field))) {
							t.Fatalf("%s retained a heading or help target", label)
						}
					}
					m.profileCreateSetField(profileCreateSave)
					check(false, label)
					m.profileCreateSetField(tc.field)
					check(true, tc.hint)
					m.profileCreateSetField(profileCreateSave)
					check(false, label)
					if input.Value() != "" {
						t.Fatal("placeholder became a value")
					}
				}
			})
		}
	}
}

func TestProfileInputLabelFollowsFocusAndValidation(t *testing.T) {
	m := profilesPreview(false)
	m.locale, m.width, m.height = i18n.New(i18n.Chinese), 80, 24
	m.openProfileCreate()
	check := func(edge, label string) {
		t.Helper()
		m.layout()
		hit := findTarget(t, m, "profile-create.source")
		screen := uv.NewScreenBuffer(m.width, m.height)
		uv.NewStyledString(m.View().Content).Draw(screen, screen.Bounds())
		corner, title := screen.CellAt(hit.X, hit.Y), screen.CellAt(hit.X+3, hit.Y)
		if corner.Content != "╭" || title.Content != "订" || corner.Style.Fg != lipgloss.Color(edge) || title.Style.Fg != lipgloss.Color(label) {
			t.Fatalf("unexpected source frame: %v / %v", corner, title)
		}
	}
	check(theme.Accent, theme.Accent)
	m.profileDialogs.fields.source.SetValue("https://example.invalid/sub")
	m.profileCreateSetField(profileCreateName)
	check(theme.Border, theme.Muted)
	m.profileDialogs.fields.source.Reset()
	m.profileSourceError("订阅地址无效")
	check(theme.Error, theme.Error)
}

func TestProfileCreateShortWindowPlacesMatchesBelowSource(t *testing.T) {
	m := profilesPreview(false)
	m.width, m.height = 40, 16
	m.openProfileCreate()
	m.profileDialogs.fields.source.SetValue("~/sub")
	m.paths = profiles.Completion{Active: true, Index: 1, Matches: []profiles.PathMatch{{Label: "sub-a.yaml", Path: "~/sub-a.yaml"}, {Label: "sub-b.yaml", Path: "~/sub-b.yaml"}}}
	m.layout()
	source := findTarget(t, m, "profile-create.source")
	save := findTarget(t, m, "profile-create.save")
	rows := strings.Split(ansi.Strip(m.screen), "\n")
	firstMatch := source.Y + source.H
	if !strings.HasPrefix(strings.TrimSpace(rows[source.Y]), "╭─ "+m.tr("profile_settings.local_path")+" * ") {
		t.Fatal("New local subscription has the wrong source label")
	}
	if firstMatch >= save.Y || !strings.Contains(rows[firstMatch], ".yaml") || !strings.Contains(strings.Join(rows[firstMatch:save.Y], "\n"), "› sub-b.yaml") {
		t.Fatalf("short window hid the selected completion or the actions:\n%s", strings.Join(rows, "\n"))
	}
	for _, hit := range m.targets {
		if hit.ID == "profile-create.user-agent" {
			t.Fatal("local source retained a User-Agent field")
		}
	}
	m, _ = update(m, special(tea.KeyTab))
	if m.profileDialogs.fields.source.Value() != "~/sub-b.yaml" || m.focus != source.ID {
		t.Fatal("Tab did not complete the visible selection into the source field")
	}
}

func TestProfileCreateNarrowWindowStacksCompleteFields(t *testing.T) {
	m := profilesPreview(false)
	m.locale, m.width, m.height = i18n.New(i18n.Chinese), 36, 40
	m.openProfileCreate()
	m.layout()
	fields := []string{"profile-create.name", "profile-create.description", "profile-create.source", "profile-create.user-agent"}
	source := findTarget(t, m, fields[0])
	nextY := source.Y
	for _, id := range fields {
		hit := findTarget(t, m, id)
		if hit.X != source.X || hit.W != source.W || hit.Y < nextY {
			t.Fatalf("field %s did not stack across the available width: %+v", id, hit)
		}
		nextY = hit.Y + hit.H
	}

	m.profileCreateSetField(profileCreateName)
	m, _ = update(m, tea.WindowSizeMsg{Width: 36, Height: 14})
	save := findTarget(t, m, "profile-create.save")
	m, _ = update(m, special(tea.KeyPgDown))
	if hasAction(m.targets, source.ID) || findTarget(t, m, save.ID).Y != save.Y {
		t.Fatal("paging down should move the fields while keeping the action bar in place")
	}
	m, _ = update(m, special(tea.KeyPgUp))
	for _, id := range fields {
		focused := findTarget(t, m, id)
		if m.focus != id || m.View().Cursor == nil {
			t.Fatalf("short layout lost its active editor %s: %+v", id, focused)
		}
		edges := map[int]bool{}
		for _, hit := range m.targets {
			if !slices.Contains(fields, hit.ID) {
				continue
			}
			if hit.InputWidth == 0 {
				t.Fatalf("short layout exposed a clipped field while editing %s: %+v", id, hit)
			}
			edges[hit.Y], edges[hit.Y+hit.H-1] = true, true
		}
		for y, row := range strings.Split(ansi.Strip(m.screen), "\n") {
			frame := ansi.Cut(row, source.X, source.X+source.W)
			if (strings.HasPrefix(frame, "╭─") || strings.HasPrefix(frame, "╰─")) && !edges[y] {
				t.Fatalf("short layout painted a detached field border while editing %s: %q", id, frame)
			}
		}
		m, _ = update(m, special(tea.KeyTab))
	}
}

func TestProfilePageUpFitsPreviousFields(t *testing.T) {
	m := profilesPreview(false)
	m.locale = i18n.New(i18n.English)
	m.openProfileCreate()
	m.profileDialogs.fields.source.SetValue("https://example.invalid/sub")
	m.profileCreateSetField(profileCreateName)
	// At this width the address needs a separate label. The first page
	// fits two editors, but the second can only show the address.
	m.profileFormBody(20, 6)
	m.profileCreateKey(special(tea.KeyPgDown))
	body, _ := m.profileFormBody(20, 6)
	if !hasAction(body.Targets, "profile-create.source") || hasAction(body.Targets, "profile-create.description") {
		t.Fatal("Page Down should start at the address")
	}
	m.profileCreateKey(special(tea.KeyPgUp))
	body, _ = m.profileFormBody(20, 6)
	if !hasAction(body.Targets, "profile-create.name") || !hasAction(body.Targets, "profile-create.description") {
		t.Fatal("Page Up did not return to both preceding fields")
	}
}

func TestProfileModalShortFieldKeepsLabelAndError(t *testing.T) {
	for _, lang := range []string{i18n.English, i18n.Chinese} {
		m := profilesPreview(false)
		m.locale = i18n.New(lang)
		m.openProfileCreate()
		for _, invalid := range []bool{false, true} {
			if invalid {
				m.profileSourceError("Invalid")
			}
			field := m.profileFormField(profileCreateSource, 20, 4)
			text := ansi.Strip(strings.Join(field.Lines, "\n"))
			if len(field.Lines) > 4 || !strings.Contains(text, m.tr("profile_settings.address")) ||
				strings.Contains(text, m.tr("profiles.source_rule")) || strings.HasSuffix(text, "Invalid") != invalid {
				t.Fatalf("unexpected narrow subscription input: %q", text)
			}
		}
	}
}

func TestProfileModalHelpPreservesAddressDraft(t *testing.T) {
	const secret = "private-draft-value"
	m := profilesPreview(true)
	m.width, m.height = 80, 24
	fields := &m.profileDialogs.fields
	fields.source.SetValue("https://example.invalid/" + secret)
	fields.privateDraft = true
	m.layout()
	for _, field := range []int{profileCreateDescription, profileCreateSource, profileCreateUserAgent, profileCreateTimeout, profileCreateProxyUpdates} {
		m, _ = update(m, special(tea.KeyTab))
		if field == profileCreateDescription {
			continue
		}
		id := profileCreateFieldID(field)
		icon := findTarget(t, m, layout.TooltipPrefix+id)
		m, _ = update(m, special(tea.KeyF1))
		if m.focus != id || m.tooltip.open != icon.ID || m.profileDialogs.fields.source.Value() != "https://example.invalid/"+secret {
			t.Fatalf("help for %s changed focus or modified the address", id)
		}
		m, _ = update(m, special(tea.KeyEsc))
		if m.form != "profile-settings" || m.tooltip.open != "" {
			t.Fatal("Escape closed the profile instead of its help")
		}
	}
	m.profileDialogs.fields.source.SetValue(secret)
	m, _ = clickTarget(t, m, "profile-create.save")
	source := findTarget(t, m, "profile-create.source")
	rows := strings.Split(ansi.Strip(m.screen), "\n")
	if m.focus != source.ID || m.failure == "" || !strings.Contains(rows[source.Y+source.H], m.failure) || !strings.Contains(rows[source.Y+1], secret) || m.View().Cursor == nil {
		t.Fatal("failed Save should focus the visible draft and place the error below it")
	}
}

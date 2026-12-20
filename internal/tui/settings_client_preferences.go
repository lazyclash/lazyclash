package tui

import (
	"slices"
	"strconv"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/preferences"
	settingspage "github.com/nelvko/lazyclash/internal/tui/pages/settings"
)

const clientPreferenceForm = "client-preference"

type clientSettingSaved struct {
	id    uint64
	value preferences.ClientSettings
	err   error
}

type clientPreferenceDraft struct {
	id, invalid, returnFocus string
	keys                     []preferences.ClientSetting
	inputs                   []textinput.Model
}

var clientSettings = map[string][2]preferences.ClientSetting{
	settingspage.SubscriptionsID: {preferences.SubscriptionUserAgent, preferences.SubscriptionTimeout},
	settingspage.DelayID:         {preferences.ManualDelayEndpoint, preferences.ManualDelayTimeout},
}

var clientSettingPlaceholders = map[preferences.ClientSetting]string{
	preferences.SubscriptionUserAgent: preferences.ClientSettings{}.UserAgent(),
	preferences.SubscriptionTimeout:   strconv.Itoa(preferences.DefaultSubscriptionSeconds),
	preferences.ManualDelayEndpoint:   preferences.ClientSettings{}.DelayURL(),
	preferences.ManualDelayTimeout:    strconv.Itoa(preferences.DefaultManualDelaySeconds),
}

func (m *Model) openClientSetting(id string) tea.Cmd {
	pair, ok := clientSettings[id]
	if !ok {
		return nil
	}
	return m.openClientPreferences(id, []preferences.ClientSetting{pair[0], pair[1]})
}

func (m *Model) openAdvancedSettings() tea.Cmd {
	return m.openClientPreferences(settingspage.AdvancedID, []preferences.ClientSetting{
		preferences.SubscriptionUserAgent,
		preferences.SubscriptionTimeout,
		preferences.ManualDelayEndpoint,
		preferences.ManualDelayTimeout,
	})
}

func (m *Model) openClientPreferences(id string, keys []preferences.ClientSetting) tea.Cmd {
	if len(keys) == 0 || m.busy || m.quitting || m.page != "settings" {
		return nil
	}
	d := clientPreferenceDraft{id: id, keys: slices.Clone(keys), returnFocus: settingspage.AdvancedID,
		inputs: make([]textinput.Model, len(keys))}
	for i, key := range d.keys {
		input := textinput.New()
		input.CharLimit = 8192
		input.Placeholder = clientSettingPlaceholders[key]
		input.SetValue(m.snapshot.ClientSettings.Value(key))
		d.inputs[i] = input
	}
	m.clientSetting, m.form, m.failure, m.hover = d, clientPreferenceForm, "", ""
	return m.focusFormInput(string(keys[0]))
}

func (m *Model) clientEdits() []preferences.ClientEdit {
	d := &m.clientSetting
	var edits []preferences.ClientEdit
	for i, key := range d.keys {
		if value := d.inputs[i].Value(); value != m.snapshot.ClientSettings.Value(key) {
			edits = append(edits, preferences.ClientEdit{Key: key, Value: value})
		}
	}
	return edits
}

func (m *Model) saveClientSetting() tea.Cmd {
	edits := m.clientEdits()
	next, invalid, err := m.snapshot.ClientSettings.Apply(edits...)
	if err != nil {
		m.failure, m.clientSetting.invalid = m.localizeError(err), string(invalid)
		return m.focusFormInput(string(invalid))
	}
	if next == m.snapshot.ClientSettings {
		m.closeClientSetting()
		return nil
	}
	ctx := m.newJob(clientPreferenceForm)
	id, backend := m.id, m.backend
	return func() tea.Msg {
		saved, err := backend.SaveClientSettings(ctx, edits...)
		return clientSettingSaved{id, saved, err}
	}
}

func (m *Model) closeClientSetting() {
	focus := m.clientSetting.returnFocus
	if focus == "" {
		focus = m.clientSetting.id
	}
	m.form, m.failure, m.focus, m.hover = "", "", focus, ""
	m.clientSetting = clientPreferenceDraft{}
	m.revealContentFocus()
}

func (v clientSettingSaved) preferenceJobID() uint64 { return v.id }

func (v clientSettingSaved) applyPreference(m *Model) tea.Cmd {
	if v.err != nil {
		m.failure, m.clientSetting.invalid = m.localizeError(v.err), ""
		return nil
	}
	m.snapshot.ClientSettings = v.value
	m.closeClientSetting()
	return nil
}

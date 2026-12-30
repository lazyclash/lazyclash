package profiles

import (
	"crypto/sha256"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
)

const pasteTimeout = 15 * time.Second

type PasteTimeout struct{ Deadline time.Time }

type InputAction struct {
	Command tea.Cmd
	Focus   string
	Import  bool
}

func (m *Model) InputKey(key tea.KeyPressMsg) (InputAction, bool) {
	m.FocusURL()
	switch key.String() {
	case "tab", "shift+tab":
		m.Blur()
		return InputAction{}, false
	case "esc":
		m.Blur()
		return InputAction{Focus: "profiles.add"}, true
	case "enter":
		return InputAction{Import: !key.IsRepeat}, true
	}
	m.PasteDeadline, m.PasteUnavailable = time.Time{}, false
	var cmd tea.Cmd
	m.URL, cmd = m.URL.Update(key)
	if m.URL.Value() != m.URLErrorValue {
		m.ClearValidation()
	}
	return InputAction{Command: cmd}, true
}

func (m *Model) FocusURL() tea.Cmd {
	m.Editing = true
	return m.URL.Focus()
}

func (m *Model) Blur() {
	m.Editing = false
	m.URL.Blur()
}

func (m *Model) ClearValidation() {
	m.URLError, m.URLErrorValue = "", ""
}

// Remember the insertion point without retaining another copy of the URL.
type pasteTarget struct {
	position int
	digest   [sha256.Size]byte
}

func (m *Model) currentPasteTarget() pasteTarget {
	return pasteTarget{m.URL.Position(), sha256.Sum256([]byte(m.URL.Value()))}
}

func (m *Model) PasteTargetUnchanged() bool {
	return m.pasteTarget == m.currentPasteTarget()
}

func (m *Model) RequestPaste() tea.Cmd {
	focus := m.FocusURL()
	if !m.PasteDeadline.IsZero() {
		return focus
	}
	m.PasteUnavailable = false
	deadline := time.Now().Add(pasteTimeout)
	m.PasteDeadline = deadline
	m.pasteTarget = m.currentPasteTarget()
	return tea.Batch(focus, tea.ReadClipboard, tea.Tick(time.Until(deadline), func(time.Time) tea.Msg {
		return PasteTimeout{Deadline: deadline}
	}))
}

func (m *Model) FinishPaste(content string, active bool) tea.Cmd {
	deadline := m.PasteDeadline
	if deadline.IsZero() {
		return nil
	}
	m.PasteDeadline = time.Time{}
	if !active {
		return nil
	}
	// A reply can reach the update loop before its timeout message.
	if time.Now().After(deadline) || strings.TrimSpace(content) == "" {
		m.PasteUnavailable = true
		return nil
	}
	return m.Paste(tea.PasteMsg{Content: content})
}

func (m *Model) Paste(paste tea.PasteMsg) tea.Cmd {
	m.PasteDeadline, m.PasteUnavailable = time.Time{}, false
	m.FocusURL()
	var cmd tea.Cmd
	m.URL, cmd = m.URL.Update(paste)
	return cmd
}

package tui

import (
	"strings"

	"github.com/nelvko/lazyclash/internal/tui/internal/shortcuts"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

func helpText(s, background string, dimmed bool) string {
	// Keep key names brighter than explanations without changing cell geometry.
	parts := strings.Split(s, " ")
	keys := map[string]bool{
		"Tab": true, "Enter": true, "Esc": true, "F1": true, "Ctrl+C": true,
		toggleKeyHintsKey.Help().Key: true, shortcuts.InstallLanguage.Help().Key: true,
		shortcuts.ToggleSky.Help().Key: true, shortcuts.ToggleScene.Help().Key: true,
		shortcuts.PetCat.Help().Key: true, shortcuts.TransferDetails.Help().Key: true,
		"↑↓": true, "←→": true, "?": true, "q": true,
	}
	for i, word := range parts {
		if word == "" {
			continue
		}
		color := theme.Muted
		// Translations can attach punctuation directly to a key name.
		if key := strings.TrimRight(word, ":："); keys[key] || primaryHintKey(key) != key {
			color = theme.Foreground
		}
		parts[i] = theme.Render(word, color, background, dimmed)
	}
	return strings.Join(parts, theme.Render(" ", theme.Muted, background, dimmed))
}

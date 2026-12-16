package profiles

import (
	"bytes"
	"strings"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/profile"
)

// YAML returns only the saved document, never an unsaved preview or a template.
func (b *OverrideBaseline) YAML(kind string) string {
	return overrideDocument(b.Documents, kind)
}

func overrideDocument(docs profile.Customization, kind string) string {
	switch kind {
	case "rules":
		return docs.Rules
	case "proxies":
		return docs.Proxies
	case "groups":
		return docs.Groups
	}
	return ""
}

// YAMLValue opens the authored text verbatim. Only an empty document needs
// a generated template, which is not itself a pending edit.
func (s *OverrideSession) YAMLValue(kind string) (string, error) {
	if stored := overrideDocument(s.Draft.Documents, kind); stored != "" {
		return stored, nil
	}
	var raw []byte
	var err error
	switch kind {
	case "rules":
		raw, err = mihomo.EncodeRuleEditorYAML(s.Draft.Edits.Rules)
	case "groups":
		raw, err = mihomo.EncodeOutboundEditorYAML(s.Draft.Edits.Groups)
	default:
		raw, err = mihomo.EncodeOutboundEditorYAML(s.Draft.Edits.Proxies)
	}
	return string(raw), err
}

// YAMLSubmission builds a candidate for either preview or save without
// changing the accepted draft, even if the edited YAML cannot be parsed.
func (s *OverrideSession) YAMLSubmission(kind, text string, crlf bool) (app.ProfileCustomization, error) {
	draft := s.Draft
	if kind == "rules" {
		rules, err := mihomo.DecodeRuleEditorYAML([]byte(text))
		if err != nil {
			return app.ProfileCustomization{}, err
		}
		draft.Edits.Rules = rules
	} else {
		edits := &draft.Edits.Proxies
		if kind == "groups" {
			edits = &draft.Edits.Groups
		}
		outbounds, err := mihomo.DecodeOutboundEditorYAML([]byte(text))
		if err != nil {
			return app.ProfileCustomization{}, err
		}
		// A comment or formatting change must not reorder an otherwise unchanged
		// aggregate patch or introduce its redundant definition name.
		currentYAML, oldErr := mihomo.EncodeOutboundEditorYAML(*edits)
		nextYAML, err := mihomo.EncodeOutboundEditorYAML(outbounds)
		if err != nil {
			return app.ProfileCustomization{}, err
		}
		if oldErr != nil || !bytes.Equal(currentYAML, nextYAML) {
			*edits = outbounds
		}
	}
	draft.YAMLKind, draft.YAMLText = kind, text
	if crlf {
		draft.YAMLText = strings.ReplaceAll(text, "\n", "\r\n")
	}
	return draft, nil
}

type OverrideCount struct {
	Added, Removed int
	Unavailable    bool
}

// Count declarations before applying them to any source. One remove entry can
// match several base rules, or nothing; it still represents one saved operation.
func overrideCounts(docs profile.Customization) [3]OverrideCount {
	var counts [3]OverrideCount
	rules, err := mihomo.DecodeRuleEditorYAML([]byte(docs.Rules))
	counts[0] = OverrideCount{
		Added: len(rules.Prepend) + len(rules.Append), Removed: len(rules.Remove), Unavailable: err != nil,
	}
	for i, raw := range [2]string{docs.Proxies, docs.Groups} {
		count := &counts[i+1]
		edits, err := mihomo.DecodeOutboundEditorYAML([]byte(raw))
		if err != nil {
			count.Unavailable = true
			continue
		}
		for _, edit := range edits {
			switch edit.Action {
			case mihomo.OutboundAdd:
				count.Added++
			case mihomo.OutboundRemove:
				count.Removed++
			}
		}
	}
	return counts
}

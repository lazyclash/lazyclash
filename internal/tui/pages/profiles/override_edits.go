package profiles

import (
	"errors"
	"io"
	"slices"
	"strings"
	"unicode"

	"gopkg.in/yaml.v3"

	"github.com/nelvko/lazyclash/internal/diagnostic"
	"github.com/nelvko/lazyclash/internal/mihomo"
)

func (s *OverrideSession) OutboundRows(kind string) []mihomo.OutboundRow {
	if kind == "groups" {
		return s.Draft.View.GroupEditorRows
	}
	return s.Draft.View.ProxyEditorRows
}

func outboundEdits(edits *mihomo.ConfigEdits, kind string) *[]mihomo.OutboundEdit {
	switch kind {
	case "groups":
		return &edits.Groups
	case "proxies":
		return &edits.Proxies
	}
	return nil
}

// EditRules constructs a preview candidate. The accepted session and any
// parent checkpoint must survive rejected edits and stale async responses.
func (s *OverrideSession) EditRules(operation string, row mihomo.RuleRow, values []string) (mihomo.ConfigEdits, bool) {
	edits := s.Draft.Edits
	draft := &edits.Rules
	switch operation {
	case "restore":
		i := slices.Index(draft.Remove, row.Text)
		if i < 0 {
			return edits, false
		}
		draft.Remove = slices.Delete(slices.Clone(draft.Remove), i, i+1)
	case "prepend", "append":
		if len(values) == 0 {
			return edits, false
		}
		if operation == "prepend" {
			draft.Prepend = slices.Concat(values, draft.Prepend)
		} else {
			draft.Append = slices.Concat(draft.Append, values)
		}
	case "remove", "relocate":
		if row.Source != mihomo.EditSourceCustom {
			if operation != "remove" || slices.Contains(draft.Remove, row.Text) {
				return edits, false
			}
			draft.Remove = append(slices.Clone(draft.Remove), row.Text)
			break
		}
		slot := customRuleSlot(draft, row)
		i := row.Index
		if slot == nil || i < 0 || i >= len(*slot) {
			return edits, false
		}
		value := (*slot)[i]
		*slot = slices.Delete(slices.Clone(*slot), i, i+1)
		if operation == "relocate" {
			if row.Position == mihomo.RulePrepend {
				draft.Append = append(slices.Clone(draft.Append), value)
			} else {
				draft.Prepend = append([]string{value}, draft.Prepend...)
			}
		}
	default:
		return edits, false
	}
	return edits, true
}

func customRuleSlot(draft *mihomo.RuleEdits, row mihomo.RuleRow) *[]string {
	switch row.Position {
	case mihomo.RulePrepend:
		return &draft.Prepend
	case mihomo.RuleAppend:
		return &draft.Append
	default:
		return nil
	}
}

var invalidOutboundInput = errors.New("expected a Mihomo mapping or list")

func ParseOutboundInput(text, field string) ([]map[string]any, error) {
	decoder := yaml.NewDecoder(strings.NewReader(text))
	var document any
	if err := decoder.Decode(&document); err != nil {
		return nil, err
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		return nil, invalidOutboundInput
	}
	if value, ok := document.(map[string]any); ok {
		if list, wrapped := value[field]; wrapped && len(value) == 1 {
			document = list
		} else {
			return []map[string]any{value}, nil
		}
	}
	if list, ok := document.([]any); ok && len(list) > 0 {
		values := make([]map[string]any, 0, len(list))
		for _, item := range list {
			entry, ok := item.(map[string]any)
			name, _ := entry["name"].(string)
			if !ok || strings.TrimSpace(name) == "" {
				return nil, invalidOutboundInput
			}
			values = append(values, entry)
		}
		return values, nil
	}
	return nil, invalidOutboundInput
}

// AddOutbounds validates the whole batch before constructing a candidate.
// The first name is the selection to restore once its preview is accepted.
func (s *OverrideSession) AddOutbounds(kind string, values []map[string]any, prepend bool) (mihomo.ConfigEdits, string, error) {
	edits := s.Draft.Edits
	slot := outboundEdits(&edits, kind)
	if slot == nil || len(values) == 0 {
		return edits, "", nil
	}
	rows := s.OutboundRows(kind)
	names := make(map[string]bool, len(values)+len(*slot)+len(rows))
	for _, edit := range *slot {
		names[edit.Name] = true
	}
	for _, row := range rows {
		names[row.Name] = true
	}
	additions := make([]mihomo.OutboundEdit, 0, len(values))
	for _, fields := range values {
		name, _ := fields["name"].(string)
		if !validOutboundName(name) || names[name] {
			return edits, "", diagnostic.New("customization.outbound_name_error", "Each imported entry needs a unique name.")
		}
		if typ, _ := fields["type"].(string); strings.TrimSpace(typ) == "" {
			return edits, "", diagnostic.New("customization.outbound_type_error", "Each imported entry needs a Mihomo type.")
		}
		names[name] = true
		additions = append(additions, mihomo.OutboundEdit{Name: name, Action: mihomo.OutboundAdd, Prepend: prepend, Fields: fields})
	}
	if prepend {
		*slot = append(additions, (*slot)...)
	} else {
		*slot = slices.Concat(*slot, additions)
	}
	return edits, additions[0].Name, nil
}

func validOutboundName(name string) bool {
	return strings.TrimSpace(name) != "" && strings.IndexFunc(name, unicode.IsControl) == -1
}

func (s *OverrideSession) ChangeOutbound(kind, operation, target string) (mihomo.ConfigEdits, bool) {
	candidate := s.Draft.Edits
	slot := outboundEdits(&candidate, kind)
	if slot == nil {
		return candidate, false
	}
	edits := slices.Clone(*slot)
	i := slices.IndexFunc(edits, func(edit mihomo.OutboundEdit) bool { return edit.Name == target })
	switch operation {
	case "remove":
		if i < 0 {
			edits = append(edits, mihomo.OutboundEdit{Name: target, Action: mihomo.OutboundRemove})
		} else if edits[i].Action == mihomo.OutboundAdd {
			edits = slices.Delete(edits, i, i+1)
		} else {
			return candidate, false
		}
	case "restore":
		if i < 0 || edits[i].Action != mihomo.OutboundRemove {
			return candidate, false
		}
		edits = slices.Delete(edits, i, i+1)
	case "relocate":
		if i < 0 || edits[i].Action != mihomo.OutboundAdd {
			return candidate, false
		}
		edit := edits[i]
		edit.Prepend = !edit.Prepend
		edits = slices.Delete(edits, i, i+1)
		if edit.Prepend {
			edits = slices.Insert(edits, 0, edit)
		} else {
			edits = append(edits, edit)
		}
	default:
		return candidate, false
	}
	*slot = edits
	return candidate, true
}

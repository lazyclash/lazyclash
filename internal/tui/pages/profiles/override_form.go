package profiles

import (
	"slices"
	"strings"
	"unicode"

	"github.com/nelvko/lazyclash/internal/diagnostic"
	"github.com/nelvko/lazyclash/internal/mihomo"
)

// OverrideForm holds visual choices across focus changes and YAML previews.
// The caller supplies the active text only, so node links aren't duplicated.
type OverrideForm struct {
	RuleType, Target, GroupType string
	Members                     []string
}

func OverrideRuleTypes() []string {
	return []string{"DOMAIN", "DOMAIN-SUFFIX", "DOMAIN-KEYWORD", "IP-CIDR", "IP-CIDR6", "GEOIP", "GEOSITE", "RULE-SET"}
}

func OverrideGroupTypes() []string {
	return []string{"select", "url-test", "fallback", "load-balance", "relay"}
}

func NewOverrideForm() OverrideForm {
	return OverrideForm{RuleType: OverrideRuleTypes()[0], Target: "DIRECT", GroupType: OverrideGroupTypes()[0]}
}

func (f *OverrideForm) ToggleMember(name string) {
	if index := slices.Index(f.Members, name); index >= 0 {
		f.Members = slices.Delete(slices.Clone(f.Members), index, index+1)
	} else {
		f.Members = append(slices.Clone(f.Members), name)
	}
}

func (w *OverrideWorkspace) MemberCandidates(group, query string) []string {
	group, query = strings.TrimSpace(group), strings.ToLower(strings.TrimSpace(query))
	return slices.DeleteFunc(slices.Clone(w.Draft.View.GroupMemberNames), func(name string) bool {
		return name == group || !strings.Contains(strings.ToLower(name), query)
	})
}

// CanAdd checks completeness only. Parse links and explain invalid content on
// submit, not during typing or on every repaint.
func (w *OverrideWorkspace) CanAdd(f OverrideForm, value string) bool {
	if w.Draft.Token == "" || strings.TrimSpace(value) == "" {
		return false
	}
	switch w.Page.Name {
	case "rules":
		return slices.Contains(OverrideRuleTypes(), f.RuleType) && slices.Contains(w.Draft.View.GroupMemberNames, f.Target)
	case "proxies":
		return true
	case "groups":
		return slices.Contains(OverrideGroupTypes(), f.GroupType) && len(f.Members) > 0
	}
	return false
}

// OverrideAddition carries the selection to apply only after preview succeeds.
type OverrideAddition struct {
	Edits     mihomo.ConfigEdits
	Count     int
	FirstName string
}

func (w *OverrideWorkspace) PrepareAddition(f OverrideForm, value string, prepend bool) (OverrideAddition, error) {
	if !w.CanAdd(f, value) {
		return OverrideAddition{}, nil
	}
	var outbounds []map[string]any
	switch w.Page.Name {
	case "rules":
		content := strings.TrimSpace(value)
		if strings.ContainsRune(content, ',') || strings.ContainsFunc(content, unicode.IsControl) {
			return OverrideAddition{}, diagnostic.New("customization.rule_input_error", "Enter a valid, nonempty rule on each line.")
		}
		operation := "append"
		if prepend {
			operation = "prepend"
		}
		edits, _ := w.EditRules(operation, mihomo.RuleRow{}, []string{f.RuleType + "," + content + "," + f.Target})
		return OverrideAddition{Edits: edits, Count: 1}, nil
	case "proxies":
		nodes, err := parseIncrementalLinks(value)
		if err != nil {
			return OverrideAddition{}, err
		}
		outbounds = nodes
	case "groups":
		outbounds = []map[string]any{{"name": strings.TrimSpace(value), "type": f.GroupType, "proxies": slices.Clone(f.Members)}}
	}
	edits, name, err := w.AddOutbounds(w.Page.Name, outbounds, prepend)
	if err != nil {
		return OverrideAddition{}, err
	}
	return OverrideAddition{Edits: edits, Count: len(outbounds), FirstName: name}, nil
}

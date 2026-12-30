package mihomo

import (
	"bytes"
	"slices"

	"gopkg.in/yaml.v3"
)

// Only aggregate storage combines rules and outbounds. Each Advanced editor
// uses a document scoped to its own category.
type configEditsWire struct {
	Rules   ruleEditsWire  `yaml:",inline"`
	Proxies []OutboundEdit `yaml:"proxies,omitempty"`
	Groups  []OutboundEdit `yaml:"groups,omitempty"`
}

type ruleEditsWire struct {
	Prepend yaml.Node `yaml:"prepend,omitempty"`
	Append  yaml.Node `yaml:"append,omitempty"`
	Remove  yaml.Node `yaml:"remove,omitempty"`
}

func newConfigEditsWire(edits ConfigEdits) (configEditsWire, error) {
	if err := validateAggregateOutboundOperations(edits.Proxies, edits.Groups); err != nil {
		return configEditsWire{}, err
	}
	rules, err := newRuleEditsWire(edits.Rules)
	return configEditsWire{Rules: rules, Proxies: edits.Proxies, Groups: edits.Groups}, err
}

func (wire configEditsWire) configEdits() (ConfigEdits, error) {
	if err := validateAggregateOutboundOperations(wire.Proxies, wire.Groups); err != nil {
		return ConfigEdits{}, err
	}
	rules, err := wire.Rules.ruleEdits()
	if err != nil {
		return ConfigEdits{}, err
	}
	return ConfigEdits{Rules: rules, Proxies: wire.Proxies, Groups: wire.Groups}, nil
}

func validateAggregateOutboundOperations(proxies, groups []OutboundEdit) error {
	for _, category := range []struct {
		path  string
		edits []OutboundEdit
	}{{"edits.proxies", proxies}, {"edits.groups", groups}} {
		for i, edit := range category.edits {
			if err := validateOutboundOperation(editPath(category.path, i), edit); err != nil {
				return err
			}
		}
	}
	return nil
}

// EncodeRuleEditorYAML shows every operation in the editor, even when the
// persisted document has no entries for it.
func EncodeRuleEditorYAML(edits RuleEdits) ([]byte, error) {
	if _, err := ruleTextRemovals(edits.Remove); err != nil {
		return nil, err
	}
	return encodeEditsYAML(struct {
		Prepend []string `yaml:"prepend"`
		Append  []string `yaml:"append"`
		Remove  []string `yaml:"remove"`
	}{edits.Prepend, edits.Append, slices.Sorted(slices.Values(edits.Remove))})
}

func DecodeRuleEditorYAML(raw []byte) (RuleEdits, error) {
	if isEmptyEditorYAML(raw) {
		return RuleEdits{}, nil
	}
	var wire *ruleEditsWire
	if err := decodeEditsYAML(raw, &wire); err != nil {
		return RuleEdits{}, err
	}
	if wire == nil {
		return RuleEdits{}, invalidConfigEditsEncoding()
	}
	return wire.ruleEdits()
}

// Blank and comment-only source files have no incremental operations.
func isEmptyEditorYAML(raw []byte) bool {
	raw = bytes.TrimPrefix(raw, []byte("\ufeff"))
	// Match yaml.v3's line breaks so a leading comment cannot hide edits.
	for line := range bytes.FieldsFuncSeq(raw, func(r rune) bool {
		return r == '\n' || r == '\r' || r == '\u0085' || r == '\u2028' || r == '\u2029'
	}) {
		if line = bytes.TrimSpace(line); len(line) != 0 && line[0] != '#' {
			return false
		}
	}
	return true
}

func newRuleEditsWire(edits RuleEdits) (ruleEditsWire, error) {
	if _, err := ruleTextRemovals(edits.Remove); err != nil {
		return ruleEditsWire{}, err
	}
	var wire ruleEditsWire
	for _, field := range []struct {
		node  *yaml.Node
		texts []string
	}{
		{&wire.Prepend, edits.Prepend},
		{&wire.Append, edits.Append},
		{&wire.Remove, slices.Sorted(slices.Values(edits.Remove))},
	} {
		if len(field.texts) > 0 && field.node.Encode(field.texts) != nil {
			return ruleEditsWire{}, invalidConfigEditsEncoding()
		}
	}
	return wire, nil
}

func (wire ruleEditsWire) ruleEdits() (RuleEdits, error) {
	prependRules, err := decodeRuleTexts(&wire.Prepend)
	if err != nil {
		return RuleEdits{}, err
	}
	appendRules, err := decodeRuleTexts(&wire.Append)
	if err != nil {
		return RuleEdits{}, err
	}
	remove, err := decodeRuleTexts(&wire.Remove)
	if err != nil {
		return RuleEdits{}, err
	}
	if _, err := ruleTextRemovals(remove); err != nil {
		return RuleEdits{}, err
	}
	return RuleEdits{Prepend: prependRules, Append: appendRules, Remove: remove}, nil
}

func decodeRuleTexts(node *yaml.Node) ([]string, error) {
	if node.Kind == 0 {
		return nil, nil
	}
	if node.Kind == yaml.AliasNode {
		node = node.Alias
	}
	if node == nil || node.Kind != yaml.SequenceNode {
		return nil, invalidConfigEditsEncoding()
	}
	// Decode the nodes directly: YAML's []string decoder otherwise skips null
	// items and can coerce unquoted numbers or booleans into rule text.
	texts := make([]string, 0, len(node.Content))
	for _, item := range node.Content {
		if item.Kind == yaml.AliasNode {
			item = item.Alias
		}
		if item == nil || item.Kind != yaml.ScalarNode || item.ShortTag() != "!!str" {
			return nil, invalidConfigEditsEncoding()
		}
		texts = append(texts, item.Value)
	}
	return texts, nil
}

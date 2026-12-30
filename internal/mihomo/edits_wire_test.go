package mihomo

import (
	"bytes"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func TestConfigEditsRoundTripsOnlyTheFlatSchema(t *testing.T) {
	const text = "DOMAIN,example.invalid,DIRECT"
	const spaced = "DOMAIN, example.invalid,DIRECT  "

	edits := ConfigEdits{
		Rules: RuleEdits{
			Prepend: []string{"DOMAIN,front.example.invalid,DIRECT"}, Append: []string{"MATCH,DIRECT"},
			Remove: []string{text, spaced},
		},
		Proxies: []OutboundEdit{{Name: "test-node", Action: OutboundAdd, Fields: map[string]any{"type": "direct"}}},
		Groups:  []OutboundEdit{{Name: "test-group", Action: OutboundAdd, Fields: map[string]any{"type": "select", "proxies": []any{"test-node"}}}},
	}
	raw, err := EncodeConfigEdits(edits)
	if err != nil || bytes.Contains(raw, []byte("rules:")) {
		t.Fatalf("must use only the flat schema: %v %q", err, raw)
	}
	var fields map[string]yaml.Node
	if err := yaml.Unmarshal(raw, &fields); err != nil || len(fields) != 5 {
		t.Fatalf("missing flat operations: %v %q", err, raw)
	}
	remove := fields["remove"]
	if remove.Kind != yaml.SequenceNode || len(remove.Content) != 2 {
		t.Fatalf("remove should be a single list of rule texts: %q", raw)
	}
	for _, item := range remove.Content {
		if item.Kind != yaml.ScalarNode || item.ShortTag() != "!!str" {
			t.Fatalf("remove entry is not plain text: %q", raw)
		}
	}
	decoded, err := DecodeConfigEdits(raw)
	want := edits
	want.Rules.Remove = []string{spaced, text}
	if err != nil || !reflect.DeepEqual(decoded, want) || edits.Rules.Remove[0] != text {
		t.Fatalf("did not round-trip all operations without mutating the caller: %+v %v", decoded, err)
	}
	again, err := EncodeConfigEdits(decoded)
	if err != nil || !bytes.Equal(again, raw) {
		t.Fatalf("round trip changed the canonical YAML: %v %q", err, again)
	}
}

func TestRuleAdditionsRejectNonStringYAML(t *testing.T) {
	for _, field := range []string{"prepend", "append"} {
		for _, tc := range []struct{ name, value string }{
			{"null list", "null"},
			{"null entry", "[null]"},
			{"empty entry", "\n  -"},
			{"mixed list", "['DOMAIN,private-value.invalid,DIRECT', ~]"},
			{"boolean", "[false]"},
			{"number", "[123]"},
		} {
			t.Run(field+"/"+tc.name, func(t *testing.T) {
				raw := []byte(field + ": " + tc.value)
				if _, err := DecodeRuleEditorYAML(raw); err == nil || strings.Contains(err.Error(), "private-value") {
					t.Errorf("expected a redacted editor error, got %v", err)
				}
				if _, err := DecodeConfigEdits(raw); err == nil || strings.Contains(err.Error(), "private-value") {
					t.Errorf("expected a redacted aggregate error, got %v", err)
				}
			})
		}
	}
}

func TestRuleAdditionsPreserveYAMLOrderDuplicatesAndAliases(t *testing.T) {
	raw := []byte("prepend: &rules [&first 'DOMAIN,z.invalid,DIRECT', 'DOMAIN,a.invalid,REJECT', *first]\nappend: *rules\nremove: [*first]\n")
	want := []string{"DOMAIN,z.invalid,DIRECT", "DOMAIN,a.invalid,REJECT", "DOMAIN,z.invalid,DIRECT"}
	edits, err := DecodeRuleEditorYAML(raw)
	if err != nil || !reflect.DeepEqual(edits, RuleEdits{Prepend: want, Append: want, Remove: want[:1]}) {
		t.Fatalf("editor lost rule text or order: %+v, %v", edits, err)
	}
	saved, err := DecodeConfigEdits(raw)
	if err != nil || !reflect.DeepEqual(saved.Rules, edits) {
		t.Fatalf("aggregate differs from editor: %+v, %v", saved, err)
	}
	encoded, err := EncodeConfigEdits(saved)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := DecodeConfigEdits(encoded); err != nil || !reflect.DeepEqual(got, saved) {
		t.Fatalf("saving changed rule order or duplicates: %+v, %v", got, err)
	}
}

func TestRuleEditorAllowsEmptyYAML(t *testing.T) {
	for _, empty := range []string{"", "  \n# comment\n", "\ufeff", "\ufeff# comment\r  # next\r\n", "{}", "prepend: []\nappend: []\nremove: []"} {
		if edits, err := DecodeRuleEditorYAML([]byte(empty)); err != nil || edits.Count() != 0 {
			t.Fatalf("expected no edits for empty YAML: %+v, %v", edits, err)
		}
		if edits, err := DecodeOutboundEditorYAML([]byte(empty)); err != nil || len(edits) != 0 {
			t.Fatalf("expected no outbound edits for empty YAML: %+v, %v", edits, err)
		}
	}
}

func TestEditorYAMLKeepsEditsAfterLeadingComments(t *testing.T) {
	for _, prefix := range []string{
		"# first\r", "# first\n", "# first\r\n", "\ufeff# first\r",
		"# first\u0085", "# first\u2028", "\ufeff# first\u2029",
	} {
		t.Run(fmt.Sprintf("%q", prefix), func(t *testing.T) {
			rules, err := DecodeRuleEditorYAML([]byte(prefix + "prepend: ['DOMAIN,one.invalid,REJECT']"))
			if err != nil {
				t.Fatal(err)
			}
			nodes, err := DecodeOutboundEditorYAML([]byte(prefix + "append: [{name: One, type: direct}]"))
			if err != nil {
				t.Fatal(err)
			}
			rules.Append = append(rules.Append, "MATCH,DIRECT")
			nodes = append(nodes, OutboundEdit{Name: "Two", Action: OutboundAdd, Fields: map[string]any{"type": "direct"}})
			raw, err := EncodeConfigEdits(ConfigEdits{Rules: rules, Proxies: nodes})
			if err != nil {
				t.Fatal(err)
			}
			got, err := DecodeConfigEdits(raw)
			if err != nil {
				t.Fatal(err)
			}
			want := RuleEdits{Prepend: []string{"DOMAIN,one.invalid,REJECT"}, Append: []string{"MATCH,DIRECT"}}
			if !reflect.DeepEqual(got.Rules, want) {
				t.Errorf("saving a second rule lost edits: %+v", got.Rules)
			}
			if len(got.Proxies) != 2 || got.Proxies[0].Name != "One" || got.Proxies[1].Name != "Two" {
				t.Errorf("saving a second node lost edits: %+v", got.Proxies)
			}
		})
	}
}

func TestConfigEditsRejectsFormerSchemasAndInvalidRemovals(t *testing.T) {
	const private = "DOMAIN,private-value.invalid,DIRECT"
	target := fmt.Sprintf("{text: %q, occurrence: 1}", private)
	for _, tc := range []struct{ name, yaml string }{
		{"old wrapper", fmt.Sprintf("rules: {prepend: [%q]}", private)},
		{"mixed wrapper", fmt.Sprintf("prepend: [%q]\nrules: {append: [%q]}", private, private)},
		{"old occurrence removal", "remove: [" + target + "]"},
		{"old inline removal", "changes: [{target: " + target + ", remove: true}]"},
		{"removed changes", "changes: [{target: " + target + "}]"},
		{"removed outbound update", "proxies: [{name: private-value, action: update, fields: {type: direct}}]"},
		{"removed group list patch", "groups: [{name: private-value, action: add, fields: {type: select}, members: {add: [DIRECT]}}]"},
		{"removed dormant patch", "groups: [{name: private-value, action: remove, fields: {proxies: [DIRECT]}}]"},
		{"duplicate field", fmt.Sprintf("remove: [%q]\nremove: []", private)},
		{"duplicate text", fmt.Sprintf("remove: [%q, %q]", private, private)},
		{"empty text", "remove: ['   ']"},
		{"numeric item", "remove: [123]"},
		{"boolean item", "remove: [false]"},
		{"null item", "remove: [null]"},
		{"null field", "remove: null"},
		{"scalar field", fmt.Sprintf("remove: %q", private)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := DecodeConfigEdits([]byte(tc.yaml)); err == nil || strings.Contains(err.Error(), "private-value") {
				t.Fatalf("expected a redacted decoding error, got %v", err)
			}
		})
	}
}

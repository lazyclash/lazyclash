package overrides

import (
	"slices"
	"strings"
	"testing"

	"github.com/nelvko/lazyclash/internal/mihomo"
)

func TestOverrideFormChecksCompletenessBeforeValidation(t *testing.T) {
	w := NewWorkspace(nil, "rules", "list")
	form := NewForm()
	w.Draft.View.GroupMemberNames = []string{"DIRECT"}
	if w.canAdd(form, "example.org") {
		t.Fatal("an unloaded workspace offered to add a rule")
	}
	w.Draft.Token = "loaded"
	if w.canAdd(form, "  ") || !w.canAdd(form, "bad,extra") {
		t.Fatal("a blank field should disable Add, while invalid content needs an explanation on submit")
	}
	if addition, err := w.PrepareAddition(form, "bad,extra", false); err == nil || addition.Count != 0 {
		t.Fatal("malformed rule reached preview")
	}
	addition, err := w.PrepareAddition(form, " example.org ", true)
	if err != nil || addition.Count != 1 || !slices.Equal(addition.Edits.Rules.Prepend, []string{"DOMAIN,example.org,DIRECT"}) {
		t.Fatal("the selected placement, rule type, or target was lost")
	}
	form.Target = "unavailable"
	if w.canAdd(form, "example.org") {
		t.Fatal("an unavailable policy remained actionable")
	}
}

func TestRuleFormRequiresExactPolicyName(t *testing.T) {
	const source = `proxies:
  - {name: 'DIRECT,no-resolve', type: socks5, server: 192.0.2.1, port: 1080}
  - {name: ' DIRECT', type: direct}
  - {name: "A\tB", type: direct}
  - {name: '香港，A B\C (1)', type: direct}
proxy-groups:
  - {name: 'DIRECT　', type: select, proxies: [DIRECT]}
  - {name: '台湾 (二)', type: select, proxies: [DIRECT]}
rules: []
`
	const cidr = "192.0.2.0/24"
	v := editorView(t, "rules", source, mihomo.ConfigEdits{})
	form := Form{RuleType: "IP-CIDR"}
	for _, tc := range []struct{ name, reason string }{
		{"DIRECT,no-resolve", "comma"},
		{" DIRECT", "whitespace"},
		{"DIRECT　", "whitespace"},
		{"A\tB", "control character"},
	} {
		form.Target = tc.name
		if !v.canAdd(form, cidr) {
			t.Fatal("a listed policy must remain actionable for validation")
		}
		add, err := v.PrepareAddition(form, cidr, true)
		if err == nil || !strings.Contains(err.Error(), tc.reason) || strings.Contains(err.Error(), tc.name) {
			t.Errorf("policy %q must explain %s without echoing the name", tc.name, tc.reason)
		}
		if add.Count != 0 || !add.Edits.Empty() {
			t.Errorf("policy %q produced edits despite changing when parsed", tc.name)
		}
	}
	custom := []string{"香港，A B\\C (1)", "台湾 (二)"}
	for _, name := range append(custom, "DIRECT", "REJECT", "REJECT-DROP", "COMPATIBLE", "PASS", "PASS-RULE") {
		form.Target = name
		add, err := v.PrepareAddition(form, cidr, false)
		if err != nil || add.Count != 1 || !slices.Equal(add.Edits.Rules.Append, []string{"IP-CIDR," + cidr + "," + name}) {
			t.Fatalf("cannot add a rule for %q: %v", name, err)
		}
		next := editorView(t, "rules", source, add.Edits)
		_, _, target := mihomo.RuleFields(next.Rules()[0].Text)
		if target != name || slices.Contains(custom, name) && len(next.Draft.View.ReferencesToOutbound(name)) != 1 {
			t.Errorf("lost target or reference for %q", name)
		}
	}
	const raw = "prepend: ['IP-CIDR,192.0.2.0/24,DIRECT,no-resolve']\n"
	draft, err := v.yamlSubmission("rules", raw, false)
	if err != nil || draft.YAMLText != raw || !slices.Equal(draft.Edits.Rules.Prepend, []string{"IP-CIDR,192.0.2.0/24,DIRECT,no-resolve"}) {
		t.Fatal("a native rule option was changed in the YAML editor")
	}
}

func TestOverrideFormFiltersAndSnapshotsMembers(t *testing.T) {
	w := NewWorkspace(nil, "groups", "list")
	w.Draft.Token = "loaded"
	w.Draft.View.GroupMemberNames = []string{"My Group", "Team A", "Team B", "DIRECT"}
	if got := w.memberCandidates(" My Group ", " tEaM "); !slices.Equal(got, []string{"Team A", "Team B"}) {
		t.Fatal("member filter lost case folding or order")
	}
	if got := w.memberCandidates(" My Group ", ""); slices.Contains(got, "My Group") {
		t.Fatal("a group can include itself")
	}
	form := NewForm()
	if w.canAdd(form, "My Group") {
		t.Fatal("an empty membership enabled Add")
	}
	form.toggleMember("Team B")
	form.toggleMember("Team A")
	previous := form
	addition, err := w.PrepareAddition(form, " My Group ", false)
	if err != nil || addition.FirstName != "My Group" || addition.Count != 1 {
		t.Fatal("group candidate lost its name or selection")
	}
	form.toggleMember("Team B")
	if !slices.Equal(previous.Members, []string{"Team B", "Team A"}) || !slices.Equal(form.Members, []string{"Team A"}) {
		t.Fatal("membership changes mutated the previous form")
	}
	previous.Members[0] = "changed"
	if got := addition.Edits.Groups[0].Fields["proxies"].([]string); !slices.Equal(got, []string{"Team B", "Team A"}) {
		t.Fatal("an in-flight preview shared its members with the form")
	}
}

func TestOverrideFormRejectsPrivateLinkBatchAtomically(t *testing.T) {
	w := NewWorkspace(nil, "proxies", "list")
	w.Draft.Token = "loaded"
	const links = "socks5://192.0.2.1:1080#first\nunknown://secret-marker@example.invalid:443"
	addition, err := w.PrepareAddition(NewForm(), links, false)
	if err == nil || strings.Contains(err.Error(), "secret-marker") || addition.Count != 0 || len(addition.Edits.Proxies) != 0 {
		t.Fatal("an invalid link exposed credentials or accepted part of a batch")
	}
}

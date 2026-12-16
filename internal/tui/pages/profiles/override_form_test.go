package profiles

import (
	"slices"
	"strings"
	"testing"
)

func TestOverrideFormChecksCompletenessBeforeValidation(t *testing.T) {
	w := NewOverrideWorkspace(nil, "rules", "list")
	form := NewOverrideForm()
	w.Draft.View.GroupMemberNames = []string{"DIRECT"}
	if w.CanAdd(form, "example.org") {
		t.Fatal("an unloaded workspace offered to add a rule")
	}
	w.Draft.Token = "loaded"
	if w.CanAdd(form, "  ") || !w.CanAdd(form, "bad,extra") {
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
	if w.CanAdd(form, "example.org") {
		t.Fatal("an unavailable policy remained actionable")
	}
}

func TestOverrideFormFiltersAndSnapshotsMembers(t *testing.T) {
	w := NewOverrideWorkspace(nil, "groups", "list")
	w.Draft.Token = "loaded"
	w.Draft.View.GroupMemberNames = []string{"My Group", "Team A", "Team B", "DIRECT"}
	if got := w.MemberCandidates(" My Group ", " tEaM "); !slices.Equal(got, []string{"Team A", "Team B"}) {
		t.Fatal("member filter lost case folding or order")
	}
	if got := w.MemberCandidates(" My Group ", ""); slices.Contains(got, "My Group") {
		t.Fatal("a group can include itself")
	}
	form := NewOverrideForm()
	if w.CanAdd(form, "My Group") {
		t.Fatal("an empty membership enabled Add")
	}
	form.ToggleMember("Team B")
	form.ToggleMember("Team A")
	previous := form
	addition, err := w.PrepareAddition(form, " My Group ", false)
	if err != nil || addition.FirstName != "My Group" || addition.Count != 1 {
		t.Fatal("group candidate lost its name or selection")
	}
	form.ToggleMember("Team B")
	if !slices.Equal(previous.Members, []string{"Team B", "Team A"}) || !slices.Equal(form.Members, []string{"Team A"}) {
		t.Fatal("membership changes mutated the previous form")
	}
	previous.Members[0] = "changed"
	if got := addition.Edits.Groups[0].Fields["proxies"].([]string); !slices.Equal(got, []string{"Team B", "Team A"}) {
		t.Fatal("an in-flight preview shared its members with the form")
	}
}

func TestOverrideFormRejectsPrivateLinkBatchAtomically(t *testing.T) {
	w := NewOverrideWorkspace(nil, "proxies", "list")
	w.Draft.Token = "loaded"
	const links = "socks5://192.0.2.1:1080#first\nunknown://secret-marker@example.invalid:443"
	addition, err := w.PrepareAddition(NewOverrideForm(), links, false)
	if err == nil || strings.Contains(err.Error(), "secret-marker") || addition.Count != 0 || len(addition.Edits.Proxies) != 0 {
		t.Fatal("an invalid link exposed credentials or accepted part of a batch")
	}
}

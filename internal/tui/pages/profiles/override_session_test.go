package profiles

import (
	"context"
	"errors"
	"testing"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/profile"
)

// Deliberately implements only the three operations consumed by the session.
type overrideStoreFixture struct{}

func (overrideStoreFixture) GetProfileCustomization(ctx context.Context, id string) (app.ProfileCustomization, error) {
	return app.ProfileCustomization{ProfileID: id, Token: "loaded"}, ctx.Err()
}

func (overrideStoreFixture) PreviewProfileCustomization(ctx context.Context, draft app.ProfileCustomization) (app.ProfileCustomization, error) {
	draft.Documents.Rules = draft.YAMLText
	return draft, ctx.Err()
}

func (overrideStoreFixture) SaveProfileCustomization(ctx context.Context, draft app.ProfileCustomization) (app.ProfileCustomization, error) {
	draft.Token = "saved"
	return draft, ctx.Err()
}

func TestOverrideSessionAdoptsOnlySuccessfulResults(t *testing.T) {
	ctx := t.Context()
	initial, err := NewOverrideSession(overrideStoreFixture{}).Load(ctx, "office")
	if err != nil || initial.Draft.ProfileID != "office" || initial.CanSave(false) {
		t.Fatalf("opening a clean subscription: %v", err)
	}
	const authored = "# note\nprepend: ['DOMAIN,example.invalid,DIRECT']\n"
	candidate, err := initial.YAMLSubmission("rules", authored, false)
	if err != nil {
		t.Fatal(err)
	}
	preview, err := initial.Preview(ctx, candidate)
	if err != nil || !preview.CanSave(false) || !preview.ChangedSince(&initial) || preview.Saved != initial.Saved {
		t.Fatalf("preview must change the draft only: %v", err)
	}
	if initial.Dirty || len(initial.Draft.Edits.Rules.Prepend) != 0 || initial.Draft.Documents.Rules != "" {
		t.Fatal("preparing a result mutated the previous session")
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	failed, err := preview.Save(cancelled, preview.Draft)
	if !errors.Is(err, context.Canceled) || !failed.Dirty || failed.ChangedSince(&preview) || failed.Draft.Token != "loaded" || failed.Saved != initial.Saved {
		t.Fatal("cancelled save modified the pending draft or saved baseline")
	}
	saved, err := preview.Save(ctx, preview.Draft)
	if err != nil || saved.Dirty || saved.Draft.Token != "saved" || saved.Saved.YAML("rules") != authored || saved.Saved.Counts[0].Added != 1 {
		t.Fatalf("save did not adopt the new token, YAML and counts together: %v", err)
	}
	if !preview.Dirty || preview.Saved.YAML("rules") != "" {
		t.Fatal("save changed the in-flight preview")
	}
}

func TestWorkspaceCountsAuthoredOperationsBeforeMatching(t *testing.T) {
	const base = "rules: ['DOMAIN,repeated.invalid,DIRECT', 'DOMAIN,repeated.invalid,DIRECT', 'DOMAIN,repeated.invalid,DIRECT', 'MATCH,DIRECT']\n"
	docs := profile.Customization{
		Rules:   "# note\nappend: ['DOMAIN,append.invalid,DIRECT']\nprepend: ['DOMAIN,prepend.invalid,DIRECT']\nremove: ['DOMAIN,repeated.invalid,DIRECT','DOMAIN,missing.invalid,DIRECT']\n",
		Proxies: "prepend: [{name: A, type: direct}]\nremove: [absent]\n",
		Groups:  "append: [{name: G, type: select, proxies: [A, DIRECT]}]\n",
	}
	want := [3]OverrideCount{{Added: 2, Removed: 2}, {Added: 1, Removed: 1}, {Added: 1}}
	if got := overrideCounts(docs); got != want {
		t.Fatalf("counts = %+v, want %+v", got, want)
	}
	// The authored removed count is still two, independent of three matches
	// in the source and the unmatched removal of missing.invalid.
	rules, err := mihomo.DecodeRuleEditorYAML([]byte(docs.Rules))
	if err != nil {
		t.Fatal(err)
	}
	_, view, err := mihomo.BuildWithReport(mihomo.BuildOptions{Base: []byte(base), Edits: mihomo.ConfigEdits{Rules: rules}, Secret: "fixture"})
	if err != nil {
		t.Fatal(err)
	}
	matches := 0
	for _, row := range view.RuleEditorRows {
		if row.Removed {
			matches++
		}
	}
	if matches != 3 || want[0].Removed == matches {
		t.Fatalf("fixture must separate saved declarations from matched removals, got %d matches", matches)
	}

	unreadable := overrideCounts(profile.Customization{
		Rules: "remove: [unterminated", Proxies: "# comment only\n", Groups: "remove: [12]\n",
	})
	if !unreadable[0].Unavailable || unreadable[1] != (OverrideCount{}) || !unreadable[2].Unavailable {
		t.Fatalf("malformed files and genuine zero counts were confused: %+v", unreadable)
	}
}

package app

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"slices"
	"testing"

	"github.com/nelvko/lazyclash/internal/testutil"
)

func TestKeepAliveChangeWithMixedPortDisabled(t *testing.T) {
	for _, name := range []string{"no proxy listeners", "HTTP", "SOCKS", "redir", "TProxy"} {
		t.Run(name, func(t *testing.T) {
			a, svc := installedApp(t)
			settings := availableSettings(t)
			port := settings.MixedPort
			settings.MixedPort = 0
			switch name {
			case "HTTP":
				settings.HTTPPort = port
			case "SOCKS":
				settings.SOCKSPort = port
			case "redir":
				settings.RedirPort = port
			case "TProxy":
				settings.TProxyPort = port
			}
			plan, err := a.PrepareRuntimeSettings(t.Context(), settings)
			testutil.NoError(t, err)
			applyFixtureSettings(t, t.Context(), a, plan)
			svc.active = true
			reloads := 0
			onProfileReload(t, a, func() int {
				reloads++
				return http.StatusNoContent
			})
			testutil.NoError(t, editProfileOverrides(t, a, "", []byte("keep-alive-idle: 90")))
			if name == "HTTP" || name == "SOCKS" {
				if !slices.Equal(svc.actions, []string{"restart"}) || reloads != 0 {
					t.Fatalf("actions=%v reloads=%d", svc.actions, reloads)
				}
			} else if len(svc.actions) != 0 || reloads != 1 {
				t.Fatalf("actions=%v reloads=%d", svc.actions, reloads)
			}
		})
	}
}

func TestKeepAliveRestartsOnlyForEffectiveListenerChanges(t *testing.T) {
	a, svc := runningApp(t)
	fields := map[string]string{}
	for _, tc := range []struct {
		key, value string
		restart    bool
	}{
		{"keep-alive-idle", "15", false}, // Equivalent to Go's default.
		{"keep-alive-idle", "90", true},
		{"keep-alive-interval", "6", true},
		{"disable-keep-alive", "true", true},
		{"keep-alive-idle", "11", false},
		{"keep-alive-interval", "4", false},
		{"disable-keep-alive", "false", true},
	} {
		svc.actions = nil
		fields[tc.key] = tc.value
		override := ""
		for key, value := range fields {
			override += fmt.Sprintf("%s: %s\n", key, value)
		}
		testutil.NoError(t, editProfileOverrides(t, a, "", []byte(override)))
		var want []string
		if tc.restart {
			want = []string{"restart"}
		}
		if !slices.Equal(svc.actions, want) || !svc.active {
			t.Fatalf("%s=%s: actions %v, want %v; active=%t", tc.key, tc.value, svc.actions, want, svc.active)
		}
	}
}

func TestKeepAliveRestartFailureRestoresPreviousListenerPolicy(t *testing.T) {
	a, svc := installedApp(t)
	_, previous, err := a.load()
	testutil.NoError(t, err)
	svc.active = true
	rejected := errors.New("failed to restart the candidate")
	svc.actionHook = func(_ context.Context, action string) error {
		_, target, err := a.load()
		idle := appliedConfigFields(t, a)["keep-alive-idle"]
		testutil.NoError(t, err)
		if action != "restart" {
			t.Fatalf("unexpected recovery action %s", action)
		}
		if len(svc.actions) == 1 && target != previous && idle == 90 {
			return rejected
		}
		if len(svc.actions) != 2 || target != previous || idle != nil {
			t.Fatalf("restart used wrong generation: %v, idle=%v", svc.actions, idle)
		}
		return nil
	}
	if err := editProfileOverrides(t, a, "", []byte("keep-alive-idle: 90")); !errors.Is(err, rejected) {
		t.Fatalf("change returned %v, want original restart error", err)
	}
	if !svc.active || len(svc.actions) != 2 {
		t.Fatalf("previous listener was not restarted: actions=%v, active=%t", svc.actions, svc.active)
	}
	assertMissing(t, filepath.Join(a.Home, "apply-pending.json"))
	doc, err := a.GetProfileDocument(t.Context(), "", ProfileOverrides)
	if err != nil || len(doc.Bytes) != 0 {
		t.Fatal("failed restart left the global override published", err)
	}
}

func TestOverrideEditReviewsBeforePublishingAndChecksApproval(t *testing.T) {
	for _, scope := range []string{"global", "profile"} {
		t.Run(scope, func(t *testing.T) {
			a, svc := installedApp(t)
			applyFixtureProfile(t, a, "approved")
			m, _, err := a.load()
			testutil.NoError(t, err)
			id := ""
			if scope == "profile" {
				id = m.Applied
			}
			svc.active = true
			get := func() ProfileDocument {
				t.Helper()
				doc, err := a.GetProfileDocument(t.Context(), id, ProfileOverrides)
				testutil.NoError(t, err)
				return doc
			}
			for _, operation := range []string{"write", "disable", "enable", "remove"} {
				svc.actions = nil
				doc := get()
				edit := OverrideEdit{Document: doc}
				switch operation {
				case "write":
					edit.Text = []byte("keep-alive-idle: 51\n")
				case "disable", "enable":
					edit.Toggle = true
				}
				_, base, err := a.loadCurrent()
				testutil.NoError(t, err)
				review, err := a.SaveOverrideEdit(t.Context(), edit, nil)
				if err != nil || review == nil {
					t.Fatalf("%s: missing restart review: %v", operation, err)
				}
				assertMissing(t, filepath.Join(a.Home, profileEditJournalName))
				assertMissing(t, filepath.Join(a.Home, "apply-pending.json"))
				noop := OverrideEdit{Document: doc, Text: doc.Bytes}
				if _, err := a.SaveOverrideEdit(t.Context(), noop, review); err == nil {
					t.Fatalf("%s: accepted an approval without its edit", operation)
				}
				other := OverrideEdit{Document: doc, Text: []byte("keep-alive-idle: 77\n")}
				if _, err := a.SaveOverrideEdit(t.Context(), other, review); err == nil {
					t.Fatalf("%s: reused approval for another change", operation)
				}
				_, current, err := a.loadCurrent()
				testutil.NoError(t, err)
				if got := get(); !bytes.Equal(got.Bytes, doc.Bytes) || got.OverrideEnabled != doc.OverrideEnabled || current.target != base.target ||
					!bytes.Equal(current.raw, base.raw) || len(svc.actions) != 0 {
					t.Fatalf("%s: unapproved edit changed the document or runtime", operation)
				}
				if next, err := a.SaveOverrideEdit(t.Context(), edit, review); err != nil || next != nil {
					t.Fatalf("%s: approval failed: %v", operation, err)
				}
				if !slices.Equal(svc.actions, []string{"restart"}) {
					t.Fatalf("%s: service actions %v", operation, svc.actions)
				}
				saved := get()
				if saved.OverrideEnabled != (operation == "enable" || operation == "write") || (len(saved.Bytes) == 0) != (operation == "remove") {
					t.Fatalf("%s: wrong saved document state", operation)
				}
				if _, err := a.SaveOverrideEdit(t.Context(), edit, review); err == nil {
					t.Fatal("reused stale document")
				}
			}
		})
	}
}

func TestOverrideEditChecksGenerationAndRunningCore(t *testing.T) {
	a, svc := runningApp(t)
	doc, err := a.GetProfileDocument(t.Context(), "", ProfileOverrides)
	testutil.NoError(t, err)
	edit := OverrideEdit{Document: doc, Text: []byte("disable-keep-alive: true\n")}
	review, err := a.SaveOverrideEdit(t.Context(), edit, nil)
	testutil.NoError(t, err)
	svc.active = false
	if _, err := a.SaveOverrideEdit(t.Context(), edit, review); err == nil {
		t.Fatal("accepted approval after service stopped")
	}
	testutil.NoError(t, a.SetCoreSetting(t.Context(), "unified-delay", "on"))
	svc.active = true
	if _, err := a.SaveOverrideEdit(t.Context(), edit, review); err == nil {
		t.Fatal("accepted approval for previous generation")
	}
	edit.Text = []byte("tcp-concurrent: true\nkeep-alive-interval: 15\n")
	if next, err := a.SaveOverrideEdit(t.Context(), edit, nil); err != nil || next != nil || len(svc.actions) != 0 {
		t.Fatal("an effective hot reload should not ask for a restart", err)
	}
}

package app

import (
	"github.com/nelvko/lazyclash/internal/testutil"

	"bytes"
	"context"
	"encoding/base64"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

func TestSubscriptionErrorResponsesNeverReplacePublishedInputsOrRuntime(t *testing.T) {
	for _, response := range []struct{ name, raw string }{
		{name: "error-json", raw: `{"error":"private-content-token","code":403}`},
		{name: "error-yaml", raw: "error: private-content-token\n"},
		{name: "foreign-outbounds", raw: "outbounds: [{type: direct, tag: private-content-token}]\n"},
		{name: "foreign-dns", raw: "outbounds: null\ndns: {servers: [{tag: private-content-token, type: local}]}\n"},
	} {
		t.Run(response.name, func(t *testing.T) {
			a, svc := installedApp(t)
			var content atomic.Value
			content.Store([]byte("rules: ['MATCH,DIRECT']\n"))
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				_, _ = w.Write(content.Load().([]byte))
			}))
			defer server.Close()
			a.HTTP = server.Client()
			address := server.URL + "/private-source-token?token=private-source-token"
			testutil.NoError(t, addTestSubscription(t.Context(), a, "saved", address))
			testutil.NoError(t, a.Apply(t.Context(), "saved"))
			svc.active = true
			beforeTree, err := installationTree(filepath.Join(a.Home, "installation"))
			testutil.NoError(t, err)
			indexPath := filepath.Join(a.Home, "profiles.json")
			beforeIndex := read(t, indexPath)
			snapshotPath := savedSourcePath(t, a, "saved")
			beforeSnapshot := read(t, snapshotPath)
			snapshotsPath := filepath.Dir(snapshotPath)
			beforeEntries, err := os.ReadDir(snapshotsPath)
			testutil.NoError(t, err)
			validations := 0
			a.Validate = func(context.Context, string, string, string) error { validations++; return nil }
			content.Store([]byte(response.raw))
			operations := []func() error{
				func() error { return a.Refresh(t.Context(), "saved") },
				func() error { return addTestSubscription(t.Context(), a, "rejected-profile", address) },
				func() error { return addTestSubscription(t.Context(), a, "rejected-subscription", address) },
			}
			for _, operation := range operations {
				err := operation()
				if err == nil || strings.Contains(err.Error(), "private-content-token") || strings.Contains(err.Error(), "private-source-token") || strings.Contains(err.Error(), server.URL) {
					t.Fatalf("error response was accepted or exposed sensitive input: %v", err)
				}
			}
			afterTree, err := installationTree(filepath.Join(a.Home, "installation"))
			if err != nil || !maps.Equal(beforeTree, afterTree) || !svc.active || len(svc.actions) != 0 || validations != 0 {
				t.Fatal("format rejection reached native validation or affected the running configuration", err)
			}
			afterEntries, err := os.ReadDir(snapshotsPath)
			if err != nil || len(afterEntries) != len(beforeEntries) || !bytes.Equal(beforeIndex, read(t, indexPath)) || !bytes.Equal(beforeSnapshot, read(t, snapshotPath)) {
				t.Fatal("error response changed published or immutable input data", err)
			}
			assertLibraryEntryMissing(t, a, "rejected-profile")
			assertLibraryEntryMissing(t, a, "rejected-subscription")
		})
	}
}

func TestRemoteErrorWithEmptyProfileCannotReplaceSubscription(t *testing.T) {
	const address = "https://provider.invalid/sub"
	const original = "rules: ['MATCH,REJECT']\n"
	const response = `{"code":403,"error":"private","profile":null}`
	t.Run("local", func(t *testing.T) {
		a, _ := installedApp(t)
		path := fixtureFile(t, "local.yaml", []byte(response))
		testutil.NoError(t, addTestSubscription(t.Context(), a, "saved", path))
		if string(read(t, savedSourcePath(t, a, "saved"))) != response {
			t.Fatal("remote error detection changed the local configuration")
		}
	})
	for _, tc := range []struct{ name, body string }{
		{"direct", response},
		{"base64", base64.StdEncoding.EncodeToString([]byte(response))},
	} {
		for _, operation := range []string{"import", "refresh"} {
			t.Run(tc.name+"/"+operation, func(t *testing.T) {
				a, _ := installedApp(t)
				body := original
				a.HTTP = &http.Client{Transport: fixtureTransport(func(r *http.Request) (*http.Response, error) {
					return proxyTestResponse(r, body), nil
				})}
				ctx := t.Context()
				if operation == "refresh" {
					testutil.NoError(t, addTestSubscription(ctx, a, "saved", address))
				}
				_, index, err := a.library().Load()
				testutil.NoError(t, err)
				before, target, err := a.load()
				testutil.NoError(t, err)
				validations := 0
				a.Validate = func(context.Context, string, string, string) error { validations++; return nil }
				body = tc.body
				if operation == "refresh" {
					err = a.Refresh(ctx, "saved")
				} else {
					err = addTestSubscription(ctx, a, "saved", address)
				}
				customRulesDiagnostic(t, err, "diagnostic.source.unrecognized")
				if strings.Contains(err.Error(), "private") {
					t.Error("response text leaked through the import diagnostic")
				}
				lib, current, err := a.library().Load()
				testutil.NoError(t, err)
				if !bytes.Equal(index, current) || validations != 0 {
					t.Errorf("format check failed to protect the index or reached validation (%d calls)", validations)
				}
				if operation == "refresh" {
					if string(read(t, savedSourcePath(t, a, "saved"))) != original {
						t.Error("refresh replaced the saved source")
					}
				} else if len(lib.Profiles) != 0 {
					t.Error("import created a profile from an error object")
				}
				after, generation, err := a.load()
				testutil.NoError(t, err)
				if generation != target || after.Applied != before.Applied || after.SHA != before.SHA {
					t.Error("error response replaced the current generation")
				}
			})
		}
	}
}

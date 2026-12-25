package app

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/nelvko/lazyclash/internal/download"
	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/mihomo/geodata/geotest"
	"github.com/nelvko/lazyclash/internal/testutil"
)

// Exercise actual loader diagnostics without installing a service, using
// credentials or allowing a built-in download to reach the network.
func TestRealGeoCandidateSharedDAT(t *testing.T) {
	bin := os.Getenv("LAZYCLASH_TEST_MIHOMO")
	if bin == "" || os.Geteuid() == 0 {
		t.Skip("set LAZYCLASH_TEST_MIHOMO and run as an ordinary user")
	}
	for _, loader := range []string{"standard", "memconservative"} {
		for _, db := range []struct {
			kind, file string
			cn         []byte
		}{
			{"geosite", "GeoSite.dat", geotest.GeoSite()},
			{"geoip", "GeoIP.dat", geotest.GeoIP()},
		} {
			t.Run(loader+"/"+db.kind, func(t *testing.T) {
				a, _ := installedApp(t)
				a.Validate = mihomo.Validate
				a.DownloadGeo = func(context.Context, string, string, download.Config, func(download.Progress)) error {
					t.Fatal("unexpected built-in download")
					return nil
				}
				_, _, live := a.paths()
				file := filepath.Join(live, db.file)
				write(t, file, db.cn)
				region := func(code string) []byte {
					return append(bytes.Clone(db.cn), bytes.ReplaceAll(db.cn, []byte("CN"), []byte(code))...)
				}
				expanded, jp, fr := region("US"), region("JP"), region("FR")
				versions := map[string][]byte{"/db": expanded, "/jp": jp, "/fr": fr}
				var requests atomic.Int32
				server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					requests.Add(1)
					body, ok := versions[r.URL.Path]
					if !ok {
						t.Errorf("unexpected download at %q", r.URL.Path)
						http.Error(w, "offline", http.StatusServiceUnavailable)
						return
					}
					_, _ = w.Write(body)
				}))
				defer server.Close()
				check := func(path, rules string, want []byte, downloads int32) {
					t.Helper()
					requests.Store(0)
					cfg := fmt.Sprintf("geodata-mode: true\ngeodata-loader: %s\ngeox-url: {%s: '%s%s'}\n%s\n", loader, db.kind, server.URL, path, rules)
					c, err := a.prepareGeoCandidate(t.Context(), bin, []byte(cfg))
					if want == nil {
						if c != nil || err == nil {
							c.Close()
							t.Fatal("missing rule was accepted")
						}
					} else {
						testutil.NoError(t, err)
						defer c.Close()
						if len(c.After) != 1 || c.After[db.file] != digest(want) {
							t.Fatal("wrong candidate database")
						}
					}
					if requests.Load() != downloads {
						t.Fatalf("%s requests=%d, want %d", rules, requests.Load(), downloads)
					}
				}
				validate := func(path, code string, want []byte, downloads int32) {
					t.Helper()
					check(path, fmt.Sprintf("rules: ['%s,%s,DIRECT']", strings.ToUpper(db.kind), code), want, downloads)
				}
				validate("/offline", "cn", db.cn, 0)
				validate("/db", "us", expanded, 1)
				validate("/offline", "us", expanded, 0)
				validate("/db", "missing", nil, 1)
				validate("/offline", "us", expanded, 0)
				// A classical provider can drop only the unrecognized rule
				// and exit successfully. Recheck it after replacing the DAT.
				provider := "rule-providers: {test: {type: inline, behavior: classical, payload: ['" + strings.ToUpper(db.kind) + ",%s']}}\nrules: ['RULE-SET,test,DIRECT']"
				check("/offline", fmt.Sprintf(provider, "us"), expanded, 0)
				check("/db", fmt.Sprintf(provider, "missing"), nil, 1)
				if db.kind == "geosite" {
					for _, filter := range []string{
						"enhanced-mode: fake-ip, fake-ip-filter: ['geosite:us']",
						"fallback: [127.0.0.2], fallback-filter: {geoip: false, geosite: [us]}",
					} {
						check("/offline", "dns: {enable: true, nameserver: [127.0.0.1], "+filter+"}", expanded, 0)
					}
				}
				if !bytes.Equal(read(t, file), db.cn) {
					t.Fatal("inactive validation changed the live database")
				}
				write(t, file, append(bytes.Clone(db.cn), 0xff))
				write(t, filepath.Join(a.Home, ".geo-cache", db.file), []byte("broken"))
				validate("/db", "us", expanded, 1)
				// None of the three custom files can satisfy either of the
				// other two rules. Reopen the cache for every validation.
				validate("/jp", "jp", jp, 1)
				validate("/fr", "fr", fr, 1)
				validate("/db", "missing", nil, 1)
				for range 2 {
					validate("/offline", "us", expanded, 0)
					validate("/offline", "jp", jp, 0)
					validate("/offline", "fr", fr, 0)
				}
			})
		}
	}
}

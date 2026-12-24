package geodata

import (
	"bytes"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/nelvko/lazyclash/internal/mihomo/geodata/geotest"
	"github.com/nelvko/lazyclash/internal/testutil"
)

func TestLocalGeoSourceExposesOnlyPinnedSnapshots(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "GeoSite.dat")
	data := geotest.GeoSite()
	testutil.NoError(t, os.WriteFile(file, data, 0600))
	s, err := ServeLocal(t.Context(), map[string]string{"geosite": file})
	testutil.NoError(t, err)
	defer s.Close()
	testutil.NoError(t, os.Rename(file, file+".old"))
	testutil.NoError(t, os.WriteFile(file, []byte("replacement"), 0600))
	urls := s.URLs()
	if len(urls) != 4 {
		t.Fatal("all updater URLs must be overridden")
	}
	address := "127.0.0.1:" + strconv.Itoa(s.Port())
	for _, raw := range urls {
		u, err := url.Parse(raw)
		if err != nil || u.Scheme != "http" || u.Host != address || len(u.Path) < 28 {
			t.Fatal("expected private loopback URL")
		}
	}
	client := http.Client{Transport: &http.Transport{}, Timeout: time.Second * 3}
	defer client.CloseIdleConnections()
	for _, test := range []struct{ method, path, host string }{
		{"GET", "http://" + address + "/geosite", address},
		{"GET", urls["geoip"], address},
		{"GET", urls["geosite"] + "/../owner", address},
		{"POST", urls["geosite"], address},
		{"GET", urls["geosite"], "example.invalid"},
	} {
		req, err := http.NewRequestWithContext(t.Context(), test.method, test.path, nil)
		testutil.NoError(t, err)
		req.Host = test.host
		resp, err := client.Do(req)
		testutil.NoError(t, err)
		resp.Body.Close()
		if resp.StatusCode != http.StatusNotFound || s.Requested("geosite") {
			t.Fatal("unrelated request reached a database")
		}
	}
	resp, err := client.Get(urls["geosite"])
	testutil.NoError(t, err)
	body, err := io.ReadAll(resp.Body)
	resp.Body.Close()
	testutil.NoError(t, err)
	if !s.Requested("geosite") || s.Requested("geoip") || !bytes.Equal(data, body) || resp.Header.Get("Cache-Control") != "no-store" {
		t.Fatal("served something other than the opened snapshot")
	}
	s.Close()
	if resp, err := client.Get(urls["geosite"]); err == nil {
		resp.Body.Close()
		t.Fatal("source still available after closing")
	}
}

func TestLocalGeoSourceRejectsLinks(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "GeoSite.dat")
	testutil.NoError(t, os.WriteFile(file, geotest.GeoSite(), 0600))
	testutil.NoError(t, os.Symlink(file, file+".link"))
	testutil.NoError(t, os.Link(file, file+".hard"))
	for _, name := range []string{dir, file, file + ".link", file + ".hard"} {
		if source, err := ServeLocal(t.Context(), map[string]string{"geosite": name}); err == nil {
			source.Close()
			t.Fatal("unsafe snapshot accepted")
		}
	}
}

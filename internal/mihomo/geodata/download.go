package geodata

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/download"
)

const maxDefaultGeoSize = 64 << 20

// Download verifies an asset from a built-in source in a private staging directory.
// Publishing these bytes in a service-writable runtime is the caller's transaction.
func Download(ctx context.Context, kind, dest string, cfg download.Config, progress func(download.Progress)) error {
	asset, ok := defaultAsset(kind)
	if !ok {
		return diag.New("diagnostic.geo.seedKind", "unsupported default GEO asset")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	client, err := download.NewClient(cfg, 5*time.Minute)
	if err != nil {
		return err
	}
	defer client.CloseIdleConnections()
	upstreamURL := geoRelease + asset.upstream
	label := asset.Filename
	report := func(p download.Progress) {
		if progress != nil {
			progress(p)
		}
	}
	report(download.Progress{Stage: "geodata", Detail: label})
	sumResponse, err := fetchGeo(ctx, client, cfg, upstreamURL+".sha256sum")
	if err != nil {
		return err
	}
	const maxChecksum = 512
	sum, err := io.ReadAll(io.LimitReader(sumResponse.Body, maxChecksum+1))
	sumResponse.Body.Close()
	if err != nil {
		return download.Failure(ctx, "GEO data download", err)
	}
	fields := strings.Fields(string(sum))
	if len(sum) > maxChecksum || len(fields) != 2 || fields[1] != asset.upstream {
		return diag.New("diagnostic.geo.seedChecksum", "invalid GEO checksum file from the built-in source")
	}
	want, err := hex.DecodeString(fields[0])
	if err != nil || len(want) != sha256.Size {
		return diag.New("diagnostic.geo.seedChecksum", "invalid GEO checksum file from the built-in source")
	}

	resp, err := fetchGeo(ctx, client, cfg, upstreamURL)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.ContentLength > maxDefaultGeoSize {
		return diag.New("diagnostic.geo.seedSize", "default GEO file exceeds 64 MiB")
	}
	file, err := os.CreateTemp(filepath.Dir(dest), ".geo-download-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	defer file.Close()
	h := sha256.New()
	start := time.Now()
	total := max(resp.ContentLength, 0)
	initial := download.Progress{Stage: "geodata", Detail: label, Total: total, Sample: true}
	report(initial)
	stop := download.WatchFile(ctx, initial, file.Stat, progress)
	n, err := io.Copy(io.MultiWriter(file, h), io.LimitReader(resp.Body, maxDefaultGeoSize+1))
	stop()
	report(download.Progress{Stage: "geodata", Detail: label, Downloaded: n, Total: total, BytesPerSecond: float64(n) / time.Since(start).Seconds()})
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil {
		return download.Failure(ctx, "GEO data download", err)
	}
	if n > maxDefaultGeoSize {
		return diag.New("diagnostic.geo.seedSize", "default GEO file exceeds 64 MiB")
	}
	if !bytes.Equal(want, h.Sum(nil)) {
		return diag.New("diagnostic.geo.seedMismatch", "downloaded GEO data does not match the checksum from the built-in source")
	}
	if err := file.Sync(); err != nil {
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	if err := Validate(ctx, kind, file.Name()); err != nil {
		return err
	}
	// No replace: a concurrent writer may have filled this destination.
	if err := os.Link(file.Name(), dest); err != nil {
		return err
	}
	return nil
}

func fetchGeo(ctx context.Context, client *http.Client, cfg download.Config, upstreamURL string) (*http.Response, error) {
	source, err := cfg.URL(upstreamURL)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, source, nil)
	if err != nil {
		return nil, diag.New("diagnostic.geo.seedRequest", "cannot construct GEO asset request")
	}
	req.Header.Set("Accept-Encoding", "identity")
	resp, err := client.Do(req)
	if err != nil {
		return nil, download.Failure(ctx, "GEO data download", err)
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		return nil, download.HTTPError("GEO data download", resp.StatusCode)
	}
	return resp, nil
}

package controller

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"net/http"
	"time"

	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/mihomo"
)

// ReloadGeo is used only with a short-lived local source. Like a configuration
// reload it must settle before rollback can safely reuse the same process.
func (c Client) ReloadGeo(ctx context.Context) (bool, error) {
	return c.applyConfigRequest(ctx, http.MethodPost, "/configs/geo", nil)
}

func GeoReloadUnsupported(err error) bool {
	var status *apiHTTPError
	return errors.As(err, &status) && (status.status == http.StatusNotFound ||
		status.status == http.StatusMethodNotAllowed || status.status == http.StatusNotImplemented)
}

// GeoConfigMatches checks every URL, even for families not mentioned by the
// incoming profile. GET /configs names the two DAT fields differently to YAML.
func (c Client) GeoConfigMatches(ctx context.Context, mode string, sources map[string]string) (bool, error) {
	raw, err := c.request(ctx, http.MethodGet, "/configs", nil)
	if err != nil {
		return false, err
	}
	var cfg struct {
		Mode string            `json:"mode"`
		URLs map[string]string `json:"geox-url"`
	}
	if json.Unmarshal(raw, &cfg) != nil {
		return false, diag.New("diagnostic.api.configResponse", "invalid Mihomo runtime configuration response")
	}
	urls := map[string]string{
		"geoip": cfg.URLs["geo-ip"], "geosite": cfg.URLs["geo-site"],
		"mmdb": cfg.URLs["mmdb"], "asn": cfg.URLs["asn"],
	}
	return cfg.Mode == mode && maps.Equal(mihomo.GeoSourceHashes(urls), sources), nil
}

// UpdateGeo waits for Mihomo to update the databases it has initialized.
// Closing the connection does not cancel the core's updater.
func (c Client) UpdateGeo(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	const limit = 2 * time.Minute
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	var cl http.Client
	if c.HTTP != nil {
		cl = *c.HTTP
	}
	cl.Timeout = limit
	c.HTTP = &cl
	response, err := c.open(ctx, http.MethodPost, "/configs/geo", nil)
	if err != nil {
		if ctx.Err() != nil {
			return diag.New("diagnostic.geo.updateWaitStopped", "stopped waiting for the GEO update, Mihomo may continue updating: %w", ctx.Err())
		}
		return err
	}
	_ = response.Close()
	return nil
}

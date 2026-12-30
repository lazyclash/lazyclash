package app

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"strings"

	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/profile"
)

// DNS overrides and TUN affect validation and the list of fields masked by
// instance policy. Keep only a digest of private resolver addresses in the index.
func (m manifest) validationStamp(global profile.Override) string {
	stamp := global.ValidationStamp()
	if !m.DNSOverride.Enabled && !m.TUN && m.TUNSettings == (mihomo.TUNSettings{}) {
		return stamp
	}
	dns := m.DNSOverride
	if !dns.Enabled {
		dns = mihomo.DNSOverride{}
	}
	raw, _ := json.Marshal([]any{stamp, dns, m.TUN, m.TUN && m.tunIPv4Only, m.TUNSettings})
	return digest(raw)
}

// ValidateSavedProfile retries the stored revision with the current instance
// settings. It neither fetches the source nor publishes a runtime generation.
func (a *App) ValidateSavedProfile(ctx context.Context, id string) error {
	check := savedValidation{id: id}
	return check.run(ctx, a, nil)
}

// Called under the management lock, only for the exact snapshot that was
// checked. A subsequent deployment error is separate from this result.
func (a *App) recordProfileValidation(ctx context.Context, lib profile.Library, old []byte, id string, m manifest, notices int, checkErr error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if id == "default" || errors.Is(checkErr, context.Canceled) {
		return checkErr
	}
	if checkErr != nil {
		// A missing or tampered source never reached the builder or core.
		// Preserve the index for recovery, including its last actual check.
		var d *diag.Error
		if !errors.As(checkErr, &d) || (d.Code != "diagnostic.profile.build" && d.Code != "diagnostic.profile.validate") {
			return checkErr
		}
	}
	entry := lib.Profiles[id]
	failure := validationFailure(checkErr)
	stamp := m.validationStamp(lib.Global)
	if entry.Validated == (checkErr == nil) && entry.ValidationFailure == failure && entry.ValidatedGlobal == stamp && entry.EditNotices == notices {
		return checkErr
	}
	entry.Validated, entry.ValidationFailure = checkErr == nil, failure
	entry.ValidatedGlobal = stamp
	entry.EditNotices = notices
	lib.Profiles[id] = entry
	if err := a.library().Save(lib, old); err != nil {
		return errors.Join(checkErr, err)
	}
	return checkErr
}

// MatchesValidationFailure reports whether this card can explain the failed
// operation. Another check may have updated the card before it was read back.
func (info ProfileInfo) MatchesValidationFailure(err error) bool {
	if info.ValidationFailure.Code == "" || info.Validated {
		return false
	}
	// Follow single wrappers (including first import), never discard another
	// cause of a joined failure such as a failed save or snapshot refresh.
	for cause := err; cause != nil; cause = errors.Unwrap(cause) {
		d, ok := cause.(*diag.Error)
		if ok && (d.Code == "diagnostic.profile.build" || d.Code == "diagnostic.profile.validate") {
			return len(d.Args) > 0 && d.Args[0] == info.ID && validationFailure(d) == info.ValidationFailure
		}
	}
	return false
}

// Extract a localizable diagnostic without copying user-supplied strings or
// engine output into the library. Only fixed fields and GEO labels may persist.
func validationFailure(err error) profile.ValidationFailure {
	if err == nil {
		return profile.ValidationFailure{}
	}
causes:
	for cause := err; cause != nil; cause = errors.Unwrap(cause) {
		d, ok := cause.(*diag.Error)
		if !ok || (len(d.Args) > 0 && !strings.HasPrefix(d.Code, "diagnostic.config.")) {
			continue
		}
		failure := profile.ValidationFailure{Code: d.Code}
		for _, arg := range d.Args {
			switch v := arg.(type) {
			case string:
				switch v {
				case "rules", "proxies", "proxy-groups", "proxy-providers", "rule-providers":
				case "GeoSite.dat", "GeoIP.dat", "geoip.metadb", "ASN.mmdb":
					if !strings.HasPrefix(d.Code, "diagnostic.config.geo") {
						continue causes
					}
				default:
					continue causes
				}
				failure.Field = v
			case int:
				if failure.Entry != 0 {
					continue causes
				}
				failure.Entry = v
			default:
				continue causes
			}
		}
		return failure
	}
	code := "diagnostic.config.validation"
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		code = "diagnostic.config.validationTimeout"
	case errors.Is(err, fs.ErrNotExist):
		code = "diagnostic.config.validationMissingFile"
	case errors.Is(err, fs.ErrPermission):
		code = "diagnostic.config.validationPermission"
	}
	return profile.ValidationFailure{Code: code}
}

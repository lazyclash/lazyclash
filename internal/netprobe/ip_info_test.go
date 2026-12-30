package netprobe

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

func TestLookupIPInfoPrefersIPPure(t *testing.T) {
	var hosts []string
	client := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		hosts = append(hosts, r.Host)
		if r.Host != "my.ippure.com" {
			t.Fatalf("unexpected fallback request to %s", r.Host)
		}
		return response(200, `{"ip":"203.0.113.7","asn":64500,"asOrganization":"Example ISP","country":"Japan","region":"Tokyo","city":"Tokyo","fraudScore":25,"isResidential":true,"isBroadcast":false}`), nil
	})}

	info, err := LookupIPInfo(t.Context(), client)
	want := IPInfo{IP: "203.0.113.7", Country: "Japan", City: "Tokyo", Region: "Tokyo", ISP: "Example ISP", ASN: "AS64500",
		RiskScore: 25, RiskScoreKnown: true, Residential: true, ResidentialKnown: true, BroadcastKnown: true}
	if err != nil || info != want || strings.Join(hosts, ",") != "my.ippure.com" {
		t.Fatalf("got %+v, err %v, hosts %v", info, err, hosts)
	}
}

func TestLookupIPInfoFallsBackToIPWho(t *testing.T) {
	var hosts []string
	client := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		hosts = append(hosts, r.Host)
		if r.Host == "my.ippure.com" {
			return response(503, "unavailable"), nil
		}
		if r.Host == "ipwho.is" {
			return response(200, `{"success":true,"ip":"2001:db8::1","country":"Japan","city":"Tokyo","region":"Tokyo","connection":{"asn":64500,"isp":"Example ISP"}}`), nil
		}
		t.Fatalf("unexpected request to %s", r.Host)
		return nil, nil
	})}

	info, err := LookupIPInfo(t.Context(), client)
	want := IPInfo{IP: "2001:db8::1", Country: "Japan", City: "Tokyo", Region: "Tokyo", ISP: "Example ISP", ASN: "AS64500"}
	if err != nil || info != want || strings.Join(hosts, ",") != "my.ippure.com,ipwho.is" {
		t.Fatalf("got %+v, err %v, hosts %v", info, err, hosts)
	}
}

func TestLookupIPInfoCleansDisplayFields(t *testing.T) {
	const body = `{
		"success":true, "ip":"203.0.113.7",
		"country":"  \u061cالعربية\u200f  ",
		"region":"North\u2028Hill\u2029Town",
		"city":"\u2067東京\u2069 · Cafe\u0301",
		"asOrganization":"\u202aA\u202c · 👩\u200d💻 · می\u200cروم",
		"connection":{"isp":"\u202aA\u202c · 👩\u200d💻 · می\u200cروم"}
	}`
	for _, source := range []string{"IPPure", "ipwho.is"} {
		t.Run(source, func(t *testing.T) {
			client := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				if source == "ipwho.is" && r.Host == "my.ippure.com" {
					return response(503, ""), nil
				}
				return response(200, body), nil
			})}
			info, err := LookupIPInfo(t.Context(), client)
			if err != nil {
				t.Fatal(err)
			}
			if info.Country != "العربية" || info.Region != "North Hill Town" || info.City != "東京 · Cafe\u0301" ||
				info.ISP != "A · 👩\u200d💻 · می\u200cروم" {
				t.Fatal("display fields retained directional controls or separators, or lost valid text")
			}
		})
	}
}

func TestLookupIPInfoReservesTimeForFallback(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		start := time.Now()
		ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
		defer cancel()
		client := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			if r.Host == "my.ippure.com" {
				<-r.Context().Done()
				return nil, r.Context().Err()
			}
			if r.Host != "ipwho.is" || ctx.Err() != nil || r.Context().Err() != nil {
				t.Fatalf("unusable fallback request to %q", r.Host)
			}
			time.Sleep(time.Second)
			return response(200, `{"success":true,"ip":"203.0.113.1"}`), nil
		})}
		got, err := LookupIPInfo(ctx, client)
		if err != nil || got.IP != "203.0.113.1" || ctx.Err() != nil || time.Since(start) != 7*time.Second {
			t.Fatalf("after %s, got %+v, %v", time.Since(start), got, err)
		}
	})
}

func TestLookupIPInfoSharesCallerDeadline(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		start := time.Now()
		ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
		defer cancel()
		var hosts []string
		client := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			hosts = append(hosts, r.Host)
			<-r.Context().Done()
			return nil, r.Context().Err()
		})}
		_, err := LookupIPInfo(ctx, client)
		if !errors.Is(err, context.DeadlineExceeded) || time.Since(start) != 2*time.Second ||
			strings.Join(hosts, ",") != "my.ippure.com,ipwho.is" {
			t.Fatalf("requests %v after %s, error %v", hosts, time.Since(start), err)
		}
	})
}

func TestLookupIPInfoCancellationStopsFallback(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
	defer cancel()
	client := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.Host != "my.ippure.com" {
			t.Fatal("started a fallback after the caller canceled")
		}
		cancel()
		return nil, r.Context().Err()
	})}
	if _, err := LookupIPInfo(ctx, client); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestLookupIPInfoValidatesBothResponses(t *testing.T) {
	for _, tc := range []struct {
		name     string
		primary  *http.Response
		fallback *http.Response
	}{
		{name: "invalid IPPure JSON", primary: response(200, `{"ip":"private"}`), fallback: response(200, `{"success":true,"ip":"private"}`)},
		{name: "formatting inside address", primary: response(200, `{"ip":"203.0.\u200f113.7"}`), fallback: response(200, `{"success":true,"ip":"203.0.\u200f113.7"}`)},
		{name: "invalid IPWho JSON", primary: response(503, "private"), fallback: response(200, `{"success":true`)},
		{name: "oversized IPPure response", primary: response(200, `{"ip":"203.0.113.7"}`+strings.Repeat(" ", 16<<10)), fallback: response(200, `{"success":true,"ip":"private"}`)},
		{name: "rate limited both", primary: response(429, "private"), fallback: response(429, "private")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				if r.Host == "my.ippure.com" {
					return tc.primary, nil
				}
				return tc.fallback, nil
			})}
			if _, err := LookupIPInfo(t.Context(), client); err == nil {
				t.Fatal("invalid lookup response was accepted")
			}
		})
	}
}

func response(code int, body string) *http.Response {
	return &http.Response{StatusCode: code, Body: io.NopCloser(strings.NewReader(body))}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

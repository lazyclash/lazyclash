package controller

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestQueryDNSIPv4(t *testing.T) {
	const question = `"Question":[{"Name":"Host.Example.","Qtype":1,"Qclass":1}]`
	for _, tc := range []struct {
		name, reply string
		fail        bool
		want        string
	}{
		{"addresses", `{` + question + `,"Status":0,"Answer":[{"type":5,"data":"alias.example."},{"type":1,"data":"192.0.2.10"},{"type":28,"data":"2001:db8::1"},{"type":1,"data":"192.0.2.11"}]}`, false, "192.0.2.10,192.0.2.11"},
		{"no data", `{` + question + `,"Status":0}`, false, ""},
		{"name error", `{` + question + `,"Status":3}`, false, ""},
		{"server failure", `{` + question + `,"Status":2}`, true, ""},
		{"invalid A data", `{` + question + `,"Status":0,"Answer":[{"type":1,"data":"private"}]}`, true, ""},
		{"unrelated", `{"Status":0,"Question":[{"Name":"other.example.","Qtype":1,"Qclass":1}]}`, true, ""},
		{"truncated", `{` + question + `,"Status":0,"TC":true}`, true, ""},
		{"no status", `{` + question + `}`, true, ""},
		{"unparseable", "private", true, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.RequestURI() != "/dns/query?name=host.example&type=A" {
					t.Errorf("unexpected request: %s %s", r.Method, r.URL.RequestURI())
				}
				_, _ = w.Write([]byte(tc.reply))
			}))
			defer server.Close()
			client := Client{BaseURL: server.URL}
			ips, err := client.QueryDNSIPv4(t.Context(), "host.example")
			var got []string
			for _, ip := range ips {
				got = append(got, ip.String())
			}
			if (err != nil) != tc.fail || err != nil && strings.Contains(err.Error(), "private") || strings.Join(got, ",") != tc.want {
				t.Fatalf("answers %v, error %v", ips, err)
			}
		})
	}
}

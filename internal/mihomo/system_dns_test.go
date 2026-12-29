package mihomo

import (
	"strings"
	"testing"
)

func TestSystemDNSUpstreams(t *testing.T) {
	const base = "dns:\n  enable: true\n  nameserver: [1.1.1.1, 'https://example.org/dns-query']\n"
	for _, field := range []string{"fallback: [system]", "direct-nameserver: ['dhcp://eth0']", "nameserver-policy: {'+.example.org': ['127.0.0.53:53']}", "proxy-server-nameserver-policy: {'+.example.org': 'system://'}", "proxy-server-nameserver: ['https://[::1]/secret']", "default-nameserver: [198.18.0.2]"} {
		if err := ValidateSystemDNS([]byte(base + "  " + field)); err == nil || strings.Contains(err.Error(), "secret") {
			t.Errorf("unsafe upstream accepted or exposed: %s", field)
		}
	}
	if err := ValidateSystemDNS([]byte(base + "  nameserver-policy: {'+.lan': '192.168.1.1'}")); err != nil {
		t.Fatal(err)
	}
}

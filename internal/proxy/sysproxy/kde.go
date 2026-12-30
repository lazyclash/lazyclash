package sysproxy

import (
	"context"
	"errors"
	"net/url"
	"os"
	"strconv"
	"strings"

	"github.com/nelvko/lazyclash/internal/dbusconn"
	"github.com/nelvko/lazyclash/internal/proxy"
)

const (
	errKConfig unavailable = "cannot safely update kioslaverc. Check ownership, write permissions and XDG_CONFIG_DIRS"
	errKiosk   unavailable = "Plasma proxy settings are locked. Check the kioslaverc policy or use the terminal proxy"
	errKFormat unavailable = "cannot safely interpret kioslaverc. Check for duplicate or specially encoded proxy settings"
	errLocked  unavailable = "kioslaverc is busy. Close the Plasma proxy settings panel and retry"
)

var plasmaKeys = []string{"ProxyType", "httpProxy", "httpsProxy", "ftpProxy", "socksProxy", "NoProxyFor", "ReversedException"}

func plasmaDefaults() snapshot {
	base := snapshot{}
	for _, key := range plasmaKeys {
		base[key] = field{"", false}
	}
	base["ProxyType"], base["ReversedException"] = field{"0", false}, field{"false", false}
	return base
}

func (s session) plasma(ctx context.Context, c *change) (snapshot, error) {
	paths, err := plasmaPaths(s.config, os.Getenv("XDG_CONFIG_DIRS"))
	if err != nil {
		return nil, err
	}
	return paths.access(ctx, c)
}

// An empty protocol reloads all KIO workers. Qt/libproxy also watch the file.
func (s session) notifyKIO(ctx context.Context) error {
	bus, err := dbusconn.OpenUser(ctx, s.bus)
	if err == nil {
		defer bus.Close()
		err = bus.Emit("/KIO/Scheduler", "org.kde.KIO.Scheduler.reparseSlaveConfiguration", "")
	}
	if err != nil {
		return errors.New("proxy settings saved, but KDE notification failed. Reopen affected applications")
	}
	return nil
}

// KConfig stores a space before the port. Also accept URL form as used by
// other clients. Never put userinfo, path, query or fragment in a receipt.
func plasmaAddress(value string) (string, int) {
	if !strings.Contains(value, "://") {
		value = "http://" + value
	}
	u, err := url.Parse(strings.Replace(value, " ", ":", 1))
	if err != nil || u.User != nil || !safeHost(u.Hostname()) || u.Path != "" && u.Path != "/" || u.RawQuery != "" || u.Fragment != "" {
		return "", 0
	}
	switch u.Scheme {
	case "http", "https", "socks", "socks4", "socks5", "ftp":
		if u.Port() == "" {
			return u.Hostname(), 0
		}
		if port, err := strconv.ParseUint(u.Port(), 10, 16); err == nil {
			return u.Hostname(), int(port)
		}
	}
	return "", 0
}

func (s snapshot) safePlasma() bool {
	if !s["ProxyType"].User || len(s) != len(plasmaKeys) {
		return false
	}
	for _, key := range plasmaKeys {
		v, ok := s[key]
		if !ok || strings.ContainsAny(v.Value, "@\r\n\x00\\") {
			return false
		}
		if strings.HasSuffix(key, "Proxy") && v.Value != "" {
			if host, _ := plasmaAddress(v.Value); host == "" {
				return false
			}
		}
	}
	switch strings.ToLower(s["ReversedException"].Value) {
	case "false", "0", "no", "off", "true", "1", "yes", "on":
		return !strings.Contains(s["NoProxyFor"].Value, "://")
	}
	return false
}

func reversed(s snapshot) bool {
	switch strings.ToLower(s["ReversedException"].Value) {
	case "true", "yes", "on", "1":
		return true
	}
	return false
}

func plasmaTarget(original snapshot, ep endpoint) snapshot {
	// Reversed exceptions name destinations to proxy, not to bypass.
	base := original["NoProxyFor"].Value
	if reversed(original) {
		base = ""
	}
	address := proxy.Host + " " + strconv.Itoa(ep.Port)
	http, socks := field{"http://" + address, true}, field{"socks://" + address, true}
	return snapshot{"ProxyType": {"1", true}, "httpProxy": http, "httpsProxy": http, "ftpProxy": http,
		"socksProxy": socks, "NoProxyFor": {ep.mergeHosts(base, ","), true}, "ReversedException": {"false", true}}
}

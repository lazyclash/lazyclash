package tun

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"

	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/service/internal/syscmd"
	"github.com/nelvko/lazyclash/internal/store"
)

const previousHelper = "/usr/local/libexec/lazyclash-tun"

// All pre-native installations had a key, even without a grant. Only a
// matching, administrator-owned receipt proves there is something to revoke.
type previousReceipt struct {
	Account, Key, Instance, Service string
}

func (i Identity) PreviousGrant(key string) (bool, error) {
	uid := os.Geteuid()
	if uid == 0 {
		return false, nil
	} // System instances never had a per-user grant.
	path := filepath.Join("/etc/lazyclash/tun-grants", strconv.Itoa(uid)+".json")
	if err := trustedFile(path, false); errors.Is(err, os.ErrNotExist) {
		return false, nil
	} else if err != nil {
		return false, err
	}
	raw, err := store.Read(path)
	if err != nil {
		return false, err
	}
	owner, err := account(uid)
	if err != nil {
		return false, err
	}
	return i.matchesPreviousGrant(raw, key, owner)
}

func (i Identity) matchesPreviousGrant(raw []byte, key, owner string) (bool, error) {
	var g previousReceipt
	if json.Unmarshal(raw, &g) != nil || !hexDigest.MatchString(g.Account) || !hexDigest.MatchString(g.Key) ||
		!instanceID.MatchString(g.Instance) || !serviceName.MatchString(g.Service) {
		return false, errors.New("invalid previous TUN grant")
	}
	if g.Instance != i.Instance || g.Service != i.Service {
		return false, nil // Another independent installation. Never revoke it.
	}
	expected, _ := json.Marshal(previousReceipt{Account: owner, Key: hash(key), Instance: i.Instance, Service: i.Service})
	if !bytes.Equal(raw, expected) {
		return false, errors.New("previous TUN grant does not match this account and installation")
	}
	return true, nil
}

// PreviousClient is the administrator's copy of the previous client. A user
// installation without systemd has no private lifecycle binary. This is the
// only copy it can still use to restore its UID tunnel after a failed upgrade.
func (i Identity) PreviousClient(key string) (string, error) {
	ok, err := i.PreviousGrant(key)
	if err != nil {
		return "", err
	}
	if !ok {
		return "", errors.New("previous TUN grant changed during upgrade")
	}
	if err := trustedFile(previousHelper, true); err != nil {
		return "", err
	}
	return previousHelper, mihomo.SafeExecutable(previousHelper)
}

// RevokePrevious only runs after the ordinary proxy has passed its checks.
// The fixed old helper verifies the calling account and exact grant again.
// It is never installed here or invoked to create a grant.
func (i Identity) RevokePrevious(ctx context.Context, key string) error {
	path, err := i.PreviousClient(key)
	if err != nil {
		return err
	}
	sudo, err := syscmd.LookPath("sudo")
	if err != nil {
		return err
	}
	cmd := exec.CommandContext(ctx, sudo, "--", path, "__tun", "revoke", i.Service, i.Instance, hash(key))
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stderr, os.Stderr
	return cmd.Run()
}

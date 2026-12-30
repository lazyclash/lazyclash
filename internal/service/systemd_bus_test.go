package service

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/godbus/dbus/v5"

	"github.com/nelvko/lazyclash/internal/testutil"
)

func TestUnitBusProperties(t *testing.T) {
	const unit = "/manager config/lazyclash-test.service"
	reply := map[string]dbus.Variant{
		"LoadState":                       dbus.MakeVariant("loaded"),
		"ActiveState":                     dbus.MakeVariant("active"),
		"SubState":                        dbus.MakeVariant("running"),
		"Result":                          dbus.MakeVariant("success"),
		"MainPID":                         dbus.MakeVariant(uint32(123)),
		"ExecMainPID":                     dbus.MakeVariant(uint32(123)),
		"ExecMainStartTimestampMonotonic": dbus.MakeVariant(uint64(1)),
		"ExecMainStatus":                  dbus.MakeVariant(int32(0)),
		"InvocationID":                    dbus.MakeVariant([]byte("0123456789abcdef")),
		"NRestarts":                       dbus.MakeVariant(uint32(7)),
		"UnitFileState":                   dbus.MakeVariant("enabled"),
		"FragmentPath":                    dbus.MakeVariant(unit),
		"DropInPaths":                     dbus.MakeVariant([]string{}),
		"NeedDaemonReload":                dbus.MakeVariant(false),
		"Environment":                     dbus.MakeVariant([]string{"not-for-display"}),
	}
	const fields = "LoadState,ActiveState,SubState,MainPID,ExecMainPID,ExecMainStartTimestampMonotonic,Result,ExecMainStatus,InvocationID,NRestarts,UnitFileState," + unitOwnershipFields
	properties, err := unitProperties(t.Context(), reply, fields)
	testutil.NoError(t, err)
	if _, retained := properties["Environment"]; retained {
		t.Fatal("kept unrelated unit data")
	}
	s, _ := testManager(t)
	status, err := s.parseProcess(t.Context(), s.Name, 252, properties)
	testutil.NoError(t, err)
	if !status.Active || !status.Enabled || status.PID != 123 || status.Restarts != 7 ||
		status.Invocation != "30313233343536373839616263646566" || status.SubState != "running" ||
		status.Result != "success" || status.ExitCode != 0 {
		t.Fatalf("unexpected process status: %+v", status)
	}
	testutil.NoError(t, verifyLoadedDefinition(properties, unit))
	for key, changed := range map[string]any{
		"FragmentPath":     "/other\nFragmentPath=" + unit,
		"DropInPaths":      []string{"/drop-in.conf"},
		"NeedDaemonReload": true,
	} {
		original := reply[key]
		reply[key] = dbus.MakeVariant(changed)
		got, err := unitProperties(t.Context(), reply, fields)
		testutil.NoError(t, err)
		if verifyLoadedDefinition(got, unit) == nil {
			t.Errorf("ignored %s change", key)
		}
		reply[key] = original
	}
}

func TestUnitBusPropertiesRejectInvalidReplies(t *testing.T) {
	for field, bad := range map[string]any{
		"MainPID": "0", "ExecMainPID": int32(0), "ExecMainStatus": false,
		"ExecMainStartTimestampMonotonic": uint32(5), "NRestarts": int32(-1),
		"DropInPaths": "", "NeedDaemonReload": "no", "InvocationID": []byte("sensitive"),
		"LoadState": []byte("not-found"),
	} {
		if _, err := unitProperties(t.Context(), map[string]dbus.Variant{field: dbus.MakeVariant(bad)}, field); err == nil || strings.Contains(err.Error(), "sensitive") {
			t.Fatalf("did not safely reject invalid %s: %v", field, err)
		}
		if _, err := unitProperties(t.Context(), nil, field); err == nil {
			t.Fatalf("accepted missing %s", field)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := unitProperties(ctx, nil, "MainPID"); !errors.Is(err, context.Canceled) {
		t.Fatalf("lost cancellation: %v", err)
	}
}

func TestCommandPropertiesRejectDuplicateKeys(t *testing.T) {
	for _, reply := range []string{
		"DropInPaths=/sensitive\nDropInPaths=\n",
		"NeedDaemonReload=yes\nNeedDaemonReload=no\n",
		"MainPID=123\nMainPID=0\n",
		"Linger=no\nLinger=yes\n",
	} {
		if _, err := commandProperties([]byte(reply)); err == nil || strings.Contains(err.Error(), "sensitive") {
			t.Errorf("accepted or exposed duplicate properties: %v", err)
		}
	}
}

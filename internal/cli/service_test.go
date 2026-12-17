package cli

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
)

type lifecycleFixture struct {
	action    string
	autostart *bool
	terminal  *bool
	removed   int
	err       error
}

func (f *lifecycleFixture) Control(_ context.Context, action string) error {
	f.action = action
	return f.err
}
func (f *lifecycleFixture) RemoveCore(context.Context) error { f.removed++; return f.err }
func (f *lifecycleFixture) SetAutostart(_ context.Context, enabled bool) error {
	f.autostart = &enabled
	return f.err
}
func (f *lifecycleFixture) SetTerminalProxy(_ context.Context, enabled bool) error {
	f.terminal = &enabled
	return f.err
}

func TestAutostartSetsExplicitValueWithoutChangingProcess(t *testing.T) {
	for _, action := range []string{"enable", "disable"} {
		f := &lifecycleFixture{}
		cmd := autostartCommand(action, func() serviceBackend { return f })
		cmd.SetArgs([]string{})
		if err := cmd.Execute(); err != nil || f.autostart == nil || *f.autostart != (action == "enable") || f.action != "" {
			t.Fatalf("autostart %s: %+v, %v", action, f, err)
		}
	}
}

func TestOffOnlyStopsAfterSuccessfulDisableRequestAndExplicitFlag(t *testing.T) {
	for _, tc := range []struct {
		args   []string
		err    error
		action string
	}{
		{[]string{}, nil, ""},
		{[]string{"--stop"}, nil, "stop"},
		{[]string{"--stop"}, errors.New("unverified shell"), ""},
	} {
		f := &lifecycleFixture{err: tc.err}
		cmd := offCommand(func() terminalBackend { return f })
		cmd.SetArgs(tc.args)
		var out, stderr bytes.Buffer
		cmd.SetOut(&out)
		cmd.SetErr(&stderr)
		cmd.SilenceErrors, cmd.SilenceUsage = true, true
		if err := cmd.Execute(); !errors.Is(err, tc.err) || f.terminal == nil || *f.terminal || f.action != tc.action {
			t.Fatalf("off %v: %+v, %v", tc.args, f, err)
		}
		if strings.Contains(stderr.String(), "Mihomo") != (tc.action == "stop") || (out.Len() != 0) != (tc.err == nil) {
			t.Fatalf("off %v: stdout=%q stderr=%q", tc.args, out.String(), stderr.String())
		}
	}
}

func TestUninstallUsesSharedRemovalWithoutStopping(t *testing.T) {
	f := &lifecycleFixture{err: errors.New("stop the core first")}
	cmd := uninstallCommand(func() removalBackend { return f })
	cmd.SetErr(&bytes.Buffer{})
	if err := cmd.Execute(); !errors.Is(err, f.err) || f.removed != 1 || f.action != "" {
		t.Fatal("uninstall hid preconditions or changed lifecycle automatically", err)
	}
}

func TestServiceCommandsUseSharedLifecycle(t *testing.T) {
	for _, action := range []string{"start", "stop", "restart"} {
		t.Run(action, func(t *testing.T) {
			f := &lifecycleFixture{}
			cmd := serviceCommand(action, func() serviceBackend { return f })
			if err := cmd.Execute(); err != nil || f.action != action {
				t.Fatalf("action=%q err=%v", f.action, err)
			}
		})
	}
}

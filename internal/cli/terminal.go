package cli

import (
	"context"
	"fmt"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/spf13/cobra"
)

func newOnCommand(backend func() *app.App) *cobra.Command {
	return &cobra.Command{
		Use: "on", Short: "Enable the proxy in this terminal, starting Mihomo if needed", Args: noArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			s, err := backend().EnsureTerminalProxy(cmd.Context())
			if err != nil {
				return err
			}
			tr := commandLocale(cmd).T
			message := tr("cli.terminal.enabling")
			if s.Pending && s.ActivationCommand != "" {
				message = tr("cli.terminal.activate", safe(s.ActivationCommand))
			} else if s.Applied && s.RevisionOnly {
				message = tr("terminal.state.on")
			}
			_, err = fmt.Fprintln(cmd.OutOrStdout(), message)
			return err
		},
	}
}

type terminalBackend interface {
	SetTerminalProxy(context.Context, bool) error
	Control(context.Context, string) error
}

func newOffCommand(backend func() *app.App) *cobra.Command {
	return offCommand(func() terminalBackend { return backend() })
}

func offCommand(backend func() terminalBackend) *cobra.Command {
	var stop bool
	cmd := &cobra.Command{
		Use: "off [--stop]", Short: "Disable the proxy in this terminal without stopping Mihomo", Args: noArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			a := backend()
			if err := a.SetTerminalProxy(cmd.Context(), false); err != nil {
				return err
			}
			tr := commandLocale(cmd).T
			fmt.Fprintln(cmd.OutOrStdout(), tr("cli.terminal.disabling"))
			if stop {
				fmt.Fprintln(cmd.ErrOrStderr(), tr("cli.terminal.stopping"))
				return a.Control(cmd.Context(), "stop")
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&stop, "stop", false, "Stop Mihomo and disconnect all its clients")
	return cmd
}

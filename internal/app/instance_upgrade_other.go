//go:build !linux

package app

import "context"

func (a *App) UpgradeInstance(context.Context, ConfirmInstanceUpgrade) error { return nil }

//go:build !linux

package app

import (
	"context"
	"errors"
	"os"

	"github.com/nelvko/lazyclash/internal/service/tun"
)

func (a *App) startTUNWatch(tun.Owner, *os.File) error { return errors.ErrUnsupported }
func (a *App) watchTUN(context.Context) error          { return errors.ErrUnsupported }

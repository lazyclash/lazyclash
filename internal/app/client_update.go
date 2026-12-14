package app

import (
	"context"

	"github.com/nelvko/lazyclash/internal/buildinfo"
	"github.com/nelvko/lazyclash/internal/clientrelease"
	"github.com/nelvko/lazyclash/internal/download"
)

// A client update has no instance transaction or service side effects.
func CheckClientUpdate(ctx context.Context, current string, cfg download.Config) clientrelease.Result {
	return clientrelease.Plan(clientrelease.Check(ctx, current, cfg), current, cfg)
}

func UpgradeClient(ctx context.Context, review clientrelease.Result, cfg download.Config, report func(download.Progress)) error {
	return clientrelease.Install(ctx, buildinfo.Version, review, cfg, report)
}

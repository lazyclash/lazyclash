package app

import "context"

// ConfirmInstanceUpgrade is called only for a previous TUN policy or grant.
// Neither decision permits a grant of host-wide network access.
type ConfirmInstanceUpgrade func(ctx context.Context, revokeUserGrant bool) (bool, error)

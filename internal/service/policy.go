package service

import "context"

// Managed operations use a single registration from verification
// through dispatch.
type Managed interface {
	Install(context.Context, string, string, string) error
	Verify(context.Context, string, string, string) error
	RemoveOwned(context.Context, string, string, string) error
	RemoveRegistered(context.Context, string, string, string, Registration) error
	Action(context.Context, string) error
}

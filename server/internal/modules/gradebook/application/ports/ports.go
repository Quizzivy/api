// Package ports is what the gradebook needs from outside it: the calendar
// zone of an account's profile, from identity.
package ports

import "context"

// Zones resolves the calendar zone an account's profile names, the centre's
// when it names none (adapters.ProfileZone).
type Zones interface {
	ZoneOf(ctx context.Context, userID string) (string, error)
}

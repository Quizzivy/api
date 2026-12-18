package domain

import "context"

// OwnershipTransfer gives one account's courses to another.
type OwnershipTransfer interface {
	// TransferOwnership moves every course from owns to to, deleted ones too,
	// and counts the live ones. Their units and lessons go with them.
	TransferOwnership(ctx context.Context, from, to string) (int, error)
}

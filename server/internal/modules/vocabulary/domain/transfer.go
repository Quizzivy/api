package domain

import "context"

// OwnershipTransfer gives one account's word lists to another.
type OwnershipTransfer interface {
	// TransferOwnership moves every word list from owns to to, deleted ones too,
	// and counts the live ones. Their words go with them.
	TransferOwnership(ctx context.Context, from, to string) (int, error)
}

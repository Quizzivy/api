package command

import (
	"context"

	"quizzivy/internal/modules/vocabulary/domain"
)

// TransferOwnership gives every word list From owns to To.
type TransferOwnership struct {
	From string
	To   string
}

// TransferOwnershipHandler moves word lists through Repo, which is bound to the
// transaction the whole transfer runs in.
type TransferOwnershipHandler struct {
	Repo domain.OwnershipTransfer
}

// Handle returns how many live word lists moved.
func (h TransferOwnershipHandler) Handle(ctx context.Context, cmd TransferOwnership) (int, error) {
	return h.Repo.TransferOwnership(ctx, cmd.From, cmd.To)
}

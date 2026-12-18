package command

import (
	"context"

	"quizzivy/internal/modules/courses/domain"
)

// TransferOwnership gives every course From owns to To.
type TransferOwnership struct {
	From string
	To   string
}

// TransferOwnershipHandler moves courses through Repo, which is bound to the
// transaction the whole transfer runs in.
type TransferOwnershipHandler struct {
	Repo domain.OwnershipTransfer
}

// Handle returns how many live courses moved.
func (h TransferOwnershipHandler) Handle(ctx context.Context, cmd TransferOwnership) (int, error) {
	return h.Repo.TransferOwnership(ctx, cmd.From, cmd.To)
}

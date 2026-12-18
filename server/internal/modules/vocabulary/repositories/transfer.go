package repositories

import (
	"context"
	"fmt"
)

// TransferOwnership implements domain.OwnershipTransfer, locking the word lists
// in id order.
func (p *Postgres) TransferOwnership(ctx context.Context, from, to string) (int, error) {
	var moved int
	if err := p.QueryRow(ctx, `
	WITH locked AS (
		SELECT x.id FROM app.word_lists x WHERE x.owner_id = $1::uuid ORDER BY x.id FOR NO KEY UPDATE
	), moved AS (
		UPDATE app.word_lists x SET owner_id = $2::uuid, updated_by = NULL FROM locked WHERE x.id = locked.id RETURNING x.deleted_at IS NULL AS live
	)
	SELECT count(*) FILTER (WHERE live)::int FROM moved`, from, to).Scan(&moved); err != nil {
		return 0, fmt.Errorf("vocabulary: transfer ownership: %w", err)
	}
	return moved, nil
}

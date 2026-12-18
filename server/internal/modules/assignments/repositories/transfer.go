package repositories

import (
	"context"
	"fmt"
)

// TransferOwnership implements domain.OwnershipTransfer. A course's lesson that
// both teachers deliver stays with each: the two are one assignment per teacher,
// and the new owner reaches the one left behind through its classes.
func (s *Postgres) TransferOwnership(ctx context.Context, from, to string) (int, error) {
	var moved int
	if err := s.QueryRow(ctx, `
	WITH locked AS (
		SELECT x.id FROM app.assignments x WHERE x.created_by = $1::uuid
		   AND NOT EXISTS (SELECT 1 FROM app.assignments o WHERE o.course_lesson_id = x.course_lesson_id AND o.created_by = $2::uuid) ORDER BY x.id FOR NO KEY UPDATE
	), moved AS (
		UPDATE app.assignments x SET created_by = $2::uuid FROM locked WHERE x.id = locked.id RETURNING true AS live
	)
	SELECT count(*) FILTER (WHERE live)::int FROM moved`, from, to).Scan(&moved); err != nil {
		return 0, fmt.Errorf("assignments: transfer ownership: %w", err)
	}
	return moved, nil
}

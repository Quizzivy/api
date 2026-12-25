package repositories

import (
	"context"
	"errors"
	"quizzivy/internal/modules/assignments/domain"
	"quizzivy/internal/shared/audit"
	"quizzivy/internal/shared/opt"
	"quizzivy/internal/shared/visibility"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

const entityAssignment = "assignment"

// Delete removes an inactive assignment the actor reaches while preserving
// assigned work and retained history. Another teacher's answers ErrNotFound
// before either refusal can reveal it. It answers the students who are to be
// told, read before the assignment is gone.
func (s *Postgres) Delete(ctx context.Context, req domain.Request, now time.Time) (domain.Extension, error) {
	tx, err := s.Begin(ctx)
	if err != nil {
		return domain.Extension{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var allowed bool
	err = tx.QueryRow(ctx, `SELECT published_at IS NULL OR closed_at IS NOT NULL OR closes_at <= $2 FROM app.assignments
		 WHERE id = $1 AND ($3::boolean OR id IN `+visibility.AssignmentIDs(4)+`) FOR UPDATE`,
		req.ID, now, req.All, opt.String(req.ActorID)).Scan(&allowed)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Extension{}, domain.ErrNotFound
	}
	if err != nil {
		return domain.Extension{}, err
	}
	if !allowed {
		return domain.Extension{}, domain.ErrNotArchived
	}

	tell, err := closes(ctx, tx, deletedQuery, req.ID, req.ActorID, now)
	if err != nil {
		return domain.Extension{}, err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM app.assignments WHERE id = $1`, req.ID); err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && (pgErr.Code == "23503" || pgErr.Code == "23001") {
			return domain.Extension{}, domain.ErrReferenced
		}
		return domain.Extension{}, err
	}
	if err := audit.Write(ctx, tx, audit.Entry{
		ActorUserID: &req.ActorID, Action: "assignment.deleted", Entity: entityAssignment, EntityID: &req.ID,
		OccurredAt: now, IP: opt.String(req.IP), UserAgent: opt.String(req.UserAgent),
	}); err != nil {
		return domain.Extension{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return domain.Extension{}, err
	}
	return tell, nil
}

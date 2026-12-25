package repositories

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"quizzivy/internal/modules/notifications/domain"
)

const insertUnlessSwitchedOff = `
	INSERT INTO app.notifications AS n (user_id, kind, params, target, dedupe_key)
	SELECT $1::uuid, $2::text, $3::text::jsonb, $4::text::jsonb, $5::text
	 WHERE coalesce((SELECT p.in_app FROM app.notification_preferences p
	                  WHERE p.user_id = $1::uuid AND p.event = $6::text), $7::boolean)
	ON CONFLICT (user_id, dedupe_key) DO UPDATE`

const upsert = insertUnlessSwitchedOff + `
	   SET kind    = EXCLUDED.kind,
	       target  = EXCLUDED.target,
	       read_at = NULL,
	       params  = CASE WHEN $8::boolean
	                 THEN EXCLUDED.params || jsonb_strip_nulls(jsonb_build_object(
	                        'count',   COALESCE((n.params->>'count')::int, 0)   + (EXCLUDED.params->>'count')::int,
	                        'toGrade', COALESCE((n.params->>'toGrade')::int, 0) + (EXCLUDED.params->>'toGrade')::int))
	                 ELSE EXCLUDED.params END
	RETURNING n.id::text`

const renew = insertUnlessSwitchedOff + `
	   SET kind       = EXCLUDED.kind,
	       target     = EXCLUDED.target,
	       read_at    = NULL,
	       id         = uuidv7(),
	       created_at = now(),
	       params     = EXCLUDED.params || CASE WHEN EXCLUDED.params ? 'count' THEN jsonb_build_object('count',
	                      CASE WHEN n.read_at IS NULL THEN COALESCE((n.params->>'count')::int, 0) ELSE 0 END
	                      + (EXCLUDED.params->>'count')::int) ELSE '{}'::jsonb END
	RETURNING n.id::text`

// recent is a stored row Since joins: one written within $8 of now.
const recent = `n.created_at > now() - $8::interval`

const since = insertUnlessSwitchedOff + `
	   SET kind       = EXCLUDED.kind,
	       target     = EXCLUDED.target,
	       read_at    = NULL,
	       id         = CASE WHEN ` + recent + ` THEN n.id ELSE uuidv7() END,
	       created_at = CASE WHEN ` + recent + ` THEN n.created_at ELSE now() END,
	       params     = EXCLUDED.params || CASE WHEN ` + recent + ` AND n.params ? 'previousScore'
	                      THEN jsonb_build_object('previousScore', n.params->'previousScore') ELSE '{}'::jsonb END
	RETURNING n.id::text`

// Upsert writes the notice in one statement, so that concurrent notices for
// one user and key each add to what the others stored and none is lost. The
// insert is skipped while the user's switch for the kind's event is off, or,
// never saved, is off by default (domain.DefaultInApp: the weekly summary); a
// kind without a switch is always written. On a conflict the stored row takes
// the notice's kind and target and becomes unread, and its params become the
// notice's under Replace, or under Add the notice's with count and toGrade
// summed with the stored ones where the notice carries them. Under Renew it
// also takes a new id and is created now, and its count is the notice's added
// to the stored one while that was unread, or the notice's alone, where it
// carries one. Under Since it joins a row written within domain.ChangeWindow and
// keeps what that one started from, or is Renew; a row that then says that a
// mark went back to where it was is deleted, and nothing was told. Only Renew
// and Since write the id and the moment, so a role that may update a
// notification's kind, params, target and read_at alone can write the others.
func (p *Postgres) Upsert(ctx context.Context, n domain.Notice) (bool, error) {
	params, err := domain.Encode(n.Params)
	if err != nil {
		return false, err
	}
	var target *string
	if n.Target != nil {
		encoded, err := json.Marshal(n.Target)
		if err != nil {
			return false, fmt.Errorf("notifications: target: %w", err)
		}
		target = new(string(encoded))
	}
	var event *string
	inApp := true
	if governing, ok := n.Kind.Event(); ok {
		event, inApp = new(string(governing)), domain.DefaultInApp(governing)
	}
	statement, args := upsert, []any{n.UserID, string(n.Kind), string(params), target, n.DedupeKey, event, inApp, n.Merge == domain.Add}
	switch n.Merge {
	case domain.Renew:
		statement, args = renew, args[:7]
	case domain.Since:
		return p.since(ctx, append(args[:7:7], domain.ChangeWindow))
	}
	var id string
	err = p.QueryRow(ctx, statement, args...).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("notifications: upsert: %w", err)
	}
	return true, nil
}

func (p *Postgres) since(ctx context.Context, args []any) (bool, error) {
	wrote := false
	err := p.InTx(ctx, "notifications: upsert a change", func(tx pgx.Tx) error {
		var id string
		err := tx.QueryRow(ctx, since, args...).Scan(&id)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("notifications: upsert a change: %w", err)
		}
		back, err := tx.Exec(ctx, `DELETE FROM app.notifications WHERE id = $1::uuid AND params->'previousScore' = params->'score'`, id)
		if err != nil {
			return fmt.Errorf("notifications: take a change back: %w", err)
		}
		wrote = back.RowsAffected() == 0
		return nil
	})
	return wrote, err
}

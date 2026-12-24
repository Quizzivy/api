package repositories

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"quizzivy/internal/modules/timetable/domain"
	"quizzivy/internal/platform/db"
	"quizzivy/internal/shared/visibility"
)

// tell gives move to the class's open notice, opening one when by asked to tell
// the class, and answers the notice's id, or nothing when nobody is told. It
// runs in the transaction of the write it tells, which holds the class's lock.
func tell(ctx context.Context, tx pgx.Tx, classID string, move domain.Move, by domain.Writer) (string, error) {
	n := domain.Notice{OpenedAt: by.Now}
	err := tx.QueryRow(ctx, `
		SELECT n.id::text, n.entries, n.authors::text[]
		  FROM app.class_session_notices n
		 WHERE n.class_id = $1::uuid AND n.opened_at > $2 AND n.opened_at <= $3
		 ORDER BY n.opened_at DESC LIMIT 1`, classID, by.Now.Add(-domain.NoticeWindow), by.Now).Scan(&n.ID, &n.Entries, &n.Authors)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return "", fmt.Errorf("timetable: the open notice of class %s: %w", classID, err)
	}
	if !n.Take(move, by.ActorID, by.Tell.Notify, by.Now) {
		return "", nil
	}
	entries, err := json.Marshal(n.Entries)
	if err != nil {
		return "", fmt.Errorf("timetable: encode the notice of class %s: %w", classID, err)
	}
	if n.ID != "" {
		if _, err := tx.Exec(ctx, `UPDATE app.class_session_notices SET entries = $2, authors = $3::uuid[] WHERE id = $1::uuid`, n.ID, entries, n.Authors); err != nil {
			return "", fmt.Errorf("timetable: update notice %s: %w", n.ID, err)
		}
		return n.ID, nil
	}
	if _, err := tx.Exec(ctx, `DELETE FROM app.class_session_notices WHERE class_id = $1::uuid AND opened_at < $2`, classID, by.Now.Add(-domain.NoticeKept)); err != nil {
		return "", fmt.Errorf("timetable: delete the old notices of class %s: %w", classID, err)
	}
	if err := tx.QueryRow(ctx, `
		INSERT INTO app.class_session_notices (class_id, opened_at, entries, authors)
		VALUES ($1::uuid, $2, $3, $4::uuid[]) RETURNING id::text`, classID, n.OpenedAt, entries, n.Authors).Scan(&n.ID); err != nil {
		return "", fmt.Errorf("timetable: open a notice for class %s: %w", classID, err)
	}
	return n.ID, nil
}

// ClassNotice returns the notice with whom it tells, in two queries.
func (p *Postgres) ClassNotice(ctx context.Context, noticeID string) (domain.ClassNotice, error) {
	out := domain.ClassNotice{}
	var teacher, zone *string
	err := p.QueryRow(ctx, `
		SELECT n.id::text, n.opened_at, n.entries, n.authors::text[], c.id::text, c.name, t.id::text, coalesce(t.time_zone, $2::text),
		       coalesce((SELECT jsonb_object_agg(w.id, coalesce(nullif(w.display_name, ''), w.full_name))
		                   FROM app.users w WHERE w.id = ANY(n.authors)), '{}')
		  FROM app.class_session_notices n
		  JOIN app.classes c ON c.id = n.class_id AND c.archived_at IS NULL
		  LEFT JOIN app.users t ON t.id = c.teacher_id AND t.disabled_at IS NULL
		 WHERE n.id = $1::uuid`, noticeID, domain.DefaultZone).
		Scan(&out.ID, &out.OpenedAt, &out.Entries, &out.Authors, &out.ClassID, &out.ClassName, &teacher, &zone, &out.Names)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.ClassNotice{}, domain.ErrNotFound
	}
	if err != nil {
		return domain.ClassNotice{}, fmt.Errorf("timetable: read notice %s: %w", noticeID, err)
	}
	if teacher != nil {
		out.Teacher = &domain.Reader{ID: *teacher, Zone: *zone}
	}
	out.Students, err = db.QueryMany(ctx, p, `
		SELECT u.id::text, coalesce(u.time_zone, $2::text)
		  FROM app.class_members m
		  JOIN app.users u ON u.id = m.user_id AND u.disabled_at IS NULL AND `+visibility.StudentLike("u")+`
		 WHERE m.class_id = $1::uuid
		 ORDER BY u.id`, []any{out.ClassID, domain.DefaultZone}, func(rows pgx.Rows) (domain.Reader, error) {
		var r domain.Reader
		return r, rows.Scan(&r.ID, &r.Zone)
	})
	if err != nil {
		return domain.ClassNotice{}, fmt.Errorf("timetable: the students of notice %s: %w", noticeID, err)
	}
	return out, nil
}

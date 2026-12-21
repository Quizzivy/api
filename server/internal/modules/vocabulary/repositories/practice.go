package repositories

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"quizzivy/internal/modules/vocabulary/domain"
	"quizzivy/internal/platform/db"
	"quizzivy/internal/shared/opt"
)

const ofStudent = `SELECT l.id AS list_id, l.name AS list_name, c.id AS class_id, c.name AS class_name,
	       max(f.new_words_per_day) OVER (PARTITION BY l.id)::int AS allowance, f.daily_reminder
	  FROM app.class_members m
	  JOIN app.classes c ON c.id = m.class_id AND c.archived_at IS NULL
	  JOIN app.flashcard_assignments f ON f.class_id = c.id
	  JOIN app.word_lists l ON l.id = f.word_list_id AND l.deleted_at IS NULL
	 WHERE m.user_id = $1::uuid`

func today(ctx context.Context, q db.Querier, studentID string, now time.Time) (domain.Day, error) {
	var zone string
	if err := q.QueryRow(ctx, `SELECT coalesce(time_zone, '') FROM app.users WHERE id = $1::uuid`, studentID).Scan(&zone); err != nil {
		return domain.Day{}, fmt.Errorf("vocabulary: student's zone: %w", err)
	}
	return domain.DayOf(now, zone), nil
}

// Today is the student's own day at now.
func (p *Postgres) Today(ctx context.Context, studentID string, now time.Time) (domain.Day, error) {
	return today(ctx, p, studentID, now)
}

// Home reads what the student has to practise today.
func (p *Postgres) Home(ctx context.Context, studentID string, now time.Time) (domain.PracticeHome, error) {
	day, err := today(ctx, p, studentID, now)
	if err != nil {
		return domain.PracticeHome{}, err
	}
	lists, err := db.QueryMany(ctx, p, `WITH mine AS (`+ofStudent+`)
		SELECT mine.list_id::text, mine.list_name, mine.class_id::text, mine.class_name, mine.allowance, mine.daily_reminder, t.words, t.known, t.review, t.unmet, t.met_today
		  FROM mine JOIN LATERAL (
		    SELECT count(*) AS words, count(*) FILTER (WHERE `+known+`) AS known, count(*) FILTER (WHERE r.due_at < $3) AS review,
		           count(*) FILTER (WHERE r.last_grade IS NULL) AS unmet, count(*) FILTER (WHERE r.first_reviewed_at >= $2) AS met_today
		      FROM app.words w
		      LEFT JOIN app.word_reviews r ON r.word_id = w.id AND r.student_id = $1::uuid AND r.last_grade IS NOT NULL
		     WHERE w.list_id = mine.list_id) t ON true
		 ORDER BY mine.class_name, mine.class_id, mine.list_name, mine.list_id`, []any{studentID, day.Start, day.End},
		func(rows pgx.Rows) (domain.PractisedList, error) {
			var list domain.PractisedList
			return list, rows.Scan(&list.ID, &list.Name, &list.Class.ID, &list.Class.Name, &list.Allowance, &list.Reminder,
				&list.Words, &list.Known, &list.Review, &list.Unmet, &list.MetToday)
		})
	if err != nil {
		return domain.PracticeHome{}, fmt.Errorf("vocabulary: student's lists: %w", err)
	}
	practised, err := db.QueryMany(ctx, p, `SELECT day FROM app.practice_days WHERE student_id = $1::uuid`, []any{studentID},
		func(rows pgx.Rows) (day time.Time, err error) { return day, rows.Scan(&day) })
	if err != nil {
		return domain.PracticeHome{}, fmt.Errorf("vocabulary: practised days: %w", err)
	}
	later, err := p.laterDue(ctx, studentID, day)
	if err != nil {
		return domain.PracticeHome{}, err
	}
	return domain.HomeOf(day, lists, practised, later), nil
}

// Practises is whether the asset is the recording of a word in a list the
// student practises.
func (p *Postgres) Practises(ctx context.Context, studentID, assetID string) (practised bool, err error) {
	if err := p.QueryRow(ctx, `WITH mine AS (`+ofStudent+`)
		SELECT EXISTS (SELECT 1 FROM app.words w WHERE w.audio_asset_id = $2::uuid AND w.list_id IN (SELECT list_id FROM mine))`,
		studentID, assetID).Scan(&practised); err != nil {
		return false, fmt.Errorf("vocabulary: practised recording: %w", err)
	}
	return practised, nil
}

func (p *Postgres) laterDue(ctx context.Context, studentID string, day domain.Day) (*domain.DueOn, error) {
	var due domain.DueOn
	err := p.QueryRow(ctx, `WITH mine AS (`+ofStudent+`)
		SELECT (r.due_at AT TIME ZONE $3)::date AS due_on, count(*)
		  FROM app.words w JOIN app.word_reviews r ON r.word_id = w.id AND r.student_id = $1::uuid AND r.last_grade IS NOT NULL
		 WHERE w.list_id IN (SELECT list_id FROM mine) AND r.due_at >= $2
		 GROUP BY due_on ORDER BY due_on LIMIT 1`, studentID, day.End, day.Zone()).Scan(&due.Day, &due.Count)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("vocabulary: next due day: %w", err)
	}
	return &due, nil
}

// Session reads the cards to practise now: the words met before, the longest
// due first, then today's new ones in each list's order.
func (p *Postgres) Session(ctx context.Context, studentID, listID string, now time.Time) (domain.Session, error) {
	if listID != "" {
		has, err := db.Exists(ctx, p, `SELECT 1 FROM (`+ofStudent+`) mine WHERE mine.list_id = $2::uuid`, studentID, listID)
		if err != nil {
			return domain.Session{}, fmt.Errorf("vocabulary: student's list: %w", err)
		}
		if !has {
			return domain.Session{}, domain.ErrListNotFound
		}
	}
	return p.cards(ctx, studentID, `SELECT DISTINCT mine.list_id, mine.list_name, mine.allowance
		  FROM (`+ofStudent+`) mine WHERE $4::uuid IS NULL OR mine.list_id = $4::uuid`, listID, now)
}

// LessonSession reads the cards of a lesson's list. A lesson asks the student to
// meet every word, so no allowance holds.
func (p *Postgres) LessonSession(ctx context.Context, studentID, listID string, now time.Time) (domain.Session, error) {
	return p.cards(ctx, studentID, `SELECT l.id, l.name, NULL::int FROM app.word_lists l WHERE l.id = $4::uuid AND l.deleted_at IS NULL`, listID, now)
}

// cards runs its statement with db.CustomPlan: the generic plan, which cannot see
// whose reviews they are, reads every student's reviews of each word.
func (p *Postgres) cards(ctx context.Context, studentID, lists, listID string, now time.Time) (domain.Session, error) {
	day, err := today(ctx, p, studentID, now)
	if err != nil {
		return domain.Session{}, err
	}
	var session domain.Session
	total := 0
	rows, err := p.Query(ctx, `WITH lists(id, name, allowance) AS (`+lists+`), met AS (
		  SELECT w.id, r.due_at, r.ease, r.interval_days, r.repetitions, r.lapses
		    FROM lists JOIN app.words w ON w.list_id = lists.id
		    JOIN app.word_reviews r ON r.word_id = w.id AND r.student_id = $1::uuid AND r.last_grade IS NOT NULL
		   WHERE r.due_at < $3
		), today AS MATERIALIZED (
		  SELECT lists.id, (SELECT count(*) FROM app.words o JOIN app.word_reviews r ON r.word_id = o.id AND r.student_id = $1::uuid
		           WHERE o.list_id = lists.id AND r.last_grade IS NOT NULL AND r.first_reviewed_at >= $2) AS met_today
		    FROM lists
		), unmet AS (
		  SELECT w.id, lists.allowance, lists.name, lists.id AS list_id, w.ordinal,
		         row_number() OVER (PARTITION BY lists.id ORDER BY w.ordinal) AS nth, today.met_today
		    FROM lists JOIN today ON today.id = lists.id JOIN app.words w ON w.list_id = lists.id
		   WHERE NOT EXISTS (SELECT 1 FROM app.word_reviews r WHERE r.word_id = w.id AND r.student_id = $1::uuid AND r.last_grade IS NOT NULL)
		), due AS (
		  SELECT id, false AS is_new, due_at, '' AS name, NULL::uuid AS list_id, 0 AS ordinal,
		         (ease * 100)::int AS ease, interval_days, repetitions, lapses FROM met
		  UNION ALL
		  SELECT id, true, NULL, name, list_id, ordinal, 0, 0, 0, 0 FROM unmet WHERE allowance IS NULL OR nth <= allowance - met_today
		)
		SELECT `+wordColumns+`, due.is_new, due.ease, due.interval_days, due.repetitions, due.lapses, count(*) OVER ()
		  FROM due JOIN app.words w ON w.id = due.id
		 ORDER BY due.is_new, due.due_at, due.name, due.list_id, due.ordinal, due.id LIMIT $5`,
		db.CustomPlan, studentID, day.Start, day.End, opt.String(listID), domain.MaxSessionCards)
	if err != nil {
		return session, fmt.Errorf("vocabulary: cards: %w", err)
	}
	var card domain.Card
	if _, err := pgx.ForEachRow(rows, []any{&card.ID, &card.Term, &card.PartOfSpeech, &card.Meaning, &card.Example, &card.AudioAssetID,
		&card.IsNew, &card.Review.Ease, &card.Review.IntervalDays, &card.Review.Repetitions, &card.Review.Lapses, &total}, func() error {
		if card.IsNew {
			card.Review = domain.NewReview()
		}
		session.Cards = append(session.Cards, card)
		return nil
	}); err != nil {
		return domain.Session{}, fmt.Errorf("vocabulary: cards: %w", err)
	}
	session.Remaining = total - len(session.Cards)
	return session, nil
}

// Review grades the word. The row of the student and the word is made first when
// there is none, without a grade, so that two grades at once wait for each
// other on it.
func (p *Postgres) Review(ctx context.Context, grade domain.Graded, lessonListID string) (outcome domain.Scheduled, err error) {
	err = p.InTx(ctx, "vocabulary: review", func(tx pgx.Tx) error {
		listID, err := lockReviewed(ctx, tx, grade, lessonListID)
		if err != nil {
			return err
		}
		card, last, err := lockCard(ctx, tx, grade)
		if err != nil {
			return err
		}
		if last != nil {
			outcome = *last
			return nil
		}
		next, due, err := domain.Next(card, grade.Grade, grade.Now)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE app.word_reviews
			   SET ease = $3::int / 100.0, interval_days = $4, repetitions = $5, lapses = $6, due_at = $7, last_grade = $8, last_review_id = $9::uuid, last_reviewed_at = $10
			 WHERE student_id = $1::uuid AND word_id = $2::uuid`, grade.StudentID, grade.WordID,
			next.Ease, next.IntervalDays, next.Repetitions, next.Lapses, due, grade.Grade, grade.ReviewID, grade.Now); err != nil {
			return fmt.Errorf("vocabulary: grade: %w", err)
		}
		outcome = domain.Scheduled{DueAt: due, IntervalDays: next.IntervalDays, Known: domain.IsKnown(next.IntervalDays, grade.Grade)}
		return recordPractice(ctx, tx, grade, listID)
	})
	if err != nil {
		return domain.Scheduled{}, err
	}
	return outcome, nil
}

// lockCard answers the card to grade, and how it was last graded when that was
// this very grade.
func lockCard(ctx context.Context, tx pgx.Tx, grade domain.Graded) (card domain.Review, last *domain.Scheduled, err error) {
	if _, err := tx.Exec(ctx, `INSERT INTO app.word_reviews (student_id, word_id, ease, interval_days, repetitions, lapses, due_at, last_review_id, first_reviewed_at, last_reviewed_at)
		 VALUES ($1::uuid, $2::uuid, $3::int / 100.0, 0, 0, 0, $4, $5::uuid, $4, $4) ON CONFLICT (student_id, word_id) DO NOTHING`,
		grade.StudentID, grade.WordID, domain.StartEase, grade.Now, grade.ReviewID); err != nil {
		return card, nil, fmt.Errorf("vocabulary: new card: %w", err)
	}
	var due time.Time
	var graded *domain.Grade
	var reviewID string
	if err := tx.QueryRow(ctx, `SELECT (ease * 100)::int, interval_days, repetitions, lapses, due_at, last_grade, last_review_id::text
		  FROM app.word_reviews WHERE student_id = $1::uuid AND word_id = $2::uuid FOR UPDATE`, grade.StudentID, grade.WordID).
		Scan(&card.Ease, &card.IntervalDays, &card.Repetitions, &card.Lapses, &due, &graded, &reviewID); err != nil {
		return card, nil, fmt.Errorf("vocabulary: card: %w", err)
	}
	if graded != nil && reviewID == grade.ReviewID {
		last = &domain.Scheduled{DueAt: due, IntervalDays: card.IntervalDays, Known: domain.IsKnown(card.IntervalDays, *graded)}
	}
	return card, last, nil
}

func lockReviewed(ctx context.Context, tx pgx.Tx, grade domain.Graded, lessonListID string) (listID string, err error) {
	err = tx.QueryRow(ctx, `SELECT w.list_id::text FROM app.words w JOIN app.word_lists l ON l.id = w.list_id AND l.deleted_at IS NULL
		 WHERE w.id = $2::uuid AND CASE WHEN $3::uuid IS NULL THEN w.list_id IN (SELECT mine.list_id FROM (`+ofStudent+`) mine) ELSE w.list_id = $3::uuid END
		   FOR KEY SHARE OF w`, grade.StudentID, grade.WordID, opt.String(lessonListID)).Scan(&listID)
	if err != nil {
		return "", fmt.Errorf("vocabulary: word to grade: %w", notFoundAs(err, domain.ErrWordNotFound))
	}
	return listID, nil
}

func recordPractice(ctx context.Context, tx pgx.Tx, grade domain.Graded, listID string) error {
	day, err := today(ctx, tx, grade.StudentID, grade.Now)
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO app.practice_days AS d (student_id, day, reviews) VALUES ($1::uuid, $2::date, 1)
		 ON CONFLICT (student_id, day) DO UPDATE SET reviews = d.reviews + 1`, grade.StudentID, day.Date); err != nil {
		return fmt.Errorf("vocabulary: practised day: %w", err)
	}
	if grade.LessonID == "" {
		return nil
	}
	if _, err := tx.Exec(ctx, `INSERT INTO app.lesson_progress (lesson_id, student_id, completed_at)
		 SELECT $2::uuid, $1::uuid, $4
		  WHERE NOT EXISTS (SELECT 1 FROM app.words w WHERE w.list_id = $3::uuid AND NOT EXISTS (
		    SELECT 1 FROM app.word_reviews r WHERE r.word_id = w.id AND r.student_id = $1::uuid AND r.last_grade IS NOT NULL))
		 ON CONFLICT (lesson_id, student_id) DO NOTHING`, grade.StudentID, grade.LessonID, listID, grade.Now); err != nil {
		return fmt.Errorf("vocabulary: complete lesson: %w", err)
	}
	return nil
}

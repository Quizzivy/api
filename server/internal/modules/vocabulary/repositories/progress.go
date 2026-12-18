package repositories

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"quizzivy/internal/modules/vocabulary/domain"
	"quizzivy/internal/platform/db"
	"quizzivy/internal/shared/access"
	"quizzivy/internal/shared/opt"
	"quizzivy/internal/shared/paging"
)

const defaultStudents = 20

const practisedThisWeek = `EXISTS (SELECT 1 FROM app.practice_days d WHERE d.student_id = u.id
	AND d.day >= date_trunc('week', %s::timestamptz AT TIME ZONE coalesce(u.time_zone, '` + domain.DefaultZone + `'))::date)`

type practice struct {
	listID  string
	viewer  string
	classID string
	query   string
}

type tallied struct {
	id    string
	term  string
	tally *domain.WordTally
}

func (p practice) students() string {
	return `(SELECT DISTINCT u.id FROM ` + practisingClasses("$1::uuid", 2) + ` AND ($3::uuid IS NULL OR c.id = $3::uuid) JOIN ` + joinedMembers("c.id") + `)`
}

func (p practice) args(rest ...any) []any {
	return append([]any{p.listID, opt.String(p.viewer), opt.String(p.classID)}, rest...)
}

func (p *Postgres) tallies(ctx context.Context, of practice) ([]tallied, error) {
	words, err := db.QueryMany(ctx, p, `WITH s AS MATERIALIZED `+of.students()+`, t AS (
		  SELECT r.word_id, count(*) AS graded, count(*) FILTER (WHERE `+known+`) AS known, count(*) FILTER (WHERE r.last_grade <= 2) AS struggling,
		         count(*) FILTER (WHERE r.last_grade = 1) AS forgotten
		    FROM app.words w JOIN app.word_reviews r ON r.word_id = w.id AND r.last_grade IS NOT NULL
		   WHERE w.list_id = $1::uuid AND r.student_id IN (SELECT id FROM s)
		   GROUP BY r.word_id
		)
		SELECT w.id::text, w.term, EXISTS (SELECT 1 FROM `+practisingClasses("$1::uuid", 2)+`), (SELECT count(*) FROM s),
		       coalesce(t.graded, 0), coalesce(t.known, 0), coalesce(t.struggling, 0), coalesce(t.forgotten, 0)
		  FROM app.words w LEFT JOIN t ON t.word_id = w.id
		 WHERE w.list_id = $1::uuid AND ($4 = '' OR `+matches("w.term", 4)+` OR `+matches("w.meaning", 4)+`)
		 ORDER BY w.ordinal`, of.args(db.EscapeLike(of.query)), func(rows pgx.Rows) (tallied, error) {
		var word tallied
		var practised bool
		var tally domain.WordTally
		err := rows.Scan(&word.id, &word.term, &practised, &tally.Students, &tally.Graded, &tally.Known, &tally.Struggling, &tally.Forgotten)
		if practised {
			word.tally = &tally
		}
		return word, err
	})
	if err != nil {
		return nil, fmt.Errorf("vocabulary: tallies: %w", err)
	}
	return words, nil
}

// Stats reads how the list is going over the caller's classes that practise it,
// or over classID alone.
func (p *Postgres) Stats(ctx context.Context, scope access.Scope, listID, classID string) (domain.ListStats, error) {
	if _, err := getList(ctx, p, scope, listID); err != nil {
		return domain.ListStats{}, err
	}
	of := practice{listID: listID, viewer: scope.UserID, classID: classID}
	if classID != "" {
		if err := p.givenClass(ctx, scope, listID, classID); err != nil {
			return domain.ListStats{}, err
		}
	}
	words, err := p.tallies(ctx, of)
	if err != nil {
		return domain.ListStats{}, err
	}
	tallied := make([]domain.TalliedWord, len(words))
	for i, word := range words {
		tallied[i] = domain.TalliedWord{ID: word.id, Term: word.term}
		if word.tally != nil {
			tallied[i].WordTally = *word.tally
		}
	}
	var assigned, practising int
	if err := p.QueryRow(ctx, `SELECT count(*), count(*) FILTER (WHERE EXISTS (
		  SELECT 1 FROM app.word_reviews r JOIN app.words w ON w.id = r.word_id AND w.list_id = $1::uuid WHERE r.student_id = s.id))
		  FROM `+of.students()+` s`, of.args()...).Scan(&assigned, &practising); err != nil {
		return domain.ListStats{}, fmt.Errorf("vocabulary: students practising: %w", err)
	}
	return domain.StatsOf(tallied, assigned, practising), nil
}

func (p *Postgres) givenClass(ctx context.Context, scope access.Scope, listID, classID string) error {
	found, err := db.Exists(ctx, p, `SELECT 1 FROM `+givenClasses("$1::uuid", 2)+` WHERE c.id = $3::uuid`,
		listID, opt.String(scope.UserID), classID)
	if err != nil {
		return fmt.Errorf("vocabulary: class of list: %w", err)
	}
	if !found {
		return domain.ErrClassNotFound
	}
	return nil
}

// Classes returns the caller's classes that have the list, by name with the
// archived ones last.
func (p *Postgres) Classes(ctx context.Context, scope access.Scope, listID string, now time.Time) ([]domain.ClassProgress, error) {
	return classesOf(ctx, p, scope, listID, nil, now)
}

func classesOf(ctx context.Context, q db.Querier, scope access.Scope, listID string, only []string, now time.Time) ([]domain.ClassProgress, error) {
	list, err := getList(ctx, q, scope, listID)
	if err != nil {
		return nil, err
	}
	classes, err := db.QueryMany(ctx, q, `SELECT c.id::text, c.name, c.archived_at IS NOT NULL, f.new_words_per_day, f.daily_reminder, s.students, s.practised, s.known
		  FROM `+givenClasses("$1::uuid", 2)+`
		  CROSS JOIN LATERAL (
		    SELECT count(*) AS students, count(*) FILTER (WHERE `+fmt.Sprintf(practisedThisWeek, "$3")+`) AS practised,
		           coalesce(sum((SELECT count(*) FROM app.words w JOIN app.word_reviews r ON r.word_id = w.id AND `+known+`
		             WHERE w.list_id = $1::uuid AND r.student_id = u.id)), 0)::int AS known
		      FROM (VALUES (c.id)) k(id) JOIN `+joinedMembers("k.id")+`) s
		 WHERE $4::uuid[] IS NULL OR c.id = ANY($4::uuid[])
		 ORDER BY c.archived_at IS NOT NULL, c.name, c.id`, []any{listID, opt.String(scope.UserID), now, only}, func(rows pgx.Rows) (domain.ClassProgress, error) {
		var class domain.ClassProgress
		var knows int
		err := rows.Scan(&class.Class.ID, &class.Class.Name, &class.Archived, &class.NewWordsPerDay, &class.DailyReminder,
			&class.Students, &class.PractisedThisWeek, &knows)
		class.KnownPercent = domain.AverageKnown(knows, class.Students, list.WordCount)
		return class, err
	})
	if err != nil {
		return nil, fmt.Errorf("vocabulary: classes of list: %w", err)
	}
	return classes, nil
}

// Students returns a page of the class's active students: those who have not
// practised this week first, then the one who practised longest ago, then by
// name.
func (p *Postgres) Students(ctx context.Context, scope access.Scope, filter domain.StudentFilter, now time.Time) ([]domain.StudentProgress, paging.Page, error) {
	number, size, offset := paging.Clamp(filter.Page, filter.Limit, defaultStudents, maxPageSize)
	page := paging.Page{Number: number, Size: size}
	if _, err := getList(ctx, p, scope, filter.ListID); err != nil {
		return nil, page, err
	}
	if err := p.givenClass(ctx, scope, filter.ListID, filter.ClassID); err != nil {
		return nil, page, err
	}
	students := `(SELECT u.id, ` + personName + ` AS name, ` + fmt.Sprintf(practisedThisWeek, "$2") + ` AS practised,
		       (SELECT max(d.day) FROM app.practice_days d WHERE d.student_id = u.id) AS last_day
		  FROM (VALUES ($1::uuid)) k(id) JOIN ` + joinedMembers("k.id") + `) s WHERE ($3::boolean IS NULL OR s.practised = $3::boolean)
		   AND ($4 = '' OR ` + matches("s.name", 4) + `)`
	args := []any{filter.ClassID, now, filter.Practised, db.EscapeLike(filter.Query)}
	var err error
	if page.Total, err = db.Count(ctx, p, `SELECT count(*) FROM `+students, args...); err != nil {
		return nil, page, fmt.Errorf("vocabulary: count students: %w", err)
	}
	rows, err := db.QueryMany(ctx, p, `SELECT s.id::text, s.name, s.practised, s.last_day, r.met, r.known FROM (SELECT * FROM `+students+`) s
		 CROSS JOIN LATERAL (SELECT count(*) AS met, count(*) FILTER (WHERE `+known+`) AS known
		   FROM app.words w JOIN app.word_reviews r ON r.word_id = w.id AND r.last_grade IS NOT NULL
		  WHERE w.list_id = $5::uuid AND r.student_id = s.id) r
		 ORDER BY s.practised, s.last_day NULLS FIRST, s.name, s.id LIMIT $6 OFFSET $7`,
		append(args, filter.ListID, size, offset), func(rows pgx.Rows) (domain.StudentProgress, error) {
			var student domain.StudentProgress
			return student, rows.Scan(&student.Student.ID, &student.Student.Name, &student.PractisedThisWeek, &student.LastPractisedOn,
				&student.WordsMet, &student.WordsKnown)
		})
	if err != nil {
		return nil, page, fmt.Errorf("vocabulary: students: %w", err)
	}
	return rows, page, nil
}

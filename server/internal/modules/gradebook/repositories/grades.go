package repositories

import (
	"context"
	"fmt"
	"time"

	"quizzivy/internal/modules/gradebook/domain"
	"quizzivy/internal/shared/answered"
	"quizzivy/internal/shared/bands"
	"quizzivy/internal/shared/schedule"
)

// MemberClasses reads the student's classes by name, each with whether an
// assignment given through it holds an attempt they handed in.
func (p *Postgres) MemberClasses(ctx context.Context, studentID string) ([]domain.MemberClass, error) {
	rows, err := p.Query(ctx, `
		SELECT c.id::text, c.name, c.archived_at IS NOT NULL,
		       EXISTS (SELECT 1 FROM app.assignment_classes ac
		                 JOIN app.attempts at ON at.assignment_id = ac.assignment_id
		                WHERE ac.class_id = c.id AND at.student_id = $1::uuid
		                  AND at.status IN ('submitted', 'timed_out', 'graded'))
		  FROM app.class_members m
		  JOIN app.classes c ON c.id = m.class_id
		 WHERE m.user_id = $1::uuid
		 ORDER BY c.name, c.id`, studentID)
	if err != nil {
		return nil, fmt.Errorf("gradebook: the student's classes: %w", err)
	}
	defer rows.Close()
	out := []domain.MemberClass{}
	for rows.Next() {
		var c domain.MemberClass
		if err := rows.Scan(&c.ID, &c.Name, &c.Archived, &c.HasResults); err != nil {
			return nil, fmt.Errorf("gradebook: the student's classes: %w", err)
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// chosen is, per assignment the student $1 handed in (given through class
// $2 when it is set), the attempt an item holds and whether it shows its
// score at $3: the best graded attempt when the review policy shows the
// score now under the student's own close, else the latest handed in.
// Voided attempts never count.
func chosen() string {
	return `
		WITH mine AS (
		  SELECT at.id, at.assignment_id, at.submitted_at, at.graded_at, at.score_earned, at.score_total,
		         a.review_show_score AND (a.review_release = 'on_submit' OR $3::timestamptz >= ` + schedule.CloseOf("o") + `) AS shows
		    FROM app.attempts at
		    JOIN app.assignments a ON a.id = at.assignment_id AND a.course_lesson_id IS NULL
		    ` + schedule.OverrideJoin("at.student_id") + `
		   WHERE at.student_id = $1::uuid AND at.status IN ('submitted', 'timed_out', 'graded')
		     AND ($2::uuid IS NULL OR EXISTS (SELECT 1 FROM app.assignment_classes ac
		                                       WHERE ac.assignment_id = at.assignment_id AND ac.class_id = $2::uuid))
		), best AS (
		  SELECT DISTINCT ON (m.assignment_id) m.assignment_id, m.id
		    FROM mine m
		   WHERE m.shows AND m.graded_at IS NOT NULL
		   ORDER BY m.assignment_id, m.score_earned / nullif(m.score_total, 0) DESC NULLS LAST, m.submitted_at DESC, m.id
		), latest AS (
		  SELECT DISTINCT ON (m.assignment_id) m.assignment_id, m.id
		    FROM mine m
		   ORDER BY m.assignment_id, m.submitted_at DESC, m.id DESC
		), chosen AS (
		  SELECT l.assignment_id, coalesce(b.id, l.id) AS attempt_id, b.id IS NOT NULL AS scored
		    FROM latest l LEFT JOIN best b ON b.assignment_id = l.assignment_id
		)`
}

// GradeItems reads up to q.Limit+1 items, newest first by the chosen
// attempt's hand-in. An item's class is the class given $2, else the
// student's first class by name among the assignment's targets, else none.
func (p *Postgres) GradeItems(ctx context.Context, q domain.GradesQuery) ([]domain.StudentGradeItem, error) {
	rows, err := p.Query(ctx, chosen()+`
		SELECT ch.assignment_id::text, c.id::text, t.title, cl.id::text, cl.name, c.submitted_at, ch.scored,
		       EXISTS (SELECT 1 FROM app.attempt_answers ans WHERE ans.attempt_id = c.id AND `+answered.AwaitsGrade("ans")+`),
		       CASE WHEN ch.scored THEN c.score_earned::float8 END,
		       CASE WHEN ch.scored THEN c.score_total::float8 END,
		       CASE WHEN ch.scored THEN `+bands.OfPaper("c")+`::float8 END
		  FROM chosen ch
		  JOIN app.attempts c ON c.id = ch.attempt_id
		  JOIN app.assignments a ON a.id = ch.assignment_id
		  JOIN app.tests t ON t.id = a.test_id
		  LEFT JOIN LATERAL (
		    SELECT x.id, x.name FROM app.assignment_classes ac
		      JOIN app.classes x ON x.id = ac.class_id
		      JOIN app.class_members m ON m.class_id = x.id AND m.user_id = $1::uuid
		     WHERE ac.assignment_id = ch.assignment_id AND ($2::uuid IS NULL OR x.id = $2::uuid)
		     ORDER BY x.name, x.id LIMIT 1
		  ) cl ON true
		 WHERE $4::timestamptz IS NULL OR c.submitted_at < $4::timestamptz
		 ORDER BY c.submitted_at DESC, c.id DESC
		 LIMIT $5`,
		q.StudentID, nullable(q.ClassID), q.Now, q.Before, q.Limit+1)
	if err != nil {
		return nil, fmt.Errorf("gradebook: the student's grades: %w", err)
	}
	defer rows.Close()
	out := []domain.StudentGradeItem{}
	for rows.Next() {
		var it domain.StudentGradeItem
		var classID, className *string
		var scored, waiting bool
		var earned, total, band *float64
		var at *time.Time
		if err := rows.Scan(&it.AssignmentID, &it.AttemptID, &it.Title, &classID, &className, &at, &scored, &waiting, &earned, &total, &band); err != nil {
			return nil, fmt.Errorf("gradebook: the student's grades: %w", err)
		}
		if at != nil {
			it.SubmittedAt = *at
		}
		if classID != nil {
			it.Class = &domain.Class{ID: *classID, Name: deref(className)}
		}
		it.Display = display(scored, waiting)
		if scored && earned != nil && total != nil {
			it.Score, it.Max, it.Band = *earned, *total, band
			if *total > 0 {
				percent := domain.Round1(100 * *earned / *total)
				it.Percent = &percent
			}
		}
		out = append(out, it)
	}
	return out, rows.Err()
}

func display(scored, waiting bool) domain.GradeDisplay {
	switch {
	case scored:
		return domain.DisplayScore
	case waiting:
		return domain.DisplayPending
	default:
		return domain.DisplaySubmitted
	}
}

func nullable(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

// GradeSummary reads, over the items showing a score, the mean percentage
// and, per skill frozen on the attempts' questions, earned over possible.
func (p *Postgres) GradeSummary(ctx context.Context, q domain.GradesQuery) (*float64, []domain.StudentSkill, error) {
	rows, err := p.Query(ctx, chosen()+`, scored AS (
		  SELECT c.id, c.test_version_id, c.score_earned, c.score_total
		    FROM chosen ch JOIN app.attempts c ON c.id = ch.attempt_id
		   WHERE ch.scored
		)
		SELECT NULL::text, round(avg(100 * s.score_earned / nullif(s.score_total, 0)), 1)::float8
		  FROM scored s
		UNION ALL
		SELECT x.skill, round(100 * x.earned / x.possible, 1)::float8
		  FROM (
		    SELECT tq.skill, sum(coalesce(ans.final_score, 0)) AS earned, sum(tq.points) AS possible
		      FROM scored s
		      JOIN app.test_version_sections ts ON ts.test_version_id = s.test_version_id
		      JOIN app.test_version_questions tq ON tq.test_version_section_id = ts.id
		      LEFT JOIN app.attempt_answers ans ON ans.attempt_id = s.id AND ans.question_id = tq.id
		     WHERE tq.skill IS NOT NULL AND tq.points > 0
		     GROUP BY tq.skill
		  ) x
		 WHERE x.possible > 0`,
		q.StudentID, nullable(q.ClassID), q.Now)
	if err != nil {
		return nil, nil, fmt.Errorf("gradebook: the student's summary: %w", err)
	}
	defer rows.Close()
	var average *float64
	skills := []domain.StudentSkill{}
	for rows.Next() {
		var skill *string
		var value *float64
		if err := rows.Scan(&skill, &value); err != nil {
			return nil, nil, fmt.Errorf("gradebook: the student's summary: %w", err)
		}
		switch {
		case skill == nil:
			average = value
		case value != nil:
			skills = append(skills, domain.StudentSkill{Skill: *skill, Percent: *value})
		}
	}
	return average, skills, rows.Err()
}

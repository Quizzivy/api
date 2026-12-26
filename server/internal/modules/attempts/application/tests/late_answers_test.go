//go:build integration

package application_test

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"quizzivy/internal/modules/attempts/application"
	"quizzivy/internal/modules/attempts/application/command"
	"quizzivy/internal/modules/attempts/application/query"
	"quizzivy/internal/modules/attempts/domain"
	notificationsdomain "quizzivy/internal/modules/notifications/domain"
	"quizzivy/internal/shared/access"
)

func choose(option string) []byte {
	return []byte(`{"type":"choice","optionIds":["` + option + `"]}`)
}

func write(words string) []byte { return []byte(`{"type":"text","value":"` + words + `"}`) }

func lateInput(w world, s domain.Session, answers map[string][]byte) domain.LateInput {
	in := domain.LateInput{AttemptID: s.Attempt.ID, StudentID: w.student, SessionID: s.SessionID}
	for id, payload := range answers {
		in.Answers = append(in.Answers, domain.LateSubmission{Answer: domain.Answer{QuestionID: id, Payload: payload}})
	}
	return in
}

func sendLate(t *testing.T, svc *application.Application, in domain.LateInput) domain.LateResult {
	t.Helper()
	taken, err := svc.Commands.SendLate.Handle(t.Context(), command.SendLate{Input: in})
	if err != nil {
		t.Fatalf("send late: %v", err)
	}
	return taken
}

func saveOne(t *testing.T, svc *application.Application, w world, s domain.Session, question string, payload []byte) {
	t.Helper()
	active := 1000
	if _, err := svc.Commands.Save.Handle(t.Context(), command.Save{Input: domain.SaveInput{
		AttemptID: s.Attempt.ID, StudentID: w.student, SessionID: s.SessionID, ActiveMs: &active,
		Answers: []domain.Answer{{QuestionID: question, Payload: payload}},
	}}); err != nil {
		t.Fatalf("save: %v", err)
	}
}

func wrongOption(t *testing.T, pool *pgxpool.Pool, question string) string {
	t.Helper()
	var id string
	if err := pool.QueryRow(t.Context(),
		`SELECT id::text FROM app.test_version_options WHERE test_version_question_id = $1::uuid AND NOT is_correct ORDER BY ordinal LIMIT 1`, question).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

func paperNow(t *testing.T, pool *pgxpool.Pool, attempt string) (status string, earned float64) {
	t.Helper()
	if err := pool.QueryRow(t.Context(), `SELECT status::text, coalesce(score_earned, -1)::float8 FROM app.attempts WHERE id = $1::uuid`, attempt).Scan(&status, &earned); err != nil {
		t.Fatal(err)
	}
	return status, earned
}

func lateRowsOf(t *testing.T, pool *pgxpool.Pool, attempt string) int {
	t.Helper()
	return count(t, pool, `SELECT count(*) FROM app.attempt_late_answers WHERE attempt_id = $1::uuid`, attempt)
}

// lateWorld is a paper whose time ran out while its student was offline: the
// choice saved wrong, everything else unsaved.
func lateWorld(t *testing.T) (*pgxpool.Pool, *told, *application.Application, world, domain.Session) {
	t.Helper()
	pool := newPool(t)
	w := seedWorld(t, pool, openAssignment())
	tell := &told{}
	svc := announcing(pool, tell, nil)
	session := startFor(t, svc, w, w.student)
	saveOne(t, svc, w, session, w.choice, choose(wrongOption(t, pool, w.choice)))
	expire(t, pool, session.Attempt.ID)
	return pool, tell, svc, w, session
}

// TestAnswersThatArriveLateAreKeptApartAndChangeNoMark fails when an answer
// typed offline and sent after the deadline is lost, counted, or told as counted
// to the student or the teacher.
func TestAnswersThatArriveLateAreKeptApartAndChangeNoMark(t *testing.T) {
	pool, tell, svc, w, session := lateWorld(t)
	right := correctOption(t, pool, w.choice)
	in := lateInput(w, session, map[string][]byte{w.choice: choose(right), w.essay: write("Tôi dậy lúc 6 giờ."), w.listening: []byte(`{"type":"choice","optionIds":[]}`)})
	taken := sendLate(t, svc, in)

	want := []string{w.choice, w.essay}
	slices.Sort(want)
	if !slices.Equal(taken.Late, want) {
		t.Errorf("late = %v, want the choice and the essay %v", taken.Late, want)
	}
	if status, earned := paperNow(t, pool, session.Attempt.ID); status != "timed_out" || earned != 0 {
		t.Errorf("the paper is %s with %v, want timed_out with 0: a late answer earns nothing", status, earned)
	}
	if n := answerCount(t, pool, session.Attempt.ID); n != 1 {
		t.Errorf("%d answers count, want the one saved in time", n)
	}

	result, err := svc.Queries.Result.Handle(t.Context(), query.Result{AttemptID: session.Attempt.ID, StudentID: w.student})
	if err != nil {
		t.Fatal(err)
	}
	if result.Score == nil || result.Score.Earned != 0 || result.Score.PendingManual != 0 {
		t.Errorf("the student reads %+v, want 0 with nothing to mark", result.Score)
	}
	for _, q := range result.Questions {
		late := q.ID == w.choice || q.ID == w.essay
		if (q.Late != nil) != late || late && q.Late.AcceptedAt != nil {
			t.Errorf("question %s: late = %+v", q.ID, q.Late)
		}
		if q.ID == w.essay && q.Answer != nil {
			t.Errorf("the essay reads as answered: %s", q.Answer)
		}
	}
	review, err := svc.Queries.Review.Handle(t.Context(), query.Review{AttemptID: session.Attempt.ID, Scope: everyone})
	if err != nil {
		t.Fatal(err)
	}
	if len(review.LateAnswers) != 2 || len(review.Answers) != 1 || review.Score.Earned != 0 || review.Score.PendingManual != 0 {
		t.Errorf("the teacher reads %d late, %d counted and %+v", len(review.LateAnswers), len(review.Answers), review.Score)
	}

	told := tell.of(notificationsdomain.AttemptLateAnswers)
	if len(told) != 1 {
		t.Fatalf("told %+v, want the teacher once", told)
	}
	n := told[0]
	if n.UserID != w.admin || n.Params != (notificationsdomain.LateAnswers{StudentName: "Người dùng", Title: titleOf(t, pool, w), Count: 2}) ||
		*n.Target != (notificationsdomain.Target{Route: notificationsdomain.RouteAttempt, AttemptID: session.Attempt.ID, AssignmentID: w.assignment}) {
		t.Errorf("notice %+v on %+v", n, *n.Target)
	}
	if submitted := tell.of(notificationsdomain.AttemptSubmitted); len(submitted) != 1 {
		t.Errorf("told of %d papers handed in, want the one this closed", len(submitted))
	}
}

// TestSendingLateAnswersAgainChangesNothing fails when a retry after a lost
// response rewrites what arrived first, or tells the teacher twice.
func TestSendingLateAnswersAgainChangesNothing(t *testing.T) {
	pool, tell, svc, w, session := lateWorld(t)
	first := sendLate(t, svc, lateInput(w, session, map[string][]byte{w.essay: write("Lần một")}))
	again := sendLate(t, svc, lateInput(w, session, map[string][]byte{w.essay: write("Lần một")}))
	if want := []string{w.essay}; !slices.Equal(first.Late, want) || !slices.Equal(again.Late, want) || len(first.NotKept)+len(again.NotKept) != 0 {
		t.Errorf("told %+v then %+v, want the essay as late both times", first, again)
	}
	second := sendLate(t, svc, lateInput(w, session, map[string][]byte{w.essay: write("Lần hai")}))
	if len(second.Late) != 0 || !slices.Equal(second.NotKept, []string{w.essay}) {
		t.Errorf("told %+v of other words, want them not kept: the teacher reads the first", second)
	}
	var words string
	if err := pool.QueryRow(t.Context(), `SELECT payload->>'value' FROM app.attempt_late_answers WHERE attempt_id = $1::uuid`, session.Attempt.ID).Scan(&words); err != nil {
		t.Fatal(err)
	}
	if words != "Lần một" {
		t.Errorf("kept %q, want the first to arrive", words)
	}
	if n := len(tell.of(notificationsdomain.AttemptLateAnswers)); n != 1 {
		t.Errorf("told %d times, want once", n)
	}
}

// TestAPaperHandedInOnTimeNamesTheAnswersItLacks fails when a student is told
// that an answer was lost whose save did arrive, only its response did not, or
// is not told of one that did not.
func TestAPaperHandedInOnTimeNamesTheAnswersItLacks(t *testing.T) {
	pool := newPool(t)
	svc, w, session := started(t, pool)
	picked := choose(correctOption(t, pool, w.choice))
	saveOne(t, svc, w, session, w.choice, picked)
	hand(t, svc, session, w.student)
	_, err := svc.Commands.SendLate.Handle(t.Context(), command.SendLate{Input: lateInput(w, session, map[string][]byte{w.choice: picked, w.essay: write("Tôi dậy sớm")})})
	var refused *domain.LateRefusedError
	if !errors.As(err, &refused) || !slices.Equal(refused.QuestionIDs, []string{w.essay}) {
		t.Errorf("refused with %v, want the essay named alone", err)
	}
}

// refusedNaming reads a refusal as a closed paper that names n answers as not counted.
func refusedNaming(n int) func(error) bool {
	return func(err error) bool {
		var refused *domain.LateRefusedError
		return errors.As(err, &refused) && len(refused.QuestionIDs) == n
	}
}

// TestAPaperThatDidNotRunOutOfTimeTakesNoLateAnswer fails when a late answer is
// kept for a paper that is open, was handed in, belongs to another tab or
// student, or no longer counts.
func TestAPaperThatDidNotRunOutOfTimeTakesNoLateAnswer(t *testing.T) {
	for name, c := range map[string]struct {
		before func(t *testing.T, pool *pgxpool.Pool, svc *application.Application, w world, s domain.Session, in *domain.LateInput)
		want   func(error) bool
	}{
		"its time was extended": {
			before: func(*testing.T, *pgxpool.Pool, *application.Application, world, domain.Session, *domain.LateInput) {},
			want:   func(err error) bool { return errors.As(err, new(*domain.DeadlineNotReachedError)) },
		},
		"handed in on time": {
			before: func(t *testing.T, _ *pgxpool.Pool, svc *application.Application, w world, s domain.Session, _ *domain.LateInput) {
				hand(t, svc, s, w.student)
			},
			want: func(err error) bool { return errors.Is(err, domain.ErrAttemptClosed) },
		},
		"another tab went on with it": {
			before: func(t *testing.T, _ *pgxpool.Pool, svc *application.Application, w world, _ domain.Session, _ *domain.LateInput) {
				startFor(t, svc, w, w.student)
			},
			want: func(err error) bool { return errors.Is(err, domain.ErrSessionSuperseded) },
		},
		"another tab went on with it until its time ran out": {
			before: func(t *testing.T, pool *pgxpool.Pool, svc *application.Application, w world, s domain.Session, _ *domain.LateInput) {
				startFor(t, svc, w, w.student)
				expire(t, pool, s.Attempt.ID)
			},
			want: refusedNaming(1),
		},
		"another tab went on with it and handed it in": {
			before: func(t *testing.T, _ *pgxpool.Pool, svc *application.Application, w world, _ domain.Session, _ *domain.LateInput) {
				hand(t, svc, startFor(t, svc, w, w.student), w.student)
			},
			want: refusedNaming(1),
		},
		"voided after it ran out": {
			before: func(t *testing.T, pool *pgxpool.Pool, svc *application.Application, w world, s domain.Session, _ *domain.LateInput) {
				expire(t, pool, s.Attempt.ID)
				if _, err := svc.Commands.Void.Handle(t.Context(), command.Void{Request: domain.Request{ActorID: w.admin, All: true}, AttemptID: s.Attempt.ID, Reason: "Nhầm lớp"}); err != nil {
					t.Fatal(err)
				}
			},
			want: func(err error) bool { return errors.Is(err, domain.ErrAttemptVoided) },
		},
		"another student's": {
			before: func(t *testing.T, pool *pgxpool.Pool, _ *application.Application, w world, s domain.Session, in *domain.LateInput) {
				expire(t, pool, s.Attempt.ID)
				in.StudentID = w.outsider
			},
			want: func(err error) bool { return errors.Is(err, domain.ErrForbidden) },
		},
	} {
		t.Run(name, func(t *testing.T) {
			pool := newPool(t)
			svc, w, session := started(t, pool)
			in := lateInput(w, session, map[string][]byte{w.essay: write("Tôi dậy sớm")})
			c.before(t, pool, svc, w, session, &in)
			_, err := svc.Commands.SendLate.Handle(t.Context(), command.SendLate{Input: in})
			if !c.want(err) {
				t.Errorf("error %v", err)
			}
			if n := lateRowsOf(t, pool, session.Attempt.ID); n != 0 {
				t.Errorf("%d late answers were kept", n)
			}
		})
	}
}

// TestWhatTheServerSaysOfALateAnswer fails when the teacher is told the wrong
// moment the paper was last heard from, or that the result was out when it was
// not, or not when it was.
func TestWhatTheServerSaysOfALateAnswer(t *testing.T) {
	const shown = `review_show_correct_answers = true, review_show_explanations = false, review_release = 'on_submit'`
	const afterClose = `review_show_correct_answers = true, review_release = 'after_close'`
	const hidden = `review_show_score = false, review_show_correct_answers = false, review_show_explanations = false, review_release = 'on_submit'`
	for name, c := range map[string]struct {
		policy       string
		transcript   bool
		closedBefore bool
		released     bool
		since        string
	}{
		"closed by its own arrival":           {shown, true, false, false, ""},
		"closed before, with the answers out": {shown, false, true, true, ""},
		"closed before, explanations out":     {`review_show_score = false, review_show_correct_answers = false, review_show_explanations = true, review_release = 'on_submit'`, false, true, true, ""},
		"closed before, only the scores out":  {`review_show_score = true, review_show_correct_answers = false, review_show_explanations = false, review_release = 'on_submit'`, false, true, true, ""},
		"closed before, a transcript out":     {hidden, true, true, true, ""},
		"closed before, answers after close":  {afterClose, false, true, false, ""},
		"closed before, nothing ever shown":   {hidden, false, true, false, ""},
		"the answers were out, then the assignment was reopened": {afterClose, false, true, true,
			`INSERT INTO app.audit_log (action, entity, entity_id) SELECT 'assignment.reopened', 'assignment', $1::uuid WHERE $2::uuid IS NOT NULL`},
		"reopened, and nothing was ever shown": {hidden, false, true, false,
			`INSERT INTO app.audit_log (action, entity, entity_id) SELECT 'assignment.reopened', 'assignment', $1::uuid WHERE $2::uuid IS NOT NULL`},
		"the answers were out, then the student was given more time": {afterClose, false, true, true,
			`WITH closed AS (UPDATE app.assignments SET closes_at = now() - interval '1 second' WHERE id = $1::uuid RETURNING id),
			      longer AS (INSERT INTO app.assignment_student_overrides (assignment_id, student_id, closes_at, reason) SELECT id, $2::uuid, now() + interval '1 hour', 'mất mạng' FROM closed)
			 INSERT INTO app.audit_log (action, entity, entity_id, diff) SELECT 'assignment.override_set', 'assignment', id, jsonb_build_object('studentId', $2::uuid, 'closes_at', jsonb_build_object('old', NULL)) FROM closed`},
	} {
		t.Run(name, func(t *testing.T) {
			pool, _, svc, w, session := lateWorld(t)
			exec(t, pool, `UPDATE app.assignments SET `+c.policy+` WHERE id = $1::uuid`, w.assignment)
			exec(t, pool, `UPDATE app.test_version_questions SET audio_show_transcript_after = $2 WHERE id = $1::uuid`, w.listening, c.transcript)
			var heard time.Time
			if err := pool.QueryRow(t.Context(), `UPDATE app.attempts SET active_reported_at = deadline_at - interval '18 minutes' WHERE id = $1::uuid RETURNING active_reported_at`,
				session.Attempt.ID).Scan(&heard); err != nil {
				t.Fatal(err)
			}
			if c.closedBefore {
				if _, err := svc.Queries.Get.Handle(t.Context(), query.Get{AttemptID: session.Attempt.ID, StudentID: w.student}); err != nil {
					t.Fatal(err)
				}
			}
			if c.since != "" {
				exec(t, pool, c.since, w.assignment, w.student)
			}
			taken := sendLate(t, svc, lateInput(w, session, map[string][]byte{w.essay: write("Tôi dậy sớm")}))
			review, err := svc.Queries.Review.Handle(t.Context(), query.Review{AttemptID: session.Attempt.ID, Scope: everyone})
			if err != nil {
				t.Fatal(err)
			}
			late := review.LateAnswers[w.essay]
			if late.ResultReleased != c.released {
				t.Errorf("result released = %v, want %v", late.ResultReleased, c.released)
			}
			if !late.LastHeardAt.Equal(heard) || late.ReceivedAt.Sub(taken.ReceivedAt).Abs() > time.Millisecond || late.TypedAt != nil {
				t.Errorf("last heard %v, received %v, typed %v; want %v, %v and nothing", late.LastHeardAt, late.ReceivedAt, late.TypedAt, heard, taken.ReceivedAt)
			}
		})
	}
}

func acceptLate(svc *application.Application, w world, attempt string, questions ...string) (domain.Score, error) {
	return svc.Commands.AcceptLate.Handle(context.Background(), command.AcceptLate{
		AttemptID: attempt, Actor: domain.Request{ActorID: w.admin, All: true}, QuestionIDs: questions, Scope: everyone,
	})
}

// TestAcceptingLateAnswersCountsThemAndSaysSo fails when an accepted answer is
// not marked as at hand-in, when what it replaced is lost, when the acceptance
// is not audited or the audit holds the student's words, or when the student
// whose settled mark moved is not told.
func TestAcceptingLateAnswersCountsThemAndSaysSo(t *testing.T) {
	pool, tell, svc, w, session := lateWorld(t)
	attempt := session.Attempt.ID
	wrong, right := wrongOption(t, pool, w.choice), correctOption(t, pool, w.choice)
	sendLate(t, svc, lateInput(w, session, map[string][]byte{w.choice: choose(right), w.listening: choose(correctOption(t, pool, w.listening))}))
	tell.sent = nil

	score, err := acceptLate(svc, w, attempt, w.choice, w.listening, w.choice)
	if err != nil {
		t.Fatal(err)
	}
	if score.Earned != 10 || score.PendingManual != 0 {
		t.Errorf("score %+v, want 10 with nothing to mark", score)
	}
	if status, earned := paperNow(t, pool, attempt); status != "timed_out" || earned != 10 {
		t.Errorf("the paper is %s with %v", status, earned)
	}
	review, err := svc.Queries.Review.Handle(t.Context(), query.Review{AttemptID: attempt, Scope: everyone})
	if err != nil {
		t.Fatal(err)
	}
	late := review.LateAnswers[w.choice]
	var replaced struct{ OptionIDs []string }
	if err := json.Unmarshal(late.Replaced, &replaced); err != nil || !slices.Equal(replaced.OptionIDs, []string{wrong}) {
		t.Errorf("replaced %s (%v), want the option picked in time", late.Replaced, err)
	}
	if late.AcceptedAt == nil || late.AcceptedBy == nil || *late.AcceptedBy != "Người dùng" || review.LateAnswers[w.listening].Replaced != nil {
		t.Errorf("accepted %v by %v; listening replaced %s", late.AcceptedAt, late.AcceptedBy, review.LateAnswers[w.listening].Replaced)
	}

	var diff string
	if err := pool.QueryRow(t.Context(), `SELECT diff::text FROM app.audit_log WHERE entity_id = $1::uuid AND action = 'attempt.late_answers_accepted' AND actor_user_id = $2::uuid`, attempt, w.admin).Scan(&diff); err != nil {
		t.Fatalf("read the audit entry: %v", err)
	}
	var entry struct {
		Questions []string                   `json:"question_ids"`
		Score     struct{ Old, New float64 } `json:"score_earned"`
	}
	if err := json.Unmarshal([]byte(diff), &entry); err != nil {
		t.Fatal(err)
	}
	if len(entry.Questions) != 2 || entry.Score.Old != 0 || entry.Score.New != 10 {
		t.Errorf("audited %s", diff)
	}

	changed := onlyNotice(t, tell)
	if want := (notificationsdomain.MarkChanged{Title: titleOf(t, pool, w), PreviousScore: 0, Score: 10, MaxScore: 10, TeacherName: "Người dùng"}); changed.UserID != w.student || changed.Params != want {
		t.Errorf("told %+v, want the student %+v", changed, want)
	}

	if _, err := acceptLate(svc, w, attempt, w.choice); err != nil {
		t.Errorf("accepting again: %v", err)
	}
	if n := count(t, pool, `SELECT count(*) FROM app.audit_log WHERE entity_id = $1::uuid AND action = 'attempt.late_answers_accepted'`, attempt); n != 1 || tell.count() != 1 {
		t.Errorf("accepting again wrote %d entries and told %d", n, tell.count())
	}
	if again := sendLate(t, svc, lateInput(w, session, map[string][]byte{w.choice: choose(right)})); len(again.Late) != 0 {
		t.Errorf("an accepted answer is told as not counted: %v", again.Late)
	}
}

// TestALateEssayTakesAGradedPaperBackToMarking fails when a paper stays graded
// with an unread answer, when a mark outlives the words it was given to, or when
// the student is told a mark that is not settled.
func TestALateEssayTakesAGradedPaperBackToMarking(t *testing.T) {
	pool := newPool(t)
	w := seedWorld(t, pool, openAssignment())
	tell := &told{}
	svc := announcing(pool, tell, nil)
	session := startFor(t, svc, w, w.student)
	saveOne(t, svc, w, session, w.essay, write("Tôi dậy"))
	expire(t, pool, session.Attempt.ID)
	attempt := session.Attempt.ID
	sendLate(t, svc, lateInput(w, session, map[string][]byte{w.essay: write("Tôi dậy lúc 6 giờ, rồi chạy bộ.")}))
	if _, err := svc.Commands.Grade.Handle(t.Context(), command.Grade{AttemptID: attempt, GraderID: w.admin, Scope: everyone,
		Items: []domain.GradeItem{{QuestionID: w.essay, Points: pts(2), Comment: comment("Ngắn quá")}}}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Commands.Finish.Handle(t.Context(), command.Finish{AttemptID: attempt, Scope: everyone}); err != nil {
		t.Fatal(err)
	}
	tell.sent = nil

	score, err := acceptLate(svc, w, attempt, w.essay)
	if err != nil {
		t.Fatal(err)
	}
	if score.Earned != 0 || score.PendingManual != 1 {
		t.Errorf("score %+v, want 0 with the essay to mark", score)
	}
	if n := count(t, pool, `SELECT count(*) FROM app.attempts a JOIN app.attempt_answers x ON x.attempt_id = a.id
		WHERE a.id = $1::uuid AND a.status = 'timed_out' AND a.graded_at IS NULL
		  AND x.manual_score IS NULL AND x.grader_comment IS NULL AND x.graded_by IS NULL AND x.graded_at IS NULL AND x.requires_manual`, attempt); n != 1 {
		t.Error("the paper is still graded, or keeps the mark of the words it no longer holds")
	}
	if tell.count() != 0 {
		t.Errorf("told %+v of a mark still to come", tell.sent)
	}
	if _, err := svc.Commands.Finish.Handle(t.Context(), command.Finish{AttemptID: attempt, Scope: everyone}); !errors.Is(err, domain.ErrGradingIncomplete) {
		t.Errorf("finishing without the mark: %v", err)
	}
}

// TestNothingIsAcceptedThatCannotBe fails when a question with no late answer,
// one the retention policy emptied, a voided paper or another teacher's is
// accepted, whole or in part.
func TestNothingIsAcceptedThatCannotBe(t *testing.T) {
	pool, _, svc, w, session := lateWorld(t)
	attempt := session.Attempt.ID
	sendLate(t, svc, lateInput(w, session, map[string][]byte{w.essay: write("Tôi dậy sớm"), w.listening: choose(correctOption(t, pool, w.listening))}))
	untouched := func(when string) {
		t.Helper()
		if n := count(t, pool, `SELECT count(*) FROM app.attempt_late_answers WHERE attempt_id = $1::uuid AND accepted_at IS NOT NULL`, attempt); n != 0 {
			t.Errorf("%s: %d were accepted", when, n)
		}
	}

	var missing *domain.LateAnswerMissingError
	if _, err := acceptLate(svc, w, attempt, w.listening, w.choice); !errors.As(err, &missing) || !slices.Equal(missing.QuestionIDs, []string{w.choice}) {
		t.Errorf("a question with none: %v", err)
	}
	untouched("a question with none")

	if _, err := svc.Commands.AcceptLate.Handle(t.Context(), command.AcceptLate{AttemptID: attempt, Actor: domain.Request{ActorID: w.outsider},
		QuestionIDs: []string{w.listening}, Scope: access.Scope{UserID: w.outsider}}); !errors.Is(err, domain.ErrPaperNotFound) {
		t.Errorf("out of scope: %v", err)
	}
	untouched("out of scope")

	exec(t, pool, `UPDATE app.attempt_late_answers SET payload = '{"removed": true}' WHERE attempt_id = $1::uuid AND question_id = $2::uuid`, attempt, w.essay)
	var removed *domain.AnswerRemovedError
	if _, err := acceptLate(svc, w, attempt, w.listening, w.essay); !errors.As(err, &removed) || !slices.Equal(removed.QuestionIDs, []string{w.essay}) {
		t.Errorf("a removed one: %v", err)
	}
	untouched("a removed one")

	if _, err := svc.Commands.Void.Handle(t.Context(), command.Void{Request: domain.Request{ActorID: w.admin, All: true}, AttemptID: attempt, Reason: "Nhầm lớp"}); err != nil {
		t.Fatal(err)
	}
	if _, err := acceptLate(svc, w, attempt, w.listening); !errors.Is(err, domain.ErrPaperVoided) {
		t.Errorf("a voided paper: %v", err)
	}
	untouched("a voided paper")
}

// readVersions is the version of w.essay on attempt in the three places a
// teacher marks it from; the queue's is 0 once the answer waits for no mark.
func readVersions(t *testing.T, svc *application.Application, w world, attempt string) [3]int {
	t.Helper()
	review, err := svc.Queries.Review.Handle(t.Context(), query.Review{AttemptID: attempt, Scope: everyone})
	if err != nil {
		t.Fatal(err)
	}
	out := [3]int{review.Answers[w.essay].Version}
	byQuestion, err := svc.Queries.AnswersForQuestion.Handle(t.Context(), query.AnswersForQuestion{AssignmentID: w.assignment, QuestionID: w.essay, Scope: everyone})
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range byQuestion.Items {
		if item.AttemptID == attempt {
			out[1] = item.Version
		}
	}
	queue, err := svc.Queries.GradingQueue.Handle(t.Context(), query.GradingQueue{AssignmentID: &w.assignment, Scope: everyone})
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range queue.Items {
		if item.AttemptID == attempt && item.Question.ID == w.essay {
			out[2] = item.Answer.Version
		}
	}
	return out
}

func markEssay(ctx context.Context, svc *application.Application, w world, attempt string, points float64, version *int) error {
	_, err := svc.Commands.Grade.Handle(ctx, command.Grade{AttemptID: attempt, GraderID: w.admin, Scope: everyone,
		Items: []domain.GradeItem{{QuestionID: w.essay, AnswerVersion: version, Points: pts(points), Comment: comment("Tốt")}}})
	return err
}

// lateEssayWorld is a paper with a short essay, and a longer one that came late.
func lateEssayWorld(t *testing.T) (*pgxpool.Pool, *application.Application, world, string) {
	t.Helper()
	pool := newPool(t)
	w := seedWorld(t, pool, openAssignment())
	svc := announcing(pool, &told{}, nil)
	session := startFor(t, svc, w, w.student)
	saveOne(t, svc, w, session, w.essay, write("Tôi dậy"))
	expire(t, pool, session.Attempt.ID)
	sendLate(t, svc, lateInput(w, session, map[string][]byte{w.essay: write("Tôi dậy lúc 6 giờ, rồi chạy bộ.")}))
	return pool, svc, w, session.Attempt.ID
}

func essayMark(t *testing.T, pool *pgxpool.Pool, w world, attempt string) *float64 {
	t.Helper()
	var mark *float64
	if err := pool.QueryRow(t.Context(), `SELECT manual_score::float8 FROM app.attempt_answers WHERE attempt_id = $1::uuid AND question_id = $2::uuid`,
		attempt, w.essay).Scan(&mark); err != nil {
		t.Fatal(err)
	}
	return mark
}

// TestAMarkCountsOnlyForTheAnswerItWasReadWith fails when a mark given to an
// answer lands on the late one accepted in its place since, when part of such a
// save is kept, or when a mark that names no answer is refused.
func TestAMarkCountsOnlyForTheAnswerItWasReadWith(t *testing.T) {
	pool, svc, w, attempt := lateEssayWorld(t)
	closed, accepted := domain.AnswerAsClosed, domain.AnswerAccepted

	if got := readVersions(t, svc, w, attempt); got != [3]int{closed, closed, closed} {
		t.Errorf("before the acceptance the review, the list and the queue say %v", got)
	}
	if err := markEssay(t.Context(), svc, w, attempt, 1, &closed); err != nil {
		t.Fatalf("a mark for the answer that counts: %v", err)
	}
	if _, err := acceptLate(svc, w, attempt, w.essay); err != nil {
		t.Fatal(err)
	}
	if got := readVersions(t, svc, w, attempt); got != [3]int{accepted, accepted, accepted} {
		t.Errorf("after it they say %v", got)
	}

	before := count(t, pool, `SELECT count(*) FROM app.audit_log WHERE entity_id = $1::uuid`, attempt)
	var changed *domain.AnswerChangedError
	if err := markEssay(t.Context(), svc, w, attempt, 2, &closed); !errors.As(err, &changed) || !slices.Equal(changed.QuestionIDs, []string{w.essay}) {
		t.Errorf("a mark for the answer that was replaced: %v", err)
	}
	if mark := essayMark(t, pool, w, attempt); mark != nil {
		t.Errorf("the refused mark was kept: %v", *mark)
	}
	if n := count(t, pool, `SELECT count(*) FROM app.audit_log WHERE entity_id = $1::uuid`, attempt); n != before {
		t.Errorf("the refused mark wrote %d entries", n-before)
	}

	if err := markEssay(t.Context(), svc, w, attempt, 2, &accepted); err != nil {
		t.Errorf("a mark for the late answer: %v", err)
	}
	if err := markEssay(t.Context(), svc, w, attempt, 1.5, nil); err != nil {
		t.Errorf("a mark that names no answer: %v", err)
	}
	if mark := essayMark(t, pool, w, attempt); mark == nil || *mark != 1.5 {
		t.Errorf("the mark is %v, want 1.5", mark)
	}
}

// TestAMarkForABlankDoesNotGoToTheLateAnswerThere fails when a mark given to a
// question the paper left blank lands on the answer accepted there since.
func TestAMarkForABlankDoesNotGoToTheLateAnswerThere(t *testing.T) {
	pool := newPool(t)
	w := seedWorld(t, pool, openAssignment())
	svc := announcing(pool, &told{}, nil)
	session := startFor(t, svc, w, w.student)
	attempt, closed := session.Attempt.ID, domain.AnswerAsClosed
	expire(t, pool, attempt)
	sendLate(t, svc, lateInput(w, session, map[string][]byte{w.essay: write("Tôi dậy lúc 6 giờ.")}))

	var invalid *domain.GradeValidationError
	if err := markEssay(t.Context(), svc, w, attempt, 0, &closed); !errors.As(err, &invalid) || invalid.Items[0].Reason != "unanswered" {
		t.Errorf("a mark for the blank: %v", err)
	}
	if _, err := acceptLate(svc, w, attempt, w.essay); err != nil {
		t.Fatal(err)
	}
	var changed *domain.AnswerChangedError
	if err := markEssay(t.Context(), svc, w, attempt, 0, &closed); !errors.As(err, &changed) {
		t.Errorf("a mark for the blank after the acceptance: %v", err)
	}
	if mark := essayMark(t, pool, w, attempt); mark != nil {
		t.Errorf("the late answer got the mark %v", *mark)
	}
}

// TestAMarkAndAnAcceptanceAtTheSameMoment fails when either order leaves the
// mark of one answer on the other: both wait for the paper, and the second to
// get it finds what the first one did.
func TestAMarkAndAnAcceptanceAtTheSameMoment(t *testing.T) {
	closed := domain.AnswerAsClosed
	for _, tc := range []struct {
		name        string
		acceptFirst bool
	}{
		{name: "the acceptance is first", acceptFirst: true},
		{name: "the mark is first"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pool, svc, w, attempt := lateEssayWorld(t)
			holder, err := pool.Begin(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = holder.Rollback(context.Background()) }()
			if _, err := holder.Exec(t.Context(), `SELECT 1 FROM app.attempts WHERE id = $1::uuid FOR UPDATE`, attempt); err != nil {
				t.Fatal(err)
			}

			marked, accepted := make(chan error, 1), make(chan error, 1)
			mark := func() { marked <- markEssay(context.Background(), svc, w, attempt, 2, &closed) }
			accept := func() {
				_, err := acceptLate(svc, w, attempt, w.essay)
				accepted <- err
			}
			first, second := mark, accept
			if tc.acceptFirst {
				first, second = accept, mark
			}
			go first()
			awaitWaiting(t, pool, holder, 1)
			go second()
			awaitWaiting(t, pool, holder, 2)
			if err := holder.Rollback(t.Context()); err != nil {
				t.Fatal(err)
			}

			if err := <-accepted; err != nil {
				t.Errorf("accepting: %v", err)
			}
			var changed *domain.AnswerChangedError
			switch err := <-marked; {
			case tc.acceptFirst && !errors.As(err, &changed):
				t.Errorf("the mark that came second: %v, want it refused", err)
			case !tc.acceptFirst && err != nil:
				t.Errorf("the mark that came first: %v", err)
			}
			if mark := essayMark(t, pool, w, attempt); mark != nil {
				t.Errorf("the late answer holds a mark nobody gave it: %v", *mark)
			}
		})
	}
}

// awaitWaiting returns once n sessions wait, one behind the other, for the row
// that holder has locked.
func awaitWaiting(t *testing.T, pool *pgxpool.Pool, holder pgx.Tx, n int) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		var waiting int
		if err := pool.QueryRow(t.Context(), `
			WITH RECURSIVE behind(pid) AS (
			  SELECT $1::int UNION
			  SELECT s.pid FROM pg_stat_activity s JOIN behind b ON b.pid = ANY(pg_blocking_pids(s.pid))
			) SELECT count(*) - 1 FROM behind`, holder.Conn().PgConn().PID()).Scan(&waiting); err != nil {
			t.Fatal(err)
		}
		if waiting >= n {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("fewer than %d sessions wait for the paper", n)
}

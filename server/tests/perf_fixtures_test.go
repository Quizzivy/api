//go:build perf && !e2e

package e2e

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"testing"
	"time"

	"github.com/google/uuid"
)

// volumePassword is every volume-seed account's password (seed/volume).
const volumePassword = "quizzivy-dev"

// volumeAdmin is the volume seed's one Admin.
const volumeAdmin = "admin@volume.quizzivy.test"

// volumeFixtures are the subjects the screens read, chosen from the seed by
// size so that each screen meets its heaviest case and a small one beside it.
type volumeFixtures struct {
	teacher, otherTeacher, student, lightStudent, taker *client
	// busiest is the teacher with the most open classes, busiestClasses
	// their number: the reports and the export across classes hold only the
	// caller's own classes, an Admin's too (Quizzivy/api#127), so the widest
	// read is theirs. The seed's Admin teaches none.
	busiest        *client
	busiestClasses int

	// smallClass and bigClass are the teacher's smallest and largest
	// classes, by members; their assignments are the latest each opened.
	smallClass, bigClass           string
	smallAssignment, bigAssignment string
	// busyAttempt and quietAttempt are the teacher's attempts with the most
	// and the fewest integrity events.
	busyAttempt, quietAttempt string
	// liveAttempt is the taker's attempt in progress, held under session.
	liveAttempt, session string
	// answer is what every autosave sends.
	answer map[string]any
	// monday is the first day of this week in the centre's zone.
	monday time.Time

	// learner and newLearner are the students who have met the most and the
	// fewest words of the lists their open classes have.
	learner, newLearner learning
	// bigList and smallList are the teacher's most reviewed list and the other
	// teacher's least reviewed, course one that both follow.
	bigList, smallList, course string
}

// learning is one student's reading of the Learn screens: a course their class
// follows, a reading lesson of its first unit, which is open, and a word they
// practise.
type learning struct {
	as                   *client
	course, lesson, word string
}

// one reads a single text value, failing the test when there is none.
func one(t *testing.T, w *world, sql string, args ...any) string {
	t.Helper()
	var v string
	if err := w.pool.QueryRow(context.Background(), sql, args...).Scan(&v); err != nil {
		t.Fatalf("volume fixture: %v\n%s", err, sql)
	}
	return v
}

func signedIn(t *testing.T, w *world, email string) *client {
	t.Helper()
	c := w.browser()
	c.login(email, volumePassword)
	return c
}

func loadVolumeFixtures(t *testing.T, w *world) *volumeFixtures {
	t.Helper()
	if one(t, w, `SELECT count(*)::text FROM app.users WHERE email = $1`, volumeAdmin) != "1" {
		t.Fatalf("TEST_DATABASE_URL does not hold the volume seed: load seed/volume/volume.sql (make seed-volume) first")
	}
	fx := &volumeFixtures{}
	const members = `(SELECT count(*) FROM app.class_members m WHERE m.class_id = c.id)`
	teacherID := one(t, w, `SELECT c.teacher_id::text FROM app.classes c WHERE c.archived_at IS NULL ORDER BY `+members+` DESC, c.id LIMIT 1`)
	fx.teacher = signedIn(t, w, one(t, w, `SELECT email FROM app.users WHERE id = $1`, teacherID))
	// The rate limits are per user, and the test paces calls per client: the
	// busiest teacher is the same client as the teacher when they are one user.
	busiestID := one(t, w, `SELECT c.teacher_id::text FROM app.classes c WHERE c.archived_at IS NULL
		GROUP BY c.teacher_id ORDER BY count(*) DESC, sum(`+members+`) DESC, c.teacher_id LIMIT 1`)
	fx.busiest = fx.teacher
	if busiestID != teacherID {
		fx.busiest = signedIn(t, w, one(t, w, `SELECT email FROM app.users WHERE id = $1`, busiestID))
	}
	n, err := strconv.Atoi(one(t, w, `SELECT count(*)::text FROM app.classes WHERE teacher_id = $1 AND archived_at IS NULL`, busiestID))
	if err != nil {
		t.Fatal(err)
	}
	fx.busiestClasses = n
	otherID := one(t, w, `SELECT u.id::text FROM app.users u JOIN app.classes c ON c.teacher_id = u.id
		WHERE u.id <> $1 GROUP BY u.id ORDER BY sum(`+members+`), u.id LIMIT 1`, teacherID)
	fx.otherTeacher = signedIn(t, w, one(t, w, `SELECT email FROM app.users WHERE id = $1`, otherID))
	fx.smallClass = one(t, w, `SELECT c.id::text FROM app.classes c WHERE c.teacher_id = $1 ORDER BY `+members+`, c.id LIMIT 1`, teacherID)
	fx.bigClass = one(t, w, `SELECT c.id::text FROM app.classes c WHERE c.teacher_id = $1 ORDER BY `+members+` DESC, c.id LIMIT 1`, teacherID)
	const latest = `SELECT a.id::text FROM app.assignment_classes ac JOIN app.assignments a ON a.id = ac.assignment_id
		WHERE ac.class_id = $1 AND a.published_at IS NOT NULL AND a.opens_at <= now() ORDER BY a.opens_at DESC, a.id LIMIT 1`
	fx.smallAssignment = one(t, w, latest, fx.smallClass)
	fx.bigAssignment = one(t, w, latest, fx.bigClass)
	const events = `SELECT e.attempt_id::text FROM app.attempt_events e JOIN app.attempts at ON at.id = e.attempt_id
		JOIN app.assignments a ON a.id = at.assignment_id WHERE a.created_by = $1 GROUP BY e.attempt_id ORDER BY count(*) %s, e.attempt_id LIMIT 1`
	fx.busyAttempt = one(t, w, fmt.Sprintf(events, "DESC"), teacherID)
	fx.quietAttempt = one(t, w, fmt.Sprintf(events, "ASC"), teacherID)
	const attempts = `SELECT u.email FROM app.users u JOIN app.attempts at ON at.student_id = u.id WHERE u.disabled_at IS NULL
		GROUP BY u.id ORDER BY count(*) %s, u.id LIMIT 1`
	fx.student = signedIn(t, w, one(t, w, fmt.Sprintf(attempts, "DESC")))
	fx.lightStudent = signedIn(t, w, one(t, w, fmt.Sprintf(attempts, "ASC")))
	fx.takeLiveAttempt(t, w)
	fx.learner = learningOf(t, w, "DESC")
	fx.newLearner = learningOf(t, w, "ASC")
	const lists = `SELECT l.id::text FROM app.word_lists l JOIN app.words x ON x.list_id = l.id JOIN app.word_reviews r ON r.word_id = x.id WHERE l.owner_id = $1
		GROUP BY l.id ORDER BY count(*) %s, l.id LIMIT 1`
	fx.bigList = one(t, w, fmt.Sprintf(lists, "DESC"), teacherID)
	fx.smallList = one(t, w, fmt.Sprintf(lists, "ASC"), otherID)
	fx.course = one(t, w, `SELECT k.id::text FROM app.courses k JOIN app.course_classes cc ON cc.course_id = k.id
		JOIN app.classes c ON c.id = cc.class_id
		WHERE c.teacher_id IN ($1, $2) GROUP BY k.id ORDER BY count(DISTINCT c.teacher_id) DESC, count(*) DESC, k.id LIMIT 1`, teacherID, otherID)
	zone, err := time.LoadLocation("Asia/Ho_Chi_Minh")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().In(zone)
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, zone)
	fx.monday = today.AddDate(0, 0, -((int(today.Weekday()) + 6) % 7))
	return fx
}

func learningOf(t *testing.T, w *world, order string) learning {
	t.Helper()
	const held = `FROM app.class_members m JOIN app.classes c ON c.id = m.class_id AND c.archived_at IS NULL
		JOIN app.flashcard_assignments f ON f.class_id = c.id JOIN app.words x ON x.list_id = f.word_list_id
		JOIN app.word_reviews r ON r.word_id = x.id AND r.student_id = m.user_id `
	email := one(t, w, `SELECT u.email `+held+`JOIN app.users u ON u.id = m.user_id WHERE u.disabled_at IS NULL
		GROUP BY u.id ORDER BY count(*) `+order+`, u.id LIMIT 1`)
	lesson := one(t, w, `SELECT l.id::text FROM app.users u JOIN app.class_members m ON m.user_id = u.id
		JOIN app.classes c ON c.id = m.class_id AND c.archived_at IS NULL JOIN app.course_classes cc ON cc.class_id = c.id
		JOIN app.course_units un ON un.course_id = cc.course_id AND un.ordinal = 0 JOIN app.course_lessons l ON l.unit_id = un.id AND l.kind = 'reading'
		WHERE u.email = $1 AND cc.starts_on <= current_date ORDER BY cc.starts_on, l.ordinal, l.id LIMIT 1`, email)
	return learning{
		as: signedIn(t, w, email), lesson: lesson,
		course: one(t, w, `SELECT un.course_id::text FROM app.course_units un JOIN app.course_lessons l ON l.unit_id = un.id WHERE l.id = $1`, lesson),
		word:   one(t, w, `SELECT x.id::text `+held+`JOIN app.users u ON u.id = m.user_id WHERE u.email = $1 ORDER BY x.id LIMIT 1`, email),
	}
}

// takeLiveAttempt finds an attempt in progress with time left, or starts one
// for a student on an open assignment they have not used up, and reads its
// paper once to choose the answer the autosaves send.
func (fx *volumeFixtures) takeLiveAttempt(t *testing.T, w *world) {
	t.Helper()
	var attemptID, session, email string
	err := w.pool.QueryRow(context.Background(), `SELECT at.id::text, at.session_id::text, u.email
		  FROM app.attempts at JOIN app.users u ON u.id = at.student_id JOIN app.assignments a ON a.id = at.assignment_id
		 WHERE at.status = 'in_progress' AND at.deadline_at > now() + interval '15 minutes' AND a.closes_at > now() + interval '15 minutes'
		 ORDER BY at.deadline_at DESC, at.id LIMIT 1`).Scan(&attemptID, &session, &email)
	if err == nil {
		fx.taker = signedIn(t, w, email)
	} else {
		attemptID, session = fx.startAttempt(t, w)
	}
	fx.liveAttempt, fx.session = attemptID, session
	paper := fx.taker.must(http.StatusOK, http.MethodGet, "/app/attempts/"+attemptID+"?session="+session, nil)
	fx.answer = autosaveAnswer(t, paper)
}

func (fx *volumeFixtures) startAttempt(t *testing.T, w *world) (attemptID, session string) {
	t.Helper()
	var assignmentID, email string
	err := w.pool.QueryRow(context.Background(), `SELECT a.id::text, u.email
		  FROM app.assignments a JOIN app.assignment_classes ac ON ac.assignment_id = a.id
		  JOIN app.class_members m ON m.class_id = ac.class_id JOIN app.users u ON u.id = m.user_id
		 WHERE a.published_at IS NOT NULL AND a.opens_at <= now() AND a.closes_at > now() + interval '30 minutes'
		   AND u.disabled_at IS NULL AND m.joined_at <= a.opens_at
		   AND (SELECT count(*) FROM app.attempts x WHERE x.assignment_id = a.id AND x.student_id = u.id) < a.max_attempts
		 ORDER BY a.closes_at DESC, a.id, u.id LIMIT 1`).Scan(&assignmentID, &email)
	if err != nil {
		t.Fatalf("volume fixture: no attempt in progress and none to start: %v", err)
	}
	fx.taker = signedIn(t, w, email)
	started := fx.taker.must(http.StatusOK, http.MethodPost, "/app/assignments/"+assignmentID+"/attempts", map[string]any{})
	attempt, _ := started["attempt"].(map[string]any)
	attemptID, _ = attempt["id"].(string)
	session, _ = started["sessionId"].(string)
	return attemptID, session
}

// autosaveAnswer is an answer to the paper's first question that takes a
// choice or a true or false.
func autosaveAnswer(t *testing.T, paper map[string]any) map[string]any {
	t.Helper()
	questions, _ := paper["questions"].([]any)
	for _, raw := range questions {
		q, _ := raw.(map[string]any)
		id, _ := q["id"].(string)
		switch q["type"] {
		case "true_false":
			return map[string]any{id: map[string]any{"type": "true_false", "value": true}}
		case "single_choice":
			options, _ := q["options"].([]any)
			if len(options) > 0 {
				option, _ := options[0].(map[string]any)
				return map[string]any{id: map[string]any{"type": "choice", "optionIds": []any{option["id"]}}}
			}
		}
	}
	t.Fatalf("volume fixture: the live attempt's paper has no question an autosave can answer")
	return nil
}

func get(path string, query ...string) request {
	if len(query) > 0 {
		v := url.Values{}
		for i := 0; i+1 < len(query); i += 2 {
			v.Set(query[i], query[i+1])
		}
		path += "?" + v.Encode()
	}
	return request{method: http.MethodGet, path: path}
}

func day(t time.Time) string { return t.Format(time.DateOnly) }

// screens are the twelve screens of T-R9.11 and the Learn screens of T-R10.19
// with their budgets and pinned statement counts, ambient statements left out (screenStatements). The
// budgets are the plan's; the grading queue has none there, and holds the
// gradebook page's 300 ms. The reports and the export across classes are read
// as the teacher with the most open classes, their heaviest case since an
// Admin's lists hold only the Admin's own classes (Quizzivy/api#127).
func (pw *perfWorld) screens(fx *volumeFixtures) []screen {
	week := func(class ...string) request {
		q := []string{"from", day(fx.monday), "to", day(fx.monday.AddDate(0, 0, 7))}
		if len(class) > 0 {
			q = append(q, "classId", class[0])
		}
		return get("/teacher/calendar", q...)
	}
	autosave := request{method: http.MethodPatch, path: "/app/attempts/" + fx.liveAttempt + "/answers", body: func() any {
		return map[string]any{"sessionId": fx.session, "answers": fx.answer}
	}}
	review := func(l learning) request {
		return request{method: http.MethodPost, path: "/app/flashcards/reviews", body: func() any {
			return map[string]any{"reviewId": uuid.NewString(), "wordId": l.word, "grade": "good"}
		}}
	}
	learners := func(read func(learning) request) []probe {
		return []probe{
			{"fewest words met", fx.newLearner.as, read(fx.newLearner)},
			{"most words met", fx.learner.as, read(fx.learner)},
		}
	}
	course := func(l learning) request { return get("/app/courses/" + l.course) }
	lesson := func(l learning) request { return get("/app/lessons/" + l.lesson) }
	stats := func(list string) request { return get("/teacher/word-lists/" + list + "/stats") }
	progress := get("/teacher/courses/" + fx.course + "/progress")
	return []screen{
		{name: "monitor", budget: 200 * time.Millisecond, statements: 3, as: fx.teacher,
			req: get("/teacher/assignments/" + fx.bigAssignment + "/attempts"),
			sizes: []probe{
				{"small class", fx.teacher, get("/teacher/assignments/" + fx.smallAssignment + "/attempts")},
				{"large class", fx.teacher, get("/teacher/assignments/" + fx.bigAssignment + "/attempts")},
			}},
		{name: "attempt payload", budget: 150 * time.Millisecond, statements: 15, as: fx.taker,
			req: get("/app/attempts/"+fx.liveAttempt, "session", fx.session)},
		{name: "integrity timeline", budget: 300 * time.Millisecond, statements: 2, as: fx.teacher,
			req: get("/teacher/attempts/" + fx.busyAttempt + "/events"),
			sizes: []probe{
				{"fewest events", fx.teacher, get("/teacher/attempts/" + fx.quietAttempt + "/events")},
				{"most events", fx.teacher, get("/teacher/attempts/" + fx.busyAttempt + "/events")},
			}},
		{name: "autosave", budget: 100 * time.Millisecond, statements: 5, as: fx.taker, req: autosave},
		{name: "dashboard", budget: 200 * time.Millisecond, statements: 10, as: fx.teacher,
			req: get("/teacher/dashboard"),
			sizes: []probe{
				{"smallest teacher", fx.otherTeacher, get("/teacher/dashboard")},
				{"largest teacher", fx.teacher, get("/teacher/dashboard")},
			}},
		{name: "gradebook page", budget: 300 * time.Millisecond, statements: 6, as: fx.teacher,
			req: get("/teacher/gradebook", "classId", fx.bigClass),
			sizes: []probe{
				{"small class", fx.teacher, get("/teacher/gradebook", "classId", fx.smallClass, "allTerms", "true", "limit", "100")},
				{"large class", fx.teacher, get("/teacher/gradebook", "classId", fx.bigClass, "allTerms", "true", "limit", "100")},
				{"page of 5", fx.teacher, get("/teacher/gradebook", "classId", fx.bigClass, "allTerms", "true", "limit", "5")},
			}},
		{name: "reports", budget: 400 * time.Millisecond, statements: 6, as: fx.busiest,
			req: get("/teacher/reports", "range", "12w"),
			sizes: []probe{
				{"small class", fx.teacher, get("/teacher/reports", "range", "12w", "classId", fx.smallClass)},
				{"large class", fx.teacher, get("/teacher/reports", "range", "12w", "classId", fx.bigClass)},
				{"all classes", fx.busiest, get("/teacher/reports", "range", "12w")},
			}},
		{name: "student grades", budget: 200 * time.Millisecond, statements: 3, as: fx.student,
			req: get("/app/grades"),
			sizes: []probe{
				{"fewest attempts", fx.lightStudent, get("/app/grades")},
				{"most attempts", fx.student, get("/app/grades")},
			}},
		{name: "grading queue", budget: 300 * time.Millisecond, statements: 6, as: fx.teacher,
			req: get("/teacher/grading/queue"),
			sizes: []probe{
				{"smallest teacher", fx.otherTeacher, get("/teacher/grading/queue")},
				{"largest teacher", fx.teacher, get("/teacher/grading/queue")},
			}},
		{name: "notifications", budget: 100 * time.Millisecond, statements: 1, as: fx.teacher,
			req: get("/me/notifications"),
			sizes: []probe{
				{"student", fx.lightStudent, get("/me/notifications")},
				{"teacher", fx.teacher, get("/me/notifications")},
			}},
		{name: "calendar week", budget: 200 * time.Millisecond, statements: 5, as: fx.teacher,
			req: week(),
			sizes: []probe{
				{"small class", fx.teacher, week(fx.smallClass)},
				{"large class", fx.teacher, week(fx.bigClass)},
			}},
		// Three statements, then three a class, the gradebook's own, over the
		// busiest teacher's open classes: per class, never per student, and at
		// most 40 classes (EXPORT_TOO_LARGE).
		{name: "all-classes export", budget: 3 * time.Second, statements: 3 + 3*fx.busiestClasses, as: fx.busiest, perMinute: 10,
			req: get("/teacher/gradebook/export", "scope", "all", "format", "xlsx", "comments", "true"),
			sizes: []probe{
				{"small class", fx.teacher, get("/teacher/gradebook/export", "classId", fx.smallClass, "allTerms", "true")},
				{"large class", fx.teacher, get("/teacher/gradebook/export", "classId", fx.bigClass, "allTerms", "true")},
			}},
		{name: "flashcards", budget: 150 * time.Millisecond, statements: 4, as: fx.learner.as, req: get("/app/flashcards"),
			sizes: learners(func(learning) request { return get("/app/flashcards") })},
		{name: "flashcard session", budget: 150 * time.Millisecond, statements: 2, as: fx.learner.as, req: get("/app/flashcards/session"),
			sizes: learners(func(learning) request { return get("/app/flashcards/session") })},
		{name: "flashcard review", budget: 100 * time.Millisecond, statements: 8, as: fx.learner.as, req: review(fx.learner), sizes: learners(review)},
		{name: "student course", budget: 150 * time.Millisecond, statements: 5, as: fx.learner.as, req: course(fx.learner), sizes: learners(course)},
		{name: "student lesson", budget: 100 * time.Millisecond, statements: 5, as: fx.learner.as, req: lesson(fx.learner), sizes: learners(lesson)},
		{name: "course progress", budget: 300 * time.Millisecond, statements: 5, as: fx.teacher, req: progress,
			sizes: []probe{{"smallest teacher", fx.otherTeacher, progress}, {"largest teacher", fx.teacher, progress}}},
		{name: "word list stats", budget: 300 * time.Millisecond, statements: 3, as: fx.teacher, req: stats(fx.bigList),
			sizes: []probe{
				{"least reviewed list", fx.otherTeacher, stats(fx.smallList)},
				{"most reviewed list", fx.teacher, stats(fx.bigList)},
			}},
	}
}

func mustJSON(t *testing.T, v any) []byte {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

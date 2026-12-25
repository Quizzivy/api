package repositories

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"quizzivy/internal/modules/assignments/domain"
	"quizzivy/internal/shared/access"
	"quizzivy/internal/shared/audit"
	"quizzivy/internal/shared/opt"
	"quizzivy/internal/shared/schedule"
	"quizzivy/internal/shared/validation"
	"quizzivy/internal/shared/visibility"
	"time"

	"github.com/jackc/pgx/v5"
)

var anyAssignment = access.Scope{All: true}

// Create assigns a version of a test the actor owns to classes the actor
// teaches and students the actor reaches, or to anything under scope.all. A
// version, class or student outside that answers exactly as a missing one.
// CloseNow belongs to Update: a new assignment is never closed, and Create
// ignores the field, as the contract says.
func (s *Postgres) Create(ctx context.Context, req domain.Request, in domain.WriteInput) (domain.Assignment, error) {
	in.CloseNow = false
	if err := in.Validate(); err != nil {
		return domain.Assignment{}, err
	}

	tx, err := s.Begin(ctx)
	if err != nil {
		return domain.Assignment{}, fmt.Errorf("assignments: begin create: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	testID, err := publishedTestFor(ctx, tx, versionReader(req, in), in.TestVersionID)
	if err != nil {
		return domain.Assignment{}, err
	}
	if err := checkOptionShuffle(ctx, tx, in); err != nil {
		return domain.Assignment{}, err
	}
	if err := checkTargets(ctx, tx, req.Scope(), "", in); err != nil {
		return domain.Assignment{}, err
	}

	var id string
	if err := tx.QueryRow(ctx, `
		INSERT INTO app.assignments
		       (test_id, test_version_id, opens_at, closes_at,
		        duration_minutes, max_attempts, shuffle_questions, shuffle_options,
		        review_show_score, review_show_correct_answers, review_show_explanations,
		        review_release, review_show_class_average, student_note,
		        integrity_require_fullscreen, integrity_block_copy_paste,
		        integrity_max_focus_loss, integrity_on_limit_exceeded, integrity_min_away_ms,
		        created_by, published_at, mode, gradebook_category, gradebook_weight, course_lesson_id)
		VALUES ($1::uuid, $2::uuid, $3, $4, $5, $6, $7, $8, $9, $10, $11,
		        $12, $13, $14, $15, $16, $17, $18::app.integrity_action, $19, $20::uuid, $21,
		        $22::app.assignment_mode, $23, $24, $25::uuid)
		RETURNING id::text`,
		testID, in.TestVersionID, in.OpensAt, in.ClosesAt,
		in.DurationMin, in.MaxAttempts, in.ShuffleQ, in.ShuffleO,
		in.Review.ShowScore, in.Review.ShowCorrectAnswers, in.Review.ShowExplanations,
		string(in.Review.Release), in.Review.ShowClassAverage, in.StudentNote,
		in.Integrity.RequireFullscreen, in.Integrity.BlockCopyPaste,
		in.Integrity.MaxFocusLoss, in.Integrity.OnLimitExceeded, in.Integrity.MinAwayMs,
		cmp.Or(in.TeacherID, req.ActorID), domain.Schedule.PublishedAtOf(in), string(in.Mode.OrStrict()),
		string(gradebookOf(in).Category), gradebookOf(in).Weight, opt.String(in.CourseLessonID)).Scan(&id); err != nil {
		return domain.Assignment{}, fmt.Errorf("assignments: insert: %w", err)
	}

	if err := writeTargets(ctx, tx, id, in); err != nil {
		return domain.Assignment{}, err
	}
	if err := audit.Write(ctx, tx, audit.Entry{
		ActorUserID: &req.ActorID,
		Action:      "assignment.created",
		Entity:      entityAssignment,
		EntityID:    &id,
		OccurredAt:  in.Now,
		IP:          opt.String(req.IP),
		UserAgent:   opt.String(req.UserAgent),
	}); err != nil {
		return domain.Assignment{}, err
	}

	created, err := s.get(ctx, tx, req.Scope(), id, false)
	if err != nil {
		return domain.Assignment{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return domain.Assignment{}, fmt.Errorf("assignments: commit create: %w", err)
	}
	return created, nil
}

// versionStillFree refuses a version change once anyone has started.
func versionStillFree(current lockedRow, next string) error {
	if next != current.versionID && current.started {
		return domain.ErrVersionLocked
	}
	return nil
}

// Update rewrites an assignment the actor reaches, and lengthens the deadline
// of each attempt in progress that its window now lets run longer, in the
// same transaction: the maintenance-windows lock, then the assignment row,
// then the attempt rows. A new version must belong
// to a test the actor owns; the version already assigned needs no such check,
// so a teacher reaching the assignment through a class can still close it. The
// targets are replaced within the actor's reach: classes and students the
// actor cannot see are kept as they are. It answers the window it moved away
// from, for the students to be told.
func (s *Postgres) Update(ctx context.Context, req domain.Request, in domain.WriteInput) (domain.Updated, error) {
	if err := in.Validate(); err != nil {
		return domain.Updated{}, err
	}

	tx, err := s.Begin(ctx)
	if err != nil {
		return domain.Updated{}, fmt.Errorf("assignments: begin update: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if err := schedule.LockWindows(ctx, tx); err != nil {
		return domain.Updated{}, err
	}
	current, err := lockForUpdate(ctx, tx, req.Scope(), req.ID)
	if err != nil {
		return domain.Updated{}, err
	}
	testID, err := checkUpdate(ctx, tx, req, in, current)
	if err != nil {
		return domain.Updated{}, err
	}

	next := domain.Schedule.ClosedAtAfter(current.closedAt, in)

	if _, err := tx.Exec(ctx, `
		UPDATE app.assignments
		   SET test_id = $2::uuid, test_version_id = $3::uuid,
		       opens_at = $4, closes_at = $5, closed_at = $6,
		       duration_minutes = $7, max_attempts = $8,
		       shuffle_questions = $9, shuffle_options = $10,
		       review_show_score = $11, review_show_correct_answers = $12,
		       review_show_explanations = $13,
		       review_release = CASE WHEN $20::boolean THEN $21::text ELSE review_release END,
		       review_show_class_average = CASE WHEN $22::boolean THEN $23::boolean ELSE review_show_class_average END,
		       student_note = CASE WHEN $24::boolean THEN $25::text ELSE student_note END,
		       integrity_require_fullscreen = $14, integrity_block_copy_paste = $15,
		       integrity_max_focus_loss = $16,
		       integrity_on_limit_exceeded = $17::app.integrity_action,
		       integrity_min_away_ms = $18,
		       published_at = $19,
		       mode = $26::app.assignment_mode,
		       gradebook_category = coalesce($27::text, gradebook_category),
		       gradebook_weight = coalesce($28::smallint, gradebook_weight)
		 WHERE id = $1::uuid`,
		req.ID, testID, in.TestVersionID, in.OpensAt, in.ClosesAt, next,
		in.DurationMin, in.MaxAttempts, in.ShuffleQ, in.ShuffleO,
		in.Review.ShowScore, in.Review.ShowCorrectAnswers, in.Review.ShowExplanations,
		in.Integrity.RequireFullscreen, in.Integrity.BlockCopyPaste,
		in.Integrity.MaxFocusLoss, in.Integrity.OnLimitExceeded,
		in.Integrity.MinAwayMs, domain.Schedule.NextPublishedAt(current.publishedAt, in),
		in.ReleaseSet, string(in.Review.Release), in.ClassAverageSet, in.Review.ShowClassAverage,
		in.StudentNoteSet, in.StudentNote, string(modeAfter(current, in)),
		gradebookCategoryArg(in), gradebookWeightArg(in)); err != nil {
		return domain.Updated{}, fmt.Errorf("assignments: update: %w", err)
	}
	if err := replaceTargets(ctx, tx, req.Scope(), req.ID, in); err != nil {
		return domain.Updated{}, err
	}
	if err := audit.Write(ctx, tx, audit.Entry{
		ActorUserID: &req.ActorID,
		Action:      updateAction(in, current),
		Entity:      entityAssignment,
		EntityID:    &req.ID,
		OccurredAt:  in.Now,
		IP:          opt.String(req.IP),
		UserAgent:   opt.String(req.UserAgent),
	}); err != nil {
		return domain.Updated{}, err
	}
	if _, err := schedule.RecomputeDeadlines(ctx, tx, recomputeFor(req, nil, "assignment_updated", in.Now)); err != nil {
		return domain.Updated{}, err
	}

	saved, err := s.get(ctx, tx, req.Scope(), req.ID, false)
	if err != nil {
		return domain.Updated{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return domain.Updated{}, fmt.Errorf("assignments: commit update: %w", err)
	}
	return domain.Updated{Assignment: saved, MovedFrom: movedFrom(current, in)}, nil
}

// movedFrom is the window an update moved away from: nil for a draft or one it
// publishes, whose students have not been told of a window, for one it closes,
// and for a course's lesson, whose window the course decides.
func movedFrom(current lockedRow, in domain.WriteInput) *domain.Window {
	if current.publishedAt == nil || in.CloseNow || current.courseLesson != nil {
		return nil
	}
	was := domain.Window{OpensAt: current.opensAt, ClosesAt: current.closesAt}
	return was.MovedFrom(domain.Window{OpensAt: in.OpensAt, ClosesAt: in.ClosesAt}, in.Now)
}

// lockedRow is what Update needs of the row it is about to overwrite.
type lockedRow struct {
	versionID             string
	opensAt, closesAt     time.Time
	closedAt, publishedAt *time.Time
	durationMin           int
	maxAttempts           int
	mode                  domain.Mode
	shuffleQ, shuffleO    bool
	courseLesson          *string
	// started is whether any attempt exists on the assignment, read once the
	// row is locked (lockForUpdate).
	started bool
}

// gradebookOf is the gradebook a create stores: the one it names, or
// DefaultGradebook.
func gradebookOf(in domain.WriteInput) domain.Gradebook {
	if in.Gradebook == nil {
		return domain.DefaultGradebook
	}
	return *in.Gradebook
}

// gradebookCategoryArg and gradebookWeightArg are an update's parameters: nil
// keeps the stored value, so a client that names no gradebook (a v0.15.x tab
// during the deploy) cannot reset a weight.
func gradebookCategoryArg(in domain.WriteInput) *string {
	if in.Gradebook == nil {
		return nil
	}
	c := string(in.Gradebook.Category)
	return &c
}

func gradebookWeightArg(in domain.WriteInput) *int {
	if in.Gradebook == nil {
		return nil
	}
	w := in.Gradebook.Weight
	return &w
}

// modeAfter is the mode an update leaves: the one it names, or the stored one.
func modeAfter(current lockedRow, in domain.WriteInput) domain.Mode {
	if in.Mode == "" {
		return current.mode
	}
	return in.Mode
}

func checkUpdate(ctx context.Context, tx pgx.Tx, req domain.Request, in domain.WriteInput, current lockedRow) (string, error) {
	if err := requireTeachersOwn(ctx, tx, req, in, current); err != nil {
		return "", err
	}
	if err := requireUnlocked(current, in); err != nil {
		return "", err
	}
	if err := requireStaysClosed(current, in); err != nil {
		return "", err
	}
	reader := versionReader(req, in)
	if in.TestVersionID == current.versionID {
		reader = anyAssignment
	}
	testID, err := publishedTestFor(ctx, tx, reader, in.TestVersionID)
	if err != nil {
		return "", err
	}
	if err := versionStillFree(current, in.TestVersionID); err != nil {
		return "", err
	}
	if err := checkOptionShuffle(ctx, tx, in); err != nil {
		return "", err
	}
	if err := checkTargets(ctx, tx, req.Scope(), req.ID, in); err != nil {
		return "", err
	}
	return testID, nil
}

func versionReader(req domain.Request, in domain.WriteInput) access.Scope {
	if in.CourseLessonID != "" {
		return anyAssignment
	}
	return req.Scope()
}

// requireTeachersOwn refuses a teacher's change to what the course decides of an
// assignment that delivers a lesson. Values sent as they are stored pass, and so
// does closing it now.
func requireTeachersOwn(ctx context.Context, tx pgx.Tx, req domain.Request, in domain.WriteInput, current lockedRow) error {
	if current.courseLesson == nil || in.CourseLessonID == *current.courseLesson {
		return nil
	}
	if in.TestVersionID != current.versionID || modeAfter(current, in) != current.mode ||
		in.DurationMin != current.durationMin || in.MaxAttempts != current.maxAttempts ||
		in.ShuffleQ != current.shuffleQ || in.ShuffleO != current.shuffleO ||
		!in.OpensAt.Equal(current.opensAt) || !in.ClosesAt.Equal(current.closesAt) ||
		(in.Draft && current.publishedAt != nil) || len(in.StudentIDs) > 0 {
		return domain.ErrManagedByCourse
	}
	var same bool
	if err := tx.QueryRow(ctx, `SELECT coalesce(array_agg(ac.class_id ORDER BY ac.class_id), '{}')
		        = (SELECT coalesce(array_agg(DISTINCT n.id ORDER BY n.id), '{}') FROM unnest($2::uuid[]) n(id))
		  FROM app.assignment_classes ac
		 WHERE ac.assignment_id = $1::uuid AND ($3::boolean OR ac.class_id IN `+visibility.TaughtClassIDs(4)+`)`,
		req.ID, in.ClassIDs, req.All, opt.String(req.ActorID)).Scan(&same); err != nil {
		return fmt.Errorf("assignments: compare targets: %w", err)
	}
	if !same {
		return domain.ErrManagedByCourse
	}
	return nil
}

func requireUnlocked(current lockedRow, in domain.WriteInput) error {
	status := domain.Schedule.StatusAt(in.Now, current.publishedAt, current.opensAt, current.closesAt, current.closedAt)
	if domain.ModeLocked(current.mode, in.Mode, status, current.started) {
		return domain.ErrModeLocked
	}
	if status != domain.Open {
		return nil
	}
	if in.TestVersionID != current.versionID || in.DurationMin != current.durationMin || in.MaxAttempts != current.maxAttempts {
		return domain.ErrAssignmentLocked
	}
	return nil
}

func requireStaysClosed(current lockedRow, in domain.WriteInput) error {
	if domain.Schedule.Reopens(current.publishedAt, current.closedAt, current.opensAt, current.closesAt, in) {
		return domain.ErrReopens
	}
	return nil
}

// lockForUpdate locks the assignment row and then reads whether any attempt
// exists, in a statement of its own: a start holds the row FOR SHARE while it
// inserts, and a statement that waited on that lock still reads from the
// snapshot it took before the wait, so only a later statement sees the
// attempt. A start after the lock waits for this transaction and reads what
// it leaves.
func lockForUpdate(ctx context.Context, tx pgx.Tx, scope access.Scope, id string) (lockedRow, error) {
	var row lockedRow
	err := tx.QueryRow(ctx, `
		SELECT test_version_id::text, opens_at, closes_at, closed_at, published_at,
		       duration_minutes, max_attempts, mode::text, shuffle_questions, shuffle_options, course_lesson_id::text
		  FROM app.assignments a
		 WHERE id = $1::uuid AND ($2::boolean OR id IN `+visibility.AssignmentIDs(3)+`) FOR UPDATE OF a`,
		id, scope.All, opt.String(scope.UserID)).
		Scan(&row.versionID, &row.opensAt, &row.closesAt, &row.closedAt, &row.publishedAt,
			&row.durationMin, &row.maxAttempts, &row.mode, &row.shuffleQ, &row.shuffleO, &row.courseLesson)
	switch {
	case err == nil:
	case errors.Is(err, pgx.ErrNoRows):
		return lockedRow{}, domain.ErrNotFound
	default:
		return lockedRow{}, fmt.Errorf("assignments: load for update: %w", err)
	}
	if err := tx.QueryRow(ctx,
		`SELECT EXISTS (SELECT 1 FROM app.attempts WHERE assignment_id = $1::uuid)`,
		id).Scan(&row.started); err != nil {
		return lockedRow{}, fmt.Errorf("assignments: attempt check: %w", err)
	}
	return row, nil
}

func replaceTargets(ctx context.Context, tx pgx.Tx, scope access.Scope, id string, in domain.WriteInput) error {
	if _, err := tx.Exec(ctx,
		`DELETE FROM app.assignment_classes ac WHERE ac.assignment_id = $1::uuid
		    AND ($2::boolean OR ac.class_id IN `+visibility.TaughtClassIDs(3)+`)`,
		id, scope.All, opt.String(scope.UserID)); err != nil {
		return fmt.Errorf("assignments: clear class targets: %w", err)
	}
	if _, err := tx.Exec(ctx,
		`DELETE FROM app.assignment_students t WHERE t.assignment_id = $1::uuid
		    AND ($2::boolean OR t.user_id IN `+visibility.StudentIDs(3)+`)`,
		id, scope.All, opt.String(scope.UserID)); err != nil {
		return fmt.Errorf("assignments: clear student targets: %w", err)
	}
	return writeTargets(ctx, tx, id, in)
}

// updateAction names the audit row: closing early and first publication are
// the two updates a teacher will be asked about later.
func updateAction(in domain.WriteInput, current lockedRow) string {
	switch {
	case in.CloseNow && current.closedAt == nil:
		return "assignment.closed"
	case current.publishedAt == nil && !in.Draft:
		return "assignment.published"
	default:
		return "assignment.updated"
	}
}

// publishedTestFor is the live, published test whose version versionID a
// scope may assign: any test whose versions the scope can read
// (visibility.TestVersionsAccess), its owner's, scope.all's, and one shared
// with the scope at either level (D4), itself or through a course (T-R10.10).
// Anything else is domain.ErrTestNotPublished.
func publishedTestFor(ctx context.Context, tx pgx.Tx, scope access.Scope, versionID string) (string, error) {
	var testID string
	err := tx.QueryRow(ctx, `
		SELECT v.test_id::text
		  FROM app.test_versions v
		  JOIN app.tests t ON t.id = v.test_id
		 WHERE v.id = $1::uuid AND t.deleted_at IS NULL AND t.status = 'published'
		   AND `+visibility.TestVersionsAccess("t", 2, 3)+` IS NOT NULL`,
		versionID, scope.All, opt.String(scope.UserID)).Scan(&testID)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", domain.ErrTestNotPublished
	}
	if err != nil {
		return "", fmt.Errorf("assignments: resolve version: %w", err)
	}
	return testID, nil
}

func checkOptionShuffle(ctx context.Context, tx pgx.Tx, in domain.WriteInput) error {
	if !in.ShuffleO {
		return nil
	}
	var fixed bool
	err := tx.QueryRow(ctx, `SELECT EXISTS (
        SELECT 1 FROM app.test_version_group_members m
        JOIN app.test_version_groups g ON g.id=m.group_id
        JOIN app.test_version_sections s ON s.id=g.test_version_section_id
        WHERE s.test_version_id=$1 AND m.option_order='fixed')`, in.TestVersionID).Scan(&fixed)
	if err != nil {
		return fmt.Errorf("assignments: check option order: %w", err)
	}
	if fixed {
		return validation.Refuse("shuffleOptions", "Đề có câu hỏi dùng thứ tự đáp án cố định. Hãy tắt xáo trộn đáp án.", "The test has a question whose options keep a fixed order. Turn off shuffling the options.")
	}
	return nil
}

func checkTargets(ctx context.Context, tx pgx.Tx, scope access.Scope, assignmentID string, in domain.WriteInput) error {
	fields := &domain.ValidationError{}

	if len(in.ClassIDs) > 0 {
		missing, err := missingIDs(ctx, tx,
			`SELECT id::text FROM app.classes WHERE id = ANY($1::uuid[]) AND ($2::boolean OR id IN `+visibility.TaughtClassIDs(3)+`)`,
			in.ClassIDs, scope.All, opt.String(scope.UserID))
		if err != nil {
			return err
		}
		for _, id := range missing {
			fields.AddIn("targets.classIds", fmt.Sprintf("Không tìm thấy lớp %s.", id), fmt.Sprintf("Class %s was not found.", id))
		}
	}

	if len(in.StudentIDs) > 0 {
		missing, err := missingIDs(ctx, tx,
			`SELECT u.id::text FROM app.users u
			  WHERE u.id = ANY($1::uuid[])
			    AND ($2::boolean OR u.id IN `+visibility.StudentIDs(3)+`)
			    AND ((u.disabled_at IS NULL
			          AND u.role_id IN (SELECT r.id FROM app.student_like_roles r))
			         OR u.id IN (SELECT s.user_id FROM app.assignment_students s
			                      WHERE s.assignment_id = $4::uuid))`,
			in.StudentIDs, scope.All, opt.String(scope.UserID), opt.String(assignmentID))
		if err != nil {
			return err
		}
		for _, id := range missing {
			fields.AddIn("targets.studentIds", fmt.Sprintf("Không tìm thấy học viên %s.", id), fmt.Sprintf("Student %s was not found.", id))
		}
	}

	if err := fields.OrNil(); err != nil {
		return err
	}
	return nil
}

func missingIDs(ctx context.Context, tx pgx.Tx, query string, want []string, args ...any) ([]string, error) {
	rows, err := tx.Query(ctx, query, append([]any{want}, args...)...)
	if err != nil {
		return nil, fmt.Errorf("assignments: check targets: %w", err)
	}
	defer rows.Close()

	found := map[string]bool{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("assignments: check targets: %w", err)
		}
		found[id] = true
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("assignments: check targets: %w", err)
	}

	var missing []string
	for _, id := range want {
		if !found[id] {
			missing = append(missing, id)
		}
	}
	return missing, nil
}

func writeTargets(ctx context.Context, tx pgx.Tx, assignmentID string, in domain.WriteInput) error {
	if len(in.ClassIDs) > 0 {
		if _, err := tx.Exec(ctx, `
			INSERT INTO app.assignment_classes (assignment_id, class_id)
			SELECT $1::uuid, unnest($2::uuid[])
			ON CONFLICT DO NOTHING`, assignmentID, in.ClassIDs); err != nil {
			return fmt.Errorf("assignments: insert class targets: %w", err)
		}
	}
	if len(in.StudentIDs) > 0 {
		if _, err := tx.Exec(ctx, `
			INSERT INTO app.assignment_students (assignment_id, user_id)
			SELECT $1::uuid, unnest($2::uuid[])
			ON CONFLICT DO NOTHING`, assignmentID, in.StudentIDs); err != nil {
			return fmt.Errorf("assignments: insert student targets: %w", err)
		}
	}
	return nil
}

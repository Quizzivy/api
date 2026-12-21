//go:build integration

package adapters_test

import (
	"context"
	"errors"
	"quizzivy/internal/core/adapters"
	assignmentscmd "quizzivy/internal/modules/assignments/application/command"
	assignmentsrepo "quizzivy/internal/modules/assignments/repositories"
	classescmd "quizzivy/internal/modules/classes/application/command"
	classesrepo "quizzivy/internal/modules/classes/repositories"
	coursescmd "quizzivy/internal/modules/courses/application/command"
	coursesrepo "quizzivy/internal/modules/courses/repositories"
	identitydomain "quizzivy/internal/modules/identity/domain"
	identityrepo "quizzivy/internal/modules/identity/repositories"
	mediacmd "quizzivy/internal/modules/media/application/command"
	mediarepo "quizzivy/internal/modules/media/repositories"
	questionscmd "quizzivy/internal/modules/questions/application/command"
	questionsrepo "quizzivy/internal/modules/questions/repositories"
	sharingcmd "quizzivy/internal/modules/sharing/application/command"
	sharingrepo "quizzivy/internal/modules/sharing/repositories"
	testscmd "quizzivy/internal/modules/tests/application/command"
	testsrepo "quizzivy/internal/modules/tests/repositories"
	vocabularycmd "quizzivy/internal/modules/vocabulary/application/command"
	vocabularyrepo "quizzivy/internal/modules/vocabulary/repositories"
	"quizzivy/internal/platform/db"
	"quizzivy/internal/shared/cqrs"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgerrcode"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

type transferWorld struct {
	pool  *pgxpool.Pool
	q     db.Querier
	dbx   db.Context
	users []string
}

func newTransferWorld(t *testing.T) *transferWorld {
	t.Helper()
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, db.TestDSN(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	w := &transferWorld{pool: pool, q: pool, dbx: db.NewContext(pool)}
	t.Cleanup(func() {
		if len(w.users) == 0 {
			return
		}
		for _, sql := range []string{
			`DELETE FROM app.audit_log WHERE entity_id = ANY($1::uuid[]) OR actor_user_id = ANY($1::uuid[])`,
			`DELETE FROM app.media_assets WHERE uploaded_by = ANY($1::uuid[])`,
			`DELETE FROM app.content_shares WHERE granted_by = ANY($1::uuid[])`,
			`DELETE FROM app.courses WHERE created_by = ANY($1::uuid[])`,
			`DELETE FROM app.word_lists WHERE created_by = ANY($1::uuid[])`,
			`DELETE FROM app.question_sets WHERE created_by = ANY($1::uuid[])`,
			`DELETE FROM app.question_groups WHERE created_by = ANY($1::uuid[])`,
			`DELETE FROM app.questions WHERE created_by = ANY($1::uuid[])`,
			`DELETE FROM app.tests WHERE created_by = ANY($1::uuid[])`,
			`DELETE FROM app.class_members WHERE user_id = ANY($1::uuid[])`,
			`DELETE FROM app.classes WHERE teacher_id = ANY($1::uuid[])`,
			`DELETE FROM app.users WHERE created_by = ANY($1::uuid[])`,
			`DELETE FROM app.users WHERE id = ANY($1::uuid[])`,
		} {
			if _, err := pool.Exec(context.Background(), sql, w.users); err != nil {
				t.Errorf("cleanup %q: %v", sql, err)
			}
		}
	})
	return w
}

func (w *transferWorld) rolledBack(t *testing.T) {
	t.Helper()
	tx, err := w.pool.Begin(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tx.Rollback(context.Background()) })
	w.q, w.dbx = tx, db.NewContext(tx)
}

func (w *transferWorld) user(t *testing.T, builtin string, disabled bool) (id, roleID string) {
	t.Helper()
	err := w.q.QueryRow(context.Background(), `
		INSERT INTO app.users (email, full_name, role_id, disabled_at)
		VALUES ($1, 'Transfer ' || $2::text || ' ' || substr($1, 1, 8), (SELECT id FROM app.roles WHERE builtin_key = $2), CASE WHEN $3 THEN now() END)
		RETURNING id::text, role_id::text`, uuid.NewString()+"@example.test", builtin, disabled).Scan(&id, &roleID)
	if err != nil {
		t.Fatal(err)
	}
	w.users = append(w.users, id)
	return id, roleID
}

func (w *transferWorld) content(t *testing.T, owner string) {
	t.Helper()
	for _, sql := range []string{
		`INSERT INTO app.classes (name, teacher_id) VALUES ('Lớp chuyển', $1::uuid)`,
		`INSERT INTO app.classes (name, teacher_id, archived_at) VALUES ('Lớp đã lưu trữ', $1::uuid, now())`,
		`INSERT INTO app.tests (title, owner_id, created_by) VALUES ('Đề còn', $1::uuid, $1::uuid)`,
		`INSERT INTO app.tests (title, owner_id, created_by, deleted_at) VALUES ('Đề đã xoá', $1::uuid, $1::uuid, now())`,
		`INSERT INTO app.questions (type, prompt, points, owner_id, created_by) VALUES ('short_answer', 'Còn?', 1, $1::uuid, $1::uuid)`,
		`INSERT INTO app.questions (type, prompt, points, owner_id, created_by) VALUES ('short_answer', 'Còn nữa?', 1, $1::uuid, $1::uuid)`,
		`INSERT INTO app.questions (type, prompt, points, owner_id, created_by, deleted_at) VALUES ('short_answer', 'Đã xoá?', 1, $1::uuid, $1::uuid, now())`,
		`INSERT INTO app.question_sets (name, owner_id, created_by) VALUES ('Bộ còn', $1::uuid, $1::uuid)`,
		`INSERT INTO app.question_sets (name, owner_id, created_by, deleted_at) VALUES ('Bộ đã xoá', $1::uuid, $1::uuid, now())`,
		`INSERT INTO app.question_groups (title, owner_id, created_by) VALUES ('Nhóm', $1::uuid, $1::uuid)`,
		`INSERT INTO app.question_groups (title, owner_id, created_by, archived_at) VALUES ('Nhóm cũ', $1::uuid, $1::uuid, now())`,
		`INSERT INTO app.word_lists (name, owner_id, created_by) VALUES ('Từ còn', $1::uuid, $1::uuid)`,
		`INSERT INTO app.word_lists (name, owner_id, created_by, deleted_at) VALUES ('Từ đã xoá', $1::uuid, $1::uuid, now())`,
		`INSERT INTO app.courses (title, owner_id, created_by) VALUES ('Khoá còn', $1::uuid, $1::uuid)`,
		`INSERT INTO app.courses (title, owner_id, created_by, deleted_at) VALUES ('Khoá đã xoá', $1::uuid, $1::uuid, now())`,
		`WITH unit AS (INSERT INTO app.course_units (course_id, ordinal, title, release_rule)
		   SELECT id, 0, 'Chương', 'open' FROM app.courses WHERE owner_id = $1::uuid AND deleted_at IS NULL RETURNING id)
		 INSERT INTO app.course_lessons (unit_id, ordinal, kind, title, word_list_id)
		   SELECT unit.id, 0, 'flashcards', 'Thẻ', (SELECT id FROM app.word_lists WHERE owner_id = $1::uuid AND deleted_at IS NULL) FROM unit`,
		`INSERT INTO app.media_assets (kind, mime_type, bytes, checksum_sha256, original_filename, storage_key, owner_id, uploaded_by, deleted_at)
		 VALUES ('image', 'image/png', 1, sha256(gen_random_uuid()::text::bytea), 'a.png', gen_random_uuid()::text, $1::uuid, $1::uuid, now())`,
	} {
		if _, err := w.q.Exec(context.Background(), sql, owner); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
	}
}

func (w *transferWorld) owned(t *testing.T, id string) [8]int {
	t.Helper()
	var n [8]int
	err := w.q.QueryRow(context.Background(), `
		SELECT (SELECT count(*) FROM app.classes WHERE teacher_id = $1::uuid)::int,
		       (SELECT count(*) FROM app.tests WHERE owner_id = $1::uuid)::int,
		       (SELECT count(*) FROM app.questions WHERE owner_id = $1::uuid)::int,
		       (SELECT count(*) FROM app.question_groups WHERE owner_id = $1::uuid)::int,
		       (SELECT count(*) FROM app.media_assets WHERE owner_id = $1::uuid)::int,
		       (SELECT count(*) FROM app.question_sets WHERE owner_id = $1::uuid)::int,
		       (SELECT count(*) FROM app.word_lists WHERE owner_id = $1::uuid)::int,
		       (SELECT count(*) FROM app.courses WHERE owner_id = $1::uuid)::int`, id).Scan(&n[0], &n[1], &n[2], &n[3], &n[4], &n[5], &n[6], &n[7])
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func (w *transferWorld) audits(t *testing.T, id string) int {
	t.Helper()
	var n int
	if err := w.q.QueryRow(context.Background(), `SELECT count(*)::int FROM app.audit_log WHERE action = 'user.content_transferred' AND entity_id = $1::uuid`, id).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func movers(scoped db.Context) adapters.ContentMovers {
	return adapters.ContentMovers{
		Ledger:      identityrepo.NewTransferLedger(scoped),
		Classes:     classescmd.TransferOwnershipHandler{Repo: classesrepo.NewPostgres(scoped)},
		Courses:     coursescmd.TransferOwnershipHandler{Repo: coursesrepo.NewPostgres(scoped, nil, nil)},
		WordLists:   vocabularycmd.TransferOwnershipHandler{Repo: vocabularyrepo.NewPostgres(scoped)},
		Tests:       testscmd.TransferOwnershipHandler{Repo: testsrepo.NewPostgres(scoped, nil, nil)},
		Questions:   questionscmd.TransferOwnershipHandler{Repo: questionsrepo.NewPostgres(scoped)},
		Media:       mediacmd.TransferOwnershipHandler{Repo: mediarepo.NewPostgres(scoped)},
		Assignments: assignmentscmd.TransferOwnershipHandler{Repo: assignmentsrepo.NewPostgres(scoped)},
		Shares:      sharingcmd.TransferOwnershipHandler{Repo: sharingrepo.NewPostgres(scoped)},
	}
}

func (w *transferWorld) move(from, fromRole, to string, change func(*adapters.ContentMovers)) (identitydomain.TransferredContent, error) {
	mover := adapters.ContentTransfer{DB: w.dbx, Movers: func(scoped db.Context) adapters.ContentMovers {
		m := movers(scoped)
		if change != nil {
			change(&m)
		}
		return m
	}}
	req := identitydomain.WriteRequest{ActorID: to, IP: "203.0.113.4", UserAgent: "transfer-test"}
	return mover.Move(context.Background(), req, identitydomain.ContentTransfer{FromID: from, FromRoleID: fromRole, ToID: to, Now: time.Now()})
}

func TestATransferMovesDeletedRowsUncountedLeavesProvenanceAndAuditsTheCounts(t *testing.T) {
	w := newTransferWorld(t)
	from, fromRole := w.user(t, "teacher", true)
	to, _ := w.user(t, "teacher", false)
	w.content(t, from)
	for _, sql := range []string{
		`INSERT INTO app.content_shares (kind, word_list_id, grantee_id, access, granted_by)
		 SELECT 'word_list', id, $2::uuid, 'use', $1::uuid FROM app.word_lists WHERE owner_id = $1::uuid`,
		`INSERT INTO app.content_shares (kind, course_id, grantee_id, access, granted_by)
		 SELECT 'course', id, $2::uuid, 'edit', $1::uuid FROM app.courses WHERE owner_id = $1::uuid`,
	} {
		if _, err := w.pool.Exec(context.Background(), sql, from, to); err != nil {
			t.Fatal(err)
		}
	}

	got, err := w.move(from, fromRole, to, nil)

	if err != nil {
		t.Fatal(err)
	}
	var held int
	if err := w.pool.QueryRow(context.Background(), `SELECT count(*) FROM app.content_shares WHERE grantee_id = $1::uuid`, to).Scan(&held); err != nil || held != 0 {
		t.Errorf("the recipient still holds %d grants to what is now theirs (%v)", held, err)
	}
	want := identitydomain.MovedContent{Classes: 2, Tests: 1, Questions: 2, QuestionGroups: 1, QuestionSets: 1, WordLists: 1, Courses: 1, Media: 0, Assignments: 0}
	if got.Moved != want {
		t.Errorf("moved %+v, want every class and only the live rows of the rest counted: %+v", got.Moved, want)
	}
	if n := w.owned(t, from); n != [8]int{} {
		t.Errorf("the source still owns %v", n)
	}
	if n := w.owned(t, to); n != [8]int{2, 2, 3, 2, 1, 2, 2, 2} {
		t.Errorf("the recipient owns %v, want every row, deleted and archived ones too", n)
	}
	var strangers int
	if err := w.pool.QueryRow(context.Background(), `
		SELECT count(*) FROM app.course_lessons l JOIN app.course_units u ON u.id = l.unit_id JOIN app.courses k ON k.id = u.course_id
		  JOIN app.word_lists x ON x.id = l.word_list_id WHERE k.owner_id = $1::uuid AND x.owner_id <> k.owner_id`, to).Scan(&strangers); err != nil {
		t.Fatal(err)
	}
	if strangers != 0 {
		t.Errorf("%d lessons of the moved course hold a word list of another owner", strangers)
	}
	var madeBy int
	if err := w.pool.QueryRow(context.Background(), `
		SELECT (SELECT count(*) FROM app.tests WHERE created_by = $1::uuid) + (SELECT count(*) FROM app.questions WHERE created_by = $1::uuid)
		     + (SELECT count(*) FROM app.question_groups WHERE created_by = $1::uuid) + (SELECT count(*) FROM app.media_assets WHERE uploaded_by = $1::uuid)`, from).Scan(&madeBy); err != nil {
		t.Fatal(err)
	}
	if madeBy != 8 {
		t.Errorf("%d rows still name the source as their maker, want all 8", madeBy)
	}
	var diff string
	if err := w.pool.QueryRow(context.Background(), `
		SELECT diff::text FROM app.audit_log WHERE action = 'user.content_transferred' AND entity_id = $1::uuid AND actor_user_id = $2::uuid`, from, to).Scan(&diff); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(diff, "Transfer teacher") {
		t.Errorf("the audit row %s holds a name, which the append-only log could never anonymise", diff)
	}
	for _, part := range []string{
		`"owner": {"new": "` + to + `", "old": "` + from + `"}`, `"classes": 2`, `"tests": 1`, `"questions": 2`, `"questionGroups": 1`, `"questionSets": 1`, `"wordLists": 1`, `"courses": 1`, `"importsLeft": 0`,
	} {
		if !strings.Contains(diff, part) {
			t.Errorf("audit diff %s lacks %s", diff, part)
		}
	}
}

func TestATransferIsRefusedForEachWrongPartyAndMovesNothing(t *testing.T) {
	w := newTransferWorld(t)
	from, fromRole := w.user(t, "teacher", true)
	active, activeRole := w.user(t, "teacher", false)
	to, _ := w.user(t, "teacher", false)
	gone, _ := w.user(t, "teacher", true)
	pupil, _ := w.user(t, "student", false)
	var adminRole string
	if err := w.pool.QueryRow(context.Background(), `SELECT id::text FROM app.roles WHERE builtin_key = 'admin'`).Scan(&adminRole); err != nil {
		t.Fatal(err)
	}
	w.content(t, from)

	for label, c := range map[string]struct {
		from, role, to string
		want           error
	}{
		"a missing source":          {uuid.NewString(), fromRole, to, identitydomain.ErrUserNotFound},
		"a source whose role moved": {from, adminRole, to, identitydomain.ErrRoleChanged},
		"an active source":          {active, activeRole, to, identitydomain.ErrUserNotDisabled},
		"the source itself":         {from, fromRole, from, identitydomain.ErrInvalidRecipient},
		"a missing recipient":       {from, fromRole, uuid.NewString(), identitydomain.ErrInvalidRecipient},
		"a disabled recipient":      {from, fromRole, gone, identitydomain.ErrInvalidRecipient},
		"a student":                 {from, fromRole, pupil, identitydomain.ErrInvalidRecipient},
	} {
		if _, err := w.move(c.from, c.role, c.to, nil); !errors.Is(err, c.want) {
			t.Errorf("%s: %v, want %v", label, err, c.want)
		}
	}
	if n := w.owned(t, from); n != [8]int{2, 2, 3, 2, 1, 2, 2, 2} {
		t.Errorf("a refusal moved rows: the source owns %v", n)
	}
	if n := w.audits(t, from); n != 0 {
		t.Errorf("a refusal wrote %d audit rows", n)
	}
}

// A failure at any step rolls back every step before it: the assignments,
// and the grant deletion this task added after them, which runs last.
func TestAFailingStepMovesNothingAndADeadlockIsAContendedWrite(t *testing.T) {
	deadlock := &pgconn.PgError{Code: "40P01", Message: "deadlock detected"}
	for step, fail := range map[string]func(*adapters.ContentMovers){
		"assignments": func(m *adapters.ContentMovers) {
			m.Assignments = cqrs.HandlerFunc[assignmentscmd.TransferOwnership, int](func(context.Context, assignmentscmd.TransferOwnership) (int, error) {
				return 0, deadlock
			})
		},
		"the grants, last": func(m *adapters.ContentMovers) {
			drop := m.Shares
			m.Shares = cqrs.HandlerFunc[sharingcmd.TransferOwnership, int](func(ctx context.Context, cmd sharingcmd.TransferOwnership) (int, error) {
				if _, err := drop.Handle(ctx, cmd); err != nil {
					return 0, err
				}
				return 0, deadlock
			})
		},
	} {
		t.Run(step, func(t *testing.T) {
			w := newTransferWorld(t)
			from, fromRole := w.user(t, "teacher", true)
			to, _ := w.user(t, "teacher", false)
			w.content(t, from)
			test := w.insert(t, `SELECT id::text FROM app.tests WHERE owner_id = $1::uuid AND deleted_at IS NULL`, from)
			set := w.insert(t, `SELECT id::text FROM app.question_sets WHERE owner_id = $1::uuid AND deleted_at IS NULL`, from)
			grants := []string{w.grant(t, "test", test, to, "edit", from), w.grant(t, "question_set", set, to, "use", from)}

			_, err := w.move(from, fromRole, to, fail)

			if !errors.Is(err, identitydomain.ErrWriteContended) || !errors.Is(err, deadlock) {
				t.Errorf("a deadlock on %s: %v, want ErrWriteContended keeping the database error", step, err)
			}
			if n := w.owned(t, from); n != [8]int{2, 2, 3, 2, 1, 2, 2, 2} {
				t.Errorf("a failed transfer moved rows: the source owns %v", n)
			}
			if n := w.audits(t, from); n != 0 {
				t.Errorf("a failed transfer wrote %d audit rows", n)
			}
			if left := w.texts(t, `SELECT id::text FROM app.content_shares WHERE id = ANY($1::uuid[])`, grants); len(left) != len(grants) {
				t.Errorf("a failed transfer deleted grants: %d of %d remain", len(left), len(grants))
			}
			if n := w.texts(t, `SELECT id::text FROM app.audit_log WHERE action = 'share.revoked' AND actor_user_id = $1::uuid`, to); len(n) != 0 {
				t.Errorf("a failed transfer wrote %d share.revoked rows", len(n))
			}
		})
	}
}

// A grant keeps a disabled owner's sets open, so a grantee's write in a set's
// context can run beside the transfer. That write locks the set and then the
// question (UpdateInSet: FOR UPDATE, then LockForDraftUse; CopySet: FOR SHARE,
// then FOR SHARE OF q); the transfer must take them in the same order, or
// each holds what the other awaits.
func TestATransferLocksASetBeforeItsQuestionsAsASetWriteDoes(t *testing.T) {
	for write, strength := range map[string]string{"an edit in the set": "FOR UPDATE", "a copy of the set": "FOR SHARE"} {
		t.Run(write, func(t *testing.T) {
			w := newTransferWorld(t)
			ctx := context.Background()
			from, fromRole := w.user(t, "teacher", true)
			to, _ := w.user(t, "teacher", false)
			w.content(t, from)
			set := w.insert(t, `SELECT id::text FROM app.question_sets WHERE owner_id = $1::uuid AND deleted_at IS NULL`, from)
			question := w.insert(t, `SELECT id::text FROM app.questions WHERE owner_id = $1::uuid AND deleted_at IS NULL ORDER BY id LIMIT 1`, from)
			holder, err := w.pool.Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = holder.Rollback(ctx) }()
			if _, err := holder.Exec(ctx, `SELECT 1 FROM app.question_sets WHERE id = $1::uuid `+strength, set); err != nil {
				t.Fatal(err)
			}

			moved := make(chan error, 1)
			go func() {
				_, err := w.move(from, fromRole, to, nil)
				moved <- err
			}()
			w.waitBlockedBy(t, w.backend(t, holder))
			_, probed := holder.Exec(ctx, `SELECT 1 FROM app.questions WHERE id = $1::uuid `+strength+` NOWAIT`, question)
			if err := holder.Commit(ctx); err != nil && probed == nil {
				t.Fatal(err)
			}
			select {
			case err := <-moved:
				if err != nil {
					t.Errorf("the transfer: %v, want it done once the set write ends", err)
				}
			case <-time.After(15 * time.Second):
				t.Fatal("the transfer never finished")
			}
			if probed != nil {
				t.Errorf("%s could not take its question while the transfer waited on the set (%v): the transfer locks questions before sets, and the two deadlock", write, probed)
			}
		})
	}
}

func TestAnActiveAdminTakesAnAccountsContentLikeATeacher(t *testing.T) {
	w := newTransferWorld(t)
	w.rolledBack(t)
	from, fromRole := w.user(t, "teacher", true)
	to, _ := w.user(t, "admin", false)
	w.content(t, from)

	got, err := w.move(from, fromRole, to, nil)

	if err != nil {
		t.Fatalf("moving to an Admin: %v, want it done: the Admin holds the teacher workspace", err)
	}
	if got.Moved.Classes != 2 || got.Moved.Questions != 2 {
		t.Errorf("moved %+v, want the content counted", got.Moved)
	}
	if n := w.owned(t, to); n != [8]int{2, 2, 3, 2, 1, 2, 2, 2} {
		t.Errorf("the Admin owns %v, want every row", n)
	}
}

func (w *transferWorld) backend(t *testing.T, tx pgx.Tx) int {
	t.Helper()
	var pid int
	if err := tx.QueryRow(context.Background(), `SELECT pg_backend_pid()`).Scan(&pid); err != nil {
		t.Fatal(err)
	}
	return pid
}

func (w *transferWorld) waitBlockedBy(t *testing.T, pid int) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		var blocked bool
		if err := w.pool.QueryRow(context.Background(), `
			SELECT EXISTS (SELECT 1 FROM pg_stat_activity a WHERE $1::int = ANY(pg_blocking_pids(a.pid)))`, pid).Scan(&blocked); err != nil {
			t.Fatal(err)
		}
		if blocked {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("nothing waited on the holder")
}

func (w *transferWorld) lockNowait(table, id string) error {
	tx, err := w.pool.Begin(context.Background())
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	_, err = tx.Exec(context.Background(), `SELECT 1 FROM app.`+table+` WHERE id = $1::uuid FOR NO KEY UPDATE NOWAIT`, id)
	return err
}

func TestTheLedgerHoldsTheRecipientsRoleUntilTheTransferEnds(t *testing.T) {
	w := newTransferWorld(t)
	from, fromRole := w.user(t, "teacher", true)
	to, toRole := w.user(t, "teacher", false)
	tx, err := w.pool.Begin(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()

	if err := identityrepo.NewTransferLedger(db.NewContext(tx)).LockTransfer(context.Background(), identitydomain.ContentTransfer{FromID: from, FromRoleID: fromRole, ToID: to}); err != nil {
		t.Fatal(err)
	}

	var pg *pgconn.PgError
	if err := w.lockNowait("roles", toRole); !errors.As(err, &pg) || pg.Code != pgerrcode.LockNotAvailable {
		t.Errorf("an edit of the recipient's role during the transfer: %v, want it to wait on the transfer's share lock", err)
	}
	for _, id := range []string{from, to} {
		if err := w.lockNowait("users", id); !errors.As(err, &pg) || pg.Code != pgerrcode.LockNotAvailable {
			t.Errorf("a write to account %s during the transfer: %v, want it to wait", id, err)
		}
	}
}

func TestTheLedgerLocksBothAccountsInIdOrderAndNotInTheOrderTheTableHoldsThem(t *testing.T) {
	w := newTransferWorld(t)
	ctx := context.Background()
	a, aRole := w.user(t, "teacher", true)
	b, bRole := w.user(t, "teacher", true)
	lower, higher, from, fromRole, to := a, b, a, aRole, b
	if b < a {
		lower, higher, from, fromRole, to = b, a, b, bRole, a
	}
	if _, err := w.pool.Exec(ctx, `UPDATE app.users SET disabled_at = NULL WHERE id = $1::uuid`, to); err != nil {
		t.Fatal(err)
	}
	for round := 0; ; round++ {
		var after bool
		if err := w.pool.QueryRow(ctx, `
			SELECT (SELECT ctid FROM app.users WHERE id = $1::uuid) > (SELECT ctid FROM app.users WHERE id = $2::uuid)`, lower, higher).Scan(&after); err != nil {
			t.Fatal(err)
		}
		if after {
			break
		}
		if round == 50 {
			t.Fatal("the lower id never moved past the higher one in the table")
		}
		if _, err := w.pool.Exec(ctx, `UPDATE app.users SET email = 'm' || email WHERE id = $1::uuid`, lower); err != nil {
			t.Fatal(err)
		}
	}
	holder, err := w.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = holder.Rollback(ctx) }()
	if _, err := holder.Exec(ctx, `SELECT 1 FROM app.users WHERE id = $1::uuid FOR NO KEY UPDATE`, lower); err != nil {
		t.Fatal(err)
	}
	ledger, err := w.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ledger.Rollback(ctx) }()
	if _, err := ledger.Exec(ctx, `SET LOCAL enable_indexscan = off; SET LOCAL enable_indexonlyscan = off; SET LOCAL enable_bitmapscan = off`); err != nil {
		t.Fatal(err)
	}

	locked := make(chan error, 1)
	go func() {
		locked <- identityrepo.NewTransferLedger(db.NewContext(ledger)).LockTransfer(ctx, identitydomain.ContentTransfer{FromID: from, FromRoleID: fromRole, ToID: to})
	}()
	w.waitBlockedBy(t, w.backend(t, holder))
	probed := w.lockNowait("users", higher)
	if err := holder.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-locked:
		if err != nil {
			t.Fatalf("the lock: %v", err)
		}
	case <-time.After(15 * time.Second):
		t.Fatal("the lock never finished")
	}
	if probed != nil {
		t.Errorf("the higher id was locked while the lower one was still awaited (%v): the ledger locks in table order, not id order", probed)
	}
}

func (w *transferWorld) student(t *testing.T, createdBy string) string {
	t.Helper()
	var id string
	if err := w.q.QueryRow(context.Background(), `
		INSERT INTO app.users (email, full_name, role_id, created_by)
		VALUES ($1, 'Học sinh chuyển', (SELECT id FROM app.roles WHERE builtin_key = 'student'), $2::uuid)
		RETURNING id::text`, uuid.NewString()+"@example.test", createdBy).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

func TestATransferCountsTheStudentsTheSourceCreatedThatTheRecipientStillDoesNotReach(t *testing.T) {
	w := newTransferWorld(t)
	w.rolledBack(t)
	from, fromRole := w.user(t, "teacher", true)
	to, _ := w.user(t, "teacher", false)
	w.content(t, from)
	alone, again, classed, own := w.student(t, from), w.student(t, from), w.student(t, from), w.student(t, to)
	staff, _ := w.user(t, "teacher", false)
	if _, err := w.q.Exec(context.Background(), `UPDATE app.users SET created_by = $2::uuid WHERE id = $1::uuid`, staff, from); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{classed, own} {
		if _, err := w.q.Exec(context.Background(), `
			INSERT INTO app.class_members (class_id, user_id, joined_via) SELECT c.id, $2::uuid, 'admin' FROM app.classes c WHERE c.teacher_id = $1::uuid AND c.archived_at IS NULL`, from, id); err != nil {
			t.Fatal(err)
		}
	}

	got, err := w.move(from, fromRole, to, nil)

	if err != nil {
		t.Fatal(err)
	}
	if got.LeftBehind.Students != 2 {
		t.Errorf("students left behind = %d, want 2: %s and %s are in no moved class, and a teacher the source created is no student", got.LeftBehind.Students, alone, again)
	}
	var left int
	if err := w.q.QueryRow(context.Background(), `
		SELECT (diff->>'studentsLeft')::int FROM app.audit_log WHERE action = 'user.content_transferred' AND entity_id = $1::uuid`, from).Scan(&left); err != nil || left != 2 {
		t.Errorf("the audit row's studentsLeft = %d (%v), want 2", left, err)
	}
}

func (w *transferWorld) insert(t *testing.T, sql string, args ...any) string {
	t.Helper()
	var id string
	if err := w.q.QueryRow(context.Background(), sql, args...).Scan(&id); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
	return id
}

func (w *transferWorld) texts(t *testing.T, sql string, args ...any) []string {
	t.Helper()
	rows, err := w.q.Query(context.Background(), sql, args...)
	if err != nil {
		t.Fatal(err)
	}
	out, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func (w *transferWorld) grant(t *testing.T, kind, resource, grantee, access, by string) string {
	t.Helper()
	column := "test_id"
	if kind == "question_set" {
		column = "question_set_id"
	}
	return w.insert(t, `INSERT INTO app.content_shares (kind, `+column+`, grantee_id, access, granted_by)
		VALUES ($1, $2::uuid, $3::uuid, $4, $5::uuid) RETURNING id::text`, kind, resource, grantee, access, by)
}

// A grant stores no owner, so the grants to the moved tests and sets follow
// them without a write; a grant to the recipient, who now owns what it names,
// is deleted and audited as share.revoked by the actor of the transfer.
func TestATransferDeletesTheRecipientsOwnGrantsAndLeavesTheRestUnwritten(t *testing.T) {
	w := newTransferWorld(t)
	w.rolledBack(t)
	from, fromRole := w.user(t, "teacher", true)
	to, _ := w.user(t, "teacher", false)
	third, _ := w.user(t, "teacher", false)
	fourth, _ := w.user(t, "teacher", false)
	admin, _ := w.user(t, "admin", false)
	test := w.insert(t, `INSERT INTO app.tests (title, owner_id, created_by) VALUES ('Đề được chia sẻ', $1::uuid, $1::uuid) RETURNING id::text`, from)
	gone := w.insert(t, `INSERT INTO app.tests (title, owner_id, created_by, deleted_at) VALUES ('Đề đã xoá', $1::uuid, $1::uuid, now()) RETURNING id::text`, from)
	set := w.insert(t, `INSERT INTO app.question_sets (name, owner_id, created_by) VALUES ('Bộ được chia sẻ', $1::uuid, $1::uuid) RETURNING id::text`, from)
	theirs := w.insert(t, `INSERT INTO app.tests (title, owner_id, created_by) VALUES ('Đề của người khác', $1::uuid, $1::uuid) RETURNING id::text`, fourth)
	dropped := map[string]string{
		w.grant(t, "test", test, to, "edit", from):       test,
		w.grant(t, "test", gone, to, "use", from):        gone,
		w.grant(t, "question_set", set, to, "use", from): set,
	}
	kept := []string{
		w.grant(t, "test", test, third, "use", from),
		w.grant(t, "question_set", set, third, "edit", from),
		w.grant(t, "test", theirs, to, "use", fourth),
		w.grant(t, "test", theirs, from, "edit", fourth),
	}
	rows := func(ids []string) []string {
		t.Helper()
		return w.texts(t, `SELECT row_to_json(g)::text FROM app.content_shares g WHERE g.id = ANY($1::uuid[]) ORDER BY g.id`, ids)
	}
	before := rows(kept)

	mover := adapters.ContentTransfer{DB: w.dbx, Movers: movers}
	req := identitydomain.WriteRequest{ActorID: admin, All: true, IP: "203.0.113.9", UserAgent: "transfer-grants-test"}
	got, err := mover.Move(context.Background(), req, identitydomain.ContentTransfer{FromID: from, FromRoleID: fromRole, ToID: to, Now: time.Now()})
	if err != nil {
		t.Fatal(err)
	}
	if got.Moved.Tests != 1 || got.Moved.QuestionSets != 1 {
		t.Errorf("moved %+v, want the live test and the set counted", got.Moved)
	}

	if after := rows(kept); strings.Join(after, "\n") != strings.Join(before, "\n") {
		t.Errorf("the grants that follow their resource were written:\nbefore %v\nafter  %v", before, after)
	}
	ids := make([]string, 0, len(dropped))
	for id := range dropped {
		ids = append(ids, id)
	}
	if left := rows(ids); len(left) != 0 {
		t.Errorf("grants to the recipient of what it now owns remain: %v", left)
	}
	audited := w.texts(t, `
		SELECT entity || ' ' || entity_id::text || ' ' || (diff->'shared_with'->'old'->>'granteeId') || ' ' || (diff->'shared_with'->'old'->>'access')
		       || ' ' || coalesce(diff->'shared_with'->>'new', 'null') || ' ' || host(ip) || ' ' || user_agent
		  FROM app.audit_log WHERE action = 'share.revoked' AND actor_user_id = $1::uuid ORDER BY entity_id`, admin)
	want := []string{
		"test " + test + " " + to + " edit null 203.0.113.9 transfer-grants-test",
		"test " + gone + " " + to + " use null 203.0.113.9 transfer-grants-test",
		"question_set " + set + " " + to + " use null 203.0.113.9 transfer-grants-test",
	}
	slices.SortFunc(want, func(a, b string) int { return strings.Compare(strings.Fields(a)[1], strings.Fields(b)[1]) })
	if strings.Join(audited, "\n") != strings.Join(want, "\n") {
		t.Errorf("the deletions are audited as\n%v\nwant\n%v", audited, want)
	}
}

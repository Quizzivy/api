//go:build integration

package application_test

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"quizzivy/internal/modules/classes/application"
	"quizzivy/internal/modules/classes/application/command"
	"quizzivy/internal/modules/classes/domain"
	"quizzivy/internal/modules/classes/repositories"
	"quizzivy/internal/platform/db"
	"quizzivy/internal/shared/limits"
)

// The seat limit is set inside one transaction that is rolled back, so the
// packages sharing the database never see it. Those packages add and remove
// accounts meanwhile, so the transaction reads one snapshot: at read committed
// an account of theirs removed before the limit is judged and another added
// after it would leave room where the test made none, with the count unmoved.
// A try whose snapshot another package's change to the settings overtook is
// made again.
func TestAJoinCodeMakesNoAccountPastTheSeatLimit(t *testing.T) {
	for _, room := range []int{0, 1} {
		for try := 1; ; try++ {
			outcome, settled := enrolWithRoom(t, room)
			if settled {
				if outcome != "" {
					t.Error(outcome)
				}
				break
			}
			if try == 10 {
				t.Fatalf("room %d: the settings changed under every one of %d tries", room, try)
			}
		}
	}
}

func enrolWithRoom(t *testing.T, room int) (string, bool) {
	t.Helper()
	ctx := context.Background()
	tx, err := newPool(t).BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	svc := application.New(repositories.NewPostgres(db.NewContext(tx)), nil, joinKeys)
	n := nonce(t)
	var teacherID, classID string
	if err := tx.QueryRow(ctx, `INSERT INTO app.users (email, full_name, role_id)
		VALUES ($1, 'Giáo viên', (SELECT id FROM app.roles WHERE builtin_key = 'admin')) RETURNING id::text`,
		"teacher-"+n+"@example.com").Scan(&teacherID); err != nil {
		t.Fatal(err)
	}
	if err := tx.QueryRow(ctx, `INSERT INTO app.classes (name, teacher_id) VALUES ($1, $2) RETURNING id::text`,
		"Lớp "+n, teacherID).Scan(&classID); err != nil {
		t.Fatal(err)
	}
	code := issueCode(t, svc, classID, teacherID)
	before, err := limits.CountAccounts(ctx, tx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `UPDATE app.organization_settings SET limit_seats = $1`, before.Seats+room); err != nil {
		var conflict *pgconn.PgError
		if errors.As(err, &conflict) && conflict.Code == "40001" {
			return "", false
		}
		t.Fatal(err)
	}
	m := newMember(t)
	result, enrolErr := svc.Commands.EnrolNewMember.Handle(ctx, command.EnrolNewMember{Member: m, Code: code, Meta: domain.Meta{}})
	var made int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM app.users WHERE email = $1`, m.Email).Scan(&made); err != nil {
		t.Fatal(err)
	}
	switch {
	case room == 0 && (!errors.Is(enrolErr, limits.ErrSeatLimit) || made != 0):
		return fmt.Sprintf("no room: %v and %d account(s), want ErrSeatLimit and none", enrolErr, made), true
	case room > 0 && (enrolErr != nil || result.Outcome != domain.PreviewOK || made != 1):
		return fmt.Sprintf("room for one: %v %v and %d account(s), want the account enrolled", enrolErr, result.Outcome, made), true
	}
	return "", true
}

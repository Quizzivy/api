package db_test

import (
	"context"
	"errors"
	"net/url"
	"testing"
	"time"

	"github.com/jackc/pgerrcode"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"quizzivy/internal/platform/db"
)

// oneConnection is a pool of a single connection, so whatever one statement
// leaves on it the next one finds.
func oneConnection(t *testing.T, dsn string) *db.Pool {
	t.Helper()
	cfg, err := db.PoolConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	cfg.MaxConns = 1
	pool, err := db.OpenConfig(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	return pool
}

func timeoutOn(ctx context.Context, t *testing.T, q db.Querier) string {
	t.Helper()
	var held string
	if err := q.QueryRow(ctx, `SHOW statement_timeout`).Scan(&held); err != nil {
		t.Fatal(err)
	}
	return held
}

func TestEveryStatementHasATimeoutAndBackgroundWorkItsOwn(t *testing.T) {
	pool := oneConnection(t, db.TestDSN(t))
	request, job := t.Context(), db.WithStatementTimeout(t.Context(), 5*time.Minute)
	for i, step := range []struct {
		ctx  context.Context
		want string
	}{{request, "15s"}, {job, "5min"}, {job, "5min"}, {request, "15s"}, {db.WithStatementTimeout(job, time.Second), "1s"}, {request, "15s"}} {
		if got := timeoutOn(step.ctx, t, pool); got != step.want {
			t.Errorf("statement %d runs under %s, want %s", i, got, step.want)
		}
	}
}

func TestATransactionKeepsTheTimeoutItBeganWith(t *testing.T) {
	pool := oneConnection(t, db.TestDSN(t))
	job := db.WithStatementTimeout(t.Context(), 5*time.Minute)
	dbx := db.NewContext(pool.Pool)
	err := dbx.InTx(job, "test", func(tx pgx.Tx) error {
		if _, err := tx.Exec(job, `SET LOCAL statement_timeout = '20min'`); err != nil {
			return err
		}
		if got := timeoutOn(t.Context(), t, tx); got != "20min" {
			t.Errorf("a transaction that set its own limit runs under %s", got)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := timeoutOn(job, t, pool); got != "5min" {
		t.Errorf("after the transaction the job runs under %s, want its 5min again", got)
	}
	if got := timeoutOn(t.Context(), t, pool); got != "15s" {
		t.Errorf("after the job a request runs under %s, want 15s", got)
	}
}

func TestAStatementPastItsTimeoutIsCancelledAndItsConnectionServesTheNext(t *testing.T) {
	pool := oneConnection(t, db.TestDSN(t))
	hurried := db.WithStatementTimeout(t.Context(), 50*time.Millisecond)
	began := time.Now()
	_, err := pool.Exec(hurried, `SELECT pg_sleep(20)`)
	var refused *pgconn.PgError
	if !errors.As(err, &refused) || refused.Code != pgerrcode.QueryCanceled {
		t.Fatalf("the statement ended with %v, want SQLSTATE %s", err, pgerrcode.QueryCanceled)
	}
	if took := time.Since(began); took > 5*time.Second {
		t.Errorf("it was cancelled after %s", took)
	}
	if got := timeoutOn(t.Context(), t, pool); got != "15s" {
		t.Errorf("the next statement runs under %s, want 15s", got)
	}
}

func TestATimeoutInTheDSNWinsOverTheDefault(t *testing.T) {
	dsn, err := url.Parse(db.TestDSN(t))
	if err != nil {
		t.Fatal(err)
	}
	query := dsn.Query()
	query.Set("statement_timeout", "7s")
	dsn.RawQuery = query.Encode()
	pool := oneConnection(t, dsn.String())
	for _, step := range []struct {
		ctx  context.Context
		want string
	}{{t.Context(), "7s"}, {db.WithStatementTimeout(t.Context(), time.Minute), "1min"}, {t.Context(), "7s"}} {
		if got := timeoutOn(step.ctx, t, pool); got != step.want {
			t.Errorf("runs under %s, want %s", got, step.want)
		}
	}
}

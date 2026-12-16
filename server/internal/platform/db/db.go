package db

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Pool wraps pgxpool so callers depend on an interface we control.
type Pool struct {
	*pgxpool.Pool
}

// Open connects using the supplied DSN.
func Open(ctx context.Context, dsn string) (*Pool, error) {
	cfg, err := PoolConfig(dsn)
	if err != nil {
		return nil, err
	}
	return OpenConfig(ctx, cfg)
}

// PoolConfig is the pool configuration Open connects with for dsn: its
// connection limits and lifetimes on top of what the DSN says.
func PoolConfig(dsn string) (*pgxpool.Config, error) {
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		return nil, fmt.Errorf("parse database dsn: %w", err)
	}
	cfg.MaxConns = 10
	cfg.MaxConnLifetime = time.Hour
	cfg.MaxConnIdleTime = 15 * time.Minute
	// No JIT unless the DSN asks for it. The application's statements are
	// short; JIT pays off only past jit_above_cost, which a short statement
	// reaches when its estimates are wrong, as they are on tables not yet
	// analysed (after a restore or a bulk load): then the monitor spent half
	// a second compiling a statement that ran in a millisecond (T-R9.11).
	if _, set := cfg.ConnConfig.RuntimeParams["jit"]; !set {
		cfg.ConnConfig.RuntimeParams["jit"] = "off"
	}
	return cfg, nil
}

// OpenConfig connects with cfg, a PoolConfig a caller may have added to: the
// query review (server/tests, build tag perf) attaches a pgx tracer there.
func OpenConfig(ctx context.Context, cfg *pgxpool.Config) (*Pool, error) {
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("connect to database: %w", err)
	}
	return &Pool{Pool: pool}, nil
}

// Ping reports whether the database is reachable. Backs /healthz, where a
// short timeout is right: a health check should fail fast, not hang.
func (p *Pool) Ping(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	return p.Pool.Ping(ctx)
}

// WaitReady blocks until the database answers, or the budget runs out.
func (p *Pool) WaitReady(ctx context.Context, budget time.Duration) error {
	deadline := time.Now().Add(budget)
	var lastErr error
	for attempt := 1; ; attempt++ {
		attemptCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		err := p.Pool.Ping(attemptCtx)
		cancel()
		if err == nil {
			return nil
		}
		lastErr = err

		if time.Now().After(deadline) {
			return fmt.Errorf("database not ready after %s (%d attempts): %w", budget, attempt, lastErr)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Second):
		}
	}
}

// CustomPlan, passed as a statement's first argument, has Postgres plan the
// statement for the values it is sent with, every time. By default pgx
// prepares each statement once per connection, and after five runs Postgres
// may switch it to a generic plan, made without the values: for a statement
// whose best plan depends on them (an array of classes, a date range) that
// plan can be many times slower. At volume the generic plans of Reports and
// the grading queue ran three to six times slower than their custom plans
// (T-R9.11, docs/perf). The description is still cached, so the statement
// still takes one round trip.
const CustomPlan = pgx.QueryExecModeCacheDescribe

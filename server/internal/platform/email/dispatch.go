package email

import (
	"context"
	"errors"
	"log/slog"
	"runtime/debug"
	"time"

	"github.com/jackc/pgx/v5"

	"quizzivy/internal/platform/db"
	"quizzivy/internal/platform/secrets"
	"quizzivy/internal/shared/access"
	"quizzivy/internal/shared/limits"
)

// BatchSize is the most rows one Dispatch claims.
const BatchSize = 10

// MaxAttempts is how many sends a message gets before it is marked failed.
const MaxAttempts = 10

const commitBudget = 10 * time.Second

// Dispatcher sends what the outbox holds. The API and the worker each run
// one; a transaction advisory lock (73819, 43) lets one of them dispatch at a
// time, so the daily budget and the provider's request rate hold across both.
//
// Sealer opens the rows' secrets; a nil one fails every row with a secret.
// Org answers the organization's short name for the header. Hosts are the two
// web hosts: a link points into the staff host when its template is StaffOnly
// or when the recipient's role, as the row is sent, opens the teacher
// workspace or the Admin console, and into the student host otherwise. DailyLimit and
// MonthlyLimit are the most messages sent in one local day and one local month
// of Location; one that is zero is read, in each batch, from the usage limits
// resolved under Limits. A message that names a time writes it in Location.
// Interval is the pause between two sends. Now is the clock, time.Now when nil.
// Prepare holds the Preparer of each Prepared template; a row of a Prepared
// template without one is never claimed, so it waits for a dispatcher that
// has it, as a row of a template this binary does not know does.
type Dispatcher struct {
	DB           db.Context
	Sealer       *secrets.Sealer
	Sender       Sender
	Renderer     *Renderer
	Org          func(context.Context) (string, error)
	Hosts        access.Hosts
	ReplyTo      string
	DailyLimit   int
	MonthlyLimit int
	Limits       limits.Env
	Interval     time.Duration
	Location     *time.Location
	Now          func() time.Time
	Logger       *slog.Logger
	Prepare      Preparers
}

// Batch is what one Dispatch did. Busy means another dispatcher held the
// lock and nothing was claimed; Claimed counts the rows it locked, and the
// rest count outcomes, Deferred being rows moved to the next local day or
// month because its budget was spent, Released rows a cap had held that were
// made due again because budget remained, Expired rows failed because
// their link expired while they waited, Skipped rows a Preparer dropped, and
// Suppressed rows whose recipient is on the suppression list. Held counts the
// rows a student's day had no more room for, which the next morning's digest
// lists.
type Batch struct {
	Busy       bool
	Claimed    int
	Sent       int
	Retried    int
	Failed     int
	Deferred   int
	Released   int
	Expired    int
	Skipped    int
	Suppressed int
	Held       int
}

type pending struct {
	id        string
	to        string
	toUserID  *string
	template  string
	locale    string
	params    []byte
	secret    []byte
	attempts  int
	staff     bool
	zone      *string
	createdAt time.Time
}

// pendingColumns are a pending's columns, of an outbox row aliased o.
var pendingColumns = `o.id::text, o.to_address, o.to_user_id::text, o.template, o.locale, o.params, o.secret_ciphertext, o.attempts,
	       EXISTS (SELECT 1 FROM app.users u WHERE u.id = o.to_user_id AND ` + limits.StaffRole("u.role_id") + `),
	       (SELECT u.time_zone FROM app.users u WHERE u.id = o.to_user_id), o.created_at`

func scanPending(r pgx.Rows) (pending, error) {
	var p pending
	err := r.Scan(&p.id, &p.to, &p.toUserID, &p.template, &p.locale, &p.params, &p.secret, &p.attempts, &p.staff, &p.zone, &p.createdAt)
	return p, err
}

type outcome struct {
	provider string
	code     string
	kind     error
	skipped  bool
}

// Dispatch claims up to BatchSize due rows and sends them, Interval apart. A
// sent row and a failed one lose their secret in the statement that records
// them. A transient failure is retried after 1, 5 and 15 minutes and then
// hourly, until the MaxAttempts-th attempt fails the row. A row whose link
// expired is failed with the code "expired" and never sent. Once the month's
// budget is spent, every due row moves to the 1st of the next local month, and
// once the day's, to the next local midnight; while budget remains, the rows a
// cap held back are due again at once, ahead of newer mail, so raising a cap
// releases them without waiting for the day or month to turn. A row of a
// template this binary does not send is never claimed, deferred or counted as
// due: it stays pending, secret and attempts intact, for a newer release's
// dispatcher, which the API and the worker may run while a deploy is rolling
// out. A row of a Prepared template is handed to its Preparer before it is
// rendered: one the Preparer drops is closed as failed with SkippedCode and
// costs neither a send nor the pause between sends, and one whose Preparer
// fails, or whose template panics anywhere, is retried as a transient failure. A due row whose recipient is on
// the suppression list (T-R7.15) is closed as failed with SuppressedCode
// before anything is claimed, whatever the budgets: it is never prepared,
// sent or deferred, spends no attempt, and leaves its claim slot to mail that
// can go; the log names the recipient's domain only. Of the due rows, R5's
// own mail is claimed before the notification emails, a student's digest before
// the others, and each in the order it fell due. A student is sent at most
// StudentMostADay notification emails on one of their own days: past that, one
// that can wait for the morning is held for the digest that lists it, which is
// written with it (T-V11.14). A digest that is sent or finally fails closes the
// rows it stands for with it.
// When ctx ends, no further row is sent and what was sent is still recorded.
func (d *Dispatcher) Dispatch(ctx context.Context) (Batch, error) {
	org, err := d.Org(ctx)
	if err != nil {
		return Batch{}, err
	}
	tx, err := d.DB.Begin(ctx)
	if err != nil {
		return Batch{}, err
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()
	var locked bool
	if err := tx.QueryRow(ctx, `SELECT pg_try_advisory_xact_lock(73819, 43)`).Scan(&locked); err != nil {
		return Batch{}, err
	}
	if !locked {
		return Batch{Busy: true}, nil
	}
	now := d.now()
	daily, monthly, err := caps(ctx, tx, d.Limits, d.DailyLimit, d.MonthlyLimit)
	if err != nil {
		return Batch{}, err
	}
	var batch Batch
	if batch.Expired, err = failExpired(ctx, tx, now); err != nil {
		return Batch{}, err
	}
	if batch.Suppressed, err = d.failSuppressed(ctx, tx, now); err != nil {
		return Batch{}, err
	}
	dayStart, nextDay := localDay(now, d.Location)
	monthStart, nextMonth := localMonth(now, d.Location)
	var sentToday, sentMonth int
	if err := tx.QueryRow(ctx, `
		SELECT count(*) FILTER (WHERE sent_at >= $1 AND sent_at < $2), count(*)
		  FROM app.email_outbox WHERE sent_at >= $3 AND sent_at < $4`,
		dayStart, nextDay, monthStart, nextMonth).Scan(&sentToday, &sentMonth); err != nil {
		return Batch{}, err
	}
	until, heldBy := time.Time{}, ""
	switch {
	case monthly-sentMonth <= 0:
		until, heldBy = nextMonth, "month"
	case daily-sentToday <= 0:
		until, heldBy = nextDay, "day"
	}
	if err := d.spend(ctx, tx, now, until, heldBy, min(BatchSize, daily-sentToday, monthly-sentMonth), org, &batch); err != nil {
		return Batch{}, err
	}
	commit, cancel := context.WithTimeout(context.WithoutCancel(ctx), commitBudget)
	defer cancel()
	if err := tx.Commit(commit); err != nil {
		return Batch{}, err
	}
	if batch.Expired > 0 {
		d.Logger.Info("email links expired while waiting", "expired", batch.Expired)
	}
	if batch.Released > 0 {
		d.Logger.Info("held email released", "released", batch.Released)
	}
	if batch.Deferred > 0 {
		d.Logger.Info("email budget spent", "deferred", batch.Deferred, "daily", daily, "monthly", monthly, "until", until)
	}
	return batch, nil
}

// spend moves every due row to until, marked held by heldBy, when a budget is
// spent, and otherwise releases the rows a cap held back and sends up to limit
// due rows.
func (d *Dispatcher) spend(ctx context.Context, tx pgx.Tx, now, until time.Time, heldBy string, limit int, org string, batch *Batch) error {
	if !until.IsZero() {
		tag, err := tx.Exec(ctx, `
			UPDATE app.email_outbox SET deliver_after = $2, held_by = $4
			 WHERE sent_at IS NULL AND failed_at IS NULL AND deliver_after <= $1 AND template = ANY($3::text[])
			   AND held_by IS DISTINCT FROM $5`,
			now, until, d.Prepare.sendable(), heldBy, heldForDigest)
		if err != nil {
			return err
		}
		batch.Deferred = int(tag.RowsAffected())
		return nil
	}
	released, err := release(ctx, tx, now, d.Prepare.sendable())
	if err != nil {
		return err
	}
	batch.Released = released
	return d.sendDue(ctx, tx, now, limit, org, batch)
}

// release makes the rows a cap held back due again and unmarks them, each at
// the time it was written so it goes ahead of newer mail.
func release(ctx context.Context, tx pgx.Tx, now time.Time, templates []string) (int, error) {
	tag, err := tx.Exec(ctx, `
		UPDATE app.email_outbox SET deliver_after = least(created_at, $1), held_by = NULL
		 WHERE sent_at IS NULL AND failed_at IS NULL AND held_by <> $3 AND template = ANY($2::text[])`,
		now, templates, heldForDigest)
	if err != nil {
		return 0, err
	}
	return int(tag.RowsAffected()), nil
}

// noticeNames are the notification emails' templates (T-R7.13), which
// sendDue claims after R5's own account and export mail: a busy day of
// notifications spends the daily budget only once a set-password or reset
// link that is due has gone.
func noticeNames() []string {
	out := make([]string, len(noticeTemplates))
	for i, t := range noticeTemplates {
		out[i] = string(t)
	}
	return out
}

func (d *Dispatcher) sendDue(ctx context.Context, tx pgx.Tx, now time.Time, limit int, org string, batch *Batch) error {
	rows, err := db.QueryMany(ctx, tx, `
		SELECT `+pendingColumns+`
		  FROM app.email_outbox o
		 WHERE o.sent_at IS NULL AND o.failed_at IS NULL AND o.deliver_after <= $1 AND o.template = ANY($3::text[])
		   AND o.held_by IS DISTINCT FROM $6
		 ORDER BY o.template = ANY($4::text[]), o.template <> $5, o.deliver_after, o.id
		 LIMIT $2
		   FOR UPDATE OF o SKIP LOCKED`, []any{now, limit, d.Prepare.sendable(), noticeNames(), string(StudentDigest), heldForDigest}, scanPending)
	if err != nil {
		return err
	}
	batch.Claimed = len(rows)
	record := context.WithoutCancel(ctx)
	sent := false
	for i := 0; i < len(rows) && ctx.Err() == nil; i++ {
		row := rows[i]
		params, early, held, err := d.ready(ctx, tx, row, org)
		if err != nil {
			return err
		}
		if held {
			batch.Held++
			continue
		}
		if early == nil {
			if sent && !pause(ctx, d.Interval) {
				break
			}
			result := d.deliver(ctx, row, params, org)
			early, sent = &result, true
		}
		if err := d.record(record, tx, row, *early, batch); err != nil {
			return err
		}
	}
	return nil
}

// ready is row as it is to be sent now: the params to render, or the outcome
// that ends it without a send. One its student's day has no room for is held
// for the digest instead, and a digest has gathered what was held for it.
func (d *Dispatcher) ready(ctx context.Context, tx pgx.Tx, row pending, org string) (params Params, early *outcome, held bool, err error) {
	defer d.spare(row, func(o outcome) { early = &o })
	if params, early = d.prepare(ctx, row); early != nil {
		return nil, early, false, nil
	}
	if held, err = d.overDay(context.WithoutCancel(ctx), tx, row, params); err != nil || held {
		return nil, nil, held, err
	}
	if digest, ok := params.(StudentDigestParams); ok {
		params, early, err = d.gather(ctx, tx, row, digest, org)
	}
	return params, early, false, err
}

// prepare reads row's params and hands them to its template's Preparer. It
// answers the params to render, or the outcome that ends the row without a
// send: unreadable params, a failed Preparer, or one that dropped the row.
func (d *Dispatcher) prepare(ctx context.Context, row pending) (Params, *outcome) {
	t := Template(row.template)
	params, err := DecodeParams(t, row.params)
	if err != nil {
		return nil, &outcome{kind: ErrPermanent, code: "params_unreadable"}
	}
	preparer := d.Prepare[t]
	if preparer == nil {
		return params, nil
	}
	draft := Draft{Params: params, CreatedAt: row.createdAt, Now: d.now()}
	if row.toUserID != nil {
		draft.ToUserID = *row.toUserID
	}
	prepared, send, err := preparer.Prepare(ctx, draft)
	switch {
	case err != nil:
		return nil, &outcome{kind: ErrTransient, code: "prepare_failed"}
	case !send:
		return nil, &outcome{kind: ErrPermanent, code: SkippedCode, skipped: true}
	case prepared == nil || prepared.Template() != t:
		return nil, &outcome{kind: ErrPermanent, code: "params_unreadable"}
	}
	return prepared, nil
}

func (d *Dispatcher) deliver(ctx context.Context, row pending, params Params, org string) (result outcome) {
	defer d.spare(row, func(o outcome) { result = o })
	var secret string
	if row.secret != nil {
		if d.Sealer == nil {
			return outcome{kind: ErrPermanent, code: "secret_unreadable"}
		}
		opened, err := d.Sealer.Open(row.secret, []byte(row.id))
		if err != nil {
			return outcome{kind: ErrPermanent, code: "secret_unreadable"}
		}
		secret = string(opened)
	}
	letter := d.letter(row, params, org)
	letter.Secret = secret
	rendered, err := d.Renderer.Render(letter)
	if err != nil {
		return outcome{kind: ErrPermanent, code: "render_failed"}
	}
	provider, err := d.Sender.Send(ctx, Message{
		To: row.to, Subject: rendered.Subject, HTML: rendered.HTML, Text: rendered.Text, ReplyTo: d.ReplyTo,
		IdempotencyKey: row.id, Tags: map[string]string{"template": row.template},
	})
	if err != nil {
		var failure *SendError
		if errors.As(err, &failure) {
			return outcome{kind: failure.Kind, code: failure.Code}
		}
		return outcome{kind: ErrTransient, code: "send_failed"}
	}
	return outcome{provider: provider}
}

// spare is deferred by the steps that run a template's own code. When one
// panics on row, the row alone answers for it: it is logged with its stack and
// ends as a transient failure, so it is retried and given up like any other
// (a digest's line ends it for good), and takes neither the batch nor what the
// batch has already sent with it.
func (d *Dispatcher) spare(row pending, end func(outcome)) {
	fault := recover()
	if fault == nil {
		return
	}
	d.Logger.Error("email panicked", "code", "EMAIL_PANICKED", "id", row.id, "template", row.template, "panic", fault, "stack", string(debug.Stack()))
	end(outcome{kind: ErrTransient, code: PanickedCode})
}

// letter is params as a message to row's recipient, on the host they belong at.
func (d *Dispatcher) letter(row pending, params Params, org string) Letter {
	home := access.AudienceStudent
	if row.staff || StaffOnly(params.Template()) {
		home = access.AudienceStaff
	}
	return Letter{Locale: row.locale, Org: org, AppURL: d.Hosts.URL(home), Params: params, Zone: d.Location, Staff: home == access.AudienceStaff}
}

// What became of one row (record).
const (
	verdictSent    = "sent"
	verdictSkipped = "skipped"
	verdictRetry   = "retry"
	verdictFailed  = "failed"
)

// record writes what became of row, and of the rows held for it when it is a
// digest.
func (d *Dispatcher) record(ctx context.Context, tx pgx.Tx, row pending, result outcome, batch *Batch) error {
	at := d.now()
	attempts := row.attempts + 1
	var err error
	verdict := verdictSent
	switch {
	case result.kind == nil:
		batch.Sent++
		_, err = tx.Exec(ctx, `
			UPDATE app.email_outbox
			   SET sent_at = $2, provider_id = $3, attempts = $4, last_error_code = NULL, secret_ciphertext = NULL
			 WHERE id = $1`, row.id, at, truncate(result.provider, 200), attempts)
	case result.skipped:
		batch.Skipped++
		verdict, attempts = verdictSkipped, row.attempts
		_, err = tx.Exec(ctx, `
			UPDATE app.email_outbox
			   SET failed_at = $2, last_error_code = $3, secret_ciphertext = NULL
			 WHERE id = $1`, row.id, at, SkippedCode)
	case errors.Is(result.kind, ErrTransient) && attempts < MaxAttempts:
		batch.Retried++
		verdict = verdictRetry
		_, err = tx.Exec(ctx, `
			UPDATE app.email_outbox SET attempts = $2, last_error_code = $3, deliver_after = $4 WHERE id = $1`,
			row.id, attempts, truncate(result.code, 64), at.Add(Backoff(attempts)))
	default:
		batch.Failed++
		verdict = verdictFailed
		_, err = tx.Exec(ctx, `
			UPDATE app.email_outbox
			   SET failed_at = $2, attempts = $3, last_error_code = $4, secret_ciphertext = NULL
			 WHERE id = $1`, row.id, at, attempts, truncate(result.code, 64))
	}
	if err != nil {
		return err
	}
	d.Logger.Info("email dispatched", "outboxId", row.id, "template", row.template, "outcome", verdict,
		"code", result.code, "attempt", attempts, "toDomain", Domain(row.to))
	return d.closeHeld(ctx, tx, row, verdict, result)
}

// failSuppressed closes, on tx, every due row of a template this dispatcher
// sends whose recipient is on the suppression list, as failed with
// SuppressedCode and its secret erased, and logs each by its recipient's
// domain alone. A row another transaction holds is left for the next batch.
// The address is compared as the list holds it, trimmed and lower-cased.
func (d *Dispatcher) failSuppressed(ctx context.Context, tx pgx.Tx, now time.Time) (int, error) {
	type closed struct{ id, template, to string }
	rows, err := db.QueryMany(ctx, tx, `
		UPDATE app.email_outbox o
		   SET failed_at = $1, last_error_code = $2, secret_ciphertext = NULL
		 WHERE o.id IN (SELECT w.id FROM app.email_outbox w
		                 WHERE w.sent_at IS NULL AND w.failed_at IS NULL AND w.deliver_after <= $1 AND w.template = ANY($3::text[])
		                   AND EXISTS (SELECT 1 FROM app.email_suppressions s WHERE s.address = lower(btrim(w.to_address)))
		                   FOR UPDATE OF w SKIP LOCKED)
		RETURNING o.id::text, o.template, o.to_address`, []any{now, SuppressedCode, d.Prepare.sendable()}, func(r pgx.Rows) (closed, error) {
		var c closed
		err := r.Scan(&c.id, &c.template, &c.to)
		return c, err
	})
	if err != nil {
		return 0, err
	}
	for _, c := range rows {
		d.Logger.Info("email dispatched", "outboxId", c.id, "template", c.template, "outcome", "suppressed",
			"code", SuppressedCode, "toDomain", Domain(c.to))
	}
	return len(rows), nil
}

// Backoff is the wait before a message's next attempt after its attempts-th
// failed transiently: 1, 5 and 15 minutes, then an hour.
func Backoff(attempts int) time.Duration {
	switch attempts {
	case 1:
		return time.Minute
	case 2:
		return 5 * time.Minute
	case 3:
		return 15 * time.Minute
	default:
		return time.Hour
	}
}

// NextDue answers when the earliest pending row of a template this
// dispatcher sends falls due or its link expires, whichever is first, and false when
// nothing is pending: a row a cap holds to the 1st is failed when its link
// expires, not on the 1st. A row held for a digest waits for the digest's own.
func (d *Dispatcher) NextDue(ctx context.Context) (time.Time, bool, error) {
	var due *time.Time
	if err := d.DB.QueryRow(ctx, `
		SELECT least(min(deliver_after), min(expires_at)) FROM app.email_outbox
		 WHERE sent_at IS NULL AND failed_at IS NULL AND template = ANY($1::text[]) AND held_by IS DISTINCT FROM $2`,
		d.Prepare.sendable(), heldForDigest).Scan(&due); err != nil {
		return time.Time{}, false, err
	}
	if due == nil {
		return time.Time{}, false, nil
	}
	return *due, true, nil
}

func (d *Dispatcher) now() time.Time {
	if d.Now == nil {
		return time.Now()
	}
	return d.Now()
}

func localDay(now time.Time, location *time.Location) (time.Time, time.Time) {
	if location == nil {
		location = time.UTC
	}
	local := now.In(location)
	start := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, location)
	return start, start.AddDate(0, 0, 1)
}

func pause(ctx context.Context, d time.Duration) bool {
	if d <= 0 {
		return ctx.Err() == nil
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}

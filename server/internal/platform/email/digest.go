package email

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"quizzivy/internal/platform/db"
)

const (
	// StudentMostADay is how many notification emails a student is sent on one
	// of their own days, a digest among them (T-V11.14). An email that would be
	// read too late the next morning goes whatever the count.
	StudentMostADay = 3
	// DigestHour is the hour of the student's own morning at which the emails
	// held back the day before go as one.
	DigestHour = 7
	// DigestMost is how many of them a digest lists; it counts the rest.
	DigestMost = 20
	// DigestedCode is the last_error_code of a row a digest listed: closed as
	// failed, since it was never sent on its own.
	DigestedCode = "DIGESTED"

	heldForDigest = "digest"
)

// StudentDigest is the one email a student gets for the notification emails
// their day had no more room for.
const StudentDigest Template = "student_digest"

// StudentDigestParams list what a student was not emailed the day before. The
// outbox holds Day, the morning's date in the student's own zone as 00:00 UTC;
// FullName is read when it is sent, and so are Lines, each from the row it
// stands for as that row's own Preparer finds it. More counts the lines past
// DigestMost.
type StudentDigestParams struct {
	Day      time.Time    `json:"day"`
	FullName string       `json:"fullName,omitempty"`
	Lines    []DigestLine `json:"-"`
	More     int          `json:"-"`
}

// DigestLine is one held email in a digest: what it says, and the page it links
// to.
type DigestLine struct {
	Text string
	Link string
}

// Template is StudentDigest.
func (StudentDigestParams) Template() Template { return StudentDigest }

// Count is how many emails the digest stands for.
func (p StudentDigestParams) Count() int { return len(p.Lines) + p.More }

// perishable params are of no use to a student who reads them after a moment:
// a test's close, or a session's start.
type perishable interface {
	// readBy is that moment as it is known at now, and zero for none.
	readBy(now time.Time) time.Time
}

// overDay holds row back for the next morning's digest when its student has
// already been sent StudentMostADay notification emails on their own day, and
// reports whether it did. An email that would come too late there is not held.
func (d *Dispatcher) overDay(ctx context.Context, tx pgx.Tx, row pending, params Params) (bool, error) {
	if row.staff || row.toUserID == nil || row.template == string(StudentDigest) || !slices.Contains(noticeTemplates, Template(row.template)) {
		return false, nil
	}
	now, zone := d.now(), d.zoneOf(row)
	today, tomorrow := localDay(now, zone)
	var sent int
	if err := tx.QueryRow(ctx, `
		SELECT count(*) FROM app.email_outbox
		 WHERE to_user_id = $1::uuid AND sent_at >= $2 AND template = ANY($3::text[])`,
		*row.toUserID, today, noticeNames()).Scan(&sent); err != nil {
		return false, fmt.Errorf("email: count a student's day: %w", err)
	}
	if sent < StudentMostADay {
		return false, nil
	}
	morning := time.Date(tomorrow.Year(), tomorrow.Month(), tomorrow.Day(), DigestHour, 0, 0, 0, zone)
	if p, ok := params.(perishable); ok {
		if by := p.readBy(now); !by.IsZero() && by.Before(morning) {
			return false, nil
		}
	}
	return true, holdForDigest(ctx, tx, row, morning)
}

// holdForDigest writes the digest before it holds row, so that a row is never
// held for a digest that does not exist.
func holdForDigest(ctx context.Context, tx pgx.Tx, row pending, morning time.Time) error {
	day := time.Date(morning.Year(), morning.Month(), morning.Day(), 0, 0, 0, 0, time.UTC)
	if _, _, err := NewOutbox(nil).Enqueue(ctx, tx, Mail{
		ToUserID: *row.toUserID, To: row.to, Params: StudentDigestParams{Day: day}, DeliverAfter: morning,
		DedupeKey: "email:digest:" + *row.toUserID + ":" + day.Format(time.DateOnly),
	}); err != nil {
		return fmt.Errorf("email: write a digest: %w", err)
	}
	if _, err := tx.Exec(ctx, `UPDATE app.email_outbox SET held_by = $2, deliver_after = $3 WHERE id = $1`,
		row.id, heldForDigest, morning); err != nil {
		return fmt.Errorf("email: hold a message for the digest: %w", err)
	}
	return nil
}

// zoneOf is the zone the recipient's days run in: the one they chose, or the
// centre's.
func (d *Dispatcher) zoneOf(row pending) *time.Location {
	if row.zone != nil && *row.zone != "" && *row.zone != "Local" {
		if zone, err := time.LoadLocation(*row.zone); err == nil {
			return zone
		}
	}
	if d.Location == nil {
		return time.UTC
	}
	return d.Location
}

// gather fills digest, a digest's params, with every row held back for its
// student that this binary sends, each prepared as if it were sent now. A row
// that is no longer true, or cannot be read, is closed at once with its own
// code. It answers the outcome that ends the digest without a send, if any:
// nothing left to say, or a held row that cannot be prepared now, which is
// tried again with the whole.
func (d *Dispatcher) gather(ctx context.Context, tx pgx.Tx, row pending, digest StudentDigestParams, org string) (StudentDigestParams, *outcome, error) {
	rows, err := db.QueryMany(ctx, tx, `
		SELECT `+pendingColumns+` FROM app.email_outbox o
		 WHERE `+heldRows+` ORDER BY o.id FOR UPDATE OF o`, []any{*row.toUserID, heldForDigest, d.Prepare.sendable()}, scanPending)
	if err != nil {
		return digest, nil, fmt.Errorf("email: read a digest: %w", err)
	}
	for _, part := range rows {
		line, over := d.line(ctx, row, part, org)
		if over != nil && errors.Is(over.kind, ErrTransient) {
			return digest, over, nil
		}
		if over != nil {
			if _, err := tx.Exec(ctx, `UPDATE app.email_outbox SET failed_at = $2, last_error_code = $3, held_by = NULL WHERE id = $1`,
				part.id, d.now(), over.code); err != nil {
				return digest, nil, fmt.Errorf("email: close a held message: %w", err)
			}
			continue
		}
		if len(digest.Lines) == DigestMost {
			digest.More++
			continue
		}
		digest.Lines = append(digest.Lines, line)
	}
	if len(digest.Lines) == 0 {
		return digest, &outcome{kind: ErrPermanent, code: SkippedCode, skipped: true}, nil
	}
	return digest, nil, nil
}

// heldRows are the rows held back for the digest of the student $1, of the
// templates $3.
const heldRows = `o.to_user_id = $1::uuid AND o.held_by = $2 AND o.sent_at IS NULL AND o.failed_at IS NULL AND o.template = ANY($3::text[])`

// line is part as one line of the digest row, or the outcome that ends it. A
// part that panics is ended for good, as one that cannot be rendered is: tried
// again with the whole, it would in the end take the lines beside it along.
func (d *Dispatcher) line(ctx context.Context, row, part pending, org string) (line DigestLine, over *outcome) {
	defer d.spare(part, func(o outcome) { line, over = DigestLine{}, &outcome{kind: ErrPermanent, code: o.code} })
	params, over := d.prepare(ctx, part)
	if over != nil {
		return DigestLine{}, over
	}
	line, err := d.Renderer.Line(d.letter(row, params, org))
	if err != nil {
		return DigestLine{}, &outcome{kind: ErrPermanent, code: "render_failed"}
	}
	return line, nil
}

// closeHeld closes, with a digest that ended with verdict, every row still held
// for it: as digested once it was sent, with the digest's own code once it was
// not, and not at all while it is to be tried again.
func (d *Dispatcher) closeHeld(ctx context.Context, tx pgx.Tx, row pending, verdict string, digest outcome) error {
	if row.template != string(StudentDigest) || row.toUserID == nil || verdict == verdictRetry {
		return nil
	}
	code := DigestedCode
	if verdict != verdictSent {
		code = digest.code
	}
	if _, err := tx.Exec(ctx, `UPDATE app.email_outbox o SET failed_at = $4, last_error_code = $5, held_by = NULL WHERE `+heldRows,
		*row.toUserID, heldForDigest, d.Prepare.sendable(), d.now(), truncate(code, 64)); err != nil {
		return fmt.Errorf("email: close a digest's messages: %w", err)
	}
	return nil
}

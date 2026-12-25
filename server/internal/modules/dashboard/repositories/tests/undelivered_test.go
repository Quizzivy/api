//go:build integration

package repositories_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"quizzivy/internal/modules/dashboard/domain"
	"quizzivy/internal/modules/dashboard/repositories"
	"quizzivy/internal/platform/db"
)

// tried is one message to the address a case is about: sent or, with a code,
// failed, days after the third of May 2031.
type tried struct {
	template string
	day      float64
	code     string
	held     string
}

type reached struct {
	name       string
	mails      []tried
	suppressed string
	since      float64 // when the suppression was made, in days after the third
	before     func(ctx context.Context, tx pgx.Tx, userID, address string) error
	noAccount  bool
	want       domain.EmailKind // empty when the address does not count
}

func exec(sql string, byAddress bool) func(context.Context, pgx.Tx, string, string) error {
	return func(ctx context.Context, tx pgx.Tx, userID, address string) error {
		arg := userID
		if byAddress {
			arg = address
		}
		_, err := tx.Exec(ctx, sql, arg)
		return err
	}
}

var mayThird = time.Date(2031, time.May, 3, 12, 0, 0, 0, time.UTC)

func afterMayThird(days float64) time.Time {
	return mayThird.Add(time.Duration(days * 24 * float64(time.Hour)))
}

var reachedCases = []reached{
	{name: "an invite given up on", mails: []tried{{template: "account_invite", day: 1, code: "http_422"}}, want: domain.EmailInvite},
	{name: "a sign-in invite given up on", mails: []tried{{template: "sign_in_invite", day: 1, code: "http_422"}}, want: domain.EmailInvite},
	{name: "a password reset not sent to a bounced address", mails: []tried{{template: "password_reset_link", day: 1, code: "SUPPRESSED"}}, suppressed: "bounced", since: -30, want: domain.EmailPasswordReset},
	{name: "an export's notice that timed out", mails: []tried{{template: "data_export_ready", day: 1, code: "timeout"}}, want: domain.EmailDataExport},
	{name: "a notification to an address that had marked one as spam", mails: []tried{{template: "result_ready", day: 1, code: "SUPPRESSED"}}, suppressed: "complained", since: -30, want: domain.EmailNotification},
	{name: "a link that expired while sending kept failing", mails: []tried{{template: "account_invite", day: 1, code: "expired"}}, want: domain.EmailInvite},
	{name: "sent, then bounced", mails: []tried{{template: "account_invite", day: 1}}, suppressed: "bounced", since: 1.1, want: domain.EmailInvite},
	{name: "sent in one batch with the message that bounced", mails: []tried{{template: "account_invite", day: 1}, {template: "result_ready", day: 1.2}}, suppressed: "bounced", since: 1.1, want: domain.EmailNotification},
	{name: "arrived, then marked as spam", mails: []tried{{template: "result_ready", day: 1}}, suppressed: "complained", since: 1.1},
	{name: "failed, then a later one arrived", mails: []tried{{template: "account_invite", day: 1, code: "http_422"}, {template: "result_ready", day: 2}}},
	{name: "arrived, then a later one failed", mails: []tried{{template: "result_ready", day: 1}, {template: "password_reset_link", day: 2, code: "http_500"}}, want: domain.EmailPasswordReset},
	{name: "failed, and the later ones were never tried", mails: []tried{
		{template: "account_invite", day: 1, code: "http_422"}, {template: "result_ready", day: 2, code: "SKIPPED"},
		{template: "result_ready", day: 3, code: "DIGESTED"}, {template: "account_invite", day: 4, code: "cancelled"}}, want: domain.EmailInvite},
	{name: "its link expired while a cap held it", mails: []tried{{template: "account_invite", day: 1, code: "expired", held: "month"}}},
	{name: "failed before the window", mails: []tried{{template: "account_invite", day: -0.1, code: "http_422"}}},
	{name: "the account is disabled by now", mails: []tried{{template: "account_invite", day: 1, code: "http_422"}},
		before: exec(`UPDATE app.users SET disabled_at = now() WHERE id = $1`, false)},
	{name: "the account has another address by now", mails: []tried{{template: "account_invite", day: 1, code: "http_422"}},
		before: exec(`UPDATE app.users SET email = 'fixed-' || email WHERE id = $1`, false)},
	{name: "a consultation request's recipient without an account", mails: []tried{{template: "lead_received", day: 1, code: "http_422"}}, noAccount: true,
		before: exec(`UPDATE app.organization_settings SET lead_recipients = ARRAY[$1::text]`, true), want: domain.EmailLead},
	{name: "an address that is nobody's by now", mails: []tried{{template: "lead_received", day: 1, code: "http_422"}}, noAccount: true},
}

// arrange writes the case's account, messages and suppression, and answers the address they are about and its account, empty when it has none.
func (c reached) arrange(t *testing.T, tx pgx.Tx) (address, userID string) {
	t.Helper()
	ctx := context.Background()
	id := person(t, tx, builtin(t, tx, "student"), "Học viên", who{})
	if err := tx.QueryRow(ctx, `SELECT email FROM app.users WHERE id = $1`, id).Scan(&address); err != nil {
		t.Fatal(err)
	}
	owner, userID := &id, id
	if c.noAccount {
		address, owner, userID = "lead-"+address, nil, ""
	}
	for _, m := range c.mails {
		if _, err := tx.Exec(ctx, `
			INSERT INTO app.email_outbox (to_user_id, to_address, template, locale, attempts, sent_at, failed_at, last_error_code, held_by)
			VALUES ($1, $2, $3, 'vi', 1, CASE WHEN $5 = '' THEN $4::timestamptz END, CASE WHEN $5 <> '' THEN $4::timestamptz END, nullif($5, ''), nullif($6, ''))`,
			owner, " "+strings.ToUpper(address), m.template, afterMayThird(m.day), m.code, m.held); err != nil {
			t.Fatal(err)
		}
	}
	if c.suppressed != "" {
		if _, err := tx.Exec(ctx, `INSERT INTO app.email_suppressions (address, reason, provider_event_id, created_at) VALUES ($1, $2, $3, $4)`,
			address, c.suppressed, nonce(t), afterMayThird(c.since)); err != nil {
			t.Fatal(err)
		}
	}
	if c.before != nil {
		if err := c.before(ctx, tx, id, address); err != nil {
			t.Fatal(err)
		}
	}
	return address, userID
}

func TestAnAddressCountsWhileItsNewestMessageDidNotArrive(t *testing.T) {
	pool := newPool(t)
	for _, c := range reachedCases {
		t.Run(c.name, func(t *testing.T) {
			tx := isolated(t, pool)
			address, userID := c.arrange(t, tx)
			want := domain.Undelivered{}
			if c.want != "" {
				want = domain.Undelivered{Addresses: 1, Address: address, UserID: userID, Kind: c.want}
			}
			got, err := repositories.NewPostgres(db.NewContext(tx)).Undelivered(context.Background(), mayThird, true)
			if err != nil {
				t.Fatal(err)
			}
			if got != want {
				t.Errorf("undelivered = %+v, want %+v", got, want)
			}
		})
	}
}

func TestAddressesAreCountedOnceAndTheNewestIsNamed(t *testing.T) {
	tx := isolated(t, newPool(t))
	reached{mails: []tried{{template: "account_invite", day: 1, code: "http_422"}, {template: "result_ready", day: 2, code: "http_422"}}}.arrange(t, tx)
	newest, owner := reached{mails: []tried{{template: "password_reset_link", day: 3, code: "http_422"}}}.arrange(t, tx)
	reached{mails: []tried{{template: "account_invite", day: 1.5, code: "http_422"}}}.arrange(t, tx)
	got, err := repositories.NewPostgres(db.NewContext(tx)).Undelivered(context.Background(), mayThird, true)
	if err != nil {
		t.Fatal(err)
	}
	if want := (domain.Undelivered{Addresses: 3, Address: newest, UserID: owner, Kind: domain.EmailPasswordReset}); got != want {
		t.Errorf("undelivered = %+v, want %+v", got, want)
	}
}

func TestARecipientWithoutAnAccountIsCountedOnlyWhenAskedFor(t *testing.T) {
	tx := isolated(t, newPool(t))
	reached{mails: []tried{{template: "lead_received", day: 1, code: "http_422"}}, noAccount: true,
		before: exec(`UPDATE app.organization_settings SET lead_recipients = ARRAY[$1::text]`, true)}.arrange(t, tx)
	got, err := repositories.NewPostgres(db.NewContext(tx)).Undelivered(context.Background(), mayThird, false)
	if err != nil {
		t.Fatal(err)
	}
	if got != (domain.Undelivered{}) {
		t.Errorf("undelivered = %+v, want nothing", got)
	}
}

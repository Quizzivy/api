package http_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"quizzivy/gen/openapi"
	aiquery "quizzivy/internal/modules/ai/application/query"
	aidomain "quizzivy/internal/modules/ai/domain"
	auditquery "quizzivy/internal/modules/audit/application/query"
	auditdomain "quizzivy/internal/modules/audit/domain"
	"quizzivy/internal/modules/dashboard/application"
	"quizzivy/internal/modules/dashboard/domain"
	dashboardhttp "quizzivy/internal/modules/dashboard/http"
	organizationmodel "quizzivy/internal/modules/organization/application/model"
	organizationquery "quizzivy/internal/modules/organization/application/query"
	"quizzivy/internal/platform/httpx"
	"quizzivy/internal/shared/access"
	"quizzivy/internal/shared/cqrs"
	"quizzivy/internal/shared/limits"
)

type centre struct{ recordingHome }

func (centre) Accounts(context.Context, time.Time) (domain.Accounts, error) {
	return domain.Accounts{Total: 10, Enabled: 9, Students: 7, Teachers: 2, TeachersDisabled: 1, MustChangePassword: 2}, nil
}
func (centre) MustChangePassword(context.Context) (int, error)                  { return 2, nil }
func (centre) NewLeads(context.Context) (int, error)                            { return 4, nil }
func (centre) ActiveBetween(context.Context, time.Time, time.Time) (int, error) { return 5, nil }
func (centre) ActiveByDay(context.Context, time.Time, time.Time) ([]domain.ActiveDay, error) {
	return nil, nil
}
func (centre) ClassCounts(context.Context) (domain.ClassCounts, error) {
	return domain.ClassCounts{Active: 4}, nil
}
func (centre) DisabledTeacherClasses(context.Context) (domain.DisabledTeacherClasses, error) {
	return domain.DisabledTeacherClasses{}, nil
}
func (centre) Undelivered(context.Context, time.Time, bool) (domain.Undelivered, error) {
	return domain.Undelivered{Addresses: 1, Address: "an@example.test", UserID: "0198c0de-0000-7000-8000-000000000001", Kind: domain.EmailPasswordReset}, nil
}
func (centre) Held(context.Context, domain.EmailWindow) (domain.Held, error) {
	return domain.Held{Seats: 9, Attempts: 9}, nil
}
func (centre) Limits(context.Context) (limits.Stored, error) { return nil, nil }

func adminApp() *application.Application {
	branding := cqrs.HandlerFunc[organizationquery.Branding, organizationmodel.Branding](func(context.Context, organizationquery.Branding) (organizationmodel.Branding, error) {
		return organizationmodel.Branding{Name: "Trung tâm Ánh Dương"}, nil
	})
	recent := cqrs.HandlerFunc[auditquery.Recent, []auditdomain.Entry](func(context.Context, auditquery.Recent) ([]auditdomain.Entry, error) {
		return nil, nil
	})
	credits := cqrs.HandlerFunc[aiquery.AdminCredits, aidomain.AdminCredits](func(context.Context, aiquery.AdminCredits) (aidomain.AdminCredits, error) {
		return aidomain.AdminCredits{Pool: aidomain.Pool{Plan: 100, Used: 40}}, nil
	})
	return application.New(centre{}).WithAdmin(branding, recent, nil, nil).WithCredits(credits)
}

func holder(keys ...access.Key) access.Principal {
	return access.Principal{UserID: uuid.NewString(), Permissions: access.NewSet(keys...)}
}

func asJSON(t *testing.T, v any) map[string]json.RawMessage {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	var out map[string]json.RawMessage
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func present(m map[string]json.RawMessage, key string) bool {
	v, ok := m[key]
	return ok && string(v) != "null"
}

func TestTheOverviewIsFilledFromTheKeysTheCallerHolds(t *testing.T) {
	cases := []struct {
		name string
		who  access.Principal
		want map[string]bool
	}{
		{"a custom role holding only the audit key", holder(access.SystemAuditRead),
			map[string]bool{"people": false, "classes": false, "dailyActive": false, "recentChanges": true, "storage": false}},
		{"a manager of people", holder(access.PeopleUsersManage),
			map[string]bool{"people": true, "classes": false, "dailyActive": true, "recentChanges": false, "storage": false}},
		{"the owner of the settings", holder(access.SystemSettingsWrite),
			map[string]bool{"people": false, "classes": false, "dailyActive": false, "recentChanges": false, "storage": true}},
		{"an Admin", holder(access.All()...),
			map[string]bool{"people": true, "classes": true, "dailyActive": true, "recentChanges": true, "storage": true}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			ctx := gatedBy(t, c.who, "GET /admin/overview", access.WorkspaceAdmin)
			res, err := dashboardhttp.NewDashboard(adminApp()).GetAdminOverview(ctx, openapi.GetAdminOverviewRequestObject{})
			if err != nil {
				t.Fatal(err)
			}
			body := asJSON(t, res)
			for key, want := range c.want {
				if got := present(body, key); got != want {
					t.Errorf("%s present = %v, want %v (%s)", key, got, want, body[key])
				}
			}
			if _, ok := body["recentChanges"]; !ok {
				t.Error("a withheld section must be the key with a null, not a missing key")
			}
			if string(body["attention"]) == "null" {
				t.Error("attention must be a list, empty when nothing needs doing")
			}
			if string(body["organizationName"]) != `"Trung tâm Ánh Dương"` {
				t.Errorf("organizationName = %s", body["organizationName"])
			}
		})
	}
}

func TestTheOverviewNamesTheAddressMailDoesNotReach(t *testing.T) {
	ctx := gatedBy(t, holder(access.PeopleUsersManage), "GET /admin/overview", access.WorkspaceAdmin)
	res, err := dashboardhttp.NewDashboard(adminApp()).GetAdminOverview(ctx, openapi.GetAdminOverviewRequestObject{})
	if err != nil {
		t.Fatal(err)
	}
	want := `{"count":1,"detail":{"emailAddress":"an@example.test","emailKind":"password_reset","userId":"0198c0de-0000-7000-8000-000000000001"},"kind":"email_undelivered"}`
	if attention := string(asJSON(t, res)["attention"]); !strings.Contains(attention, want) {
		t.Errorf("attention = %s, want the row %s", attention, want)
	}
}

func TestTheSummaryIsNullWithoutThePeopleKey(t *testing.T) {
	for name, c := range map[string]struct {
		who  access.Principal
		want string
	}{
		"a manager of people": {holder(access.PeopleUsersManage), "2"},
		"an auditor":          {holder(access.SystemAuditRead), "null"},
	} {
		t.Run(name, func(t *testing.T) {
			ctx := gatedBy(t, c.who, "GET /admin/summary", access.WorkspaceAdmin)
			res, err := dashboardhttp.NewDashboard(adminApp()).GetAdminSummary(ctx, openapi.GetAdminSummaryRequestObject{})
			if err != nil {
				t.Fatal(err)
			}
			if got := string(asJSON(t, res)["mustChangePassword"]); got != c.want {
				t.Errorf("mustChangePassword = %s, want %s", got, c.want)
			}
		})
	}
}

func TestUsageWithNothingStatedIsNullsAndZeroesNeverMissingKeys(t *testing.T) {
	ctx := gatedBy(t, holder(access.SystemSettingsWrite), "GET /admin/usage", access.WorkspaceAdmin)
	res, err := dashboardhttp.NewDashboard(adminApp()).GetUsage(ctx, openapi.GetUsageRequestObject{})
	if err != nil {
		t.Fatal(err)
	}
	body := asJSON(t, res)
	if _, ok := body["plan"]; ok {
		t.Errorf("plan = %s, want no plan key: the limits replaced it", body["plan"])
	}
	if string(body["aiCredits"]) != "null" {
		t.Errorf("aiCredits = %s, want null: the key is not held", body["aiCredits"])
	}
	for _, key := range []string{"storage", "media", "imports", "email", "database", "warnAtPercent"} {
		if _, ok := body[key]; !ok {
			t.Errorf("usage has no %q", key)
		}
	}
	if got := string(body["database"]); got != `{"bytes":0,"limit":10737418240}` {
		t.Errorf("database = %s, want the server disk's warning line", got)
	}
	var seats map[string]json.RawMessage
	if err := json.Unmarshal(body["seats"], &seats); err != nil {
		t.Fatal(err)
	}
	if string(seats["used"]) != "9" || string(seats["limit"]) != "null" {
		t.Errorf("seats = %s, want 9 used and a null limit", body["seats"])
	}
	if string(body["attemptsKept"]) != `{"count":9}` {
		t.Errorf("attemptsKept = %s", body["attemptsKept"])
	}
}

func TestUsageQuotesTheAICreditsToWhoHoldsTheKey(t *testing.T) {
	ctx := gatedBy(t, holder(access.SystemSettingsWrite, access.AICreditsManage), "GET /admin/usage", access.WorkspaceAdmin)
	res, err := dashboardhttp.NewDashboard(adminApp()).GetUsage(ctx, openapi.GetUsageRequestObject{})
	if err != nil {
		t.Fatal(err)
	}
	if got := string(asJSON(t, res)["aiCredits"]); got != `{"pool":100,"used":40}` {
		t.Errorf("aiCredits = %s", got)
	}
}

func TestAnAppWithoutTheAdminPortsAnswersNotImplemented(t *testing.T) {
	ctx := gatedBy(t, holder(access.All()...), "GET /admin/overview", access.WorkspaceAdmin)
	_, err := dashboardhttp.NewDashboard(application.New(centre{})).GetAdminOverview(ctx, openapi.GetAdminOverviewRequestObject{})
	if !errors.Is(err, httpx.ErrNotImplemented) {
		t.Errorf("error = %v, want httpx.ErrNotImplemented", err)
	}
}

// TestTheSummaryCarriesNewLeadsOnlyWithTheLeadsKey fails when the transport
// stops reading system.leads from the caller's keys, drops newLeads from the
// answer (the contract requires the key, null when withheld), or answers the
// count to a caller who holds another Admin key. The people-key test covers
// mustChangePassword.
func TestTheSummaryCarriesNewLeadsOnlyWithTheLeadsKey(t *testing.T) {
	for name, c := range map[string]struct {
		who                   access.Principal
		newLeads, mustChanges string
	}{
		"an auditor who also holds system.leads": {holder(access.SystemAuditRead, access.SystemLeads), "4", "null"},
		"a manager of people":                    {holder(access.PeopleUsersManage), "null", "2"},
		"the keys of the Admin":                  {holder(access.All()...), "4", "2"},
		"an auditor":                             {holder(access.SystemAuditRead), "null", "null"},
	} {
		t.Run(name, func(t *testing.T) {
			ctx := gatedBy(t, c.who, "GET /admin/summary", access.WorkspaceAdmin)
			res, err := dashboardhttp.NewDashboard(adminApp()).GetAdminSummary(ctx, openapi.GetAdminSummaryRequestObject{})
			if err != nil {
				t.Fatal(err)
			}
			body := asJSON(t, res)
			if got, ok := body["newLeads"]; !ok || string(got) != c.newLeads {
				t.Errorf("newLeads = %s (present %v), want %s", got, ok, c.newLeads)
			}
			if got := string(body["mustChangePassword"]); got != c.mustChanges {
				t.Errorf("mustChangePassword = %s, want %s", got, c.mustChanges)
			}
		})
	}
}

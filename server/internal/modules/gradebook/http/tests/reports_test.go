package http_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"quizzivy/gen/openapi"
	"quizzivy/internal/modules/gradebook/application"
	"quizzivy/internal/modules/gradebook/application/query"
	"quizzivy/internal/modules/gradebook/domain"
	gradebookhttp "quizzivy/internal/modules/gradebook/http"
	"quizzivy/internal/platform/httpx"
	"quizzivy/internal/shared/access"
	"quizzivy/internal/shared/cqrs"
)

func serveReports(t *testing.T, report domain.Report, err error, params openapi.GetReportsParams) (*httptest.ResponseRecorder, query.Reports) {
	t.Helper()
	var asked query.Reports
	app := &application.Application{Queries: application.Queries{
		Reports: cqrs.HandlerFunc[query.Reports, domain.Report](func(_ context.Context, q query.Reports) (domain.Report, error) {
			asked = q
			return report, err
		}),
	}}
	transport := gradebookhttp.NewGradebook(app)
	handler := httpx.WithRequestMeta(func(*http.Request) string { return "203.0.113.9" })(httpx.RequireAuth(nil, func(string) (httpx.Principal, error) {
		return httpx.Principal{UserID: caller, Access: access.Principal{UserID: caller, BuiltinKey: access.BuiltinTeacher}}, nil
	})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		out, err := transport.GetReports(r.Context(), openapi.GetReportsRequestObject{Params: params})
		if err != nil {
			t.Fatal(err)
		}
		if err := out.VisitGetReportsResponse(w); err != nil {
			t.Fatal(err)
		}
	})))
	request := httptest.NewRequest(http.MethodGet, "/teacher/reports", nil)
	request.Header.Set("Authorization", "Bearer fixture")
	request.Header.Set("Accept-Language", "en")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	return response, asked
}

func TestTheReportIsSentInTheContractsShape(t *testing.T) {
	d := func(s string) time.Time { v, _ := time.Parse(time.DateOnly, s); return v }
	avg, delta, rate := 73.3, -20.0, 66.7
	moved := 1
	report := domain.Report{
		Range:          domain.Period{From: d("2091-08-27"), To: d("2091-09-20")},
		Previous:       &domain.Period{From: d("2091-07-30"), To: d("2091-08-26")},
		AverageScore:   domain.Rate{Value: &avg, Delta: &delta},
		CompletionRate: domain.Rate{},
		Active:         2, Total: 4, ActiveDelta: &moved,
		Attendance: &domain.Attendance{Rate: rate, Sessions: 1},
		Weekly:     []domain.Week{{Monday: d("2091-08-27"), Average: &avg}, {Monday: d("2091-09-17")}},
		Skills:     []domain.ReportSkill{{Skill: "reading", Percent: 27.8, Answers: 2}},
		WatchList:  []domain.Watch{{StudentID: student, FullName: "Hà", Class: domain.Class{ID: classID, Name: "Lớp R"}, Reason: domain.WatchNeverSignedIn}},
	}
	response, asked := serveReports(t, report, nil, openapi.GetReportsParams{})
	if response.Code != http.StatusOK || asked.Range != domain.Range8w || asked.ViewerID != caller {
		t.Fatalf("status %d asking %+v: %s", response.Code, asked, response.Body.String())
	}
	var body map[string]any
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	spec, err := openapi.GetSpec()
	if err != nil {
		t.Fatal(err)
	}
	schema := spec.Paths.Find("/teacher/reports").Get.Responses.Status(http.StatusOK).Value.Content.Get("application/json").Schema.Value
	if err := schema.VisitJSON(body); err != nil {
		t.Errorf("the contract refuses the answer: %v\n%s", err, response.Body.String())
	}
	weekly := body["weekly"].([]any)
	if w := weekly[0].(map[string]any); w["isoWeek"] != "2091-W35" || w["from"] != "2091-08-27" {
		t.Errorf("first week %v, want 2091-W35 from 2091-08-27", w)
	}
}

func TestATermlessTermRangeAnswersNoCurrentTerm(t *testing.T) {
	term := openapi.GetReportsParamsRangeTerm
	response, asked := serveReports(t, domain.Report{}, domain.ErrNoCurrentTerm, openapi.GetReportsParams{Range: &term})
	if response.Code != http.StatusUnprocessableEntity || asked.Range != domain.RangeTerm {
		t.Fatalf("status %d: %s", response.Code, response.Body.String())
	}
	var body openapi.ErrorResponse
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil || body.Error.Code != openapi.NOCURRENTTERM {
		t.Errorf("body %s, want NO_CURRENT_TERM", response.Body.String())
	}
}

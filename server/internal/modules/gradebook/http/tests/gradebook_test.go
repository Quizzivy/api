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

const (
	caller  = "01935000-0000-7000-8000-0000000000c3"
	classID = "01935000-0000-7000-8000-0000000000c1"
	termID  = "01935000-0000-7000-8000-0000000000e1"
	first   = "01935000-0000-7000-8000-00000000a001"
	second  = "01935000-0000-7000-8000-00000000a002"
	student = "01935000-0000-7000-8000-0000000005a1"
	paper   = "01935000-0000-7000-8000-00000000b001"
	waiting = "01935000-0000-7000-8000-00000000b002"
)

func serve(t *testing.T, app *application.Application) *httptest.ResponseRecorder {
	t.Helper()
	transport := gradebookhttp.NewGradebook(app)
	handler := httpx.RequireAuth(nil, func(string) (httpx.Principal, error) {
		return httpx.Principal{UserID: caller, Access: access.Principal{UserID: caller, BuiltinKey: access.BuiltinTeacher}}, nil
	})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		out, err := transport.GetGradebook(r.Context(), openapi.GetGradebookRequestObject{})
		if err != nil {
			t.Fatal(err)
		}
		if err := out.VisitGetGradebookResponse(w); err != nil {
			t.Fatal(err)
		}
	}))
	request := httptest.NewRequest(http.MethodGet, "/teacher/gradebook", nil)
	request.Header.Set("Authorization", "Bearer fixture")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	return response
}

func answering(book domain.Gradebook) *application.Application {
	return &application.Application{Queries: application.Queries{
		Gradebook: cqrs.HandlerFunc[query.Gradebook, domain.Gradebook](func(context.Context, query.Gradebook) (domain.Gradebook, error) {
			return book, nil
		}),
	}}
}

func TestTheGradebookIsSentInTheContractsShape(t *testing.T) {
	spec, err := openapi.GetSpec()
	if err != nil {
		t.Fatal(err)
	}
	schema := spec.Paths.Find("/teacher/gradebook").Get.Responses.Status(http.StatusOK).Value.Content.Get("application/json").Schema.Value
	closes := time.Date(2091, 2, 10, 10, 0, 0, 0, time.UTC)
	at := closes.Add(-time.Hour)
	ratio := 0.9
	class := domain.Class{ID: classID, Name: "Lớp A"}
	term := domain.Term{ID: termID, Name: "HK1", StartsOn: time.Date(2091, 1, 1, 0, 0, 0, 0, time.UTC), EndsOn: time.Date(2091, 5, 31, 0, 0, 0, 0, time.UTC)}
	full := domain.Gradebook{
		Classes: []domain.Class{class}, Class: &class, Term: &term, Terms: []domain.Term{term},
		Columns: []domain.Column{
			{AssignmentID: first, Title: "Unit 1", Category: domain.CategoryTest, Weight: 30, ClosesAt: closes},
			{AssignmentID: second, Title: "Bài tập", Category: domain.CategoryHomework, Weight: 10, ClosesAt: closes.Add(time.Hour)},
		},
		Rows: []domain.Row{{StudentID: student, FullName: "An", Cells: []domain.Cell{
			{AssignmentID: first, State: domain.Graded, AttemptID: paper, SubmittedAt: &at, Score: 9, Max: 10, Ratio: &ratio, AwaitingGrading: true},
			{AssignmentID: second, State: domain.Pending, AttemptID: waiting, SubmittedAt: &at},
		}}},
		Page: 1, Limit: 25, Total: 1,
	}
	for name, book := range map[string]domain.Gradebook{
		"full":       full,
		"no class":   {Classes: []domain.Class{}, Terms: []domain.Term{}, Page: 1, Limit: 25},
		"every term": {Classes: []domain.Class{class}, Class: &class, Terms: []domain.Term{}, Page: 1, Limit: 25},
	} {
		response := serve(t, answering(book))
		if response.Code != http.StatusOK {
			t.Fatalf("%s: status %d: %s", name, response.Code, response.Body.String())
		}
		var body map[string]any
		if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		if err := schema.VisitJSON(body); err != nil {
			t.Errorf("%s: the contract refuses the answer: %v\n%s", name, err, response.Body.String())
		}
	}
	var body struct {
		CategoryShares struct{ Test, Homework float64 }
		Items          []struct {
			Final *float64
			Cells []struct {
				State   string
				Percent *float64
				Score   *float64
			}
		}
	}
	if err := json.Unmarshal(serve(t, answering(full)).Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	row := body.Items[0]
	if body.CategoryShares.Test != 75 || row.Final == nil || *row.Final != 90 {
		t.Errorf("shares %+v and final %v, want 75 and 90", body.CategoryShares, row.Final)
	}
	if c := row.Cells[0]; c.Percent == nil || *c.Percent != 90 || c.Score == nil || *c.Score != 9 {
		t.Errorf("the graded cell %+v, want 90%% from 9", c)
	}
	if c := row.Cells[1]; c.State != "pending" || c.Percent != nil || c.Score != nil {
		t.Errorf("the pending cell %+v, want no number", c)
	}
}

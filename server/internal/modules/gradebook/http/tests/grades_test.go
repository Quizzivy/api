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

func TestAWithheldScoreIsAbsentFromTheStudentsJSON(t *testing.T) {
	at := time.Date(2091, 2, 9, 10, 0, 0, 0, time.UTC)
	percent, band := 90.0, 6.5
	grades := domain.StudentGrades{
		Classes: []domain.Class{{ID: classID, Name: "Lớp A"}},
		Average: &percent,
		Skills:  []domain.StudentSkill{{Skill: "reading", Percent: 100}},
		Items: []domain.StudentGradeItem{
			{AssignmentID: first, AttemptID: paper, Title: "Unit 1", Class: &domain.Class{ID: classID, Name: "Lớp A"}, SubmittedAt: at,
				Display: domain.DisplayScore, Score: 9, Max: 10, Percent: &percent, Band: &band},
			{AssignmentID: second, AttemptID: waiting, Title: "Bài tập", SubmittedAt: at, Display: domain.DisplaySubmitted, Score: 7, Max: 10, Percent: &percent, Band: &band},
		},
	}
	var asked query.StudentGrades
	app := &application.Application{Queries: application.Queries{
		StudentGrades: cqrs.HandlerFunc[query.StudentGrades, domain.StudentGrades](func(_ context.Context, q query.StudentGrades) (domain.StudentGrades, error) {
			asked = q
			return grades, nil
		}),
	}}
	transport := gradebookhttp.NewGradebook(app)
	handler := httpx.RequireAuth(nil, func(string) (httpx.Principal, error) {
		return httpx.Principal{UserID: student, Access: access.Principal{UserID: student, BuiltinKey: access.BuiltinStudent}}, nil
	})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		out, err := transport.GetStudentGrades(r.Context(), openapi.GetStudentGradesRequestObject{})
		if err != nil {
			t.Fatal(err)
		}
		if err := out.VisitGetStudentGradesResponse(w); err != nil {
			t.Fatal(err)
		}
	}))
	request := httptest.NewRequest(http.MethodGet, "/app/grades", nil)
	request.Header.Set("Authorization", "Bearer fixture")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK || asked.StudentID != student {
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
	schema := spec.Paths.Find("/app/grades").Get.Responses.Status(http.StatusOK).Value.Content.Get("application/json").Schema.Value
	if err := schema.VisitJSON(body); err != nil {
		t.Errorf("the contract refuses the answer: %v\n%s", err, response.Body.String())
	}
	items := body["items"].([]any)
	shown, withheld := items[0].(map[string]any), items[1].(map[string]any)
	for _, key := range []string{"score", "max", "percent", "band"} {
		if _, ok := shown[key]; !ok {
			t.Errorf("the shown item lacks %s", key)
		}
		if _, ok := withheld[key]; ok {
			t.Errorf("the withheld item carries %s: %v", key, withheld)
		}
	}
	if withheld["class"] != nil {
		t.Errorf("an item given by name carries class %v, want null", withheld["class"])
	}
}

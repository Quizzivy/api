package http_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"quizzivy/gen/openapi"
	"quizzivy/internal/modules/media/application"
	"quizzivy/internal/modules/media/application/command"
	"quizzivy/internal/modules/media/domain"
	mediahttp "quizzivy/internal/modules/media/http"
	"quizzivy/internal/platform/httpx"
	"quizzivy/internal/shared/cqrs"
	"testing"

	"github.com/google/uuid"
)

func TestDeleteMediaReportsBothPublishedAndGroupReferences(t *testing.T) {
	asset, group, testID := uuid.New(), uuid.New(), uuid.New()
	testRef := testID.String()
	app := &application.Application{Commands: application.Commands{Delete: cqrs.HandlerFunc[command.Delete, domain.Retired](func(_ context.Context, in command.Delete) (domain.Retired, error) {
		if in.Input.ID != asset.String() || in.Input.ActorID == "" {
			t.Fatal("delete lost request identity")
		}
		return domain.Retired{}, &domain.ReferencedError{
			Tests:   []domain.TestRef{{ID: testRef, Title: "Published", Version: 2}},
			Groups:  []domain.GroupRef{{ID: group.String(), Title: "Shared context", TestID: &testRef}},
			Words:   []domain.WordRef{{ID: testRef, Term: "cat", ListID: group.String(), ListName: "Animals"}},
			Lessons: []domain.LessonRef{{ID: testRef, Title: "Nghe", CourseID: group.String(), CourseTitle: "Starters"}},
		}
	})}}
	transport := mediahttp.NewMedia(app)
	handler := httpx.RequireAuth(nil, func(string) (httpx.Principal, error) {
		return httpx.Principal{UserID: uuid.NewString()}, nil
	})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		response, err := transport.DeleteMedia(r.Context(), openapi.DeleteMediaRequestObject{Id: asset})
		if err != nil {
			t.Fatal(err)
		}
		if err := response.VisitDeleteMediaResponse(w); err != nil {
			t.Fatal(err)
		}
	}))
	request := httptest.NewRequest(http.MethodDelete, "/teacher/media/"+asset.String(), nil)
	request.Header.Set("Authorization", "Bearer fixture")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusConflict {
		t.Fatalf("status: %d", response.Code)
	}
	var body struct {
		Error struct {
			Code    string `json:"code"`
			Details struct {
				Tests   []openapi.ReferencingTest   `json:"tests"`
				Groups  []openapi.ReferencingGroup  `json:"groups"`
				Words   []openapi.ReferencingWord   `json:"words"`
				Lessons []openapi.ReferencingLesson `json:"lessons"`
			} `json:"details"`
		} `json:"error"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Error.Code != "MEDIA_REFERENCED" || len(body.Error.Details.Tests) != 1 || len(body.Error.Details.Groups) != 1 {
		t.Fatalf("missing protected references: %s", response.Body.String())
	}
	if words, lessons := body.Error.Details.Words, body.Error.Details.Lessons; len(words) != 1 || len(lessons) != 1 ||
		words[0] != (openapi.ReferencingWord{Id: testID, Term: "cat", ListId: group, ListName: "Animals"}) ||
		lessons[0] != (openapi.ReferencingLesson{Id: testID, Title: "Nghe", CourseId: group, CourseTitle: "Starters"}) {
		t.Fatalf("wrong word or lesson: %s", response.Body.String())
	}
	ref := body.Error.Details.Groups[0]
	if ref.Id != group || ref.TestId == nil || *ref.TestId != testID {
		t.Fatalf("wrong group reference: %+v", ref)
	}
}

// TestDeleteMediaCountsAnotherOwnersUseAndNamesNothing: a file another
// teacher's content uses answers 409 MEDIA_IN_USE_ELSEWHERE with how many,
// and nothing of theirs (T-R7.7).
func TestDeleteMediaCountsAnotherOwnersUseAndNamesNothing(t *testing.T) {
	asset := uuid.New()
	app := &application.Application{Commands: application.Commands{Delete: cqrs.HandlerFunc[command.Delete, domain.Retired](func(context.Context, command.Delete) (domain.Retired, error) {
		return domain.Retired{}, &domain.InUseElsewhereError{Count: 3}
	})}}
	transport := mediahttp.NewMedia(app)
	handler := httpx.RequireAuth(nil, func(string) (httpx.Principal, error) {
		return httpx.Principal{UserID: uuid.NewString()}, nil
	})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		response, err := transport.DeleteMedia(r.Context(), openapi.DeleteMediaRequestObject{Id: asset})
		if err != nil {
			t.Fatal(err)
		}
		if err := response.VisitDeleteMediaResponse(w); err != nil {
			t.Fatal(err)
		}
	}))
	request := httptest.NewRequest(http.MethodDelete, "/teacher/media/"+asset.String(), nil)
	request.Header.Set("Authorization", "Bearer fixture")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusConflict {
		t.Fatalf("status: %d", response.Code)
	}
	var body struct {
		Error struct {
			Code    string         `json:"code"`
			Details map[string]any `json:"details"`
		} `json:"error"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Error.Code != "MEDIA_IN_USE_ELSEWHERE" || len(body.Error.Details) != 1 || body.Error.Details["count"] != float64(3) {
		t.Fatalf("want MEDIA_IN_USE_ELSEWHERE with details {count: 3} and nothing else: %s", response.Body.String())
	}
}

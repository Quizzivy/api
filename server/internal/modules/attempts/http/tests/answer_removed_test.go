package http_test

import (
	"encoding/json"
	"net/http"
	"slices"
	"testing"

	"quizzivy/gen/openapi"
	"quizzivy/internal/modules/attempts/domain"
)

func TestGradingAnAnswerThatCannotTakeTheMarkNamesTheQuestions(t *testing.T) {
	ids := []string{"01935000-0000-7000-8000-000000000001", "01935000-0000-7000-8000-000000000002"}
	for _, tc := range []struct {
		refused error
		accept  string
		code    openapi.ErrorCode
		message string
	}{
		{&domain.AnswerRemovedError{QuestionIDs: ids}, "", openapi.ANSWERREMOVED, "Câu trả lời đã được xoá theo chính sách lưu trữ của trung tâm, nên không thể chấm."},
		{&domain.AnswerRemovedError{QuestionIDs: ids}, "en", openapi.ANSWERREMOVED, "This answer was removed under the centre's retention policy, so it cannot be graded."},
		{&domain.AnswerChangedError{QuestionIDs: ids}, "", openapi.STALEWRITE, "Câu trả lời này vừa được thay bằng câu trả lời đến muộn, nên điểm chưa được lưu. Hãy đọc lại rồi chấm."},
		{&domain.AnswerChangedError{QuestionIDs: ids}, "en", openapi.STALEWRITE, "A late answer has just taken the place of this one, so the score was not saved. Read it again, then grade it."},
	} {
		response := teacherRefusedIn(t, tc.accept, grading(tc.refused))
		var body struct {
			Error struct {
				Code    openapi.ErrorCode `json:"code"`
				Message string            `json:"message"`
				Details struct {
					QuestionIDs []string `json:"questionIds"`
				} `json:"details"`
			} `json:"error"`
		}
		if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
			t.Fatalf("%v in %s", err, response.Body.String())
		}
		if response.Code != http.StatusConflict || body.Error.Code != tc.code || body.Error.Message != tc.message {
			t.Errorf("Accept-Language %q answered %d %s %q", tc.accept, response.Code, body.Error.Code, body.Error.Message)
		}
		if !slices.Equal(body.Error.Details.QuestionIDs, ids) {
			t.Errorf("details name %v, want %v", body.Error.Details.QuestionIDs, ids)
		}
	}
}

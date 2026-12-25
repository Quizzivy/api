package http

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"quizzivy/gen/openapi"
	"quizzivy/internal/modules/attempts/application/command"
	"quizzivy/internal/modules/attempts/domain"
	"quizzivy/internal/platform/httpapi"
	"quizzivy/internal/platform/httpx"
	"time"
)

// SendLateAnswers takes the answers a tab still held when its paper's time ran
// out. They count for nothing until a teacher accepts them.
func (h Attempts) SendLateAnswers(ctx context.Context, request openapi.SendLateAnswersRequestObject) (openapi.SendLateAnswersResponseObject, error) {
	if h.app == nil || request.Body == nil {
		return nil, httpx.ErrNotImplemented
	}
	principal, ok := httpx.PrincipalFromContext(ctx)
	if !ok {
		return nil, httpx.ErrNotImplemented
	}
	in := domain.LateInput{AttemptID: request.Id.String(), StudentID: principal.UserID, SessionID: request.Body.SessionId.String()}
	for questionID, given := range request.Body.Answers {
		payload, err := json.Marshal(given.Answer)
		if err != nil {
			return nil, fmt.Errorf("encode late answer for %s: %w", questionID, err)
		}
		in.Answers = append(in.Answers, domain.LateSubmission{
			Answer: domain.Answer{QuestionID: questionID, Payload: payload}, TypedAt: given.TypedAt,
		})
	}

	taken, err := h.app.Commands.SendLate.Handle(ctx, command.SendLate{Input: in})
	var open *domain.DeadlineNotReachedError
	var refused *domain.LateRefusedError
	switch {
	case errors.Is(err, domain.ErrForbidden):
		return openapi.SendLateAnswers403JSONResponse{ForbiddenJSONResponse: openapi.ForbiddenJSONResponse(
			httpapi.Error(ctx, openapi.FORBIDDEN, httpx.Text(ctx,
				"Bạn không có quyền ghi vào bài làm này.", "You do not have permission to save to this attempt.")))}, nil
	case errors.As(err, &open):
		return openapi.SendLateAnswers409JSONResponse(httpapi.ErrorWithDetails(ctx, openapi.DEADLINENOTREACHED,
			httpx.Text(ctx, "Chưa hết giờ: thời gian làm bài đã được gia hạn.", "Time is not up yet: the attempt has been extended."),
			deadlineToWaitFor(open))), nil
	case errors.Is(err, domain.ErrSessionSuperseded):
		return openapi.SendLateAnswers409JSONResponse(httpapi.Error(ctx, openapi.SESSIONSUPERSEDED,
			httpx.Text(ctx, "Bài làm này đã được mở ở nơi khác.", "This attempt was opened somewhere else."))), nil
	case errors.As(err, &refused):
		return openapi.SendLateAnswers409JSONResponse(httpapi.ErrorWithDetails(ctx, openapi.ATTEMPTCLOSED,
			httpx.Text(ctx, "Bài làm này đã được nộp trước khi hết giờ.", "This attempt was submitted before its time ran out."),
			questionIDsDetail(refused.QuestionIDs))), nil
	case errors.Is(err, domain.ErrAttemptVoided):
		return openapi.SendLateAnswers409JSONResponse(attemptVoided(ctx)), nil
	case err != nil:
		return nil, err
	}

	if len(taken.Dropped) > 0 {
		h.log().WarnContext(ctx, "late answers not on the paper",
			"attempt_id", in.AttemptID,
			"session_id", in.SessionID,
			"student_id", principal.UserID,
			"dropped_question_ids", taken.Dropped,
			"submitted", len(in.Answers))
	}
	return openapi.SendLateAnswers200JSONResponse{
		ReceivedAt: taken.ReceivedAt, Late: questionUUIDs(taken.Late), NotKept: questionUUIDs(taken.NotKept),
	}, nil
}

// deadlineToWaitFor is the details of a DEADLINE_NOT_REACHED refusal: the
// deadline, and the server's clock to measure it on.
func deadlineToWaitFor(e *domain.DeadlineNotReachedError) map[string]interface{} {
	return map[string]interface{}{
		"deadlineAt": e.DeadlineAt.UTC().Format(time.RFC3339Nano),
		"serverTime": e.ServerTime.UTC().Format(time.RFC3339Nano),
	}
}

func questionUUIDs(ids []string) []openapi.Uuid {
	out := make([]openapi.Uuid, len(ids))
	for i, id := range ids {
		out[i] = httpapi.ParseUUID(id)
	}
	return out
}

// AcceptLateAnswers lets the late answers a teacher has read count.
func (h Attempts) AcceptLateAnswers(ctx context.Context, request openapi.AcceptLateAnswersRequestObject) (openapi.AcceptLateAnswersResponseObject, error) {
	if h.app == nil || request.Body == nil {
		return nil, httpx.ErrNotImplemented
	}
	req, ok := attemptRequest(ctx)
	if !ok {
		return nil, httpx.ErrNotImplemented
	}
	ids := make([]string, len(request.Body.QuestionIds))
	for i, id := range request.Body.QuestionIds {
		ids[i] = id.String()
	}
	score, err := h.app.Commands.AcceptLate.Handle(ctx, command.AcceptLate{
		AttemptID: request.Id.String(), Actor: req, QuestionIDs: ids, Scope: httpapi.ScopeFromContext(ctx),
	})
	var missing *domain.LateAnswerMissingError
	var removed *domain.AnswerRemovedError
	switch {
	case errors.As(err, &missing):
		return openapi.AcceptLateAnswers400JSONResponse(noLateAnswer(ctx, missing.QuestionIDs)), nil
	case errors.Is(err, domain.ErrPaperInProgress):
		return openapi.AcceptLateAnswers400JSONResponse(noLateAnswer(ctx, ids)), nil
	case errors.As(err, &removed):
		return openapi.AcceptLateAnswers409JSONResponse(httpapi.ErrorWithDetails(ctx, openapi.ANSWERREMOVED, httpx.Text(ctx,
			"Câu trả lời đã được xoá theo chính sách lưu trữ của trung tâm, nên không thể tính.",
			"This answer was removed under the centre's retention policy, so it cannot be accepted."),
			questionIDsDetail(removed.QuestionIDs))), nil
	case errors.Is(err, domain.ErrPaperNotFound):
		return openapi.AcceptLateAnswers404JSONResponse{NotFoundJSONResponse: openapi.NotFoundJSONResponse(httpapi.NotFound(ctx, msgAttemptNotFound(ctx)))}, nil
	case errors.Is(err, domain.ErrPaperVoided):
		return openapi.AcceptLateAnswers409JSONResponse(attemptVoided(ctx)), nil
	case err != nil:
		return nil, err
	}
	return openapi.AcceptLateAnswers200JSONResponse(*toAPIScore(score)), nil
}

// questionIDsDetail names, in a refusal's details, the questions it is about.
func questionIDsDetail(ids []string) map[string]interface{} {
	return map[string]interface{}{"questionIds": append([]string{}, ids...)}
}

func noLateAnswer(ctx context.Context, questionIDs []string) openapi.ErrorResponse {
	details := make(map[string]interface{}, len(questionIDs))
	for _, id := range questionIDs {
		details[id] = httpx.Text(ctx, "Câu này không có câu trả lời đến muộn.", "This question has no late answer.")
	}
	return httpapi.ErrorWithDetails(ctx, openapi.VALIDATIONFAILED, httpx.Text(ctx,
		"Có câu không có câu trả lời đến muộn.", "A question has no late answer."), details)
}

func toAPILateAnswers(late map[string]domain.LateAnswer) (*map[string]openapi.LateAnswer, error) {
	if len(late) == 0 {
		return nil, nil
	}
	out := make(map[string]openapi.LateAnswer, len(late))
	for id, l := range late {
		answer, removed, err := storedAnswer(id, l.Payload)
		if err != nil {
			return nil, err
		}
		replaced, _, err := storedAnswer(id, l.Replaced)
		if err != nil {
			return nil, err
		}
		out[id] = openapi.LateAnswer{
			Answer: answer, AnswerRemoved: removed, TypedAt: l.TypedAt, ReceivedAt: l.ReceivedAt, LastHeardAt: l.LastHeardAt,
			ResultReleased: l.ResultReleased, AcceptedAt: l.AcceptedAt, AcceptedBy: l.AcceptedBy, Replaced: replaced,
		}
	}
	return &out, nil
}

func toAPIResultLateAnswer(id string, late *domain.LateAnswer) (*openapi.ResultLateAnswer, error) {
	if late == nil {
		return nil, nil
	}
	answer, removed, err := storedAnswer(id, late.Payload)
	if err != nil {
		return nil, err
	}
	return &openapi.ResultLateAnswer{
		Answer: answer, AnswerRemoved: removed, ReceivedAt: late.ReceivedAt, Accepted: late.AcceptedAt != nil,
	}, nil
}

// storedAnswer is a stored payload as the contract gives it: the answer, or nil
// and true for one the retention policy removed, and nil for none.
func storedAnswer(questionID string, payload []byte) (*openapi.Answer, *bool, error) {
	if len(payload) == 0 {
		return nil, nil, nil
	}
	if domain.AnswerRemoved(payload) {
		return nil, httpapi.Ptr(true), nil
	}
	var decoded openapi.Answer
	if err := json.Unmarshal(payload, &decoded); err != nil {
		return nil, nil, fmt.Errorf("decode stored answer for %s: %w", questionID, err)
	}
	return &decoded, nil, nil
}

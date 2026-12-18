package http

import (
	"context"

	"quizzivy/gen/openapi"
	"quizzivy/internal/modules/vocabulary/application/command"
	"quizzivy/internal/modules/vocabulary/domain"
	"quizzivy/internal/platform/httpapi"
)

// AddWordListClasses implements POST /teacher/word-lists/{id}/classes.
func (h Vocabulary) AddWordListClasses(ctx context.Context, request openapi.AddWordListClassesRequestObject) (openapi.AddWordListClassesResponseObject, error) {
	actor, err := h.actor(ctx)
	if err != nil {
		return nil, err
	}
	ids := make([]string, len(request.Body.ClassIds))
	for i, id := range request.Body.ClassIds {
		ids[i] = id.String()
	}
	classes, err := h.app.Commands.AddClasses.Handle(ctx, command.AddClasses{
		By: actor, ListID: request.Id.String(), ClassIDs: ids,
		Settings: domain.ClassSettings{NewWordsPerDay: httpapi.Ptr(int(request.Body.NewWordsPerDay)), DailyReminder: &request.Body.DailyReminder},
	})
	if err != nil {
		return refuse(ctx, err)
	}
	return openapi.AddWordListClasses200JSONResponse{Items: toClasses(ctx, classes)}, nil
}

// UpdateWordListClass implements PATCH
// /teacher/word-lists/{id}/classes/{classId}.
func (h Vocabulary) UpdateWordListClass(ctx context.Context, request openapi.UpdateWordListClassRequestObject) (openapi.UpdateWordListClassResponseObject, error) {
	actor, err := h.actor(ctx)
	if err != nil {
		return nil, err
	}
	class, err := h.app.Commands.UpdateClass.Handle(ctx, command.UpdateClass{
		By: actor, ListID: request.Id.String(), ClassID: request.ClassId.String(),
		Settings: domain.ClassSettings{NewWordsPerDay: (*int)(request.Body.NewWordsPerDay), DailyReminder: request.Body.DailyReminder},
	})
	if err != nil {
		return refuse(ctx, err)
	}
	return openapi.UpdateWordListClass200JSONResponse(toClasses(ctx, []domain.ClassProgress{class})[0]), nil
}

// RemoveWordListClass implements DELETE
// /teacher/word-lists/{id}/classes/{classId}.
func (h Vocabulary) RemoveWordListClass(ctx context.Context, request openapi.RemoveWordListClassRequestObject) (openapi.RemoveWordListClassResponseObject, error) {
	actor, err := h.actor(ctx)
	if err != nil {
		return nil, err
	}
	if _, err := h.app.Commands.RemoveClass.Handle(ctx, command.RemoveClass{By: actor, ListID: request.Id.String(), ClassID: request.ClassId.String()}); err != nil {
		return refuse(ctx, err)
	}
	return openapi.RemoveWordListClass204Response{}, nil
}

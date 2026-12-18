package http

import (
	"context"
	"encoding/json"

	"quizzivy/gen/openapi"
	mediadomain "quizzivy/internal/modules/media/domain"
	"quizzivy/internal/modules/vocabulary/application"
	"quizzivy/internal/modules/vocabulary/application/command"
	"quizzivy/internal/modules/vocabulary/application/query"
	"quizzivy/internal/modules/vocabulary/domain"
	"quizzivy/internal/platform/httpapi"
	"quizzivy/internal/platform/httpx"
	"quizzivy/internal/shared/access"
	"quizzivy/internal/shared/opt"
	"quizzivy/internal/shared/validation"
)

// Media is the media library as a word's recording is played through it.
type Media interface {
	Get(ctx context.Context, id string) (mediadomain.Asset, error)
	SignedURL(ctx context.Context, asset mediadomain.Asset) (string, error)
}

// Vocabulary implements the teacher-vocabulary operations.
type Vocabulary struct {
	app   *application.Application
	media Media
}

// NewVocabulary serves app. A nil one answers every operation 501; with a nil
// media no word shows its recording.
func NewVocabulary(app *application.Application, media Media) Vocabulary {
	return Vocabulary{app: app, media: media}
}

func (h Vocabulary) actor(ctx context.Context) (httpapi.Actor, error) {
	actor, ok := httpapi.ActorFromContext(ctx)
	if h.app == nil || !ok {
		return httpapi.Actor{}, httpx.ErrNotImplemented
	}
	return actor, nil
}

func readsFigures(ctx context.Context) bool {
	principal, _ := httpx.PrincipalFromContext(ctx)
	return principal.Access.Permissions.Has(access.PeopleStudentsRead)
}

func levelOf(level string) *openapi.QuestionLevel {
	if level == "" {
		return nil
	}
	return httpapi.Ptr(openapi.QuestionLevel(level))
}

func toList(list domain.List) openapi.WordList {
	return openapi.WordList{
		Id: httpapi.ParseUUID(list.ID), Name: list.Name, Level: levelOf(list.Level), Description: opt.String(list.Description),
		WordCount: list.WordCount, Access: openapi.ContentAccess(list.Access), SharedWith: list.SharedWith,
		Owner:     openapi.PersonRef{Id: httpapi.ParseUUID(list.OwnerID), Name: list.OwnerName},
		CreatedAt: list.CreatedAt, UpdatedAt: list.UpdatedAt,
	}
}

func clearable(field string, raw json.RawMessage) (*string, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	var text *string
	if err := json.Unmarshal(raw, &text); err != nil {
		return nil, validation.Refuse(field, "Giá trị phải là văn bản.", "The value must be text.")
	}
	if text == nil {
		return new(string), nil
	}
	return text, nil
}

// ListWordLists implements GET /teacher/word-lists: the caller's own lists.
func (h Vocabulary) ListWordLists(ctx context.Context, request openapi.ListWordListsRequestObject) (openapi.ListWordListsResponseObject, error) {
	actor, err := h.actor(ctx)
	if err != nil {
		return nil, err
	}
	listed, err := h.app.Queries.Lists.Handle(ctx, query.Lists{Filter: domain.ListFilter{
		UserID: actor.ID, Query: httpapi.DerefString(request.Params.Q), Page: opt.Int(request.Params.Page), Limit: opt.Int(request.Params.Limit),
		Figures: readsFigures(ctx),
	}})
	if err != nil {
		return nil, err
	}
	out := openapi.ListWordLists200JSONResponse{
		Items: make([]openapi.WordListSummary, len(listed.Items)), Page: listed.Page.Number, PageSize: listed.Page.Size, Total: listed.Page.Total,
	}
	for i, card := range listed.Items {
		list := toList(card.List)
		out.Items[i] = openapi.WordListSummary{
			Id: list.Id, Name: list.Name, Level: list.Level, WordCount: list.WordCount, Classes: refs(card.Classes),
			MasteredPercent: card.MasteredPercent, Access: list.Access, Owner: list.Owner, SharedWith: list.SharedWith, UpdatedAt: list.UpdatedAt,
		}
	}
	return out, nil
}

// CreateWordList implements POST /teacher/word-lists.
func (h Vocabulary) CreateWordList(ctx context.Context, request openapi.CreateWordListRequestObject) (openapi.CreateWordListResponseObject, error) {
	actor, err := h.actor(ctx)
	if err != nil || request.Body == nil {
		return nil, httpx.ErrNotImplemented
	}
	list, err := h.app.Commands.CreateList.Handle(ctx, command.CreateList{By: actor, Fields: domain.ListFields{
		Name: &request.Body.Name, Level: (*string)(request.Body.Level), Description: request.Body.Description,
	}})
	if err != nil {
		return refuse(ctx, err)
	}
	return openapi.CreateWordList201JSONResponse(toList(list)), nil
}

// GetWordList implements GET /teacher/word-lists/{id}.
func (h Vocabulary) GetWordList(ctx context.Context, request openapi.GetWordListRequestObject) (openapi.GetWordListResponseObject, error) {
	actor, err := h.actor(ctx)
	if err != nil {
		return nil, err
	}
	list, err := h.app.Queries.GetList.Handle(ctx, query.GetList{Scope: actor.Scope, ID: request.Id.String()})
	if err != nil {
		return refuse(ctx, err)
	}
	return openapi.GetWordList200JSONResponse(toList(list)), nil
}

// UpdateWordList implements PATCH /teacher/word-lists/{id}.
func (h Vocabulary) UpdateWordList(ctx context.Context, request openapi.UpdateWordListRequestObject) (openapi.UpdateWordListResponseObject, error) {
	actor, err := h.actor(ctx)
	if err != nil || request.Body == nil {
		return nil, httpx.ErrNotImplemented
	}
	fields := domain.ListFields{Name: request.Body.Name}
	if fields.Level, err = clearable("level", request.Body.Level); err != nil {
		return refuse(ctx, err)
	}
	if fields.Description, err = clearable("description", request.Body.Description); err != nil {
		return refuse(ctx, err)
	}
	list, err := h.app.Commands.UpdateList.Handle(ctx, command.UpdateList{By: actor, ID: request.Id.String(), Fields: fields})
	if err != nil {
		return refuse(ctx, err)
	}
	return openapi.UpdateWordList200JSONResponse(toList(list)), nil
}

// CopyWordList implements POST /teacher/word-lists/{id}/copy.
func (h Vocabulary) CopyWordList(ctx context.Context, request openapi.CopyWordListRequestObject) (openapi.CopyWordListResponseObject, error) {
	actor, err := h.actor(ctx)
	if err != nil {
		return nil, err
	}
	list, err := h.app.Commands.CopyList.Handle(ctx, command.CopyList{By: actor, ID: request.Id.String()})
	if err != nil {
		return refuse(ctx, err)
	}
	return openapi.CopyWordList201JSONResponse(toList(list)), nil
}

// DeleteWordList implements DELETE /teacher/word-lists/{id}.
func (h Vocabulary) DeleteWordList(ctx context.Context, request openapi.DeleteWordListRequestObject) (openapi.DeleteWordListResponseObject, error) {
	actor, err := h.actor(ctx)
	if err != nil {
		return nil, err
	}
	if _, err := h.app.Commands.DeleteList.Handle(ctx, command.DeleteList{By: actor, ID: request.Id.String()}); err != nil {
		return refuse(ctx, err)
	}
	return openapi.DeleteWordList204Response{}, nil
}

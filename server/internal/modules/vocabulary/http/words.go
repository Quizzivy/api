package http

import (
	"context"
	"errors"

	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"

	"quizzivy/gen/openapi"
	mediadomain "quizzivy/internal/modules/media/domain"
	mediahttp "quizzivy/internal/modules/media/http"
	"quizzivy/internal/modules/vocabulary/application/command"
	"quizzivy/internal/modules/vocabulary/application/query"
	"quizzivy/internal/modules/vocabulary/domain"
	"quizzivy/internal/platform/httpapi"
	"quizzivy/internal/platform/httpx"
	"quizzivy/internal/shared/opt"
	"quizzivy/internal/shared/validation"
)

func toWord(word domain.Word) openapi.Word {
	out := openapi.Word{Id: httpapi.ParseUUID(word.ID), Term: word.Term, Meaning: opt.String(word.Meaning), Example: opt.String(word.Example)}
	if word.PartOfSpeech != "" {
		out.PartOfSpeech = httpapi.Ptr(openapi.PartOfSpeech(word.PartOfSpeech))
	}
	if word.AudioAssetID != "" {
		out.AudioAssetId = httpapi.Ptr(httpapi.RawUUID(word.AudioAssetID))
	}
	return out
}

func (h Vocabulary) withAudio(ctx context.Context, word domain.Word) (openapi.Word, error) {
	out := toWord(word)
	if h.media == nil || word.AudioAssetID == "" {
		return out, nil
	}
	asset, err := h.media.Get(ctx, word.AudioAssetID)
	if errors.Is(err, mediadomain.ErrNotFound) {
		return out, nil
	}
	if err != nil {
		return out, err
	}
	url, err := h.media.SignedURL(ctx, asset)
	if err != nil {
		return out, err
	}
	out.Audio = httpapi.Ptr(mediahttp.ToAPIMediaAsset(asset, url))
	return out, nil
}

// ListWords implements GET /teacher/word-lists/{id}/words.
func (h Vocabulary) ListWords(ctx context.Context, request openapi.ListWordsRequestObject) (openapi.ListWordsResponseObject, error) {
	actor, err := h.actor(ctx)
	if err != nil {
		return nil, err
	}
	figures := readsFigures(ctx)
	filter := domain.WordFilter{
		ListID: request.Id.String(), Query: httpapi.DerefString(request.Params.Q), Page: opt.Int(request.Params.Page), Limit: opt.Int(request.Params.Limit),
		Figures: figures,
	}
	if request.Params.Band != nil {
		if !figures {
			return refuse(ctx, errFigures)
		}
		filter.Band = domain.Band(*request.Params.Band)
	}
	listed, err := h.app.Queries.Words.Handle(ctx, query.Words{Scope: actor.Scope, Filter: filter})
	if err != nil {
		return refuse(ctx, err)
	}
	out := openapi.ListWords200JSONResponse{
		Items: make([]openapi.WordRow, len(listed.Items)), Page: listed.Page.Number, PageSize: listed.Page.Size, Total: listed.Page.Total,
	}
	for i, row := range listed.Items {
		word, err := h.withAudio(ctx, row.Word)
		if err != nil {
			return nil, err
		}
		out.Items[i] = openapi.WordRow{
			Id: word.Id, Term: word.Term, PartOfSpeech: word.PartOfSpeech, Meaning: word.Meaning, Example: word.Example, AudioAssetId: word.AudioAssetId, Audio: word.Audio,
		}
		if row.Tally != nil {
			out.Items[i].KnownPercent = httpapi.Ptr(row.Tally.KnownPercent())
			out.Items[i].Band = httpapi.Ptr(openapi.WordBand(row.Tally.Band()))
		}
	}
	return out, nil
}

// AddWord implements POST /teacher/word-lists/{id}/words.
func (h Vocabulary) AddWord(ctx context.Context, request openapi.AddWordRequestObject) (openapi.AddWordResponseObject, error) {
	actor, err := h.actor(ctx)
	if err != nil || request.Body == nil {
		return nil, httpx.ErrNotImplemented
	}
	word, err := h.app.Commands.AddWord.Handle(ctx, command.AddWord{By: actor, ListID: request.Id.String(), Fields: domain.WordFields{
		Term: &request.Body.Term, PartOfSpeech: (*string)(request.Body.PartOfSpeech), Meaning: request.Body.Meaning, Example: request.Body.Example,
		AudioAssetID: idText(request.Body.AudioAssetId),
	}})
	if err != nil {
		return refuse(ctx, err)
	}
	added, err := h.withAudio(ctx, word)
	return openapi.AddWord201JSONResponse(added), err
}

func idText(id *openapi_types.UUID) *string {
	if id == nil {
		return nil
	}
	return httpapi.Ptr(id.String())
}

func wordFieldsOf(body openapi.UpdateWordJSONRequestBody) (fields domain.WordFields, err error) {
	fields.Term = body.Term
	if fields.PartOfSpeech, err = clearable("partOfSpeech", body.PartOfSpeech); err != nil {
		return fields, err
	}
	if fields.Meaning, err = clearable("meaning", body.Meaning); err != nil {
		return fields, err
	}
	if fields.Example, err = clearable("example", body.Example); err != nil {
		return fields, err
	}
	if fields.AudioAssetID, err = clearable("audioAssetId", body.AudioAssetId); err != nil || opt.Deref(fields.AudioAssetID) == "" {
		return fields, err
	}
	id, err := uuid.Parse(*fields.AudioAssetID)
	if err != nil {
		return fields, validation.Refuse("audioAssetId", "Mã tệp không hợp lệ.", "The file id is not valid.")
	}
	fields.AudioAssetID = httpapi.Ptr(id.String())
	return fields, nil
}

// UpdateWord implements PATCH /teacher/words/{id}.
func (h Vocabulary) UpdateWord(ctx context.Context, request openapi.UpdateWordRequestObject) (openapi.UpdateWordResponseObject, error) {
	actor, err := h.actor(ctx)
	if err != nil || request.Body == nil {
		return nil, httpx.ErrNotImplemented
	}
	fields, err := wordFieldsOf(*request.Body)
	if err != nil {
		return refuse(ctx, err)
	}
	word, err := h.app.Commands.UpdateWord.Handle(ctx, command.UpdateWord{By: actor, ID: request.Id.String(), Fields: fields})
	if err != nil {
		return refuse(ctx, err)
	}
	updated, err := h.withAudio(ctx, word)
	return openapi.UpdateWord200JSONResponse(updated), err
}

// DeleteWord implements DELETE /teacher/words/{id}.
func (h Vocabulary) DeleteWord(ctx context.Context, request openapi.DeleteWordRequestObject) (openapi.DeleteWordResponseObject, error) {
	actor, err := h.actor(ctx)
	if err != nil {
		return nil, err
	}
	if _, err := h.app.Commands.DeleteWord.Handle(ctx, command.DeleteWord{By: actor, ID: request.Id.String()}); err != nil {
		return refuse(ctx, err)
	}
	return openapi.DeleteWord204Response{}, nil
}

// BulkWords implements POST /teacher/word-lists/{id}/words/bulk.
func (h Vocabulary) BulkWords(ctx context.Context, request openapi.BulkWordsRequestObject) (openapi.BulkWordsResponseObject, error) {
	actor, err := h.actor(ctx)
	if err != nil || request.Body == nil {
		return nil, httpx.ErrNotImplemented
	}
	if httpapi.RepeatsAnID(request.Body.WordIds) {
		return refuse(ctx, validation.Refuse("wordIds", "Mỗi từ chỉ được nêu một lần.", "Each word can be named only once."))
	}
	bulk := domain.Bulk{Action: domain.BulkAction(request.Body.Action), TargetListID: opt.Deref(idText(request.Body.TargetListId))}
	for _, id := range request.Body.WordIds {
		bulk.WordIDs = append(bulk.WordIDs, id.String())
	}
	result, err := h.app.Commands.BulkWords.Handle(ctx, command.BulkWords{By: actor, ListID: request.Id.String(), Bulk: bulk})
	if err != nil {
		return refuse(ctx, err)
	}
	out := openapi.WordBulkResult{Done: result.Done}
	out.Failed = append(out.Failed, make([]struct {
		Reason openapi.WordBulkResultFailedReason `json:"reason"`
		WordId openapi.Uuid                       `json:"wordId"`
	}, len(result.Failed))...)
	for i, failure := range result.Failed {
		out.Failed[i].WordId, out.Failed[i].Reason = httpapi.ParseUUID(failure.WordID), openapi.WordBulkResultFailedReason(failure.Fault)
	}
	return openapi.BulkWords200JSONResponse(out), nil
}

package command

import (
	"context"

	"quizzivy/internal/modules/vocabulary/application/internal/support"
	"quizzivy/internal/modules/vocabulary/domain"
	"quizzivy/internal/shared/actor"
	"quizzivy/internal/shared/cqrs"
)

// AddWord puts a word at the end of a list.
type AddWord struct {
	By     actor.Actor
	ListID string
	Fields domain.WordFields
}

type AddWordHandler struct{ *support.Service }

func (h AddWordHandler) Handle(ctx context.Context, cmd AddWord) (domain.Word, error) {
	if cmd.Fields.Term == nil {
		cmd.Fields.Term = new(string)
	}
	fields, err := cmd.Fields.Clean()
	if err != nil {
		return domain.Word{}, err
	}
	if err := h.CheckRecording(ctx, cmd.By, fields); err != nil {
		return domain.Word{}, err
	}
	return h.Repo.AddWord(ctx, h.Write(cmd.By), cmd.ListID, fields)
}

// UpdateWord changes a word.
type UpdateWord struct {
	By     actor.Actor
	ID     string
	Fields domain.WordFields
}

type UpdateWordHandler struct{ *support.Service }

func (h UpdateWordHandler) Handle(ctx context.Context, cmd UpdateWord) (domain.Word, error) {
	fields, err := cmd.Fields.Clean()
	if err != nil {
		return domain.Word{}, err
	}
	if err := h.CheckRecording(ctx, cmd.By, fields); err != nil {
		return domain.Word{}, err
	}
	return h.Repo.UpdateWord(ctx, h.Write(cmd.By), cmd.ID, fields)
}

// DeleteWord removes a word and what students know of it.
type DeleteWord struct {
	By actor.Actor
	ID string
}

type DeleteWordHandler struct{ *support.Service }

func (h DeleteWordHandler) Handle(ctx context.Context, cmd DeleteWord) (cqrs.Nothing, error) {
	return cqrs.Nothing{}, h.Repo.DeleteWord(ctx, h.Write(cmd.By), cmd.ID)
}

// BulkWords moves, resets or deletes some of a list's words.
type BulkWords struct {
	By     actor.Actor
	ListID string
	Bulk   domain.Bulk
}

type BulkWordsHandler struct{ *support.Service }

func (h BulkWordsHandler) Handle(ctx context.Context, cmd BulkWords) (domain.BulkResult, error) {
	if err := cmd.Bulk.Check(cmd.ListID); err != nil {
		return domain.BulkResult{}, err
	}
	return h.Repo.BulkWords(ctx, h.Write(cmd.By), cmd.ListID, cmd.Bulk)
}

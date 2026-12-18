// Package command holds the vocabulary module's writes.
package command

import (
	"context"

	"quizzivy/internal/modules/vocabulary/application/internal/support"
	"quizzivy/internal/modules/vocabulary/domain"
	"quizzivy/internal/shared/actor"
	"quizzivy/internal/shared/cqrs"
)

// CreateList makes an empty list owned by the actor.
type CreateList struct {
	By     actor.Actor
	Fields domain.ListFields
}

type CreateListHandler struct{ *support.Service }

func (h CreateListHandler) Handle(ctx context.Context, cmd CreateList) (domain.List, error) {
	fields, err := named(cmd.Fields)
	if err != nil {
		return domain.List{}, err
	}
	return h.Repo.CreateList(ctx, h.Write(cmd.By), fields)
}

func named(fields domain.ListFields) (domain.ListFields, error) {
	if fields.Name == nil {
		fields.Name = new(string)
	}
	return fields.Clean()
}

// UpdateList changes a list's name, level or description.
type UpdateList struct {
	By     actor.Actor
	ID     string
	Fields domain.ListFields
}

type UpdateListHandler struct{ *support.Service }

func (h UpdateListHandler) Handle(ctx context.Context, cmd UpdateList) (domain.List, error) {
	fields, err := cmd.Fields.Clean()
	if err != nil {
		return domain.List{}, err
	}
	return h.Repo.UpdateList(ctx, h.Write(cmd.By), cmd.ID, fields)
}

// DeleteList removes a list no class practises and no lesson uses.
type DeleteList struct {
	By actor.Actor
	ID string
}

type DeleteListHandler struct{ *support.Service }

func (h DeleteListHandler) Handle(ctx context.Context, cmd DeleteList) (cqrs.Nothing, error) {
	return cqrs.Nothing{}, h.Repo.DeleteList(ctx, h.Write(cmd.By), cmd.ID)
}

// CopyList makes a list of the actor's with the words of any list they can read.
type CopyList struct {
	By actor.Actor
	ID string
}

type CopyListHandler struct{ *support.Service }

func (h CopyListHandler) Handle(ctx context.Context, cmd CopyList) (domain.List, error) {
	return h.Repo.CopyList(ctx, h.Write(cmd.By), cmd.ID)
}

// ImportWords adds a sheet's words to the list ListID, or to a new one that
// New describes when ListID is empty. A Preview answers the same and writes
// nothing.
type ImportWords struct {
	By      actor.Actor
	ListID  string
	New     domain.ListFields
	Sheet   []domain.SheetRow
	Preview bool
}

type ImportWordsHandler struct{ *support.Service }

func (h ImportWordsHandler) Handle(ctx context.Context, cmd ImportWords) (domain.Imported, error) {
	if cmd.ListID != "" {
		return h.Repo.ImportWords(ctx, h.Write(cmd.By), cmd.ListID, cmd.Sheet, cmd.Preview)
	}
	fields, err := named(cmd.New)
	if err != nil {
		return domain.Imported{}, err
	}
	return h.Repo.ImportNewList(ctx, h.Write(cmd.By), fields, cmd.Sheet, cmd.Preview)
}

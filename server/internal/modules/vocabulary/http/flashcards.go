package http

import (
	"context"
	"time"

	openapi_types "github.com/oapi-codegen/runtime/types"

	"quizzivy/gen/openapi"
	"quizzivy/internal/modules/vocabulary/application/command"
	"quizzivy/internal/modules/vocabulary/application/query"
	"quizzivy/internal/modules/vocabulary/domain"
	"quizzivy/internal/shared/opt"
)

// GetFlashcards implements GET /app/flashcards.
func (h Vocabulary) GetFlashcards(ctx context.Context, _ openapi.GetFlashcardsRequestObject) (openapi.GetFlashcardsResponseObject, error) {
	actor, err := h.actor(ctx)
	if err != nil {
		return nil, err
	}
	home, err := h.app.Queries.Home.Handle(ctx, query.Home{StudentID: actor.ID})
	if err != nil {
		return nil, err
	}
	return openapi.GetFlashcards200JSONResponse(toHome(home)), nil
}

func toHome(home domain.PracticeHome) openapi.FlashcardsHome {
	out := openapi.FlashcardsHome{Minutes: home.Minutes(), Lists: make([]openapi.FlashcardList, len(home.Lists))}
	out.DueToday.Total, out.DueToday.Review, out.DueToday.New = home.Total(), home.Review, home.New
	if home.NextDue != nil {
		out.NextDue = &struct {
			Count int               `json:"count"`
			On    openapi.LocalDate `json:"on"`
		}{Count: home.NextDue.Count, On: date(home.NextDue.Day)}
	}
	for i, list := range home.Lists {
		out.Lists[i] = openapi.FlashcardList{
			Id: ref(domain.Use{ID: list.ID}).Id, Name: list.Name, Class: ref(list.Class), Words: list.Words, Known: list.Known, Due: list.Due(),
		}
	}
	out.Streak.Current = home.Streak
	for _, day := range home.Week {
		out.Streak.Week = append(out.Streak.Week, struct {
			Date      openapi.LocalDate `json:"date"`
			Practised bool              `json:"practised"`
		}{date(day.Day), day.Practised})
	}
	return out
}

func date(day time.Time) openapi_types.Date { return openapi_types.Date{Time: day} }

// GetFlashcardSession implements GET /app/flashcards/session.
func (h Vocabulary) GetFlashcardSession(ctx context.Context, request openapi.GetFlashcardSessionRequestObject) (openapi.GetFlashcardSessionResponseObject, error) {
	actor, err := h.actor(ctx)
	if err != nil {
		return nil, err
	}
	session, err := h.app.Queries.Session.Handle(ctx, query.Session{
		StudentID: actor.ID, ListID: opt.Deref(idText(request.Params.ListId)), LessonID: opt.Deref(idText(request.Params.LessonId)),
	})
	if err != nil {
		return refuse(ctx, err)
	}
	out := openapi.GetFlashcardSession200JSONResponse{Cards: make([]openapi.Flashcard, len(session.Cards)), Remaining: session.Remaining}
	for i, card := range session.Cards {
		word, next := toWord(card.Word), domain.Preview(card.Review)
		out.Cards[i] = openapi.Flashcard{
			WordId: word.Id, Term: word.Term, PartOfSpeech: word.PartOfSpeech, Meaning: word.Meaning, Example: word.Example,
			AudioAssetId: word.AudioAssetId, IsNew: card.IsNew,
			Intervals: openapi.FlashcardIntervals{Hard: days(next.Hard), Good: days(next.Good), Easy: days(next.Easy)},
		}
	}
	return out, nil
}

func days(interval time.Duration) int { return int(interval / (24 * time.Hour)) }

var grades = map[openapi.FlashcardGrade]domain.Grade{"again": domain.Again, "hard": domain.Hard, "good": domain.Good, "easy": domain.Easy}

// ReviewFlashcard implements POST /app/flashcards/reviews.
func (h Vocabulary) ReviewFlashcard(ctx context.Context, request openapi.ReviewFlashcardRequestObject) (openapi.ReviewFlashcardResponseObject, error) {
	actor, err := h.actor(ctx)
	if err != nil {
		return nil, err
	}
	scheduled, err := h.app.Commands.Review.Handle(ctx, command.Review{
		StudentID: actor.ID, WordID: request.Body.WordId.String(), ReviewID: request.Body.ReviewId.String(),
		LessonID: opt.Deref(idText(request.Body.LessonId)), Grade: grades[request.Body.Grade],
	})
	if err != nil {
		return refuse(ctx, err)
	}
	return openapi.ReviewFlashcard200JSONResponse{DueAt: scheduled.DueAt, IntervalDays: scheduled.IntervalDays, Known: scheduled.Known}, nil
}
